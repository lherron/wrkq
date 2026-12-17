//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/lherron/wrkq/internal/cursor"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/events"
	"github.com/lherron/wrkq/internal/selectors"
	"github.com/lherron/wrkq/internal/store"
	"github.com/lherron/wrkq/internal/webhooks"
)

const nsCommentAdd = "wrkq.comment.add"

// CommentAdd appends a comment to exactly one task or container and returns the
// WrkqComment DTO.
// With an idempotencyKey, the comment, event, and result receipt commit together.
func (a *API) CommentAdd(ctx context.Context, p CommentAddParams) (*WrkqComment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Body) == "" {
		return nil, NewValidationError("comment body is required", map[string]any{
			"field":    "body",
			"expected": "non-empty string",
		})
	}
	if err := domain.ValidateCommentKind(p.Kind); err != nil {
		return nil, NewValidationError(err.Error(), map[string]any{"field": "kind"})
	}
	tx, err := a.db.Begin()
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()

	var requestHash string
	if p.IdempotencyKey != "" {
		hp := p
		hp.IdempotencyKey = ""
		requestHash = canonicalRequestHash(hp)
		if raw, ok, rerr := idempotentReplayOn(tx, nsCommentAdd, p.IdempotencyKey, requestHash); rerr != nil {
			return nil, rerr
		} else if ok {
			var dto WrkqComment
			if uerr := json.Unmarshal(raw, &dto); uerr != nil {
				return nil, NewInternalError(uerr)
			}
			return &dto, nil
		}
	}

	parent, err := resolveCommentParentOn(tx, p.Task, p.Container)
	if err != nil {
		return nil, err
	}
	attr, aerr := a.attributionForScope(ctx, p.Actor, p.ScopeRef)
	if aerr != nil {
		return nil, aerr
	}
	if p.Session != nil && (attr.ScopeRef == "" || !p.Session.Valid()) {
		return nil, NewValidationError("session requires a stored scope and valid host session id and generation", map[string]any{"field": "session"})
	}

	var metaStr *string
	if p.Meta != nil {
		metaStr = metaString(p.Meta)
	}
	eventsWriter := events.NewWriter(a.db.DB)
	result, err := a.store.Comments.CreateTxWithAttribution(tx, eventsWriter, attr, store.CommentCreateParams{
		TaskUUID:      parent.taskUUID,
		ContainerUUID: parent.containerUUID,
		Kind:          p.Kind,
		Body:          p.Body,
		Meta:          metaStr,
		HostSessionID: sessionHostID(p.Session),
		Generation:    sessionGeneration(p.Session),
	})
	if err != nil {
		return nil, mapStoreError(err, parent.selector)
	}
	dto, err := loadCommentOn(tx, result.UUID, parent.taskID, parent.containerID)
	if err != nil {
		return nil, err
	}
	if p.IdempotencyKey != "" {
		if serr := idempotentStoreOn(tx, nsCommentAdd, p.IdempotencyKey, requestHash, dto); serr != nil {
			return nil, serr
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, NewInternalError(err)
	}
	eventsWriter.RunAfterCommit(a.db)
	if parent.taskUUID != "" {
		webhooks.DispatchCommentCreated(a.db, parent.taskUUID, result.EventMeta, attr.PrincipalRef, "rpc")
	}
	return dto, nil
}

// CommentList returns a paginated list of WrkqComment DTOs for one task or
// container.
func (a *API) CommentList(ctx context.Context, p CommentListParams) (*WrkqCommentListResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parent, err := resolveCommentParentOn(a.db, p.Task, p.Container)
	if err != nil {
		return nil, err
	}

	parentColumn, parentUUID := "task_uuid", parent.taskUUID
	if parent.containerUUID != "" {
		parentColumn, parentUUID = "container_uuid", parent.containerUUID
	}
	where := []string{parentColumn + " = ?"}
	args := []any{parentUUID}
	if !p.IncludeDeleted {
		where = append(where, "deleted_at IS NULL")
	}

	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	page, err := cursor.Apply(p.Cursor, cursor.ApplyOptions{
		SortFields: []string{"created_at"},
		SQLFields:  []string{"created_at"},
		Descending: []bool{false},
		IDField:    "id",
		Limit:      limit,
	})
	if err != nil {
		return nil, NewValidationError("invalid cursor", map[string]any{"field": "cursor"})
	}
	if page.WhereClause != "" {
		where = append(where, page.WhereClause)
		args = append(args, page.Params...)
	}

	query := "SELECT uuid, id, task_uuid, container_uuid, kind, body, meta, etag, created_at, updated_at, deleted_at, created_by_principal_ref, created_by_host_session_id, created_by_generation FROM comments"
	query += " WHERE " + strings.Join(where, " AND ")
	query += " " + page.OrderByClause
	if page.LimitClause != "" {
		query += " " + page.LimitClause
		args = append(args, *page.LimitParam)
	}

	rows, err := a.db.Query(query, args...)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()

	items := []WrkqComment{}
	for rows.Next() {
		c, _, scanErr := scanCommentRow(rows, parent.taskID, parent.containerID)
		if scanErr != nil {
			return nil, NewInternalError(scanErr)
		}
		items = append(items, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, NewInternalError(err)
	}

	result := &WrkqCommentListResult{Items: items}
	if len(items) > limit {
		result.Items = items[:limit]
		anchor := result.Items[limit-1]
		next, cerr := cursor.BuildNextCursor([]string{"created_at"}, []any{anchor.createdAtRaw}, anchor.ID)
		if cerr == nil {
			result.NextCursor = next
		}
	}
	return result, nil
}

func taskFriendlyIDOn(q taskQueryer, taskUUID string) (string, error) {
	var taskID string
	err := q.QueryRow("SELECT id FROM tasks WHERE uuid = ?", taskUUID).Scan(&taskID)
	if err == sql.ErrNoRows {
		return "", NewNotFoundError(taskUUID, "task")
	}
	if err != nil {
		return "", NewInternalError(err)
	}
	return taskID, nil
}

func resolveCommentParentOn(q taskQueryer, taskSelector, containerSelector string) (resolvedCommentParent, error) {
	if (strings.TrimSpace(taskSelector) == "") == (strings.TrimSpace(containerSelector) == "") {
		return resolvedCommentParent{}, NewValidationError(
			"exactly one of task or container is required",
			map[string]any{"fields": []string{"task", "container"}},
		)
	}
	if taskSelector != "" {
		taskUUID, err := resolveTaskUUIDOn(q, taskSelector)
		if err != nil {
			return resolvedCommentParent{}, err
		}
		taskID, err := taskFriendlyIDOn(q, taskUUID)
		if err != nil {
			return resolvedCommentParent{}, err
		}
		return resolvedCommentParent{selector: taskSelector, taskUUID: taskUUID, taskID: taskID}, nil
	}

	containerUUID, _, err := selectors.ResolveContainer(q, containerSelector)
	if err != nil {
		return resolvedCommentParent{}, NewNotFoundError(containerSelector, "container")
	}
	var containerID string
	if err := q.QueryRow("SELECT id FROM containers WHERE uuid = ?", containerUUID).Scan(&containerID); err != nil {
		return resolvedCommentParent{}, NewInternalError(err)
	}
	return resolvedCommentParent{
		selector: containerSelector, containerUUID: containerUUID, containerID: containerID,
	}, nil
}

// CommentShow returns the WrkqComment DTO for a comment id or uuid.
func (a *API) CommentShow(ctx context.Context, p CommentShowParams) (*WrkqComment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, NewValidationError("comment id is required", map[string]any{"field": "id"})
	}
	commentUUID, parent, err := resolveCommentOn(a.db, p.ID)
	if err != nil {
		return nil, err
	}
	return a.loadComment(commentUUID, parent.taskID, parent.containerID)
}

// CommentDelete disposes of a comment per the caller-owned-confirmation
// invariant: the disposition is the EXPLICIT, caller-supplied mode (absent/"soft"
// → reversible soft-delete; "purge" → hard-delete). The server never prompts,
// inspects a TTY, or reads stdin. Mirrors internal/rpccli/comment_rm.go semantics
// (soft-delete sets deleted_at + logs comment.deleted; purge DELETEs the row +
// logs comment.purged). IfMatch (>0) is a machine-checkable etag precondition
// (mismatch → WRKQ_CONFLICT). For soft-delete it returns the updated DTO; for
// purge (row gone) it returns the pre-purge DTO snapshot.
func (a *API) CommentDelete(ctx context.Context, p CommentDeleteParams) (*WrkqComment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, NewValidationError("comment id is required", map[string]any{"field": "id"})
	}
	mode := strings.TrimSpace(p.Mode)
	switch mode {
	case "", "soft", "purge":
	default:
		return nil, NewValidationError("invalid comment delete mode: "+mode, map[string]any{
			"field":    "mode",
			"expected": "soft | purge",
		})
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}

	// The immediate write transaction serializes the etag check with the
	// deletion, so a waiting writer observes the committed etag.
	tx, err := a.db.Begin()
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()

	commentUUID, parent, err := resolveCommentOn(tx, p.ID)
	if err != nil {
		return nil, err
	}
	taskUUID := parent.taskUUID
	preDTO, err := loadCommentOn(tx, commentUUID, parent.taskID, parent.containerID)
	if err != nil {
		return nil, err
	}
	if p.IfMatch > 0 && preDTO.ETag != p.IfMatch {
		return nil, NewConflictError("comment etag precondition failed", map[string]any{
			"currentEtag":  preDTO.ETag,
			"expectedEtag": p.IfMatch,
		})
	}

	if mode == "purge" {
		if _, eerr := tx.Exec("DELETE FROM comments WHERE uuid = ?", commentUUID); eerr != nil {
			return nil, NewInternalError(eerr)
		}
		payloadData := map[string]any{"task_id": taskUUID, "comment_id": preDTO.ID, "hard_delete": true}
		if taskUUID != "" {
			if err := store.StampTaskCampaignContext(tx, taskUUID, payloadData); err != nil {
				return nil, NewInternalError(err)
			}
		}
		payloadJSON, _ := json.Marshal(payloadData)
		payload := string(payloadJSON)
		if eerr := events.NewWriter(a.db.DB).LogEvent(tx, &domain.Event{
			PrincipalRef: attr.PrincipalRef,
			ScopeRef:     attr.ScopeRef,
			ResourceType: "comment",
			ResourceUUID: &commentUUID,
			EventType:    "comment.purged",
			Payload:      &payload,
		}); eerr != nil {
			return nil, NewInternalError(eerr)
		}
		if cerr := a.db.CommitEvents(tx); cerr != nil {
			return nil, NewInternalError(cerr)
		}
		return preDTO, nil
	}

	if _, eerr := tx.Exec(`
		UPDATE comments
		SET deleted_at = datetime('now'),
		    deleted_by_principal_ref = ?,
		    deleted_by_scope_ref = ?,
		    etag = etag + 1
		WHERE uuid = ?
	`, attr.PrincipalRef, scopeBind(attr), commentUUID); eerr != nil {
		return nil, NewInternalError(eerr)
	}

	deleted, err := loadCommentOn(tx, commentUUID, parent.taskID, parent.containerID)
	if err != nil {
		return nil, err
	}

	payloadData := map[string]any{"task_id": taskUUID, "comment_id": preDTO.ID, "deleted_by_principal_ref": attr.PrincipalRef, "soft_delete": true}
	if taskUUID != "" {
		if err := store.StampTaskCampaignContext(tx, taskUUID, payloadData); err != nil {
			return nil, NewInternalError(err)
		}
	}
	payloadJSON, _ := json.Marshal(payloadData)
	payload := string(payloadJSON)
	if eerr := events.NewWriter(a.db.DB).LogEvent(tx, &domain.Event{
		PrincipalRef: attr.PrincipalRef,
		ScopeRef:     attr.ScopeRef,
		ResourceType: "comment",
		ResourceUUID: &commentUUID,
		EventType:    "comment.deleted",
		ETag:         &deleted.ETag,
		Payload:      &payload,
	}); eerr != nil {
		return nil, NewInternalError(eerr)
	}
	if cerr := a.db.CommitEvents(tx); cerr != nil {
		return nil, NewInternalError(cerr)
	}

	return deleted, nil
}

// Resolve both kinds of comment parent without scanning nullable UUIDs into strings.
func resolveCommentOn(q taskQueryer, ref string) (string, resolvedCommentParent, error) {
	var uuid string
	var parent resolvedCommentParent
	err := q.QueryRow(`SELECT c.uuid, COALESCE(t.uuid,''), COALESCE(t.id,''), COALESCE(p.uuid,''), COALESCE(p.id,'')
 FROM comments c LEFT JOIN tasks t ON t.uuid=c.task_uuid LEFT JOIN containers p ON p.uuid=c.container_uuid
 WHERE c.id=? OR c.uuid=? LIMIT 1`, ref, ref).Scan(&uuid, &parent.taskUUID, &parent.taskID, &parent.containerUUID, &parent.containerID)
	if err == sql.ErrNoRows {
		return "", parent, NewNotFoundError(ref, "comment")
	}
	if err != nil {
		return "", parent, NewInternalError(err)
	}
	return uuid, parent, nil
}

func (a *API) loadComment(commentUUID, taskID, containerID string) (*WrkqComment, error) {
	return loadCommentOn(a.db, commentUUID, taskID, containerID)
}

func loadCommentOn(q taskQueryer, commentUUID, taskID, containerID string) (*WrkqComment, error) {
	row := q.QueryRow(
		"SELECT uuid, id, task_uuid, container_uuid, kind, body, meta, etag, created_at, updated_at, deleted_at, created_by_principal_ref, created_by_host_session_id, created_by_generation FROM comments WHERE uuid = ?",
		commentUUID,
	)
	c, _, err := scanCommentRow(row, taskID, containerID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, NewNotFoundError(commentUUID, "comment")
		}
		return nil, NewInternalError(err)
	}
	return c, nil
}

// scanCommentRow scans a comment row (column order matches the queries above).
func scanCommentRow(s rowScanner, taskID, containerID string) (*WrkqComment, string, error) {
	var (
		commentUUID, commentID, body                       string
		taskUUID, containerUUID, kind, meta                sql.NullString
		etag                                               int64
		createdAt                                          string
		updatedAt, deletedAt, createdByPrin, hostSessionID sql.NullString
		generation                                         sql.NullInt64
	)
	if err := s.Scan(
		&commentUUID, &commentID, &taskUUID, &containerUUID, &kind, &body, &meta, &etag,
		&createdAt, &updatedAt, &deletedAt, &createdByPrin, &hostSessionID, &generation,
	); err != nil {
		return nil, "", err
	}
	c := &WrkqComment{
		UUID:                   commentUUID,
		ID:                     commentID,
		Task:                   taskID,
		Container:              containerID,
		Kind:                   kind.String,
		Body:                   body,
		Meta:                   parseMeta(meta.String),
		ETag:                   etag,
		CreatedAt:              toRFC3339(createdAt),
		UpdatedAt:              toRFC3339(updatedAt.String),
		DeletedAt:              toRFC3339(deletedAt.String),
		CreatedByPrincipalRef:  createdByPrin.String,
		CreatedByHostSessionID: hostSessionID.String,
		createdAtRaw:           createdAt,
	}
	if generation.Valid {
		c.CreatedByGeneration = &generation.Int64
	}
	return c, createdAt, nil
}

func sessionHostID(session *SessionRef) *string {
	if session == nil {
		return nil
	}
	return &session.HostSessionID
}
func sessionGeneration(session *SessionRef) *int64 {
	if session == nil {
		return nil
	}
	return &session.Generation
}

const nsCommentUpdate = "wrkq.comment.update"

// CommentUpdate edits an author's comment under the same immediate write
// transaction as its history and replay receipt.
func (a *API) CommentUpdate(ctx context.Context, p CommentUpdateParams) (*WrkqComment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" || p.IfMatch <= 0 {
		return nil, NewValidationError("comment id and positive ifMatch are required", nil)
	}
	if p.Body == nil && p.Meta == nil {
		return nil, NewValidationError("supply body or meta", nil)
	}
	if p.Body != nil && strings.TrimSpace(*p.Body) == "" {
		return nil, NewValidationError("comment body is required", map[string]any{"field": "body"})
	}
	attr, err := a.attributionFor(ctx, p.Actor)
	if err != nil {
		return nil, err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()

	var hash string
	if p.IdempotencyKey != "" {
		// Include the effective caller even when the principal came from a header.
		request := p
		request.Actor = attr.PrincipalRef
		request.IdempotencyKey = ""
		hash = canonicalRequestHash(request)
		raw, ok, err := idempotentReplayOn(tx, nsCommentUpdate, p.IdempotencyKey, hash)
		if err != nil {
			return nil, err
		}
		if ok {
			var result WrkqComment
			if err := json.Unmarshal(raw, &result); err != nil {
				return nil, NewInternalError(err)
			}
			return &result, nil
		}
	}
	uuid, parent, err := resolveCommentOn(tx, p.ID)
	if err != nil {
		return nil, err
	}
	old, err := loadCommentOn(tx, uuid, parent.taskID, parent.containerID)
	if err != nil {
		return nil, err
	}
	if old.DeletedAt != "" {
		return nil, NewNotFoundError(p.ID, "comment")
	}
	if old.CreatedByPrincipalRef != attr.PrincipalRef {
		return nil, NewForbiddenError("only the comment author may edit it", nil)
	}
	if old.ETag != p.IfMatch {
		return nil, NewConflictError("comment etag precondition failed", map[string]any{"currentEtag": old.ETag, "expectedEtag": p.IfMatch})
	}
	var meta *string
	if p.Meta != nil {
		meta = metaString(*p.Meta)
	}
	if _, err := tx.Exec(`UPDATE comments SET body=COALESCE(?,body), meta=COALESCE(?,meta),
 updated_at=datetime('now'), etag=etag+1 WHERE uuid=?`, p.Body, meta, uuid); err != nil {
		return nil, NewInternalError(err)
	}
	edited, err := loadCommentOn(tx, uuid, parent.taskID, parent.containerID)
	if err != nil {
		return nil, err
	}
	payload, err := store.CommentEventPayload(tx, parent.taskUUID, parent.containerUUID, old.ID, map[string]any{
		"previous_body": old.Body, "previous_meta": old.Meta, "body": edited.Body, "meta": edited.Meta,
	})
	if err != nil {
		return nil, NewInternalError(err)
	}
	writer := events.NewWriter(a.db.DB)
	event, err := writer.LogEventReturning(tx, &domain.Event{
		PrincipalRef: attr.PrincipalRef, ScopeRef: attr.ScopeRef, ResourceType: "comment", ResourceUUID: &uuid,
		EventType: "comment.updated", ETag: &edited.ETag, Payload: &payload,
	})
	if err != nil {
		return nil, NewInternalError(err)
	}
	if p.IdempotencyKey != "" {
		if err := idempotentStoreOn(tx, nsCommentUpdate, p.IdempotencyKey, hash, edited); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, NewInternalError(err)
	}
	writer.RunAfterCommit(a.db)
	if parent.taskUUID != "" {
		webhooks.DispatchTaskEvent(a.db, parent.taskUUID, webhooks.EventContext{
			Metadata: event, Event: "comment_updated", PrincipalRef: attr.PrincipalRef, Via: "rpc",
			Changed: []string{"comment"}, Changes: map[string]webhooks.Change{"comment": {To: edited}},
		})
	}
	return edited, nil
}
