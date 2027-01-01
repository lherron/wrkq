package wrkqapi

import (
	"encoding/json"

	"github.com/lherron/wrkq/internal/webhooksub"
	"github.com/lherron/wrkq/internal/workflow"
)

type TaskCovers struct {
	Container string   `json:"container,omitempty"`
	Tasks     []string `json:"tasks,omitempty"`
}

// SubtaskSummary is one named subtask in its owner's detail.
type SubtaskSummary struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	State     string `json:"state"`
	ClaimedBy string `json:"claimedBy,omitempty"`
}

// WrkqTask is the stable task resource DTO.
type WrkqTask struct {
	Covers                *TaskCovers      `json:"covers,omitempty"`
	RoomLocator           string           `json:"roomLocator,omitempty"`
	SubtaskOwner          string           `json:"subtaskOwner,omitempty"`
	SubtaskOwnerUUID      string           `json:"subtaskOwnerUuid,omitempty"`
	OpenSubtaskCount      int              `json:"openSubtaskCount"`
	Subtasks              []SubtaskSummary `json:"subtasks,omitempty"`
	UUID                  string           `json:"uuid"`
	ID                    string           `json:"id"`
	Slug                  string           `json:"slug"`
	Title                 string           `json:"title"`
	ProjectUUID           string           `json:"projectUuid"`
	CampaignUUID          string           `json:"campaignUuid,omitempty"`
	Path                  string           `json:"path"`
	State                 string           `json:"state"`
	Priority              int              `json:"priority"`
	Kind                  string           `json:"kind"`
	RiskClass             string           `json:"riskClass,omitempty"`
	Description           string           `json:"description"`
	Specification         string           `json:"specification"`
	Outcome               *string          `json:"outcome,omitempty"`
	HasDescription        bool             `json:"hasDescription"`
	HasSpecification      bool             `json:"hasSpecification"`
	Labels                []string         `json:"labels"`
	Meta                  map[string]any   `json:"meta"`
	ETag                  int64            `json:"etag"`
	StartAt               string           `json:"startAt,omitempty"`
	DueAt                 string           `json:"dueAt,omitempty"`
	CausedBy              []string         `json:"causedBy,omitempty"`
	CreatedAt             string           `json:"createdAt"`
	UpdatedAt             string           `json:"updatedAt"`
	CompletedAt           string           `json:"completedAt,omitempty"`
	ArchivedAt            string           `json:"archivedAt,omitempty"`
	DeletedAt             string           `json:"deletedAt,omitempty"`
	AcknowledgedAt        string           `json:"acknowledgedAt,omitempty"`
	AssigneePrincipalRef  string           `json:"assigneePrincipalRef,omitempty"`
	RequesterPrincipalRef string           `json:"requesterPrincipalRef,omitempty"`
	RequesterScopeRef     string           `json:"requesterScopeRef,omitempty"`
	ClaimedBy             string           `json:"claimedBy,omitempty"`
	ClaimedScope          string           `json:"claimedScope,omitempty"`
	ClaimedNode           string           `json:"claimedNode,omitempty"`
	ClaimedAt             string           `json:"claimedAt,omitempty"`
	ClaimGeneration       int64            `json:"claimGeneration,omitempty"`
	CreatedByPrincipalRef string           `json:"createdByPrincipalRef,omitempty"`
	UpdatedByPrincipalRef string           `json:"updatedByPrincipalRef,omitempty"`

	// createdAtRaw / updatedAtRaw hold the un-normalized timestamps for cursor
	// anchoring; they are unexported and never serialized.
	createdAtRaw string
	updatedAtRaw string
}

// WrkqTaskListResult is the paginated task list envelope.
type WrkqTaskListResult struct {
	Items      []WrkqTask `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

// WrkqComment is the stable comment resource DTO.
type WrkqComment struct {
	UUID                   string         `json:"uuid"`
	ID                     string         `json:"id"`
	Task                   string         `json:"task,omitempty"`
	Container              string         `json:"container,omitempty"`
	Kind                   string         `json:"kind,omitempty"`
	Body                   string         `json:"body"`
	Meta                   map[string]any `json:"meta"`
	ETag                   int64          `json:"etag"`
	CreatedAt              string         `json:"createdAt"`
	UpdatedAt              string         `json:"updatedAt,omitempty"`
	DeletedAt              string         `json:"deletedAt,omitempty"`
	CreatedByPrincipalRef  string         `json:"createdByPrincipalRef,omitempty"`
	CreatedByHostSessionID string         `json:"created_by_host_session_id,omitempty"`
	CreatedByGeneration    *int64         `json:"created_by_generation,omitempty"`

	// createdAtRaw holds the un-normalized created_at for cursor anchoring; it is
	// unexported and never serialized.
	createdAtRaw string
}

// WrkqCommentListResult is the paginated comment list envelope.
type WrkqCommentListResult struct {
	Items      []WrkqComment `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}

// WrkqWorkflowAttachResult is returned by wrkq.workflow.attach.
// task is the full WrkqTask DTO; instance is the WrkfInstance; attached is true
// for a freshly attached instance and false on an idempotency replay.
type WrkqWorkflowAttachResult struct {
	Task     *WrkqTask          `json:"task"`
	Instance *workflow.Instance `json:"instance"`
	Attached bool               `json:"attached"`
}

// WrkqWorkflowInspectResult wraps the current workflow instance for a task.
type WrkqWorkflowInspectResult struct {
	Instance *workflow.Instance `json:"instance"`
}

// WrkqWorkflowInstancesResult wraps every workflow generation for a task.
type WrkqWorkflowInstancesResult struct {
	Instances []*workflow.Instance `json:"instances"`
}

// WrkqWorkflowTimelineResult wraps the workflow event timeline for a task.
type WrkqWorkflowTimelineResult struct {
	Events []workflow.Event `json:"events"`
}

// TaskCreateParams mirrors WrkqTaskCreateParams.
// metaRaw stores the JSON object exactly as sent, key order included; use meta
// unless that matters. causedBy is ordered and de-duplicated.
type TaskCreateParams struct {
	Covers               *TaskCovers `json:"covers,omitempty"`
	SubtaskOwner         string      `json:"subtaskOwner,omitempty"`
	Slug                 string      `json:"slug,omitempty"`
	Path                 string      `json:"path,omitempty"`
	Project              string      `json:"project,omitempty"`
	Title                string      `json:"title"`
	Description          string      `json:"description,omitempty"`
	Specification        string      `json:"specification,omitempty"`
	Kind                 string      `json:"kind,omitempty"`
	Priority             int         `json:"priority,omitempty"`
	State                string      `json:"state,omitempty"`
	RiskClass            string      `json:"riskClass,omitempty"`
	ParentTask           string      `json:"parentTask,omitempty"`
	AssigneePrincipalRef string      `json:"assigneePrincipalRef,omitempty"`
	// RequesterPrincipalRef / RequesterScopeRef name who asked for the work.
	// A scope alone derives the principal; both must agree.
	RequesterPrincipalRef string         `json:"requesterPrincipalRef,omitempty"`
	RequesterScopeRef     string         `json:"requesterScopeRef,omitempty"`
	RequestedByProjectID  string         `json:"requestedBy,omitempty"`
	AssignedProjectID     string         `json:"assignedProject,omitempty"`
	Resolution            string         `json:"resolution,omitempty"`
	Labels                []string       `json:"labels,omitempty"`
	Meta                  map[string]any `json:"meta,omitempty"`
	MetaRaw               string         `json:"metaRaw,omitempty"`
	DueAt                 string         `json:"dueAt,omitempty"`
	StartAt               string         `json:"startAt,omitempty"`
	CausedBy              []string       `json:"causedBy,omitempty"`
	Campaign              string         `json:"campaign,omitempty"`
	ForceUUID             string         `json:"forceUuid,omitempty"`
	PrincipalRef          string         `json:"principalRef,omitempty"`
	Actor                 string         `json:"actor,omitempty"`
	IdempotencyKey        string         `json:"idempotencyKey,omitempty"`
}

// TaskCreateLinkedParams adds a workstream and required receipt key to the flat create request.
// createLinked, createFromWorkstream and task.create share one key namespace, so a
// key used by one conflicts in the others. The workstream must be nonterminal and
// named by its exact ID.
type TaskCreateLinkedParams struct {
	TaskCreateParams
	WorkstreamID   string `json:"workstreamId"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type TaskCreateLinkedResult struct {
	Task       *WrkqTask `json:"task"`
	Workstream *WrkqTask `json:"workstream"`
}

// TaskCreateFromWorkstreamResult is the new task and its workstream. LegacyReplay
// means the key matched an older plain create: the original task is returned,
// workstream is absent and coverage is unchanged.
type TaskCreateFromWorkstreamResult struct {
	Task         *WrkqTask `json:"task"`
	Workstream   *WrkqTask `json:"workstream,omitempty"`
	LegacyReplay bool      `json:"legacyReplay"`
}

// WorkstreamLinkTaskParams accepts a task in any project and any state but deleted. A
// task already covered returns added=false and writes nothing.
type WorkstreamLinkTaskParams struct {
	WorkstreamID   string `json:"workstreamId"`
	TaskID         string `json:"taskId"`
	IdempotencyKey string `json:"idempotencyKey"`
}

type WorkstreamLinkTaskResult struct {
	Workstream *WrkqTask `json:"workstream"`
	Added      bool      `json:"added"`
}

// TaskShowParams mirrors WrkqTaskShowParams.
type TaskShowParams struct {
	Task string `json:"task"`
}

// TaskListParams mirrors WrkqTaskListParams. state/kind accept a string or an
// array of strings.
// Limit defaults to 50 and is capped at 500 without an error. Only deleted tasks
// are hidden by default.
type TaskListParams struct {
	Subtasks       bool       `json:"subtasks,omitempty"`
	SubtaskOwner   string     `json:"subtaskOwner,omitempty"`
	OwnerState     string     `json:"ownerState,omitempty"`
	Path           string     `json:"path,omitempty"`
	State          flexString `json:"state,omitempty"`
	Kind           flexString `json:"kind,omitempty"`
	Assignee       string     `json:"assignee,omitempty"`
	ClaimedBy      string     `json:"claimedBy,omitempty"`
	ClaimedNode    string     `json:"claimedNode,omitempty"`
	Labels         []string   `json:"labels,omitempty"`
	IncludeDeleted bool       `json:"includeDeleted,omitempty"`
	Limit          int        `json:"limit,omitempty"`
	Cursor         string     `json:"cursor,omitempty"`

	// Sort selects the ordering field. Whitelist: created_at (default),
	// updated_at, priority, id, path. Non-whitelisted values are rejected with
	// WRKQ_VALIDATION (mirrors the CLI find sort whitelist plus priority).
	Sort string `json:"sort,omitempty"`
	// Direction is "asc" (default) or "desc". An empty value preserves the
	// default ordering; any other non-empty value is rejected.
	Direction string `json:"direction,omitempty"`
	// Recursive, when true, includes tasks in containers nested under Path
	// (the whole subtree). Default false keeps the direct-container-only filter.
	Recursive bool `json:"recursive,omitempty"`
	// Summary, when true, omits the heavy text bodies from returned list items.
	// Their presence is still reported via hasDescription / hasSpecification.
	Summary bool `json:"summary,omitempty"`
}

// TaskUpdateParams mirrors WrkqTaskUpdateParams. ExpectEtag is a pointer so a
// supplied value of 0 is distinguishable from "not supplied".
// A repeated idempotencyKey returns the task as first committed, even after later
// edits. The key is bound to the caller, scope and node.
type TaskUpdateParams struct {
	Task            string    `json:"task"`
	Patch           TaskPatch `json:"patch"`
	ExpectEtag      *int64    `json:"expectEtag,omitempty"`
	Actor           string    `json:"actor,omitempty"`
	ScopeRef        string    `json:"scopeRef,omitempty"`
	ClaimScope      string    `json:"claimScope,omitempty"`
	ClaimToken      string    `json:"claimToken,omitempty"`
	ClaimGeneration int64     `json:"claimGeneration,omitempty"`
	IdempotencyKey  string    `json:"idempotencyKey,omitempty"`
}

// TaskClaimParams atomically establishes or takes over task-crank authority.
// ClaimedNode is deliberately absent: it is derived from authenticated context.
// Claimable states are open, in_progress and blocked. takeOver is the only way past
// a lost holder and raises the generation. The claim token is returned only once.
type TaskClaimParams struct {
	Task         string `json:"task"`
	PrincipalRef string `json:"principalRef"`
	Scope        string `json:"scope"`
	TakeOver     bool   `json:"takeOver,omitempty"`
}

type WrkqTaskClaim struct {
	Task            string `json:"task"`
	ClaimedBy       string `json:"claimedBy"`
	ClaimedScope    string `json:"claimedScope"`
	ClaimedNode     string `json:"claimedNode"`
	ClaimedAt       string `json:"claimedAt"`
	ClaimGeneration int64  `json:"claimGeneration"`
	ClaimToken      string `json:"claimToken,omitempty"`
}

type TaskClaimValidateParams struct {
	Task            string `json:"task"`
	PrincipalRef    string `json:"principalRef"`
	Scope           string `json:"scope"`
	ClaimGeneration int64  `json:"claimGeneration"`
	ClaimToken      string `json:"claimToken"`
}

type TaskReleaseParams struct {
	Task            string `json:"task"`
	PrincipalRef    string `json:"principalRef"`
	Scope           string `json:"scope,omitempty"`
	ClaimGeneration int64  `json:"claimGeneration,omitempty"`
	ClaimToken      string `json:"claimToken,omitempty"`
	Force           bool   `json:"force,omitempty"`
}

// TaskMoveParams mirrors WrkqTaskMoveParams.
type TaskMoveParams struct {
	Task          string `json:"task"`
	TargetPath    string `json:"targetPath"`
	OverwriteTask bool   `json:"overwriteTask,omitempty"`
	ExpectEtag    *int64 `json:"expectEtag,omitempty"`
	Actor         string `json:"actor,omitempty"`
}

// TaskPatch is the mutable subset of a task.
// "" clears dueAt, startAt, assigneePrincipalRef, parentTask and campaign. null
// leaves every field but covers unchanged.
type TaskPatch struct {
	Covers               json.RawMessage `json:"covers,omitempty"`
	Slug                 *string         `json:"slug,omitempty"`
	Title                *string         `json:"title,omitempty"`
	Description          *string         `json:"description,omitempty"`
	Specification        *string         `json:"specification,omitempty"`
	Outcome              *string         `json:"outcome,omitempty"`
	State                *string         `json:"state,omitempty"`
	Priority             *int            `json:"priority,omitempty"`
	Kind                 *string         `json:"kind,omitempty"`
	RiskClass            *string         `json:"riskClass,omitempty"`
	ParentTask           *string         `json:"parentTask,omitempty"`
	Labels               *[]string       `json:"labels,omitempty"`
	Meta                 *map[string]any `json:"meta,omitempty"`
	MetaRaw              *string         `json:"metaRaw,omitempty"`
	AssigneePrincipalRef *string         `json:"assigneePrincipalRef,omitempty"`
	// RequesterPrincipalRef "" clears both requester fields; RequesterScopeRef
	// "" clears only the scope.
	RequesterPrincipalRef *string `json:"requesterPrincipalRef,omitempty"`
	RequesterScopeRef     *string `json:"requesterScopeRef,omitempty"`
	RequestedByProjectID  *string `json:"requestedBy,omitempty"`
	AssignedProjectID     *string `json:"assignedProject,omitempty"`
	Resolution            *string `json:"resolution,omitempty"`
	DueAt                 *string `json:"dueAt,omitempty"`
	StartAt               *string `json:"startAt,omitempty"`
	Campaign              *string `json:"campaign,omitempty"`
	// CausedBy replaces the full causal-lineage set. A non-nil pointer to an empty
	// slice clears it; nil means no change (absent-vs-empty preserved).
	CausedBy *[]string `json:"causedBy,omitempty"`
}

// CommentAddParams mirrors WrkqCommentAddParams.
// To test whether a key was used, send only body and idempotencyKey. WRKQ_CONFLICT
// means it was; WRKQ_VALIDATION for task and container means it was not. Neither
// writes anything.
type CommentAddParams struct {
	Task           string         `json:"task,omitempty"`
	Container      string         `json:"container,omitempty"`
	Kind           *string        `json:"kind,omitempty"`
	Body           string         `json:"body"`
	Meta           map[string]any `json:"meta,omitempty"`
	Actor          string         `json:"actor,omitempty"`
	ScopeRef       string         `json:"scopeRef,omitempty"`
	Session        *SessionRef    `json:"session,omitempty"`
	IdempotencyKey string         `json:"idempotencyKey,omitempty"`
}

// CommentUpdateParams replaces supplied fields. An explicit {} clears meta.
type CommentUpdateParams struct {
	ID             string          `json:"id"`
	Actor          string          `json:"actor,omitempty"`
	IfMatch        int64           `json:"ifMatch"`
	Body           *string         `json:"body,omitempty"`
	Meta           *map[string]any `json:"meta,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
}

// CommentListParams mirrors WrkqCommentListParams.
// Limit defaults to 50 and is capped at 500 without an error.
type CommentListParams struct {
	Task           string `json:"task,omitempty"`
	Container      string `json:"container,omitempty"`
	IncludeDeleted bool   `json:"includeDeleted,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
}

// WorkflowAttachParams mirrors WrkqWorkflowAttachParams.
type WorkflowAttachParams struct {
	Task                  string `json:"task"`
	Workflow              string `json:"workflow"`
	Supersede             bool   `json:"supersede,omitempty"`
	PredecessorInstanceID string `json:"predecessorInstanceId,omitempty"`
	PredecessorRevision   *int64 `json:"predecessorRevision,omitempty"`
	AttachDiscontinued    bool   `json:"attachDiscontinued,omitempty"`
	Actor                 string `json:"actor,omitempty"`
	IdempotencyKey        string `json:"idempotencyKey,omitempty"`
}

// WorkflowTaskParams is the task-scoped selector for inspect/timeline.
type WorkflowTaskParams struct {
	Task string `json:"task"`
}

type WorkflowSyncMetaParams struct {
	Task  string `json:"task,omitempty"`
	Actor string `json:"actor,omitempty"`
}

type WrkqWorkflowSyncMetaResult struct {
	Synced int `json:"synced"`
}

// TaskAcknowledgeParams mirrors WrkqTaskAcknowledgeParams. force allows ack on
// non-terminal tasks (mirrors `wrkq ack --force`).
type TaskAcknowledgeParams struct {
	Task  string `json:"task"`
	Force bool   `json:"force,omitempty"`
	Actor string `json:"actor,omitempty"`
}

// TaskDeleteParams mirrors WrkqTaskDeleteParams.
//
// mode is the EXPLICIT, caller-supplied disposition (caller-owned-confirmation
// invariant): the server never infers it from a TTY/prompt. The empty mode
// preserves the legacy reversible-delete contract (state=deleted + deleted_at
// tombstone). mode="archive" applies the legacy soft-archive (state=archived +
// archived_at); mode="purge" hard-deletes the task and cleans attachment files +
// the task attachment dir. Any other value is WRKQ_VALIDATION.
type TaskDeleteParams struct {
	Task  string `json:"task"`
	Mode  string `json:"mode,omitempty"`
	Actor string `json:"actor,omitempty"`
}

// TaskRestoreParams mirrors WrkqTaskRestoreParams. state is the target state
// (default open); archived/deleted targets are rejected.
//
// Per the caller-owned-confirmation B-ruling (T-05100, hrcchat#10185 item 4) the
// restore method carries every exposed `wrkq restore` flag SERVER-side so the
// whole legacy semantic op (move-on-restore, field updates, comment, cascade,
// event payload, error precedence, etag/ifMatch) is one atomic, non-interactive
// call — never composed client-side. The mirror scopes the selectors (Task,
// ToPath) caller-side and passes explicit intent here.
//
//   - ToPath: move-on-restore destination (legacy --to). A parent-container path
//   - final slug, resolved + slug-conflict-checked + applied inside the restore.
//   - Title/Description/Priority/Labels/Assignee: field updates applied on
//     restore (legacy --title/--description/--priority/--labels/--assignee).
//     Empty/zero means "leave unchanged" (legacy semantics).
//   - Comment: appended as a comment on restore (legacy --comment).
//   - IfMatch: conditional etag precondition (legacy --if-match); mismatch →
//     WRKQ_CONFLICT (the mirror surfaces the legacy "etag mismatch" wording).
type TaskRestoreParams struct {
	Task        string `json:"task"`
	State       string `json:"state,omitempty"`
	ToPath      string `json:"toPath,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Priority    int    `json:"priority,omitempty"`
	Labels      string `json:"labels,omitempty"`
	Assignee    string `json:"assignee,omitempty"`
	Comment     string `json:"comment,omitempty"`
	IfMatch     int64  `json:"ifMatch,omitempty"`
	Actor       string `json:"actor,omitempty"`
}

// CommentShowParams mirrors WrkqCommentShowParams.
type CommentShowParams struct {
	ID string `json:"id"`
}

// CommentDeleteParams mirrors WrkqCommentDeleteParams.
//
// Mode is the EXPLICIT disposition (caller-owned-confirmation invariant): the
// server never prompts. Absent/"soft" → reversible soft-delete (sets
// deleted_at); "purge" → hard-delete the row. Any other value → WRKQ_VALIDATION.
// IfMatch, when > 0, is an optimistic-concurrency precondition on the comment
// etag (mismatch → WRKQ_CONFLICT); 0 skips the check.
type CommentDeleteParams struct {
	ID      string `json:"id"`
	Mode    string `json:"mode,omitempty"`
	IfMatch int64  `json:"ifMatch,omitempty"`
	Actor   string `json:"actor,omitempty"`
}

// WrkqAttachment is the stable attachment resource DTO. The DB/CLI field name is
// `checksum` (not sha256).
type WrkqAttachment struct {
	UUID                  string `json:"uuid"`
	ID                    string `json:"id"`
	TaskUUID              string `json:"taskUuid"`
	Filename              string `json:"filename"`
	RelativePath          string `json:"relativePath,omitempty"`
	MimeType              string `json:"mimeType,omitempty"`
	SizeBytes             int64  `json:"sizeBytes"`
	Checksum              string `json:"checksum,omitempty"`
	CreatedAt             string `json:"createdAt"`
	CreatedByPrincipalRef string `json:"createdByPrincipalRef,omitempty"`

	// createdAtRaw holds the un-normalized created_at for cursor anchoring; it is
	// unexported and never serialized.
	createdAtRaw string
}

// WrkqAttachmentListResult is the attachment list envelope.
type WrkqAttachmentListResult struct {
	Items      []WrkqAttachment `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

// AttachmentAddParams mirrors WrkqAttachmentAddParams.
// Path is read on the server's filesystem. A remote caller must use addBytes.
type AttachmentAddParams struct {
	Task           string `json:"task"`
	Path           string `json:"path"`
	Filename       string `json:"filename,omitempty"`
	MimeType       string `json:"mimeType,omitempty"`
	Actor          string `json:"actor,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

// AttachmentListParams mirrors WrkqAttachmentListParams.
// Limit defaults to 50 and is capped at 500 without an error.
type AttachmentListParams struct {
	Task   string `json:"task"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}

// AttachmentShowParams mirrors WrkqAttachmentShowParams.
type AttachmentShowParams struct {
	ID string `json:"id"`
}

// AttachmentRemoveParams mirrors WrkqAttachmentRemoveParams.
type AttachmentRemoveParams struct {
	ID    string `json:"id"`
	Actor string `json:"actor,omitempty"`
}

// AttachmentGetBytesParams requests a slice of an attachment's stored bytes.
// offset/limit are byte offsets into the decoded content; the server clamps limit
// to AttachmentByteChunkBytes. A caller streams by looping until eof is true.
type AttachmentGetBytesParams struct {
	ID     string `json:"id"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// WrkqAttachmentBytes is a single read chunk plus the whole-file metadata needed
// for client-side integrity verification. content is base64 of the [offset,
// offset+len(decoded)) slice; sizeBytes/checksum describe the FULL file.
type WrkqAttachmentBytes struct {
	UUID      string `json:"uuid"`
	ID        string `json:"id"`
	TaskUUID  string `json:"taskUuid"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mimeType,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
	Checksum  string `json:"checksum,omitempty"`
	Offset    int64  `json:"offset"`
	Content   string `json:"contentBase64"`
	EOF       bool   `json:"eof"`
}

// AttachmentAddBytesParams uploads one chunk of a stdin/byte attachment. The first
// call omits uploadId (and supplies task/filename/mimeType/actor); the server
// returns an uploadId to echo on subsequent chunks. seq is the 0-based monotonic
// chunk index. final marks the last chunk and triggers finalize (size validation,
// atomic rename into the attach dir, metadata + event). content is base64.
type AttachmentAddBytesParams struct {
	Task           string `json:"task,omitempty"`
	Filename       string `json:"filename,omitempty"`
	MimeType       string `json:"mimeType,omitempty"`
	Actor          string `json:"actor,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	UploadID       string `json:"uploadId,omitempty"`
	Seq            int    `json:"seq"`
	Content        string `json:"contentBase64,omitempty"`
	Final          bool   `json:"final,omitempty"`
}

// WrkqAttachmentAddBytesResult is the per-chunk upload ack. While the upload is
// in progress (not yet final) only uploadId/seq/bytesReceived/committed=false are
// set; the finalizing chunk additionally carries the committed WrkqAttachment.
// Check committed on every chunk: a repeated idempotencyKey answers committed=true
// on the first one, and the rest must not be sent. A chunk out of order discards
// the upload, and so do 15 minutes without a new chunk.
type WrkqAttachmentAddBytesResult struct {
	UploadID      string          `json:"uploadId"`
	Seq           int             `json:"seq"`
	BytesReceived int64           `json:"bytesReceived"`
	Committed     bool            `json:"committed"`
	Attachment    *WrkqAttachment `json:"attachment,omitempty"`
}

// WrkqRelation is the stable relation resource DTO. Relations are identified by
// the composite key (fromTask, kind, toTask); there is no synthetic id.
type WrkqRelation struct {
	FromTask  string `json:"fromTask"`
	ToTask    string `json:"toTask"`
	Kind      string `json:"kind"`
	Direction string `json:"direction,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
}

// WrkqRelationListResult is the relation list envelope.
type WrkqRelationListResult struct {
	Items []WrkqRelation `json:"items"`
}

// RelationAddParams mirrors WrkqRelationAddParams.
type RelationAddParams struct {
	FromTask       string `json:"fromTask"`
	Kind           string `json:"kind"`
	ToTask         string `json:"toTask"`
	Actor          string `json:"actor,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

// RelationListParams mirrors WrkqRelationListParams.
type RelationListParams struct {
	Task string `json:"task"`
}

// RelationRemoveParams mirrors WrkqRelationRemoveParams. Composite identity; no
// synthetic id.
type RelationRemoveParams struct {
	FromTask string `json:"fromTask"`
	Kind     string `json:"kind"`
	ToTask   string `json:"toTask"`
	Actor    string `json:"actor,omitempty"`
}

// WrkqContainer is the stable container resource DTO (camelCase; no DB column
// names leak). path is computed.
type WrkqContainer struct {
	Short         *string  `json:"short,omitempty"`
	UUID          string   `json:"uuid"`
	ID            string   `json:"id"`
	Slug          string   `json:"slug"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Specification *string  `json:"specification,omitempty"`
	Labels        []string `json:"labels"`
	CampaignState *string  `json:"campaignState,omitempty"`
	Kind          string   `json:"kind"`
	ParentUUID    string   `json:"parentUuid,omitempty"`
	Path          string   `json:"path"`
	ETag          int64    `json:"etag"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	ArchivedAt    string   `json:"archivedAt,omitempty"`

	// createdAtRaw holds the un-normalized created_at for cursor anchoring; it is
	// unexported and never serialized.
	createdAtRaw string
}

// WrkqContainerListResult is the container list envelope.
type WrkqContainerListResult struct {
	Items      []WrkqContainer `json:"items"`
	NextCursor string          `json:"nextCursor,omitempty"`
}

// WrkqLegacyActor is the legacy actor display/admin-cache DTO (T-04850, gap2).
// Actor rows are a legacy display/admin cache: they do NOT issue, validate, or
// authorize principals, so the DTO deliberately has NO principalRef field.
type WrkqLegacyActor struct {
	UUID        string         `json:"uuid"`
	ID          string         `json:"id"`
	Slug        string         `json:"slug"`
	DisplayName string         `json:"displayName,omitempty"`
	Role        string         `json:"role"`
	Meta        map[string]any `json:"meta,omitempty"`
	CreatedAt   string         `json:"createdAt"`
	UpdatedAt   string         `json:"updatedAt"`
}

// WrkqLegacyActorListResult is the legacy actor list envelope.
type WrkqLegacyActorListResult struct {
	Items []WrkqLegacyActor `json:"items"`
}

// ActorListParams is the (empty) parameter set for wrkq.admin.legacyActor.list.
type ActorListParams struct{}

// ActorCreateParams mirrors wrkq.admin.legacyActor.create params. Meta is a raw
// message so a non-object value can be rejected with WRKQ_VALIDATION instead of
// being silently coerced.
type ActorCreateParams struct {
	Slug           string          `json:"slug"`
	DisplayName    *string         `json:"displayName,omitempty"`
	Role           string          `json:"role,omitempty"`
	Meta           json.RawMessage `json:"meta,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
}

// ActorUpdateParams mirrors wrkq.admin.legacyActor.update params. Patch is a raw
// message so unknown / immutable fields can be rejected and explicit nulls
// (clear) can be distinguished from omitted fields.
type ActorUpdateParams struct {
	Actor           string          `json:"actor"`
	Patch           json.RawMessage `json:"patch"`
	ExpectUpdatedAt string          `json:"expectUpdatedAt,omitempty"`
	IdempotencyKey  string          `json:"idempotencyKey,omitempty"`
}

// ContainerCreateParams mirrors WrkqContainerCreateParams.
type ContainerCreateParams struct {
	Path       string `json:"path,omitempty"`
	Project    string `json:"project,omitempty"`
	ParentPath string `json:"parentPath,omitempty"`
	Slug       string `json:"slug,omitempty"`
	Title      string `json:"title,omitempty"`
	Kind       string `json:"kind,omitempty"`
	// CampaignState (draft|active) converts the new container to a campaign in
	// the same transaction; omitted creates a plain container.
	CampaignState string `json:"campaignState,omitempty"`
	Actor         string `json:"actor,omitempty"`
}

// ContainerShowParams mirrors WrkqContainerShowParams.
type ContainerShowParams struct {
	Path    string `json:"path,omitempty"`
	Project string `json:"project,omitempty"`
}

// ContainerListParams mirrors WrkqContainerListParams.
// Limit defaults to 50 and is capped at 500 without an error.
type ContainerListParams struct {
	Project         string `json:"project,omitempty"`
	IncludeArchived bool   `json:"includeArchived,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	Cursor          string `json:"cursor,omitempty"`
}

// ProjectSetRootParams assigns or clears the checkout root registered for one
// top-level project. Root is stored verbatim; CLI callers normalize local paths
// to ~/... before crossing the RPC boundary. An empty root clears the field.
type ProjectSetRootParams struct {
	Project    string `json:"project"`
	Root       string `json:"root"`
	ExpectETag int64  `json:"expectEtag,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

// ProjectSetShortParams assigns or clears the input alias for one top-level project.
// short must not equal any top-level slug or another short. It works as the first
// path segment in any selector; results always use the full path.
type ProjectSetShortParams struct {
	Project    string  `json:"project"`
	Short      *string `json:"short"`
	ExpectETag int64   `json:"expectEtag,omitempty"`
	Actor      string  `json:"actor,omitempty"`
}

// ContainerUpdateParams mirrors WrkqContainerUpdateParams. Patch is a raw message
// so unknown fields can be REJECTED (WRKQ_VALIDATION) rather than silently
// dropped, and the FIRST patch surface stays narrow: only {slug?, title?}. Any
// other key (kind/parentUuid/webhookUrls/archive/etc.) requires explicit future
// daedalus review (T-05112) before being accepted here.
type ContainerUpdateParams struct {
	Container      string          `json:"container"`
	Patch          json.RawMessage `json:"patch"`
	ExpectETag     int64           `json:"expectEtag,omitempty"`
	Actor          string          `json:"actor,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey,omitempty"`
}

// ContainerCampaignConvertParams adorns one plain container as a draft or
// active campaign and may seed content/labels.
type ContainerCampaignConvertParams struct {
	Container     string    `json:"container"`
	State         string    `json:"state,omitempty"`
	Description   *string   `json:"description,omitempty"`
	Specification *string   `json:"specification,omitempty"`
	Labels        *[]string `json:"labels,omitempty"`
	ExpectETag    int64     `json:"expectEtag,omitempty"`
	Actor         string    `json:"actor,omitempty"`
}

// ContainerCampaignUpdateParams edits campaign content. Pointer fields retain
// omitted-vs-explicit-empty semantics.
// labels replaces the whole list: [] clears it, and null counts as not sent.
type ContainerCampaignUpdateParams struct {
	Container     string    `json:"container"`
	Description   *string   `json:"description,omitempty"`
	Specification *string   `json:"specification,omitempty"`
	Labels        *[]string `json:"labels,omitempty"`
	ExpectETag    int64     `json:"expectEtag,omitempty"`
	Actor         string    `json:"actor,omitempty"`
}

// ContainerCampaignActivateParams activates one draft campaign.
type ContainerCampaignActivateParams struct {
	Container  string `json:"container"`
	ExpectETag int64  `json:"expectEtag,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

// ContainerCampaignCloseParams declares a draft/active campaign terminal.
// A draft can only be cancelled. completed is refused with WRKQ_WRONG_STATE while
// data.stragglers are open; missingOutcomes never blocks. A closed campaign keeps
// its members, lets them leave and accepts no new ones.
type ContainerCampaignCloseParams struct {
	Container  string `json:"container"`
	State      string `json:"state"`
	ExpectETag int64  `json:"expectEtag,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

type WrkqCampaignMemberDiagnostic struct {
	UUID       string `json:"uuid"`
	ID         string `json:"id"`
	Path       string `json:"path"`
	State      string `json:"state"`
	Membership string `json:"membership"`
}

type WrkqCampaignTransitionResult struct {
	Container       *WrkqContainer                 `json:"container"`
	PreviousState   *string                        `json:"previousState"`
	CampaignState   string                         `json:"campaignState"`
	MissingOutcomes []WrkqCampaignMemberDiagnostic `json:"missingOutcomes"`
	EventID         int64                          `json:"eventId"`
	EventTimestamp  string                         `json:"eventTimestamp"`
}

// ContainerCampaignPortfolioParams selects the complete campaign aggregate
// snapshot. Empty States defaults to draft+active.
// The newest campaign comes first and there is no paging. Archived campaigns are
// left out unless includeArchived is set.
type ContainerCampaignPortfolioParams struct {
	States          []string `json:"states,omitempty"`
	IncludeArchived bool     `json:"includeArchived,omitempty"`
}

type WrkqCampaignProject struct {
	UUID  string `json:"uuid"`
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

type WrkqCampaignFootprint struct {
	Project     WrkqCampaignProject `json:"project"`
	MemberCount int                 `json:"memberCount"`
}

type WrkqCampaignPortfolioRow struct {
	Container           WrkqContainer           `json:"container"`
	TotalMembers        int                     `json:"totalMembers"`
	StateCounts         map[string]int          `json:"stateCounts"`
	ResidentCount       int                     `json:"residentCount"`
	EnrolledCount       int                     `json:"enrolledCount"`
	InProgressCount     int                     `json:"inProgressCount"`
	MissingOutcomeCount int                     `json:"missingOutcomeCount"`
	Footprint           []WrkqCampaignFootprint `json:"footprint"`
	LastActivityAt      string                  `json:"lastActivityAt"`
}

type WrkqCampaignPortfolio struct {
	Items []WrkqCampaignPortfolioRow `json:"items"`
}

// ContainerMoveParams mirrors the container-source branch of legacy `wrkq mv`.
// DestinationIsContainer preserves the caller's resolved command shape:
// move into an existing container vs rename/move to a new path.
type ContainerMoveParams struct {
	Container              string `json:"container"`
	Destination            string `json:"destination"`
	DestinationIsContainer bool   `json:"destinationIsContainer,omitempty"`
	DryRun                 bool   `json:"dryRun,omitempty"`
	ExpectETag             int64  `json:"expectEtag,omitempty"`
	Actor                  string `json:"actor,omitempty"`
}

// ContainerWebhookSetParams mirrors the legacy `container set` webhook-url
// compatibility surface. It is separate from ContainerUpdateParams so
// wrkq.container.update stays the deliberately narrow slug/title patch method.
// Subscription entries accept BOTH wire forms — a bare URL string (receive every
// event family) and {"url":...,"events":[...]} (narrowed to those classes) — so
// pre-existing string-array callers keep working unchanged. Removal matches by
// URL, which drops a structured entry as readily as a bare one.
// Event classes are task, workflow, container, promise and envelope. An unknown
// name is stored and never matches. Adding a URL that is present replaces its
// events. all=true skips archived containers.
type ContainerWebhookSetParams struct {
	Container         string                    `json:"container,omitempty"`
	All               bool                      `json:"all,omitempty"`
	Replace           bool                      `json:"replace,omitempty"`
	WebhookURLs       []webhooksub.Subscription `json:"webhookUrls,omitempty"`
	AddWebhookURLs    []webhooksub.Subscription `json:"addWebhookUrls,omitempty"`
	RemoveWebhookURLs []string                  `json:"removeWebhookUrls,omitempty"`
	ExpectETag        int64                     `json:"expectEtag,omitempty"`
	Actor             string                    `json:"actor,omitempty"`
}

// ContainerArchiveParams mirrors WrkqContainerArchiveParams.
type ContainerArchiveParams struct {
	Container  string `json:"container,omitempty"`
	Path       string `json:"path,omitempty"`
	Project    string `json:"project,omitempty"`
	ExpectETag int64  `json:"expectEtag,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

// WrkqContainerArchiveResult is returned by container archive.
type WrkqContainerArchiveResult struct {
	Archived bool `json:"archived"`
}

// ContainerRestoreParams mirrors WrkqContainerRestoreParams.
type ContainerRestoreParams struct {
	Container string `json:"container,omitempty"`
	Path      string `json:"path,omitempty"`
	Project   string `json:"project,omitempty"`
	Actor     string `json:"actor,omitempty"`
}

// WrkqContainerRestoreResult is returned by container restore.
type WrkqContainerRestoreResult struct {
	UUID     string `json:"uuid"`
	Restored bool   `json:"restored"`
}

// ContainerDeleteParams mirrors WrkqContainerDeleteParams.
type ContainerDeleteParams struct {
	Container  string `json:"container,omitempty"`
	Path       string `json:"path,omitempty"`
	Project    string `json:"project,omitempty"`
	ExpectETag int64  `json:"expectEtag,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

// WrkqContainerDeleteResult is returned by empty-only hard delete.
type WrkqContainerDeleteResult struct {
	Deleted bool `json:"deleted"`
}

// ContainerDeleteRecursiveExpected carries the destructive impact CAS.
type ContainerDeleteRecursiveExpected struct {
	Containers  int64 `json:"containers"`
	Tasks       int64 `json:"tasks"`
	Attachments int64 `json:"attachments"`
	Bytes       int64 `json:"bytes"`
}

// ContainerDeleteRecursiveParams mirrors WrkqContainerDeleteRecursiveParams.
type ContainerDeleteRecursiveParams struct {
	Container  string                            `json:"container,omitempty"`
	Path       string                            `json:"path,omitempty"`
	Project    string                            `json:"project,omitempty"`
	DryRun     bool                              `json:"dryRun,omitempty"`
	ExpectETag int64                             `json:"expectEtag,omitempty"`
	Expected   *ContainerDeleteRecursiveExpected `json:"expected,omitempty"`
	Actor      string                            `json:"actor,omitempty"`
}

// WrkqContainerDeleteRecursiveResult is used for both dry-run and commit.
type WrkqContainerDeleteRecursiveResult struct {
	Container          *WrkqContainer `json:"container,omitempty"`
	Containers         *int64         `json:"containers,omitempty"`
	Tasks              *int64         `json:"tasks,omitempty"`
	Attachments        *int64         `json:"attachments,omitempty"`
	Bytes              *int64         `json:"bytes,omitempty"`
	Deleted            *bool          `json:"deleted,omitempty"`
	ContainersDeleted  *int64         `json:"containersDeleted,omitempty"`
	TasksDeleted       *int64         `json:"tasksDeleted,omitempty"`
	AttachmentsDeleted *int64         `json:"attachmentsDeleted,omitempty"`
	BytesFreed         *int64         `json:"bytesFreed,omitempty"`
	FileCleanupErrors  []string       `json:"fileCleanupErrors,omitempty"`
}

// WorkflowInstancesViewParams selects a read-only cross-task bootstrap page.
// Statuses default to open, active and waiting; an empty array matches nothing.
// Limit defaults to 500 and must be 1..500. Order is (createdAt, id). An unknown
// task selector is WRKQ_NOT_FOUND.
type WorkflowInstancesViewParams struct {
	Statuses []string `json:"statuses,omitempty"`
	Tasks    []string `json:"tasks,omitempty"`
	Limit    *int     `json:"limit,omitempty"`
	Cursor   string   `json:"cursor,omitempty"`
}

type WrkqWorkflowInstancesView struct {
	Items      []*workflow.Instance `json:"items"`
	NextCursor string               `json:"nextCursor,omitempty"`
}
