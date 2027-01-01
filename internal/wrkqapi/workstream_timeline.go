//go:build wrkq_local

package wrkqapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
)

const workstreamTimelineRowLimit = 40

// Keep these token boundaries aligned with ACP's legacy note associations.
var (
	workstreamThoughtRef = regexp.MustCompile(`\bC-[0-9]+\b`)
	workstreamTaskRef    = regexp.MustCompile(`\bT-[0-9]+(?:\.[\w-]+)?\b`)
)

func workstreamRefs(pattern *regexp.Regexp, body string) []string {
	refs := pattern.FindAllString(body, -1)
	slices.Sort(refs)
	return append([]string{}, slices.Compact(refs)...)
}

func (a *API) WorkstreamTimelineKeys(ctx context.Context, p WorkstreamTimelineKeysParams) (*WorkstreamTimelineKeysResult, error) {
	tx, err := a.db.BeginRead(ctx)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()
	uuid, etag, err := readWorkstream(ctx, tx, p.WorkstreamID)
	if err != nil {
		return nil, err
	}
	return readWorkstreamTimelineKeys(ctx, tx, p.WorkstreamID, uuid, etag, true)
}

func (a *API) WorkstreamTimelineRows(ctx context.Context, p WorkstreamTimelineRowsParams) (*WorkstreamTimelineRowsResult, error) {
	if p.SourceRevision == "" || len(p.CommentIDs)+len(p.TaskIDs) > workstreamTimelineRowLimit {
		return nil, NewValidationError("timeline hydration requires a sourceRevision and at most 40 row IDs", nil)
	}
	tx, err := a.db.BeginRead(ctx)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()
	uuid, etag, err := readWorkstream(ctx, tx, p.WorkstreamID)
	if err != nil {
		return nil, err
	}
	current, err := readWorkstreamTimelineKeys(ctx, tx, p.WorkstreamID, uuid, etag, false)
	if err != nil {
		return nil, err
	}
	if current.SourceRevision != p.SourceRevision {
		return nil, cursorChanged()
	}

	result := &WorkstreamTimelineRowsResult{
		SourceRevision: current.SourceRevision, Comments: []WrkqComment{}, Tasks: []WorkstreamTaskRow{},
	}
	if err := hydrateWorkstreamComments(ctx, tx, p, uuid, result); err != nil {
		return nil, err
	}
	if err := hydrateWorkstreamTasks(ctx, tx, p, result); err != nil {
		return nil, err
	}
	return result, nil
}

func readWorkstreamTimelineKeys(ctx context.Context, tx *sql.Tx, workstreamID, uuid string, etag int64, projectKeys bool) (*WorkstreamTimelineKeysResult, error) {
	result := &WorkstreamTimelineKeysResult{
		WorkstreamID: workstreamID, CoverageETag: etag, Comments: []WorkstreamTimelineCommentKey{},
		Tasks: []WorkstreamTimelineTaskKey{}, Attachments: []WorkstreamTimelineAttachment{},
	}
	digest := sha256.New()
	encode := json.NewEncoder(digest)
	if err := encode.Encode([]any{"workstream-timeline-v1", workstreamID, uuid, etag}); err != nil {
		return nil, NewInternalError(err)
	}
	if err := readWorkstreamCommentKeys(ctx, tx, uuid, projectKeys, result, encode); err != nil {
		return nil, NewInternalError(err)
	}
	if err := readWorkstreamTimelineTaskKeys(ctx, tx, projectKeys, result, encode); err != nil {
		return nil, NewInternalError(err)
	}
	if err := readWorkstreamTimelineMetadata(ctx, tx, uuid, result, encode); err != nil {
		return nil, NewInternalError(err)
	}
	result.SourceRevision = hex.EncodeToString(digest.Sum(nil))
	return result, nil
}

func readWorkstreamCommentKeys(ctx context.Context, tx *sql.Tx, uuid string, projectKeys bool, result *WorkstreamTimelineKeysResult, encode *json.Encoder) error {
	// The fence-only read does not select any bodies. The projection scans
	// note text inside the owner to extract the tokens used for grouping.
	body := "''"
	if projectKeys {
		body = "CASE WHEN created_by_principal_ref = 'agent:lance' THEN '' ELSE body END"
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, uuid, created_at, COALESCE(created_by_principal_ref,''), etag,
		       `+body+`,
		       CASE WHEN created_by_principal_ref = 'agent:lance' AND json_valid(meta)
		          THEN meta -> '$.acpThoughtImages' END
		FROM comments WHERE task_uuid = ? AND deleted_at IS NULL ORDER BY id`, uuid)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key WorkstreamTimelineCommentKey
		var commentUUID, body string
		var claim sql.NullString
		if err := rows.Scan(&key.ID, &commentUUID, &key.CreatedAt, &key.CreatedByPrincipalRef, &key.ETag, &body, &claim); err != nil {
			return err
		}
		if err := encode.Encode([]any{"comment", key.ID, commentUUID, key.ETag, key.CreatedAt, key.CreatedByPrincipalRef}); err != nil {
			return err
		}
		if projectKeys {
			key.CreatedAt = toRFC3339(key.CreatedAt)
			key.ThoughtRefs = workstreamRefs(workstreamThoughtRef, body)
			key.TaskRefs = workstreamRefs(workstreamTaskRef, body)
			if claim.Valid {
				key.Meta = map[string]json.RawMessage{"acpThoughtImages": json.RawMessage(claim.String)}
			}
			result.Comments = append(result.Comments, key)
		}
	}
	return rows.Err()
}

func readWorkstreamTimelineTaskKeys(ctx context.Context, tx *sql.Tx, projectKeys bool, result *WorkstreamTimelineKeysResult, encode *json.Encoder) error {
	rows, err := tx.QueryContext(ctx, "WITH "+workstreamCoverageSQL+`
		SELECT t.id, t.uuid, t.created_at, COALESCE(t.completed_at,''), t.state, t.etag, paths.path
		FROM covered c JOIN tasks t ON t.uuid = c.uuid JOIN v_task_paths paths ON paths.uuid = c.uuid
		ORDER BY c.id`, idSetJSON([]string{result.WorkstreamID}))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key WorkstreamTimelineTaskKey
		var uuid, path string
		if err := rows.Scan(&key.ID, &uuid, &key.CreatedAt, &key.CompletedAt, &key.State, &key.ETag, &path); err != nil {
			return err
		}
		// A container rename can change the task path without updating its etag.
		if err := encode.Encode([]any{"task", key, uuid, path}); err != nil {
			return err
		}
		if projectKeys {
			key.CreatedAt = toRFC3339(key.CreatedAt)
			key.CompletedAt = toRFC3339(key.CompletedAt)
			result.Tasks = append(result.Tasks, key)
		}
	}
	return rows.Err()
}

func readWorkstreamTimelineMetadata(ctx context.Context, tx *sql.Tx, uuid string, result *WorkstreamTimelineKeysResult, encode *json.Encoder) error {
	extensions, err := tx.QueryContext(ctx, `
		SELECT id, uuid, etag, body FROM ext
		WHERE coalesce(task_uuid, container_uuid, room_uuid) = ? AND task_uuid = ?
			AND ns = 'acp' AND kind = 'thread' AND id IN ('actions','evidence') ORDER BY id`, uuid, uuid)
	if err != nil {
		return err
	}
	defer func() { _ = extensions.Close() }()
	for extensions.Next() {
		var name, extUUID string
		var etag int64
		var body []byte
		if err := extensions.Scan(&name, &extUUID, &etag, &body); err != nil {
			return err
		}
		if err := encode.Encode([]any{"extension", name, extUUID, etag}); err != nil {
			return err
		}
		switch name {
		case "actions":
			result.ActionLinks = body
		case "evidence":
			result.Evidence = body
		}
	}
	if err := extensions.Err(); err != nil {
		return err
	}

	// Results stored one per record move the fence too. Clients read their
	// bodies through ext.listView.
	outputs, err := tx.QueryContext(ctx, `
		SELECT id, uuid, etag FROM ext
		WHERE coalesce(task_uuid, container_uuid, room_uuid) = ? AND task_uuid = ?
			AND ns = 'acp' AND kind = 'thread.output' ORDER BY id`, uuid, uuid)
	if err != nil {
		return err
	}
	defer func() { _ = outputs.Close() }()
	for outputs.Next() {
		var id, extUUID string
		var etag int64
		if err := outputs.Scan(&id, &extUUID, &etag); err != nil {
			return err
		}
		if err := encode.Encode([]any{"output", id, extUUID, etag}); err != nil {
			return err
		}
	}
	if err := outputs.Err(); err != nil {
		return err
	}

	// Exact, thread-owned attachment IDs claimed by live thought comments.
	// An unrelated upload or another thread's attachment cannot move this fence.
	attachments, err := tx.QueryContext(ctx, `
		WITH claims AS (
			SELECT DISTINCT CASE WHEN image.type = 'object' THEN json_extract(image.value,'$.id') END AS id
			FROM comments c
			JOIN json_each(CASE WHEN json_valid(c.meta) THEN c.meta ELSE '{}' END, '$.acpThoughtImages.images') image
			WHERE c.task_uuid = ? AND c.deleted_at IS NULL AND c.created_by_principal_ref = 'agent:lance'
		)
		SELECT a.id, a.uuid, COALESCE(a.mime_type,''), a.size_bytes, COALESCE(a.checksum,'')
		FROM claims JOIN attachments a ON a.id = claims.id AND a.task_uuid = ?
		ORDER BY a.id`, uuid, uuid)
	if err != nil {
		return err
	}
	defer func() { _ = attachments.Close() }()
	for attachments.Next() {
		var item WorkstreamTimelineAttachment
		var attachmentUUID string
		if err := attachments.Scan(&item.ID, &attachmentUUID, &item.MimeType, &item.SizeBytes, &item.Checksum); err != nil {
			return err
		}
		if err := encode.Encode([]any{"attachment", item, attachmentUUID}); err != nil {
			return err
		}
		result.Attachments = append(result.Attachments, item)
	}
	return attachments.Err()
}

func hydrateWorkstreamComments(ctx context.Context, tx *sql.Tx, p WorkstreamTimelineRowsParams, uuid string, result *WorkstreamTimelineRowsResult) error {
	if len(p.CommentIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT c.uuid, c.id, c.task_uuid, c.container_uuid, c.kind, c.body, c.meta, c.etag,
		       c.created_at, c.updated_at, c.deleted_at, c.created_by_principal_ref,
		       c.created_by_host_session_id, c.created_by_generation
		FROM (SELECT DISTINCT value FROM json_each(?)) wanted
		JOIN comments c ON c.id = wanted.value
		WHERE c.task_uuid = ? AND c.deleted_at IS NULL ORDER BY c.id`, idSetJSON(p.CommentIDs), uuid)
	if err != nil {
		return NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		row, _, err := scanCommentRow(rows, p.WorkstreamID, "")
		if err != nil {
			return NewInternalError(err)
		}
		result.Comments = append(result.Comments, *row)
	}
	if err := rows.Err(); err != nil {
		return NewInternalError(err)
	}
	return nil
}

func hydrateWorkstreamTasks(ctx context.Context, tx *sql.Tx, p WorkstreamTimelineRowsParams, result *WorkstreamTimelineRowsResult) error {
	if len(p.TaskIDs) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "WITH "+workstreamCoverageSQL+`
		SELECT `+workstreamTaskColumns+`
		FROM covered c JOIN tasks t ON t.uuid = c.uuid JOIN v_task_paths paths ON paths.uuid = c.uuid
		WHERE c.id IN (SELECT value FROM json_each(?)) ORDER BY c.id`,
		idSetJSON([]string{p.WorkstreamID}), idSetJSON(p.TaskIDs))
	if err != nil {
		return NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row WorkstreamTaskRow
		if err := scanWorkstreamTask(rows, &row); err != nil {
			return NewInternalError(err)
		}
		result.Tasks = append(result.Tasks, row)
	}
	if err := rows.Err(); err != nil {
		return NewInternalError(err)
	}
	return nil
}
