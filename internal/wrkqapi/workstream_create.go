//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/id"
	"github.com/lherron/wrkq/internal/scope"
	"github.com/lherron/wrkq/internal/store"
)

func (a *API) TaskCreateFromWorkstream(ctx context.Context, p TaskCreateLinkedParams) (*TaskCreateFromWorkstreamResult, error) {
	if err := validateCreateTitle(ctx, p.Title); err != nil {
		return nil, err
	}
	if err := validateWorkstreamLinkRequest(p.WorkstreamID, p.IdempotencyKey); err != nil {
		return nil, err
	}
	attr, err := a.workstreamLinkAttribution(ctx, p.PrincipalRef)
	if err != nil {
		return nil, err
	}
	seat, err := scope.ParseScopeHandle(attr.ScopeRef)
	if err != nil || !strings.HasPrefix(p.WorkstreamID, "W-") || seat.TaskID != p.WorkstreamID {
		return nil, NewValidationError("caller scope must name the requested W- workstream", map[string]any{"field": "workstreamId"})
	}

	hash := linkedCreateHash(ctx, "automatic", p, attr)
	return taskWriteWithReceipt(a, nsTaskCreate, p.IdempotencyKey, hash,
		func(tx *sql.Tx) (*TaskCreateFromWorkstreamResult, error) {
			return legacyWorkstreamCreateReplay(ctx, tx, p, attr)
		},
		func(tx *sql.Tx, writer *store.TaskWriter) (*TaskCreateFromWorkstreamResult, error) {
			result, err := a.createAndCoverTask(ctx, tx, writer, attr, p)
			if err != nil {
				return nil, err
			}
			return &TaskCreateFromWorkstreamResult{Task: result.Task, Workstream: result.Workstream}, nil
		})
}

func legacyWorkstreamCreateReplay(ctx context.Context, tx *sql.Tx, p TaskCreateLinkedParams, attr attribution.Attribution) (*TaskCreateFromWorkstreamResult, error) {
	raw, found, err := idempotentReplayOn(tx, nsTaskCreate, p.IdempotencyKey, ordinaryCreateHash(p.TaskCreateParams))
	if err != nil {
		return nil, err
	}
	conflict := NewConflictError("idempotency key has no matching ordinary receipt with workstream caller provenance",
		map[string]any{"idempotencyKey": p.IdempotencyKey})
	var task WrkqTask
	if !found || json.Unmarshal(raw, &task) != nil || !id.IsUUID(task.UUID) || !id.IsTask(task.ID) {
		return nil, conflict
	}
	// A forced UUID can be used again after a purge. Require a single
	// creation event so a later reuse cannot supply the receipt's provenance.
	var eventCount int
	var principal, storedScope sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*), MIN(principal_ref), MIN(scope_ref) FROM event_log
		WHERE resource_type = 'task' AND resource_uuid = ? AND event_type = 'task.created'`, task.UUID).
		Scan(&eventCount, &principal, &storedScope)
	if err != nil {
		return nil, NewInternalError(err)
	}
	normalized, err := NormalizeCallerScopeRef(storedScope.String)
	if eventCount != 1 || err != nil || principal.String != attr.PrincipalRef || normalized != attr.ScopeRef {
		return nil, conflict
	}
	return &TaskCreateFromWorkstreamResult{Task: &task, LegacyReplay: true}, nil
}
