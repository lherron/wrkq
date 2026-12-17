package webhooks

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/lherron/wrkq/internal/db"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/events"
	"github.com/lherron/wrkq/internal/useragent"
	"github.com/lherron/wrkq/internal/webhooksub"
)

const (
	defaultTimeout     = 500 * time.Millisecond
	defaultConcurrency = 4

	EventWorkflowAttached              = "workflow_attached"
	EventWorkflowTransitioned          = "workflow_transitioned"
	EventWorkflowSuspended             = "workflow.suspended"
	EventWorkflowSuspensionResolved    = "workflow.suspension_resolved"
	EventWorkflowInstanceCancelled     = "workflow.instance_cancelled"
	EventContainerCampaignStateChanged = "container.campaign_state_changed"
	eventCommentAdded                  = "comment_added"

	CampaignPayloadSchema = "wrkq.campaign-transition.v1"
)

// BlockerInfo represents an incomplete blocking task.
// This matches the format used in wrkq cat --json output.
type BlockerInfo struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Origin describes the source of the mutation that produced the webhook.
type Origin struct {
	Actor        string  `json:"actor"`
	RunID        *string `json:"run_id"`
	Via          string  `json:"via"`
	CausationRef *string `json:"causation_ref,omitempty"`
}

// Transition describes a task state transition. Nil endpoints encode JSON null.
type Transition struct {
	From *string `json:"from"`
	To   *string `json:"to"`
}

// Change describes a single changed field.
type Change struct {
	From interface{} `json:"from,omitempty"`
	To   interface{} `json:"to,omitempty"`
}

// Subject identifies the resource pair a webhook event is about.
type Subject struct {
	TicketID           string `json:"ticket_id"`
	TicketUUID         string `json:"ticket_uuid"`
	WorkflowInstanceID string `json:"workflow_instance_id,omitempty"`
}

// WorkflowPayload carries wrkf-specific event details inside the existing
// schema_version=2 webhook body.
type WorkflowPayload struct {
	SchemaVersion    string      `json:"schema_version,omitempty"`
	Type             string      `json:"type,omitempty"`
	EventID          string      `json:"event_id,omitempty"`
	EventSeq         int64       `json:"event_seq,omitempty"`
	InstanceID       string      `json:"instance_id"`
	Template         string      `json:"template,omitempty"`
	State            interface{} `json:"state,omitempty"`
	Transition       string      `json:"transition,omitempty"`
	Outcome          string      `json:"outcome,omitempty"`
	From             interface{} `json:"from,omitempty"`
	To               interface{} `json:"to,omitempty"`
	PrincipalRef     string      `json:"principal_ref,omitempty"`
	Role             string      `json:"role,omitempty"`
	RunID            *string     `json:"run_id,omitempty"`
	ObservedRevision *int64      `json:"observed_revision,omitempty"`
	NextRevision     *int64      `json:"next_revision,omitempty"`
	TaskDocETag      string      `json:"task_doc_etag,omitempty"`
	TaskDocHash      string      `json:"task_doc_hash,omitempty"`
	IdempotencyKey   *string     `json:"idempotency_key,omitempty"`
	Suspension       interface{} `json:"suspension"`
	Disposition      string      `json:"disposition,omitempty"`
	BeforeRevision   *int64      `json:"before_revision,omitempty"`
	AfterRevision    *int64      `json:"after_revision,omitempty"`
	Payload          interface{} `json:"payload,omitempty"`
}

// EventContext carries event-specific data that cannot be reconstructed from
// the post-mutation task row.
type EventContext struct {
	Metadata     events.EventMetadata
	Event        string
	EventID      string
	EventSeq     int64
	OccurredAt   string
	ActorUUID    *string
	PrincipalRef string
	Via          string
	Transition   *Transition
	Changed      []string
	Changes      map[string]Change
	Subject      *Subject
	Workflow     *WorkflowPayload
}

// Payload is the webhook payload for task updates.
type Payload struct {
	SubtaskOwnerID   string            `json:"subtask_owner_id,omitempty"`
	SubtaskOwnerUUID string            `json:"subtask_owner_uuid,omitempty"`
	SchemaVersion    int               `json:"schema_version"`
	EventID          string            `json:"event_id"`
	EventSeq         int64             `json:"event_seq"`
	Event            string            `json:"event"`
	OccurredAt       string            `json:"occurred_at"`
	Origin           Origin            `json:"origin"`
	TicketID         string            `json:"ticket_id"`
	TicketUUID       string            `json:"ticket_uuid"`
	ProjectID        string            `json:"project_id"`
	ProjectUUID      string            `json:"project_uuid"`
	ProjectScopeID   string            `json:"project_scope_id"`
	Transition       *Transition       `json:"transition"`
	Changed          []string          `json:"changed"`
	Changes          map[string]Change `json:"changes"`
	Title            string            `json:"title"`
	Slug             string            `json:"slug"`
	ContainerPath    string            `json:"container_path"`
	Labels           []string          `json:"labels"`
	State            string            `json:"state"`
	Priority         int               `json:"priority"`
	Kind             string            `json:"kind"`
	Resolution       *string           `json:"resolution"`
	Meta             json.RawMessage   `json:"meta"`
	ETag             int64             `json:"etag"`
	BlockedBy        []BlockerInfo     `json:"blocked_by,omitempty"`
	Subject          *Subject          `json:"subject,omitempty"`
	Workflow         *WorkflowPayload  `json:"workflow,omitempty"`
}

// CampaignPayload is the container-native campaign transition webhook. It is
// intentionally independent from the task-shaped Payload: consumers never
// receive synthetic ticket/project fields for a container mutation.
//
// Webhooks have no outbox and no retry, so a delivery can be lost or repeated.
// Receivers dedupe on IdempotencyKey, and one that must not miss a transition
// reads the event log. A null OldCampaignState means a plain container became
// a campaign.
type CampaignPayload struct {
	SchemaVersion    string  `json:"schema_version"`
	Event            string  `json:"event"`
	EventID          int64   `json:"event_id"`
	IdempotencyKey   int64   `json:"idempotency_key"`
	OccurredAt       string  `json:"occurred_at"`
	Actor            string  `json:"actor"`
	PrincipalRef     string  `json:"principal_ref"`
	CampaignUUID     string  `json:"campaign_uuid"`
	CampaignID       string  `json:"campaign_id"`
	CampaignPath     string  `json:"campaign_path"`
	OldCampaignState *string `json:"old_campaign_state"`
	NewCampaignState string  `json:"new_campaign_state"`
}

// PromiseProjection is the promise-specific resource projection carried by
// promise webhooks. It deliberately does not reuse the task payload: promises
// have principal-owned attention fields and may have no task or project.
type PromiseProjection struct {
	ID                string  `json:"id"`
	UUID              string  `json:"uuid"`
	OwnerPrincipalRef string  `json:"owner_principal_ref"`
	Subject           string  `json:"subject"`
	ReviewQuestion    *string `json:"review_question"`
	ReviewAt          string  `json:"review_at"`
	State             string  `json:"state"`
	LastReviewedAt    *string `json:"last_reviewed_at"`
	LastReviewNote    *string `json:"last_review_note"`
	ETag              int64   `json:"etag"`
}

// PromiseSubjectRef identifies the live subject used to scope a promise
// webhook. A standalone promise carries JSON null and has no dispatch target.
type PromiseSubjectRef struct {
	Type string `json:"type"`
	UUID string `json:"uuid"`
	ID   string `json:"id"`
	Path string `json:"path"`
}

// PromisePayload is the typed promise webhook body defined by
// architecture/contracts/WRKQ_PROMISES.md. Changes is the event delta, while Promise is the committed
// post-mutation projection.
type PromisePayload struct {
	Event      string                 `json:"event"`
	Promise    PromiseProjection      `json:"promise"`
	SubjectRef *PromiseSubjectRef     `json:"subject_ref"`
	Changes    map[string]interface{} `json:"changes"`
	Actor      string                 `json:"actor"`
	OccurredAt string                 `json:"occurred_at"`
}

// EnvelopeProjection is the envelope-specific resource projection carried by
// collaboration webhooks. envelope.created is the signal HRC's kicker wakes on
// (T-07612 §10), so the projection carries the addressee and delivery intent
// without the body: webhook targets are not a presentation surface.
type EnvelopeProjection struct {
	ID                    string  `json:"id"`
	UUID                  string  `json:"uuid"`
	RoomUUID              string  `json:"room_uuid"`
	RoomKey               string  `json:"room_key"`
	RoomKind              string  `json:"room_kind"`
	GroupID               *string `json:"group_id"`
	FromPrincipalRef      string  `json:"from_principal_ref"`
	FromScopeRef          *string `json:"from_scope_ref"`
	ToScopeRef            *string `json:"to_scope_ref"`
	ToPrincipalRef        *string `json:"to_principal_ref"`
	Obligation            string  `json:"obligation"`
	State                 string  `json:"state"`
	TaskID                *string `json:"task_id"`
	MaterializationIntent *string `json:"materialization_intent"`
	ETag                  int64   `json:"etag"`
}

// EnvelopePayload is the typed collaboration webhook body.
type EnvelopePayload struct {
	Event      string                 `json:"event"`
	Envelope   EnvelopeProjection     `json:"envelope"`
	Changes    map[string]interface{} `json:"changes"`
	Actor      string                 `json:"actor"`
	OccurredAt string                 `json:"occurred_at"`
}

type webhookTargetPayload interface {
	webhookEvent() string
	applyWebhookTemplate(string) string
}

func (p Payload) webhookEvent() string {
	return p.Event
}

func (p Payload) applyWebhookTemplate(raw string) string {
	result := strings.ReplaceAll(raw, "{ticket_id}", p.TicketID)
	return strings.ReplaceAll(result, "{project_id}", p.ProjectID)
}

func (p CampaignPayload) webhookEvent() string {
	return p.Event
}

func (p CampaignPayload) applyWebhookTemplate(raw string) string {
	result := strings.ReplaceAll(raw, "{campaign_id}", p.CampaignID)
	result = strings.ReplaceAll(result, "{campaign_uuid}", p.CampaignUUID)
	return strings.ReplaceAll(result, "{campaign_path}", p.CampaignPath)
}

func (p PromisePayload) webhookEvent() string {
	return p.Event
}

func (p PromisePayload) applyWebhookTemplate(raw string) string {
	result := strings.ReplaceAll(raw, "{promise_id}", p.Promise.ID)
	return strings.ReplaceAll(result, "{promise_uuid}", p.Promise.UUID)
}

func (p EnvelopePayload) webhookEvent() string {
	return p.Event
}

func (p EnvelopePayload) applyWebhookTemplate(raw string) string {
	result := strings.ReplaceAll(raw, "{envelope_id}", p.Envelope.ID)
	result = strings.ReplaceAll(result, "{envelope_uuid}", p.Envelope.UUID)
	return strings.ReplaceAll(result, "{room_key}", p.Envelope.RoomKey)
}

// TaskInfo carries task metadata needed for webhook dispatch.
type TaskInfo struct {
	SubtaskOwnerID   string
	SubtaskOwnerUUID string
	TaskID           string
	TaskUUID         string
	ProjectID        string
	ProjectUUID      string
	ProjectScopeID   string
	Title            string
	Slug             string
	ContainerPath    string
	Labels           *string
	State            string
	Priority         int
	Kind             string
	Resolution       *string
	Meta             *string
	ETag             int64
	BlockedBy        []BlockerInfo
}

// DispatchTask resolves task info then dispatches webhooks.
func DispatchTask(database *db.DB, taskUUID string) {
	info, err := LookupTaskInfo(database, taskUUID)
	if err != nil {
		log.Printf("webhooks: lookup task %s failed: %v", taskUUID, err)
		return
	}
	DispatchTaskInfo(database, info)
}

// DispatchTaskInfo dispatches webhooks using pre-fetched task info.
func DispatchTaskInfo(database *db.DB, info TaskInfo) {
	DispatchTaskInfoEvent(database, info, EventContext{
		Metadata: events.EventMetadata{ID: 0, Timestamp: time.Now().UTC().Format(time.RFC3339)},
		Event:    "updated",
		Via:      "unknown",
	})
}

// DispatchTaskEvent resolves task info then dispatches an event-aware webhook.
func DispatchTaskEvent(database *db.DB, taskUUID string, ctx EventContext) {
	info, err := LookupTaskInfo(database, taskUUID)
	if err != nil {
		log.Printf("webhooks: lookup task %s failed: %v", taskUUID, err)
		return
	}
	DispatchTaskInfoEvent(database, info, ctx)
}

// DispatchCommentCreated projects the canonical comment.created event into the
// legacy task-webhook name retained for compatibility consumers.
func DispatchCommentCreated(database *db.DB, taskUUID string, metadata events.EventMetadata, principalRef, via string) {
	DispatchTaskEvent(database, taskUUID, EventContext{
		Metadata:     metadata,
		Event:        eventCommentAdded,
		PrincipalRef: principalRef,
		Via:          via,
	})
}

// DispatchTaskInfoEvent dispatches webhooks using pre-fetched task info and event context.
func DispatchTaskInfoEvent(database *db.DB, info TaskInfo, ctx EventContext) {
	meta := json.RawMessage(`{}`)
	if info.Meta != nil && *info.Meta != "" {
		if json.Valid([]byte(*info.Meta)) {
			meta = json.RawMessage(*info.Meta)
		}
	}
	labels := parseLabels(info.Labels)
	origin := resolveOrigin(ctx.PrincipalRef, ctx.Via, nil)
	eventID := ""
	if ctx.Metadata.ID > 0 {
		eventID = fmt.Sprintf("evt_%d", ctx.Metadata.ID)
	}
	if ctx.EventID != "" {
		eventID = ctx.EventID
	}
	eventSeq := ctx.Metadata.ID
	if ctx.EventSeq != 0 {
		eventSeq = ctx.EventSeq
	}
	occurredAt := ctx.Metadata.Timestamp
	if ctx.OccurredAt != "" {
		occurredAt = ctx.OccurredAt
	}
	if ctx.Workflow != nil && ctx.Workflow.RunID != nil {
		origin.RunID = ctx.Workflow.RunID
	}
	changed := ctx.Changed
	if changed == nil {
		changed = []string{}
	}
	changes := ctx.Changes
	if changes == nil {
		changes = map[string]Change{}
	}
	payload := Payload{
		SubtaskOwnerID:   info.SubtaskOwnerID,
		SubtaskOwnerUUID: info.SubtaskOwnerUUID,
		SchemaVersion:    2,
		EventID:          eventID,
		EventSeq:         eventSeq,
		Event:            ctx.Event,
		OccurredAt:       occurredAt,
		Origin:           origin,
		TicketID:         info.TaskID,
		TicketUUID:       info.TaskUUID,
		ProjectID:        info.ProjectID,
		ProjectUUID:      info.ProjectUUID,
		ProjectScopeID:   info.ProjectScopeID,
		Transition:       ctx.Transition,
		Changed:          changed,
		Changes:          changes,
		Title:            info.Title,
		Slug:             info.Slug,
		ContainerPath:    info.ContainerPath,
		Labels:           labels,
		State:            info.State,
		Priority:         info.Priority,
		Kind:             info.Kind,
		Resolution:       info.Resolution,
		Meta:             meta,
		ETag:             info.ETag,
		BlockedBy:        info.BlockedBy,
		Workflow:         ctx.Workflow,
	}
	if ctx.Subject != nil {
		subject := *ctx.Subject
		if subject.TicketID == "" {
			subject.TicketID = info.TaskID
		}
		if subject.TicketUUID == "" {
			subject.TicketUUID = info.TaskUUID
		}
		payload.Subject = &subject
	}
	urls, err := ResolveWebhookTargets(database, info.ProjectUUID, payload)
	if err != nil {
		log.Printf("webhooks: resolve targets for task %s failed: %v", info.TaskID, err)
		return
	}
	dispatchURLs(urls, payload)
}

// DispatchCampaignTransition resolves inherited container webhook targets and
// delivers one best-effort hint for a committed campaign transition. Callers
// invoke it only after the transaction containing EventID has committed.
func DispatchCampaignTransition(
	database *db.DB,
	containerUUID string,
	from *string,
	to string,
	metadata events.EventMetadata,
	principalRef string,
) {
	var campaignID, campaignPath string
	if err := database.QueryRow(`
		SELECT c.id, COALESCE(cp.path, c.slug)
		  FROM containers c
		  LEFT JOIN v_container_paths cp ON cp.uuid = c.uuid
		 WHERE c.uuid = ?
	`, containerUUID).Scan(&campaignID, &campaignPath); err != nil {
		log.Printf("webhooks: lookup campaign container %s failed: %v", containerUUID, err)
		return
	}
	actor := strings.TrimSpace(principalRef)
	if actor == "" {
		actor = "system"
	}
	payload := CampaignPayload{
		SchemaVersion:    CampaignPayloadSchema,
		Event:            EventContainerCampaignStateChanged,
		EventID:          metadata.ID,
		IdempotencyKey:   metadata.ID,
		OccurredAt:       metadata.Timestamp,
		Actor:            actor,
		PrincipalRef:     strings.TrimSpace(principalRef),
		CampaignUUID:     containerUUID,
		CampaignID:       campaignID,
		CampaignPath:     campaignPath,
		OldCampaignState: from,
		NewCampaignState: to,
	}
	urls, err := ResolveWebhookTargets(database, containerUUID, payload)
	if err != nil {
		log.Printf("webhooks: resolve targets for campaign %s failed: %v", campaignID, err)
		return
	}
	// Network delivery must never extend or fail the lifecycle request. The
	// committed event is the durable identity; this goroutine is only a
	// best-effort hint and may be lost if the process exits.
	go dispatchURLs(urls, payload)
}

// DispatchPromiseEvent resolves an attached promise through its subject's
// container chain and delivers the typed promise projection. Standalone
// promises intentionally return before subscription collection: the existing
// webhook model has no global/principal scope for them.
func DispatchPromiseEvent(
	database *db.DB,
	promise domain.Promise,
	event string,
	changes map[string]interface{},
	metadata events.EventMetadata,
	principalRef string,
) {
	containerUUID, subjectRef, err := lookupPromiseSubject(database, &promise)
	if err != nil {
		log.Printf("webhooks: lookup promise subject %s failed: %v", promise.ID, err)
		return
	}
	if containerUUID == "" {
		return
	}
	if changes == nil {
		changes = map[string]interface{}{}
	}
	actor := strings.TrimSpace(principalRef)
	if actor == "" {
		actor = "system"
	}
	payload := PromisePayload{
		Event: event,
		Promise: PromiseProjection{
			ID: promise.ID, UUID: promise.UUID,
			OwnerPrincipalRef: promise.OwnerPrincipalRef,
			Subject:           promise.Subject, ReviewQuestion: promise.ReviewQuestion,
			ReviewAt: promise.ReviewAt, State: string(promise.State),
			LastReviewedAt: promise.LastReviewedAt, LastReviewNote: promise.LastReviewNote,
			ETag: promise.ETag,
		},
		SubjectRef: subjectRef,
		Changes:    changes,
		Actor:      actor,
		OccurredAt: metadata.Timestamp,
	}
	urls, err := ResolveWebhookTargets(database, containerUUID, payload)
	if err != nil {
		log.Printf("webhooks: resolve targets for promise %s failed: %v", promise.ID, err)
		return
	}
	dispatchURLs(urls, payload)
}

// DispatchEnvelopeEvent delivers the collaboration ledger's envelope events to
// the webhook targets of the room's owning container. HRC's kicker wakes on
// envelope.created for the scopes a node homes (T-07612 §10). An ad-hoc room has
// no container, so — like a standalone promise — it has no dispatch target and
// returns before subscription collection; the kicker's periodic sweep covers it.
func DispatchEnvelopeEvent(
	database *db.DB,
	envelope domain.Envelope,
	event string,
	changes map[string]interface{},
	principalRef string,
) {
	containerUUID, projection, err := lookupEnvelopeRoom(database, &envelope)
	if err != nil {
		log.Printf("webhooks: lookup envelope room %s failed: %v", envelope.ID, err)
		return
	}
	if containerUUID == "" {
		return
	}
	if changes == nil {
		changes = map[string]interface{}{}
	}
	actor := strings.TrimSpace(principalRef)
	if actor == "" {
		actor = "system"
	}
	payload := EnvelopePayload{
		Event:      event,
		Envelope:   *projection,
		Changes:    changes,
		Actor:      actor,
		OccurredAt: envelope.UpdatedAt,
	}
	urls, err := ResolveWebhookTargets(database, containerUUID, payload)
	if err != nil {
		log.Printf("webhooks: resolve targets for envelope %s failed: %v", envelope.ID, err)
		return
	}
	dispatchURLs(urls, payload)
}

// lookupEnvelopeRoom resolves the container that owns an envelope's room and
// builds the wire projection. A task room resolves through the task's project;
// campaign and project rooms are the container themselves.
func lookupEnvelopeRoom(database *db.DB, envelope *domain.Envelope) (string, *EnvelopeProjection, error) {
	var roomID, roomKind sql.NullString
	var roomTaskUUID, roomContainerUUID sql.NullString
	err := database.QueryRow(`SELECT id, kind, task_uuid, container_uuid
		 FROM rooms WHERE uuid = ?`, envelope.RoomUUID).
		Scan(&roomID, &roomKind, &roomTaskUUID, &roomContainerUUID)
	if err != nil {
		return "", nil, err
	}

	projection := &EnvelopeProjection{
		ID: envelope.ID, UUID: envelope.UUID, RoomUUID: envelope.RoomUUID,
		RoomKind: roomKind.String, GroupID: envelope.GroupID,
		FromPrincipalRef: envelope.FromPrincipalRef, FromScopeRef: envelope.FromScopeRef,
		ToScopeRef: envelope.ToScopeRef, ToPrincipalRef: envelope.ToPrincipalRef,
		Obligation: string(envelope.Obligation), State: string(envelope.State),
		MaterializationIntent: envelope.MaterializationIntent,
		ETag:                  envelope.ETag,
	}
	projection.RoomKey = roomID.String

	if envelope.TaskUUID != nil {
		var taskID string
		if err := database.QueryRow("SELECT id FROM tasks WHERE uuid = ?", *envelope.TaskUUID).Scan(&taskID); err == nil {
			projection.TaskID = &taskID
		}
	}

	containerUUID := ""
	switch {
	case roomTaskUUID.Valid:
		var projectUUID, taskID string
		if err := database.QueryRow("SELECT project_uuid, id FROM tasks WHERE uuid = ?", roomTaskUUID.String).
			Scan(&projectUUID, &taskID); err != nil {
			return "", nil, err
		}
		containerUUID = projectUUID
		projection.RoomKey = taskID
	case roomContainerUUID.Valid:
		var path sql.NullString
		if err := database.QueryRow(`SELECT COALESCE(cp.path, c.slug)
			 FROM containers c LEFT JOIN v_container_paths cp ON cp.uuid = c.uuid
			 WHERE c.uuid = ?`, roomContainerUUID.String).Scan(&path); err != nil {
			return "", nil, err
		}
		containerUUID = roomContainerUUID.String
		projection.RoomKey = path.String
	}
	return containerUUID, projection, nil
}

func lookupPromiseSubject(database *db.DB, promise *domain.Promise) (string, *PromiseSubjectRef, error) {
	if promise.SubjectTaskUUID != nil {
		var containerUUID, id, path string
		err := database.QueryRow(`
			SELECT t.project_uuid, t.id, COALESCE(tp.path, t.slug)
			  FROM tasks t
			  LEFT JOIN v_task_paths tp ON tp.uuid = t.uuid
			 WHERE t.uuid = ?
		`, *promise.SubjectTaskUUID).Scan(&containerUUID, &id, &path)
		if err != nil {
			return "", nil, err
		}
		return containerUUID, &PromiseSubjectRef{Type: "task", UUID: *promise.SubjectTaskUUID, ID: id, Path: path}, nil
	}
	if promise.SubjectContainerUUID != nil {
		var id, path string
		err := database.QueryRow(`
			SELECT c.id, COALESCE(cp.path, c.slug)
			  FROM containers c
			  LEFT JOIN v_container_paths cp ON cp.uuid = c.uuid
			 WHERE c.uuid = ?
		`, *promise.SubjectContainerUUID).Scan(&id, &path)
		if err != nil {
			return "", nil, err
		}
		return *promise.SubjectContainerUUID, &PromiseSubjectRef{Type: "container", UUID: *promise.SubjectContainerUUID, ID: id, Path: path}, nil
	}
	return "", nil, nil
}

func parseLabels(raw *string) []string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return []string{}
	}
	var labels []string
	if err := json.Unmarshal([]byte(*raw), &labels); err != nil {
		return []string{}
	}
	return labels
}

// resolveOrigin derives the webhook origin actor from the canonical caller
// principal ref (agent:<id>). It never reads the legacy actors table; a missing
// principal yields the "system" sentinel.
func resolveOrigin(principalRef string, via string, runID *string) Origin {
	if via == "" {
		via = "unknown"
	}
	causationRef := readCausationRefFromEnv()
	principalRef = strings.TrimSpace(principalRef)
	if principalRef == "" {
		return Origin{Actor: "system", RunID: runID, Via: via, CausationRef: causationRef}
	}
	return Origin{Actor: principalRef, RunID: runID, Via: via, CausationRef: causationRef}
}

func readCausationRefFromEnv() *string {
	value := strings.TrimSpace(os.Getenv("WRKQ_CAUSATION_REF"))
	if value == "" {
		return nil
	}
	return &value
}

// nullStringToPtr converts sql.NullString to *string.
func nullStringToPtr(ns sql.NullString) *string {
	if ns.Valid {
		return &ns.String
	}
	return nil
}

// LookupTaskInfo fetches the task and project friendly IDs for dispatch.
func LookupTaskInfo(database *db.DB, taskUUID string) (TaskInfo, error) {
	return LookupTaskInfoWith(database, taskUUID)
}

type taskInfoQueryer interface {
	QueryRow(query string, args ...interface{}) *sql.Row
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

// LookupTaskInfoWith fetches task info using either a DB or an open transaction.
func LookupTaskInfoWith(database taskInfoQueryer, taskUUID string) (TaskInfo, error) {
	var info TaskInfo
	var resolution, meta, labels sql.NullString

	err := database.QueryRow(`
		SELECT t.id, t.uuid, t.project_uuid, c.id, t.slug, t.title, cp.path,
		       t.state, t.priority, t.kind, t.resolution, t.meta, t.labels, t.etag, COALESCE(owner.id,''), COALESCE(t.subtask_owner_uuid,'')
		FROM tasks t LEFT JOIN tasks owner ON owner.uuid = t.subtask_owner_uuid
		JOIN containers c ON c.uuid = t.project_uuid
		JOIN v_container_paths cp ON cp.uuid = t.project_uuid
		WHERE t.uuid = ?
	`, taskUUID).Scan(
		&info.TaskID, &info.TaskUUID, &info.ProjectUUID, &info.ProjectID, &info.Slug, &info.Title, &info.ContainerPath,
		&info.State, &info.Priority, &info.Kind,
		&resolution, &meta, &labels, &info.ETag, &info.SubtaskOwnerID, &info.SubtaskOwnerUUID,
	)
	if err != nil {
		return TaskInfo{}, fmt.Errorf("lookup task info: %w", err)
	}

	info.ProjectScopeID = strings.Split(strings.Trim(info.ContainerPath, "/"), "/")[0]
	info.Resolution = nullStringToPtr(resolution)
	info.Meta = nullStringToPtr(meta)
	info.Labels = nullStringToPtr(labels)

	// Query incomplete blockers for this task
	blockerRows, err := database.Query(`
		SELECT t.id, t.state
		FROM task_relations r
		JOIN tasks t ON r.from_task_uuid = t.uuid
		WHERE r.to_task_uuid = ?
		  AND r.kind = 'blocks'
		  AND t.state NOT IN ('completed', 'archived', 'deleted', 'cancelled', 'idea')
		ORDER BY t.id
	`, taskUUID)
	if err != nil {
		return TaskInfo{}, fmt.Errorf("query blockers: %w", err)
	}
	defer func() { _ = blockerRows.Close() }()

	for blockerRows.Next() {
		var blocker BlockerInfo
		if err := blockerRows.Scan(&blocker.ID, &blocker.State); err != nil {
			return TaskInfo{}, fmt.Errorf("scan blocker: %w", err)
		}
		info.BlockedBy = append(info.BlockedBy, blocker)
	}
	if err := blockerRows.Err(); err != nil {
		return TaskInfo{}, fmt.Errorf("iterate blockers: %w", err)
	}

	return info, nil
}

// webhookSubscription is the dispatcher's view of a stored webhook_urls entry.
// The wire grammar (bare string vs {"url":...,"events":[...]}) is owned by
// internal/webhooksub so the CLI/write path parse it identically.
type webhookSubscription = webhooksub.Subscription

// ResolveWebhookTargets collects, templates, filters, normalizes, and de-dupes
// webhook URLs for a task-shaped or container-native payload.
func ResolveWebhookTargets(
	database *db.DB,
	containerUUID string,
	payload webhookTargetPayload,
) ([]string, error) {
	raw, err := collectWebhookSubscriptions(database, containerUUID)
	if err != nil {
		return nil, err
	}
	return normalizeWebhookURLs(raw, payload), nil
}

func collectWebhookSubscriptions(database *db.DB, containerUUID string) ([]webhookSubscription, error) {
	rows, err := database.Query(`
		WITH RECURSIVE container_chain(uuid, parent_uuid, webhook_urls) AS (
			SELECT uuid, parent_uuid, webhook_urls FROM containers WHERE uuid = ?
			UNION ALL
			SELECT c.uuid, c.parent_uuid, c.webhook_urls
			FROM containers c
			JOIN container_chain cc ON c.uuid = cc.parent_uuid
		)
		SELECT webhook_urls FROM container_chain
		WHERE webhook_urls IS NOT NULL AND webhook_urls != ''
	`, containerUUID)
	if err != nil {
		return nil, fmt.Errorf("query webhook urls: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var collected []webhookSubscription
	for rows.Next() {
		var jsonStr string
		if err := rows.Scan(&jsonStr); err != nil {
			return nil, fmt.Errorf("scan webhook urls: %w", err)
		}
		urls, err := decodeWebhookSubscriptions(jsonStr)
		if err != nil {
			return nil, fmt.Errorf("parse webhook urls: %w", err)
		}
		collected = append(collected, urls...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhook urls: %w", err)
	}
	return collected, nil
}

// decodeWebhookSubscriptions parses one container's stored webhook_urls array.
// A bare URL string (and an object with no events) carries NO explicit
// narrowing, which subscriptionMatchesEvent treats as "receive every event
// family"; subscribers narrow via the object form {"url":...,"events":[...]}.
func decodeWebhookSubscriptions(jsonStr string) ([]webhookSubscription, error) {
	return webhooksub.DecodeStrict(jsonStr)
}

func normalizeWebhookURLs(urls []webhookSubscription, payload webhookTargetPayload) []string {
	if len(urls) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(urls))
	var normalized []string

	for _, sub := range urls {
		if !subscriptionMatchesEvent(sub, payload.webhookEvent()) {
			continue
		}
		trimmed := strings.TrimSpace(sub.URL)
		if trimmed == "" {
			continue
		}
		templated := payload.applyWebhookTemplate(trimmed)
		templated = strings.TrimSpace(templated)
		if templated == "" {
			continue
		}
		templated = strings.TrimRight(templated, "/")
		if templated == "" {
			continue
		}
		if !isValidWebhookURL(templated) {
			log.Printf("webhooks: skipping invalid url %q", templated)
			continue
		}
		if _, ok := seen[templated]; ok {
			continue
		}
		seen[templated] = struct{}{}
		normalized = append(normalized, templated)
	}

	return normalized
}

func subscriptionMatchesEvent(sub webhookSubscription, event string) bool {
	if len(sub.Events) == 0 {
		// No explicit events => receive every family.
		return true
	}
	for _, allowed := range sub.Events {
		allowed = strings.ToLower(strings.TrimSpace(allowed))
		switch allowed {
		case "", "task", "task.*":
			if isTaskWebhookEvent(event) {
				return true
			}
		case "*", "all":
			return true
		case "workflow", "workflow.*":
			if isWorkflowWebhookEvent(event) {
				return true
			}
		case "container", "container.*":
			if isContainerWebhookEvent(event) {
				return true
			}
		case "promise", "promise.*":
			if isPromiseWebhookEvent(event) {
				return true
			}
		case "envelope", "envelope.*", "room", "room.*", "collaboration":
			if isCollaborationWebhookEvent(event) {
				return true
			}
		default:
			if strings.EqualFold(allowed, event) {
				return true
			}
		}
	}
	return false
}

func isWorkflowWebhookEvent(event string) bool {
	return event == EventWorkflowAttached || event == EventWorkflowTransitioned || strings.HasPrefix(event, "workflow.")
}

func isContainerWebhookEvent(event string) bool {
	return strings.HasPrefix(event, "container.")
}

func isPromiseWebhookEvent(event string) bool {
	return strings.HasPrefix(event, "promise.")
}

// isCollaborationWebhookEvent covers the room/envelope/member ledger. It is the
// class HRC subscribes to for the kicker wake on envelope.created.
func isCollaborationWebhookEvent(event string) bool {
	return strings.HasPrefix(event, "envelope.") ||
		strings.HasPrefix(event, "room.") ||
		strings.HasPrefix(event, "member.")
}

func isTaskWebhookEvent(event string) bool {
	return !isWorkflowWebhookEvent(event) && !isContainerWebhookEvent(event) &&
		!isPromiseWebhookEvent(event) && !isCollaborationWebhookEvent(event)
}

func isValidWebhookURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if parsed.Host == "" {
		return false
	}
	return true
}

func dispatchURLs(urls []string, payload webhookTargetPayload) {
	if len(urls) == 0 {
		return
	}

	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("webhooks: failed to encode payload: %v", err)
		return
	}

	client := &http.Client{Timeout: defaultTimeout}
	workers := defaultConcurrency
	if len(urls) < workers {
		workers = len(urls)
	}

	jobs := make(chan string)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for endpoint := range jobs {
				sendWebhook(client, endpoint, body)
			}
		}()
	}

	for _, endpoint := range urls {
		jobs <- endpoint
	}
	close(jobs)
	wg.Wait()
}

const webhookCaller = "wrkqd:webhooks"

func sendWebhook(client *http.Client, endpoint string, body []byte) {
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		log.Printf("webhooks: build request %q failed: %v", endpoint, err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", useragent.String())
	// Name the sender so receivers' request logs (logging L3) tell webhook
	// delivery apart from every other wrkq client.
	req.Header.Set("X-Praesidium-Caller", webhookCaller)

	resp, err := client.Do(req)
	if err != nil {
		log.Printf("webhooks: request to %q failed: %v", endpoint, err)
		return
	}
	_ = resp.Body.Close()
}
