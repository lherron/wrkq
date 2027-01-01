//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/lherron/wrkq/internal/cursor"
	"github.com/lherron/wrkq/internal/id"
	"github.com/lherron/wrkq/internal/selectors"
)

// HistoryListView reproduces legacy `wrkq log` byte-for-byte: the same resource
// resolution, the same event_log query with since/until + cursor pagination over
// id DESC, and the same legacy error wrapping ("failed to resolve resource: ..."
// / "failed to query event log: ..."). The legacy command wraps the inner errors
// CLIENT-side; here the server returns the fully-wrapped message so the mirror can
// surface it raw (after stripping the domain-code prefix), matching legacy bytes.
func (a *API) HistoryListView(ctx context.Context, p HistoryListViewParams) (*WrkqHistoryListView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	resourceUUID, resourceType, err := a.resolveLogResource(ctx, p.Target)
	if err != nil {

		return nil, prefixLogError("failed to resolve resource: ", err)
	}

	events, hasMore, err := a.queryLogEventLog(ctx, resourceUUID, resourceType, p)
	if err != nil {

		return nil, prefixLogError("failed to query event log: ", err)
	}

	view := &WrkqHistoryListView{Items: events}
	if hasMore && len(events) > 0 {
		last := events[len(events)-1]
		view.NextCursor, _ = cursor.BuildNextCursor(
			[]string{"id"},
			[]any{last.ID},
			fmt.Sprintf("%d", last.ID),
		)
	}
	return view, nil
}

// resolveLogResource resolves the already-caller-scoped target to exactly one
// (resource_uuid, resource_type) among task/container/actor, by friendly ID
// (T-*/P-*/A-*) AND UUID — byte-matching legacy resolveResource error text. The
// path-resolution branch is a PINNED divergence: legacy advertises paths in help
// but intentionally errors today.
func (a *API) resolveLogResource(ctx context.Context, target string) (string, string, error) {
	// A bare task number takes the shared newest-suffix rule; a miss names the
	// number as typed, as wrkq cat does.
	if expanded, bare, err := selectors.ExpandBareTaskID(a.db, target); err != nil {
		return "", "", err
	} else if bare {
		var uuid string
		if err := a.db.QueryRowContext(ctx, "SELECT uuid FROM tasks WHERE id = ?", expanded).Scan(&uuid); err != nil {
			return "", "", NewValidationError(fmt.Sprintf("task not found: %s", target), nil)
		}
		return uuid, "task", nil
	}
	if strings.HasPrefix(target, "PR-") {
		var uuid string
		if err := a.db.QueryRowContext(ctx, "SELECT uuid FROM promises WHERE id = ?", target).Scan(&uuid); err != nil {
			return "", "", NewValidationError(fmt.Sprintf("promise not found: %s", target), nil)
		}
		return uuid, "promise", nil
	}
	if id.IsFriendlyID(target) || id.IsTask(target) {
		prefix := target[:1]
		switch {
		case id.IsTask(target):
			var uuid string
			if err := a.db.QueryRowContext(ctx, "SELECT uuid FROM tasks WHERE id = ?", target).Scan(&uuid); err != nil {
				return "", "", NewValidationError(fmt.Sprintf("task not found: %s", target), nil)
			}
			return uuid, "task", nil
		case strings.HasPrefix(target, "P-"):
			var uuid string
			if err := a.db.QueryRowContext(ctx, "SELECT uuid FROM containers WHERE id = ?", target).Scan(&uuid); err != nil {
				return "", "", NewValidationError(fmt.Sprintf("container not found: %s", target), nil)
			}
			return uuid, "container", nil
		default:
			return "", "", NewValidationError(fmt.Sprintf("unknown friendly ID prefix: %s", prefix), nil)
		}
	}

	if len(target) == 36 && strings.Count(target, "-") == 4 {
		var count int
		if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE uuid = ?", target).Scan(&count); err == nil && count > 0 {
			return target, "task", nil
		}
		if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM containers WHERE uuid = ?", target).Scan(&count); err == nil && count > 0 {
			return target, "container", nil
		}
		if err := a.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM promises WHERE uuid = ?", target).Scan(&count); err == nil && count > 0 {
			return target, "promise", nil
		}
		return "", "", NewValidationError(fmt.Sprintf("UUID not found: %s", target), nil)
	}

	// A path names a task first, then a container (the same order cat uses).
	if uuid, _, err := selectors.ResolveTaskByPath(a.db, target); err == nil {
		return uuid, "task", nil
	}
	if uuid, _, err := selectors.WalkContainerPath(a.db, target); err == nil {
		return uuid, "container", nil
	}
	return "", "", NewValidationError(fmt.Sprintf("resource not found: %s", target), nil)
}

// taskHistoryEventIDs selects the event ids of a task, its named subtasks, and
// their comments and envelopes. It starts from the task and seeks
// event_log_resource_idx: testing each log row for membership instead walks the
// whole log whenever a task has fewer events than the page. CROSS JOIN fixes that
// order, which SQLite otherwise reverses.
//
// The last two arms find events of comments that no longer exist. A purge records
// comment.purged with the task's id. Comments removed before purges were recorded
// have only their own events, all between the task's creation and the log's first
// comment.purged, so that range is empty for any newer task.
const taskHistoryEventIDs = `
	WITH family(uuid, id) AS MATERIALIZED (
	  SELECT uuid, id FROM tasks WHERE uuid = ? OR subtask_owner_uuid = ?
	), names(name) AS MATERIALIZED (
	  SELECT uuid FROM family UNION SELECT id FROM family
	)
	SELECT e.id FROM family f
	  CROSS JOIN event_log e ON e.resource_type = 'task' AND e.resource_uuid = f.uuid
	UNION ALL
	SELECT e.id FROM family f
	  CROSS JOIN envelopes n ON n.task_uuid = f.uuid
	  CROSS JOIN event_log e ON e.resource_type = 'envelope' AND e.resource_uuid = n.uuid
	UNION ALL
	SELECT e.id FROM family f
	  CROSS JOIN comments c ON c.task_uuid = f.uuid
	  CROSS JOIN event_log e ON e.resource_type = 'comment' AND e.resource_uuid = c.uuid
	UNION ALL
	SELECT e.id FROM event_log purged
	  CROSS JOIN event_log e ON e.resource_type = 'comment' AND e.resource_uuid = purged.resource_uuid
	 WHERE purged.event_type = 'comment.purged'
	   AND json_extract(purged.payload, '$.task_id') IN (SELECT name FROM names)
	   AND NOT EXISTS (SELECT 1 FROM comments c WHERE c.uuid = purged.resource_uuid)
	UNION ALL
	SELECT e.id FROM event_log e
	 WHERE e.id >= (SELECT COALESCE(MIN(created.id), 0) FROM family f
	                  CROSS JOIN event_log created ON created.resource_type = 'task' AND created.resource_uuid = f.uuid)
	   AND e.id < (SELECT MIN(id) FROM event_log WHERE event_type = 'comment.purged')
	   AND e.resource_type = 'comment'
	   AND json_extract(e.payload, '$.task_id') IN (SELECT name FROM names)
	   AND NOT EXISTS (SELECT 1 FROM comments c WHERE c.uuid = e.resource_uuid)`

// queryLogEventLog reproduces legacy queryEventLog: cursor.Apply over e.id DESC,
// since/until time filters with legacy error text, limit+1 hasMore detection, and
// the LEFT JOIN to actors for slug/id. Server default limit = 50 (0 = unlimited)
// is applied by the registry/mirror, not here (limit flows in via p.Limit).
func (a *API) queryLogEventLog(ctx context.Context, resourceUUID, resourceType string, p HistoryListViewParams) ([]WrkqLogEvent, bool, error) {
	pag, err := cursor.Apply(p.Cursor, cursor.ApplyOptions{
		SortFields: []string{"id"},
		SQLFields:  []string{"e.id"},
		Descending: []bool{true},
		IDField:    "e.id",
		Limit:      p.Limit,
	})
	if err != nil {

		return nil, false, NewValidationError(err.Error(), nil)
	}

	query := `
		SELECT e.id, e.timestamp, e.principal_ref, e.scope_ref,
		       e.resource_type, e.resource_uuid, e.event_type, e.etag, e.payload,
        CASE e.resource_type WHEN 'task' THEN (SELECT id FROM tasks WHERE uuid=e.resource_uuid) WHEN 'comment' THEN (SELECT id FROM comments WHERE uuid=e.resource_uuid) WHEN 'envelope' THEN (SELECT id FROM envelopes WHERE uuid=e.resource_uuid) ELSE NULL END,
        CASE e.resource_type WHEN 'task' THEN (SELECT id FROM tasks WHERE uuid=e.resource_uuid) WHEN 'comment' THEN (SELECT id FROM tasks WHERE uuid=COALESCE((SELECT task_uuid FROM comments WHERE uuid=e.resource_uuid),json_extract(e.payload,'$.task_id')) OR id=json_extract(e.payload,'$.task_id')) WHEN 'envelope' THEN (SELECT t.id FROM envelopes en JOIN tasks t ON t.uuid=en.task_uuid WHERE en.uuid=e.resource_uuid) ELSE '' END
		FROM event_log e
		WHERE e.resource_uuid = ? AND e.resource_type = ?
	`
	args := []any{resourceUUID, resourceType}
	if resourceType == "task" {
		query = query[:strings.Index(query, "WHERE e.resource_uuid")] + "WHERE e.id IN (" + taskHistoryEventIDs + ")"
		args = []any{resourceUUID, resourceUUID}
	}

	if p.Since != "" {
		sinceTime, perr := parseLogTimeFilter(p.Since)
		if perr != nil {
			return nil, false, NewValidationError(fmt.Sprintf("invalid --since value: %s", perr.Error()), nil)
		}
		query += " AND e.timestamp >= ?"
		args = append(args, sinceTime.Format(time.RFC3339))
	}

	if p.Until != "" {
		untilTime, perr := parseLogTimeFilter(p.Until)
		if perr != nil {
			return nil, false, NewValidationError(fmt.Sprintf("invalid --until value: %s", perr.Error()), nil)
		}
		query += " AND e.timestamp <= ?"
		args = append(args, untilTime.Format(time.RFC3339))
	}

	if pag.WhereClause != "" {
		query += " AND " + pag.WhereClause
		args = append(args, pag.Params...)
	}

	query += " " + pag.OrderByClause

	if pag.LimitClause != "" {
		query += " " + pag.LimitClause
		args = append(args, *pag.LimitParam)
	}

	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()

	var events []WrkqLogEvent
	for rows.Next() {
		var e WrkqLogEvent
		var timestampStr string
		var taskID sql.NullString

		if err := rows.Scan(
			&e.ID,
			&timestampStr,
			&e.PrincipalRef,
			&e.ScopeRef,
			&e.ResourceType,
			&e.ResourceUUID,
			&e.EventType,
			&e.ETag,
			&e.Payload,
			&e.ResourceID,
			&taskID,
		); err != nil {
			return nil, false, NewInternalError(err)
		}

		e.TaskID = taskID.String
		e.Timestamp, err = time.Parse(time.RFC3339, timestampStr)
		if err != nil {
			e.Timestamp, _ = time.Parse("2006-01-02T15:04:05Z", timestampStr)
		}

		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, NewInternalError(err)
	}

	hasMore := false
	if p.Limit > 0 && len(events) > p.Limit {
		hasMore = true
		events = events[:p.Limit]
	}

	return events, hasMore, nil
}

// parseLogTimeFilter reproduces legacy parseTimeFilter: RFC3339, then YYYY-MM-DD,
// else the exact legacy error string.
func parseLogTimeFilter(value string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid time format: %s (use YYYY-MM-DD or RFC3339)", value)
}

// prefixLogError reproduces legacy runLog's "failed to resolve resource: %w" /
// "failed to query event log: %w" wrapping while preserving the underlying domain
// code (so the wire error.data.code and the mirror's stripped message both match
// the legacy raw text). A non-domain error is wrapped as an internal error.
func prefixLogError(prefix string, err error) error {
	if de, ok := err.(*DomainError); ok {
		return newError(de.Code(), prefix+de.Error(), de.Retryable(), de.Data(), de.Unwrap())
	}
	return NewInternalError(fmt.Errorf("%s%w", prefix, err))
}
