//go:build wrkq_local

package wrkqapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lherron/wrkq/internal/id"
)

const (
	workstreamActiveStates = "('idea','draft','open','in_progress','blocked')"
	workstreamDoneStates   = "('completed','archived','cancelled')"
	// Materialize only the exact IDs and the columns shared by each set read.
	workstreamCoverageSQL = `
		workstreams AS MATERIALIZED (
			SELECT t.id, t.uuid, t.etag, t.covers
			FROM (SELECT DISTINCT value FROM json_each(?)) wanted
			JOIN tasks t ON t.id = wanted.value
			WHERE t.kind = 'workstream' AND t.state <> 'deleted'
		),
		covered AS MATERIALIZED (
			SELECT DISTINCT w.id AS workstream_id, t.uuid, t.id, t.state
			FROM workstreams w
			JOIN json_each(w.covers, '$.tasks') link ON link.type = 'text'
			JOIN tasks t ON t.id = link.value
			WHERE t.id GLOB 'T-*' AND t.state <> 'deleted' AND t.kind <> 'workstream'
		)`
	workstreamTaskColumns = `t.id, t.title, t.state, paths.path, t.created_at,
		COALESCE(t.completed_at,''), COALESCE(t.archived_at,''), t.outcome,
		COALESCE(t.assignee_principal_ref,'')`
)

func idSetJSON(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	encoded, _ := json.Marshal(ids)
	return string(encoded)
}

func workstreamProject(path string) string {
	project, _, _ := strings.Cut(path, "/")
	return project
}

func scanWorkstreamTask(s rowScanner, row *WorkstreamTaskRow, prefix ...any) error {
	fields := []any{&row.ID, &row.Title, &row.State, &row.Path, &row.CreatedAt,
		&row.CompletedAt, &row.ArchivedAt, &row.Outcome, &row.AssigneePrincipalRef}
	if err := s.Scan(append(prefix, fields...)...); err != nil {
		return err
	}
	row.Project = workstreamProject(row.Path)
	row.CreatedAt = toRFC3339(row.CreatedAt)
	row.CompletedAt = toRFC3339(row.CompletedAt)
	row.ArchivedAt = toRFC3339(row.ArchivedAt)
	return nil
}

func readWorkstream(ctx context.Context, tx *sql.Tx, workstreamID string) (string, int64, error) {
	var uuid string
	var etag int64
	err := tx.QueryRowContext(ctx, `SELECT uuid, etag FROM tasks WHERE id = ? AND kind = 'workstream' AND state <> 'deleted'`, workstreamID).Scan(&uuid, &etag)
	if err == sql.ErrNoRows {
		return "", 0, NewNotFoundError(workstreamID, "workstream")
	}
	if err != nil {
		return "", 0, NewInternalError(err)
	}
	return uuid, etag, nil
}

func (a *API) WorkstreamTaskSummary(ctx context.Context, p WorkstreamTaskSummaryParams) (*WorkstreamTaskSummaryResult, error) {
	tx, err := a.db.BeginRead(ctx)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()

	ids := idSetJSON(p.WorkstreamIDs)
	rows, err := tx.QueryContext(ctx, "WITH "+workstreamCoverageSQL+`
		SELECT w.id, w.etag, COUNT(c.uuid)
		FROM workstreams w LEFT JOIN covered c ON c.workstream_id = w.id AND c.state IN `+workstreamDoneStates+`
		GROUP BY w.id, w.etag ORDER BY w.id`, ids)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()
	result := &WorkstreamTaskSummaryResult{Workstreams: []WorkstreamTaskSummary{}}
	index := make(map[string]int)
	for rows.Next() {
		row := WorkstreamTaskSummary{Active: []WorkstreamActiveTaskRow{}}
		if err := rows.Scan(&row.WorkstreamID, &row.CoverageETag, &row.DoneCount); err != nil {
			return nil, NewInternalError(err)
		}
		index[row.WorkstreamID] = len(result.Workstreams)
		result.Workstreams = append(result.Workstreams, row)
	}
	if err := rows.Err(); err != nil {
		return nil, NewInternalError(err)
	}
	active, err := tx.QueryContext(ctx, "WITH "+workstreamCoverageSQL+`
		SELECT c.workstream_id, t.updated_at, COALESCE(t.claimed_scope_ref, ''), `+workstreamTaskColumns+`
		FROM covered c JOIN tasks t ON t.uuid = c.uuid JOIN v_task_paths paths ON paths.uuid = c.uuid
		WHERE c.state IN `+workstreamActiveStates+` ORDER BY c.workstream_id, c.id`, ids)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = active.Close() }()
	for active.Next() {
		var workstreamID string
		var row WorkstreamActiveTaskRow
		if err := scanWorkstreamTask(active, &row.WorkstreamTaskRow, &workstreamID, &row.UpdatedAt, &row.ClaimedScope); err != nil {
			return nil, NewInternalError(err)
		}
		row.UpdatedAt = toRFC3339(row.UpdatedAt)
		summary := &result.Workstreams[index[workstreamID]]
		summary.Active = append(summary.Active, row)
	}
	if err := active.Err(); err != nil {
		return nil, NewInternalError(err)
	}
	return result, nil
}

// UNION deduplicates roots and descendants, including a descendant that was
// also linked directly. Each recursive arm follows its own indexed edge.
// The final CROSS JOIN keeps traversal ahead of the global state index.
const workstreamGraphSQL = "WITH RECURSIVE " + workstreamCoverageSQL + `,
		reachable(workstream_id, uuid) AS (
			SELECT workstream_id, uuid FROM covered
			UNION
			SELECT r.workstream_id, t.uuid FROM reachable r JOIN tasks t ON t.parent_task_uuid = r.uuid
			WHERE t.state <> 'deleted' AND t.kind <> 'workstream' AND t.id GLOB 'T-*'
			UNION
			SELECT r.workstream_id, t.uuid FROM reachable r JOIN tasks t ON t.subtask_owner_uuid = r.uuid
			WHERE t.state <> 'deleted' AND t.kind <> 'workstream' AND t.id GLOB 'T-*'
		),
		active AS MATERIALIZED (
			SELECT r.workstream_id, t.uuid, t.id, t.project_uuid
			FROM reachable r CROSS JOIN tasks t ON t.uuid = r.uuid WHERE t.state IN ` + workstreamActiveStates + `
		)
		SELECT w.id, w.etag, t.id, cp.path
		FROM workstreams w
		LEFT JOIN active t ON t.workstream_id = w.id
		LEFT JOIN v_container_paths cp ON cp.uuid = t.project_uuid
		ORDER BY w.id, t.id`

const workstreamOriginsSQL = `
	SELECT t.id, cp.path FROM (SELECT DISTINCT value FROM json_each(?)) wanted
	CROSS JOIN tasks t ON t.id = wanted.value
	JOIN v_container_paths cp ON cp.uuid = t.project_uuid
	WHERE t.id GLOB 'T-*' AND t.kind <> 'workstream' AND t.state IN ` + workstreamActiveStates + `
	ORDER BY t.id`

func (a *API) WorkstreamTaskGraph(ctx context.Context, p WorkstreamTaskGraphParams) (*WorkstreamTaskGraphResult, error) {
	tx, err := a.db.BeginRead(ctx)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()

	result := &WorkstreamTaskGraphResult{Workstreams: []WorkstreamTaskGraph{}, ActiveOrigins: []WorkstreamTaskSelector{}}
	if len(p.WorkstreamIDs) > 0 {
		if err := readWorkstreamGraph(ctx, tx, idSetJSON(p.WorkstreamIDs), result); err != nil {
			return nil, NewInternalError(err)
		}
	}
	if len(p.OriginTaskIDs) > 0 {
		rows, err := tx.QueryContext(ctx, workstreamOriginsSQL, idSetJSON(p.OriginTaskIDs))
		if err != nil {
			return nil, NewInternalError(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var taskID, path string
			if err := rows.Scan(&taskID, &path); err != nil {
				return nil, NewInternalError(err)
			}
			result.ActiveOrigins = append(result.ActiveOrigins, WorkstreamTaskSelector{taskID, workstreamProject(path)})
		}
		if err := rows.Err(); err != nil {
			return nil, NewInternalError(err)
		}
	}
	return result, nil
}

func readWorkstreamGraph(ctx context.Context, tx *sql.Tx, ids string, result *WorkstreamTaskGraphResult) error {
	rows, err := tx.QueryContext(ctx, workstreamGraphSQL, ids)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var workstreamID string
		var etag int64
		var taskID, path sql.NullString
		if err := rows.Scan(&workstreamID, &etag, &taskID, &path); err != nil {
			return err
		}
		last := len(result.Workstreams) - 1
		if last < 0 || result.Workstreams[last].WorkstreamID != workstreamID {
			result.Workstreams = append(result.Workstreams, WorkstreamTaskGraph{workstreamID, etag, []WorkstreamTaskSelector{}})
			last++
		}
		if taskID.Valid && path.Valid {
			graph := &result.Workstreams[last]
			graph.Active = append(graph.Active, WorkstreamTaskSelector{taskID.String, workstreamProject(path.String)})
		}
	}
	return rows.Err()
}

type workstreamDoneCursor struct {
	WorkstreamID string
	After        string
	Revision     string
}

func cursorChanged() error {
	return NewConflictError("cursor_changed", map[string]any{"reason": "cursor_changed"})
}

func (a *API) WorkstreamTaskDone(ctx context.Context, p WorkstreamTaskDoneParams) (*WorkstreamTaskDoneResult, error) {
	limit := p.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 200 {
		return nil, NewValidationError("limit must be between 1 and 200", nil)
	}
	var cursor workstreamDoneCursor
	if p.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(p.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.WorkstreamID != p.WorkstreamID ||
			!id.IsTask(cursor.After) || len(cursor.Revision) != sha256.Size*2 {
			return nil, NewValidationError("invalid Done cursor", nil)
		}
	}
	tx, err := a.db.BeginRead(ctx)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = tx.Rollback() }()
	_, etag, err := readWorkstream(ctx, tx, p.WorkstreamID)
	if err != nil {
		return nil, err
	}
	ids := idSetJSON([]string{p.WorkstreamID})
	result := &WorkstreamTaskDoneResult{WorkstreamID: p.WorkstreamID, CoverageETag: etag, Items: []WorkstreamTaskRow{}}
	var membership string
	err = tx.QueryRowContext(ctx, "WITH "+workstreamCoverageSQL+`
		SELECT COUNT(*), COALESCE(group_concat(id || ':' || state, ','), '') FROM (
			SELECT id, state FROM covered WHERE state IN `+workstreamDoneStates+` ORDER BY id
		)`, ids).Scan(&result.DoneCount, &membership)
	if err != nil {
		return nil, NewInternalError(err)
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", p.WorkstreamID, etag, membership)))
	revision := hex.EncodeToString(digest[:])
	if p.Cursor != "" && cursor.Revision != revision {
		return nil, cursorChanged()
	}
	rows, err := tx.QueryContext(ctx, "WITH "+workstreamCoverageSQL+`,
		page AS MATERIALIZED (
			SELECT uuid FROM covered WHERE state IN `+workstreamDoneStates+` AND id > ? ORDER BY id LIMIT ?
		)
		SELECT `+workstreamTaskColumns+` FROM page
		JOIN tasks t ON t.uuid = page.uuid JOIN v_task_paths paths ON paths.uuid = page.uuid ORDER BY t.id`, ids, cursor.After, limit+1)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var row WorkstreamTaskRow
		if err := scanWorkstreamTask(rows, &row); err != nil {
			return nil, NewInternalError(err)
		}
		result.Items = append(result.Items, row)
	}
	if err := rows.Err(); err != nil {
		return nil, NewInternalError(err)
	}
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		raw, _ := json.Marshal(workstreamDoneCursor{p.WorkstreamID, result.Items[limit-1].ID, revision})
		result.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return result, nil
}
