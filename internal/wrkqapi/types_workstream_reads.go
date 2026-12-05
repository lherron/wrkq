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
