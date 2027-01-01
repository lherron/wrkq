// Package snapshot provides canonical JSON state snapshots for wrkq.
//
// A snapshot is the complete task-ledger domain: every container, task,
// comment, promise and task relation — archived, deleted-state and
// soft-deleted rows included — with every domain column, plus the friendly-id
// high-water marks. It is NOT the whole database and NOT a disaster-recovery
// artifact: rooms, envelopes, handoffs, wrkf runtime, attachments and event
// history are outside the model (T-07498). Snapshots are deterministic JSON
// designed for patch-first Git workflows, canonicalized JCS-style.
package snapshot

import (
	"time"
)

// Snapshot represents the complete canonical state of a wrkq database.
//
// Attribution is principal-only: legacy actor scaffolding (the top-level
// "actors" map, actor UUIDs, actor slugs/roles) is no longer serialized.
// Write attribution is carried by canonical "*_principal_ref" fields.
type Snapshot struct {
	Meta          Meta                         `json:"meta"`
	Containers    map[string]ContainerEntry    `json:"containers,omitempty"`
	Tasks         map[string]TaskEntry         `json:"tasks,omitempty"`
	Promises      map[string]PromiseEntry      `json:"promises,omitempty"`
	Comments      map[string]CommentEntry      `json:"comments,omitempty"`
	Links         map[string]LinkEntry         `json:"links,omitempty"`
	Events        map[string]EventEntry        `json:"events,omitempty"`
	ProjectEvents map[string]ProjectEventEntry `json:"project_events,omitempty"`
}

// PromiseEntry represents a principal-owned attention promise in the
// snapshot. Keys under "promises" are UUIDs.
type PromiseEntry struct {
	ID                    string  `json:"id"`
	OwnerPrincipalRef     string  `json:"owner_principal_ref"`
	Subject               string  `json:"subject"`
	ReviewQuestion        *string `json:"review_question,omitempty"`
	SubjectTaskUUID       *string `json:"subject_task_uuid,omitempty"`
	SubjectContainerUUID  *string `json:"subject_container_uuid,omitempty"`
	ReviewAt              string  `json:"review_at"`
	State                 string  `json:"state"`
	ClosedAt              *string `json:"closed_at,omitempty"`
	LastReviewedAt        *string `json:"last_reviewed_at,omitempty"`
	LastReviewNote        *string `json:"last_review_note,omitempty"`
	Meta                  *string `json:"meta,omitempty"`
	ETag                  int64   `json:"etag"`
	CreatedAt             string  `json:"created_at"`
	UpdatedAt             string  `json:"updated_at"`
	CreatedByPrincipalRef string  `json:"created_by_principal_ref"`
	CreatedByScopeRef     *string `json:"created_by_scope_ref,omitempty"`
	UpdatedByPrincipalRef string  `json:"updated_by_principal_ref"`
	UpdatedByScopeRef     *string `json:"updated_by_scope_ref,omitempty"`
}

// Meta contains snapshot metadata.
type Meta struct {
	SchemaVersion           int    `json:"schema_version"`
	SnapshotRev             string `json:"snapshot_rev,omitempty"`
	GeneratedAt             string `json:"generated_at,omitempty"`
	MachineInterfaceVersion int    `json:"machine_interface_version"`
	// Sequences carries friendly-id high-water marks (container, task,
	// promise, comment) so a restore never reissues the id of a purged row.
	Sequences map[string]int64 `json:"sequences,omitempty"`
}

// ContainerEntry represents a container (project/subproject) in the snapshot.
// Keys under "containers" are UUIDs.
type ContainerEntry struct {
	ID                    string  `json:"id"`
	Slug                  string  `json:"slug"`
	Title                 string  `json:"title,omitempty"`
	Kind                  string  `json:"kind"`
	Description           string  `json:"description,omitempty"`
	ParentUUID            string  `json:"parent_uuid,omitempty"`
	SortIndex             int64   `json:"sort_index,omitempty"`
	WebhookURLs           *string `json:"webhook_urls,omitempty"`
	Root                  *string `json:"root,omitempty"`
	Short                 *string `json:"short,omitempty"`
	Specification         *string `json:"specification,omitempty"`
	Labels                *string `json:"labels,omitempty"`
	CampaignState         *string `json:"campaign_state,omitempty"`
	ETag                  int64   `json:"etag"`
	CreatedAt             string  `json:"created_at"`
	UpdatedAt             string  `json:"updated_at"`
	ArchivedAt            string  `json:"archived_at,omitempty"`
	CreatedByPrincipalRef string  `json:"created_by_principal_ref,omitempty"`
	CreatedByScopeRef     *string `json:"created_by_scope_ref,omitempty"`
	UpdatedByPrincipalRef string  `json:"updated_by_principal_ref,omitempty"`
	UpdatedByScopeRef     *string `json:"updated_by_scope_ref,omitempty"`
}

// TaskEntry represents a task in the snapshot.
// Keys under "tasks" are UUIDs.
type TaskEntry struct {
	ID                    string   `json:"id"`
	Slug                  string   `json:"slug"`
	Title                 string   `json:"title"`
	ProjectUUID           string   `json:"project_uuid"`
	CampaignUUID          string   `json:"campaign_uuid,omitempty"`
	RequestedByProjectID  string   `json:"requested_by_project_id,omitempty"`
	AssignedProjectID     string   `json:"assigned_project_id,omitempty"`
	AcknowledgedAt        string   `json:"acknowledged_at,omitempty"`
	Resolution            string   `json:"resolution,omitempty"`
	WorkflowPreset        string   `json:"workflow_preset,omitempty"`
	PresetVersion         int      `json:"preset_version,omitempty"`
	Phase                 string   `json:"phase,omitempty"`
	RiskClass             string   `json:"risk_class,omitempty"`
	State                 string   `json:"state"`
	Priority              int      `json:"priority"`
	StartAt               string   `json:"start_at,omitempty"`
	DueAt                 string   `json:"due_at,omitempty"`
	Labels                []string `json:"labels,omitempty"`
	Description           string   `json:"description,omitempty"`
	Specification         string   `json:"specification,omitempty"`
	ETag                  int64    `json:"etag"`
	CreatedAt             string   `json:"created_at"`
	UpdatedAt             string   `json:"updated_at"`
	CompletedAt           string   `json:"completed_at,omitempty"`
	ArchivedAt            string   `json:"archived_at,omitempty"`
	CreatedByPrincipalRef string   `json:"created_by_principal_ref,omitempty"`
	UpdatedByPrincipalRef string   `json:"updated_by_principal_ref,omitempty"`

	Kind                  string  `json:"kind"`
	SubtaskOwnerUUID      *string `json:"subtask_owner_uuid,omitempty"`
	ParentTaskUUID        *string `json:"parent_task_uuid,omitempty"`
	AssigneePrincipalRef  *string `json:"assignee_principal_ref,omitempty"`
	RequesterPrincipalRef *string `json:"requester_principal_ref,omitempty"`
	RequesterScopeRef     *string `json:"requester_scope_ref,omitempty"`
	Meta                  *string `json:"meta,omitempty"`
	Outcome               *string `json:"outcome,omitempty"`
	Covers                *string `json:"covers,omitempty"`
	CPProjectID           *string `json:"cp_project_id,omitempty"`
	CPRunID               *string `json:"cp_run_id,omitempty"`
	CPSessionID           *string `json:"cp_session_id,omitempty"`
	CPWorkItemID          *string `json:"cp_work_item_id,omitempty"`
	SDKSessionID          *string `json:"sdk_session_id,omitempty"`
	RunStatus             *string `json:"run_status,omitempty"`
	DeletedAt             *string `json:"deleted_at,omitempty"`
	DeletedByPrincipalRef *string `json:"deleted_by_principal_ref,omitempty"`
	CreatedByScopeRef     *string `json:"created_by_scope_ref,omitempty"`
	UpdatedByScopeRef     *string `json:"updated_by_scope_ref,omitempty"`
	DeletedByScopeRef     *string `json:"deleted_by_scope_ref,omitempty"`
	ClaimedByPrincipalRef *string `json:"claimed_by_principal_ref,omitempty"`
	ClaimedScopeRef       *string `json:"claimed_scope_ref,omitempty"`
	ClaimedNode           *string `json:"claimed_node,omitempty"`
	ClaimedAt             *string `json:"claimed_at,omitempty"`
	ClaimTokenHash        *string `json:"claim_token_hash,omitempty"`
	ClaimGeneration       int64   `json:"claim_generation,omitempty"`
}

// CommentEntry represents a comment in the snapshot.
// Keys under "comments" are UUIDs.
type CommentEntry struct {
	ID                    string `json:"id"`
	TaskUUID              string `json:"task_uuid,omitempty"`
	ContainerUUID         string `json:"container_uuid,omitempty"`
	CreatedByPrincipalRef string `json:"created_by_principal_ref,omitempty"`
	Body                  string `json:"body"`
	Meta                  string `json:"meta,omitempty"`
	ETag                  int64  `json:"etag"`
	CreatedAt             string `json:"created_at"`
	UpdatedAt             string `json:"updated_at,omitempty"`
	DeletedAt             string `json:"deleted_at,omitempty"`
	DeletedByPrincipalRef string `json:"deleted_by_principal_ref,omitempty"`

	Kind                   *string `json:"kind,omitempty"`
	CreatedByScopeRef      *string `json:"created_by_scope_ref,omitempty"`
	CreatedByHostSessionID *string `json:"created_by_host_session_id,omitempty"`
	CreatedByGeneration    *int64  `json:"created_by_generation,omitempty"`
	DeletedByScopeRef      *string `json:"deleted_by_scope_ref,omitempty"`
}

// LinkEntry represents one task_relations row. Keys under "links" are
// LinkKey(source, target, type), the table's natural primary key.
type LinkEntry struct {
	SourceUUID            string  `json:"source_uuid"`
	TargetUUID            string  `json:"target_uuid"`
	LinkType              string  `json:"link_type"`
	Meta                  *string `json:"meta,omitempty"`
	CreatedAt             string  `json:"created_at"`
	CreatedByPrincipalRef string  `json:"created_by_principal_ref,omitempty"`
	CreatedByScopeRef     *string `json:"created_by_scope_ref,omitempty"`
}

// LinkKey is the snapshot map key of a task relation.
func LinkKey(source, target, linkType string) string {
	return source + "|" + target + "|" + linkType
}

// EventEntry represents minimal event metadata in the snapshot.
// Full event payloads are only included with --include-events.
type EventEntry struct {
	ID           int64  `json:"id"`
	Timestamp    string `json:"timestamp"`
	PrincipalRef string `json:"principal_ref,omitempty"`
	ResourceType string `json:"resource_type"`
	ResourceUUID string `json:"resource_uuid,omitempty"`
	EventType    string `json:"event_type"`
	ETag         int64  `json:"etag,omitempty"`
	Payload      string `json:"payload,omitempty"`
}

// ProjectEventEntry is one foreign fact included with --include-events. Import
// accepts the table in the snapshot shape but, like event_log, does not replay
// append-only history (T-07498).
type ProjectEventEntry struct {
	ID             int64   `json:"id"`
	UUID           string  `json:"uuid"`
	ProjectUUID    string  `json:"project_uuid"`
	ContainerUUID  string  `json:"container_uuid"`
	CampaignUUID   *string `json:"campaign_uuid,omitempty"`
	TaskUUID       *string `json:"task_uuid,omitempty"`
	Type           string  `json:"type"`
	Attributes     string  `json:"attributes"`
	PrincipalRef   *string `json:"principal_ref,omitempty"`
	ScopeRef       *string `json:"scope_ref,omitempty"`
	Summary        string  `json:"summary"`
	IdempotencyKey *string `json:"idempotency_key,omitempty"`
	OccurredAt     string  `json:"occurred_at"`
	CreatedAt      string  `json:"created_at"`
}

// ExportOptions configures snapshot export behavior.
type ExportOptions struct {
	// OutputPath is the file to write to (default: .wrkq/state.json)
	OutputPath string
	// Canonical enables JCS canonicalization (default: true)
	Canonical bool
	// IncludeEvents includes full event log in snapshot
	IncludeEvents bool
}

// ImportOptions configures snapshot import behavior.
type ImportOptions struct {
	// InputPath is the file to read from (default: .wrkq/state.json)
	InputPath string
	// DryRun validates without writing
	DryRun bool
	// IfEmpty requires DB to be empty
	IfEmpty bool
	// Force allows importing into non-empty DB by truncating
	Force bool
	// AllowCascade lets Force proceed although rows outside the snapshot
	// model (rooms, envelopes, workflow instances, ...) reference the
	// modelled rows it is about to delete; they are cascade-deleted or nulled.
	AllowCascade bool
}

// ExportResult contains the result of an export operation.
type ExportResult struct {
	OutputPath        string `json:"out"`
	SnapshotRev       string `json:"snapshot_rev"`
	ContainerCount    int    `json:"containers"`
	TaskCount         int    `json:"tasks"`
	PromiseCount      int    `json:"promises,omitempty"`
	CommentCount      int    `json:"comments"`
	LinkCount         int    `json:"links,omitempty"`
	EventCount        int    `json:"events,omitempty"`
	ProjectEventCount int    `json:"project_events,omitempty"`
}

// ImportResult contains the result of an import operation.
type ImportResult struct {
	InputPath      string `json:"from"`
	SnapshotRev    string `json:"snapshot_rev"`
	ContainerCount int    `json:"containers"`
	TaskCount      int    `json:"tasks"`
	PromiseCount   int    `json:"promises,omitempty"`
	CommentCount   int    `json:"comments"`
	LinkCount      int    `json:"links,omitempty"`
	DryRun         bool   `json:"dry_run,omitempty"`
}

// VerifyResult contains the result of a verify operation.
type VerifyResult struct {
	InputPath   string `json:"input"`
	Valid       bool   `json:"valid"`
	SnapshotRev string `json:"snapshot_rev"`
	Message     string `json:"message,omitempty"`
}

// DefaultOutputPath is the default snapshot file location.
const DefaultOutputPath = ".wrkq/state.json"

// FormatTimestamp formats a time.Time as ISO-8601 with Z suffix.
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// ParseTimestamp parses an ISO-8601 timestamp.
func ParseTimestamp(s string) (time.Time, error) {
	return time.Parse("2006-01-02T15:04:05Z", s)
}
