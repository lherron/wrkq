package wrkqapi

import "encoding/json"

type WorkstreamTaskSelector struct {
	ID      string `json:"id"`
	Project string `json:"project"`
}

type WorkstreamTaskRow struct {
	WorkstreamTaskSelector
	Title                string  `json:"title"`
	State                string  `json:"state"`
	Path                 string  `json:"path"`
	CreatedAt            string  `json:"createdAt"`
	CompletedAt          string  `json:"completedAt,omitempty"`
	ArchivedAt           string  `json:"archivedAt,omitempty"`
	Outcome              *string `json:"outcome,omitempty"`
	AssigneePrincipalRef string  `json:"assigneePrincipalRef,omitempty"`
}

type WorkstreamActiveTaskRow struct {
	WorkstreamTaskRow
	UpdatedAt    string `json:"updatedAt"`
	ClaimedScope string `json:"claimedScope,omitempty"`
}

// WorkstreamTaskSummaryParams selects a batch read of open work. taskSummary and
// taskGraph omit unknown and deleted workstream IDs, while the single-workstream
// reads return WRKQ_NOT_FOUND. Covers entries that are missing, deleted or
// workstreams are skipped.
type WorkstreamTaskSummaryParams struct {
	WorkstreamIDs []string `json:"workstreamIds"`
}

type WorkstreamTaskSummary struct {
	WorkstreamID string                    `json:"workstreamId"`
	CoverageETag int64                     `json:"coverageEtag"`
	Active       []WorkstreamActiveTaskRow `json:"active"`
	DoneCount    int                       `json:"doneCount"`
}

type WorkstreamTaskSummaryResult struct {
	Workstreams []WorkstreamTaskSummary `json:"workstreams"`
}

// WorkstreamTaskGraphParams follows parent and subtask links through finished
// ancestors. An empty workstreamIds reads only originTaskIds.
type WorkstreamTaskGraphParams struct {
	WorkstreamIDs []string `json:"workstreamIds"`
	OriginTaskIDs []string `json:"originTaskIds,omitempty"`
}

type WorkstreamTaskGraph struct {
	WorkstreamID string                   `json:"workstreamId"`
	CoverageETag int64                    `json:"coverageEtag"`
	Active       []WorkstreamTaskSelector `json:"active"`
}

type WorkstreamTaskGraphResult struct {
	Workstreams   []WorkstreamTaskGraph    `json:"workstreams"`
	ActiveOrigins []WorkstreamTaskSelector `json:"activeOrigins"`
}

// WorkstreamTaskDoneParams pages in ascending ID order. Limit defaults to 20,
// maximum 200. WRKQ_CONFLICT with reason cursor_changed means the covered set
// changed: start again from the first page. Title and outcome edits keep the
// cursor valid.
type WorkstreamTaskDoneParams struct {
	WorkstreamID string `json:"workstreamId"`
	Cursor       string `json:"cursor,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

type WorkstreamTaskDoneResult struct {
	WorkstreamID string              `json:"workstreamId"`
	CoverageETag int64               `json:"coverageEtag"`
	DoneCount    int                 `json:"doneCount"`
	Items        []WorkstreamTaskRow `json:"items"`
	NextCursor   string              `json:"nextCursor,omitempty"`
}

type WorkstreamTimelineKeysParams struct {
	WorkstreamID string `json:"workstreamId"`
}

type WorkstreamTimelineCommentKey struct {
	ID                    string                     `json:"id"`
	CreatedAt             string                     `json:"createdAt"`
	CreatedByPrincipalRef string                     `json:"createdByPrincipalRef,omitempty"`
	ETag                  int64                      `json:"etag"`
	ThoughtRefs           []string                   `json:"thoughtRefs"`
	TaskRefs              []string                   `json:"taskRefs"`
	Meta                  map[string]json.RawMessage `json:"meta,omitempty"`
}

type WorkstreamTimelineTaskKey struct {
	ID          string `json:"id"`
	CreatedAt   string `json:"createdAt"`
	CompletedAt string `json:"completedAt,omitempty"`
	State       string `json:"state"`
	ETag        int64  `json:"etag"`
}

type WorkstreamTimelineAttachment struct {
	ID        string `json:"id"`
	MimeType  string `json:"mimeType,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
	Checksum  string `json:"checksum,omitempty"`
}

type WorkstreamTimelineKeysResult struct {
	WorkstreamID   string                         `json:"workstreamId"`
	CoverageETag   int64                          `json:"coverageEtag"`
	SourceRevision string                         `json:"sourceRevision"`
	Comments       []WorkstreamTimelineCommentKey `json:"comments"`
	Tasks          []WorkstreamTimelineTaskKey    `json:"tasks"`
	ActionLinks    json.RawMessage                `json:"actionLinks"`
	Evidence       json.RawMessage                `json:"evidence"`
	Attachments    []WorkstreamTimelineAttachment `json:"attachments"`
}

// WorkstreamTimelineRowsParams takes at most 40 IDs, comments and tasks together.
// If sourceRevision is out of date the call returns cursor_changed and no rows:
// read the keys again.
type WorkstreamTimelineRowsParams struct {
	WorkstreamID   string   `json:"workstreamId"`
	SourceRevision string   `json:"sourceRevision"`
	CommentIDs     []string `json:"commentIds"`
	TaskIDs        []string `json:"taskIds"`
}

type WorkstreamTimelineRowsResult struct {
	SourceRevision string              `json:"sourceRevision"`
	Comments       []WrkqComment       `json:"comments"`
	Tasks          []WorkstreamTaskRow `json:"tasks"`
}
