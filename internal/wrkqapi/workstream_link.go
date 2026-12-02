//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/id"
	"github.com/lherron/wrkq/internal/nodeauth"
	"github.com/lherron/wrkq/internal/store"
)

const nsWorkstreamLinkTask = "wrkq.workstream.linkTask"

func (a *API) TaskCreateLinked(ctx context.Context, p TaskCreateLinkedParams) (*TaskCreateLinkedResult, error) {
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
	hash := linkedCreateHash(ctx, "explicit", p, attr)
	return taskWriteWithReceipt(a, nsTaskCreate, p.IdempotencyKey, hash, nil,
		func(tx *sql.Tx, writer *store.TaskWriter) (*TaskCreateLinkedResult, error) {
			return a.createAndCoverTask(ctx, tx, writer, attr, p)
		})
}

func linkedCreateHash(ctx context.Context, mode string, p TaskCreateLinkedParams, attr attribution.Attribution) string {
	p.IdempotencyKey = ""
	node, _ := nodeauth.FromContext(ctx)
	return canonicalRequestHash(struct {
		Mode    string
		Request TaskCreateLinkedParams
		Caller  attribution.Attribution
		Node    string
	}{mode, p, attr, node})
}

func (a *API) createAndCoverTask(ctx context.Context, tx *sql.Tx, writer *store.TaskWriter, attr attribution.Attribution, p TaskCreateLinkedParams) (*TaskCreateLinkedResult, error) {
	ws, err := openWorkstreamOn(ctx, tx, p.WorkstreamID)
	if err != nil {
		return nil, err
	}
	if p.Kind == "workstream" || p.State == string(domain.StateDeleted) {
		return nil, NewValidationError("linked creation requires a non-deleted task", nil)
	}
	task, err := a.createTaskTx(ctx, tx, writer, attr, p.TaskCreateParams)
	if err != nil {
		return nil, err
	}
	result, err := appendWorkstreamTask(ctx, tx, writer, attr, ws, task.ID)
	if err != nil {
		return nil, err
	}
	return &TaskCreateLinkedResult{Task: task, Workstream: result.Workstream}, nil
}

func (a *API) WorkstreamLinkTask(ctx context.Context, p WorkstreamLinkTaskParams) (*WorkstreamLinkTaskResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateWorkstreamLinkRequest(p.WorkstreamID, p.IdempotencyKey); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(p.TaskID, "T-") || !id.IsTask(p.TaskID) {
		return nil, NewValidationError("taskId must be a canonical T- id", map[string]any{"field": "taskId"})
	}
	attr, err := a.workstreamLinkAttribution(ctx, "")
	if err != nil {
		return nil, err
	}
	hp := p
	hp.IdempotencyKey = ""
	node, _ := nodeauth.FromContext(ctx)
	hash := canonicalRequestHash(struct {
		Request WorkstreamLinkTaskParams
		Caller  attribution.Attribution
		Node    string
	}{hp, attr, node})
	return taskWriteWithReceipt(a, nsWorkstreamLinkTask, p.IdempotencyKey, hash, nil,
		func(tx *sql.Tx, writer *store.TaskWriter) (*WorkstreamLinkTaskResult, error) {
			ws, err := openWorkstreamOn(ctx, tx, p.WorkstreamID)
			if err != nil {
				return nil, err
			}
			if ws.ID == p.TaskID {
				return nil, NewValidationError("a workstream cannot link itself", map[string]any{"field": "taskId"})
			}
			var kind, state string
			err = tx.QueryRowContext(ctx, "SELECT kind, state FROM tasks WHERE id = ?", p.TaskID).Scan(&kind, &state)
			if err == sql.ErrNoRows || state == string(domain.StateDeleted) {
				return nil, NewNotFoundError(p.TaskID, "task")
			}
			if err != nil {
				return nil, NewInternalError(err)
			}
			if kind == "workstream" {
				return nil, NewValidationError("taskId must name a task", map[string]any{"field": "taskId"})
			}
			return appendWorkstreamTask(ctx, tx, writer, attr, ws, p.TaskID)
		})
}

func validateWorkstreamLinkRequest(workstreamID, key string) error {
	if !id.IsTask(workstreamID) || strings.Contains(workstreamID, ".") {
		return NewValidationError("workstreamId must be a canonical W- or legacy T- id", map[string]any{"field": "workstreamId"})
	}
	if strings.TrimSpace(key) == "" {
		return NewValidationError("idempotencyKey is required", map[string]any{"field": "idempotencyKey"})
	}
	return nil
}

func (a *API) workstreamLinkAttribution(ctx context.Context, principal string) (attribution.Attribution, error) {
	attr, err := a.attributionFor(ctx, "")
	if err != nil || strings.TrimSpace(principal) == "" {
		return attr, err
	}
	requested, err := a.principalAttribution(ctx, principal)
	if err != nil {
		return attr, err
	}
	if requested.PrincipalRef != attr.PrincipalRef {
		return attr, NewValidationError("principalRef must match the caller principal", map[string]any{"field": "principalRef"})
	}
	return attr, nil
}

func openWorkstreamOn(ctx context.Context, tx *sql.Tx, workstreamID string) (*WrkqTask, error) {
	var uuid, kind, state string
	err := tx.QueryRowContext(ctx, "SELECT uuid, kind, state FROM tasks WHERE id = ?", workstreamID).Scan(&uuid, &kind, &state)
	if err == sql.ErrNoRows {
		return nil, NewNotFoundError(workstreamID, "workstream")
	}
	if err != nil {
		return nil, NewInternalError(err)
	}
	if kind != "workstream" {
		return nil, NewValidationError("workstreamId must name a workstream", map[string]any{"field": "workstreamId"})
	}
	if domain.IsTaskTerminal(state) {
		return nil, NewWrongStateMessageError("workstream must be nonterminal", map[string]any{"workstreamId": workstreamID, "state": state})
	}
	return loadTaskOn(ctx, tx, uuid)
}

func appendWorkstreamTask(ctx context.Context, tx *sql.Tx, writer *store.TaskWriter, attr attribution.Attribution, ws *WrkqTask, taskID string) (*WorkstreamLinkTaskResult, error) {
	var covers TaskCovers
	if ws.Covers != nil {
		covers = *ws.Covers
	}
	if slices.Contains(covers.Tasks, taskID) {
		return &WorkstreamLinkTaskResult{Workstream: ws, Added: false}, nil
	}
	// Preserve retained references verbatim. Unlike a covers replacement, only
	// the new task is subject to validation.
	covers.Tasks = append(covers.Tasks, taskID)
	raw, err := json.Marshal(covers)
	if err != nil {
		return nil, NewInternalError(err)
	}
	if _, err := writer.Update(attr, ws.UUID, map[string]any{"covers": string(raw)}, ws.ETag, nil); err != nil {
		return nil, mapStoreError(err, ws.ID)
	}
	snapshot, err := loadTaskOn(ctx, tx, ws.UUID)
	if err != nil {
		return nil, err
	}
	return &WorkstreamLinkTaskResult{Workstream: snapshot, Added: true}, nil
}
