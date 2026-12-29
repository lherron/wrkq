package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/events"
	"github.com/lherron/wrkq/internal/webhooks"
)

type EnvelopeKeyConflict struct{ Key, ExistingID string }

func (e *EnvelopeKeyConflict) Error() string { return "message key already used for this recipient" }

type EnvelopeDischargeInvalidError struct {
	Envelope string
	Reason   string
}

func (e *EnvelopeDischargeInvalidError) Error() string {
	return fmt.Sprintf("invalid scoped discharge %s: %s", e.Envelope, e.Reason)
}

// EnvelopeAddressee is one resolved recipient of a say. ScopeRef is empty for a
// scope-less principal (a human), which is never kicked or summoned.
type EnvelopeAddressee struct {
	ScopeRef              string
	PrincipalRef          string
	ProjectUUID           *string
	MaterializationIntent *string
}

// EnvelopeCreateParams carries one say. Addressees empty means obligation none:
// a log entry that fires nothing.
type EnvelopeCreateParams struct {
	RoomUUID              string
	FromPrincipalRef      string
	FromScopeRef          *string
	FromProjectUUID       *string
	SenderMemberRef       string
	SenderScoped          bool
	Addressees            []EnvelopeAddressee
	Obligation            domain.EnvelopeObligation
	ReportRequired        bool
	Body                  string
	TaskUUID              *string
	RespondToPrincipalRef *string
	IdempotencyKey        *string
	Meta                  *string
	ExpiresAt             *string
	Delivery              domain.EnvelopeDelivery
	// DischargeEnvelopeIDs nil selects the legacy wide reply-is-ack rule in
	// the API. A non-nil set is validated and acked atomically with creation.
	DischargeEnvelopeIDs []string
}

// CreateEnvelopesWithAttribution writes one envelope per addressee in ONE
// transaction sharing a group id, records `addressed` membership for each, and
// emits envelope.created per row. fyi envelopes are auto-acked at their own
// presentation; a `none` envelope is acked at write because nothing will ever
// present it, and a `note` is acked at write (reason note_recorded) so nothing
// ever does.
func (rs *RoomStore) CreateEnvelopesWithAttribution(attr attribution.Attribution, params EnvelopeCreateParams) ([]domain.Envelope, error) {
	if err := requireAttribution(attr); err != nil {
		return nil, err
	}
	if err := domain.ValidateEnvelopeObligation(params.Obligation); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Body) == "" {
		return nil, fmt.Errorf("envelope body is required")
	}
	if params.Obligation == domain.EnvelopeObligationNone && len(params.Addressees) > 0 {
		return nil, fmt.Errorf("obligation none does not accept an addressee")
	}
	if params.Obligation != domain.EnvelopeObligationNone && len(params.Addressees) == 0 {
		return nil, fmt.Errorf("obligation %s requires at least one addressee", params.Obligation)
	}
	if params.ReportRequired && params.Obligation != domain.EnvelopeObligationReplyRequired {
		return nil, fmt.Errorf("report_required requires obligation reply_required")
	}
	if params.Delivery == "" {
		params.Delivery = domain.EnvelopeDeliveryQueue
	}
	if err := domain.ValidateEnvelopeDelivery(params.Delivery); err != nil {
		return nil, err
	}
	if (params.Obligation == domain.EnvelopeObligationNone || params.Obligation == domain.EnvelopeObligationNote) &&
		(params.ExpiresAt != nil || params.Delivery != domain.EnvelopeDeliveryQueue) {
		return nil, fmt.Errorf("obligation %s does not accept ttl or delivery intent", params.Obligation)
	}

	var created []domain.Envelope
	err := rs.store.withTx(func(tx *sql.Tx, ew *events.Writer) error {
		var err error
		created, err = rs.createEnvelopesTx(tx, ew, attr, params)
		return err
	})
	if err != nil {
		return nil, err
	}
	rs.dispatchCreated(created, attr)
	return created, nil
}

// EnvelopeCreateAndDischargeResult carries the envelopes written by a say with
// explicit --discharges, every envelope it cleared (explicit plus unmarked
// presented obligations swept when a marked brief is named), and any named
// envelopes that had already reached a terminal state and were left unchanged.
type EnvelopeCreateAndDischargeResult struct {
	Created      []domain.Envelope
	Acked        []domain.Envelope
	AlreadyEnded []domain.Envelope
}

// CreateEnvelopesAndDischargeWithAttribution validates the complete explicit
// discharge set, creates the reply, and acks every open named envelope in one
// transaction. Naming a marked (report_required) envelope — even one that has
// already ended — also clears every unmarked presented reply_required envelope
// from that same sender to this recipient in the room. Named envelopes that
// have already ended stay unchanged and are returned in AlreadyEnded. A
// rejected id leaves both reply and obligations untouched.
func (rs *RoomStore) CreateEnvelopesAndDischargeWithAttribution(attr attribution.Attribution, params EnvelopeCreateParams) (*EnvelopeCreateAndDischargeResult, error) {
	if params.DischargeEnvelopeIDs == nil {
		return nil, fmt.Errorf("explicit discharge set is required")
	}
	if err := requireAttribution(attr); err != nil {
		return nil, err
	}
	if params.ReportRequired && params.Obligation != domain.EnvelopeObligationReplyRequired {
		return nil, fmt.Errorf("report_required requires obligation reply_required")
	}
	var created, acked, alreadyEnded []domain.Envelope
	err := rs.store.withTx(func(tx *sql.Tx, ew *events.Writer) error {
		open, ended, err := rs.validateScopedDischargesTx(tx, params)
		if err != nil {
			return err
		}
		created, err = rs.createEnvelopesTx(tx, ew, attr, params)
		if err != nil {
			return err
		}
		dischargedUUIDs := map[string]bool{}
		for i := range open {
			replyID, err := dischargingEnvelopeID(created, open[i])
			if err != nil {
				return err
			}
			updated, derr := disposeEnvelopeTx(tx, ew, attr, open[i], EnvelopeDisposition{State: domain.EnvelopeStateAcked, Reason: "reply_scoped", DischargedBy: replyID}, 0)
			if derr != nil {
				return derr
			}
			dischargedUUIDs[open[i].UUID] = true
			acked = append(acked, *updated)
		}
		for i := range ended {
			alreadyEnded = append(alreadyEnded, *ended[i])
		}

		// Naming a marked brief (open or already ended) also clears every
		// unmarked reply_required envelope from that same sender to this
		// recipient in the room whose state is presented. Pending and deferred
		// ones stay open.
		replierScope := ""
		if params.FromScopeRef != nil {
			replierScope = *params.FromScopeRef
		}
		sweptCounterparties := map[string]bool{}
		for _, named := range append(append([]*domain.Envelope{}, open...), ended...) {
			if !named.ReportRequired {
				continue
			}
			counterpartyScope := ""
			if named.FromScopeRef != nil {
				counterpartyScope = *named.FromScopeRef
			}
			counterpartyKey := counterpartyScope
			if counterpartyKey == "" {
				counterpartyKey = "\x00" + named.FromPrincipalRef
			}
			if sweptCounterparties[counterpartyKey] {
				continue
			}
			sweptCounterparties[counterpartyKey] = true

			clauses := []string{
				"room_uuid = ?",
				"obligation = 'reply_required'",
				"state = 'presented'",
				"report_required = 0",
			}
			args := []interface{}{params.RoomUUID}
			clauses, args = appendEnvelopeParty(clauses, args, "from", counterpartyScope, named.FromPrincipalRef)
			clauses, args = appendEnvelopeParty(clauses, args, "to", replierScope, params.FromPrincipalRef)
			extras, qerr := queryEnvelopesWith(context.Background(), tx, "SELECT "+envelopeColumns+" FROM envelopes WHERE "+
				strings.Join(clauses, " AND ")+" ORDER BY "+envelopeSeqSQL, args...)
			if qerr != nil {
				return qerr
			}
			for i := range extras {
				if dischargedUUIDs[extras[i].UUID] {
					continue
				}
				replyID, err := dischargingEnvelopeID(created, &extras[i])
				if err != nil {
					return err
				}
				updated, derr := disposeEnvelopeTx(tx, ew, attr, &extras[i], EnvelopeDisposition{State: domain.EnvelopeStateAcked, Reason: "reply_scoped", DischargedBy: replyID}, 0)
				if derr != nil {
					return derr
				}
				dischargedUUIDs[extras[i].UUID] = true
				acked = append(acked, *updated)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rs.dispatchCreated(created, attr)
	return &EnvelopeCreateAndDischargeResult{
		Created:      created,
		Acked:        acked,
		AlreadyEnded: alreadyEnded,
	}, nil
}

func (rs *RoomStore) createEnvelopesTx(tx *sql.Tx, ew *events.Writer, attr attribution.Attribution, params EnvelopeCreateParams) ([]domain.Envelope, error) {
	created := []domain.Envelope{}
	if strings.TrimSpace(params.SenderMemberRef) != "" {
		if _, err := upsertRoomMemberTx(tx, ew, attr, params.RoomUUID, RoomMemberSeed{
			MemberRef: params.SenderMemberRef, MemberPrincipalRef: params.FromPrincipalRef,
			Scoped: params.SenderScoped, Source: domain.RoomMemberSourceSpoke,
		}); err != nil {
			return nil, err
		}
	}
	rows := params.Addressees
	if params.Obligation == domain.EnvelopeObligationNone {
		rows = []EnvelopeAddressee{{}}
	}
	groupID := ""
	for _, addressee := range rows {
		var toScope, toPrincipal, intent interface{}
		if params.Obligation != domain.EnvelopeObligationNone {
			toPrincipal = addressee.PrincipalRef
			if strings.TrimSpace(addressee.ScopeRef) != "" {
				toScope = addressee.ScopeRef
			}
			if addressee.MaterializationIntent != nil {
				intent = *addressee.MaterializationIntent
			}
		}
		// A `none` envelope never fires and a `note` is never presented, so both
		// are disposed at write; every other addressed envelope opens pending
		// and is disposed by delivery.
		state := domain.EnvelopeStatePending
		var terminalActor, terminalAt interface{}
		switch params.Obligation {
		case domain.EnvelopeObligationNone:
			state = domain.EnvelopeStateAcked
			terminalActor = attr.PrincipalRef
		case domain.EnvelopeObligationNote:
			state = domain.EnvelopeStateAcked
			terminalActor = attr.PrincipalRef
			now, err := serverNowTx(tx)
			if err != nil {
				return nil, err
			}
			terminalAt = now
		}

		// The idempotency key belongs to the SAY, so EVERY envelope it fanned
		// out to carries it: a consumer dual-writing into another system can
		// correlate on any addressee's row, and the per-(key, addressee)
		// unique index still collides a retried say into a rollback.
		var idempotencyKey interface{}
		if params.IdempotencyKey != nil && strings.TrimSpace(*params.IdempotencyKey) != "" {
			idempotencyKey = *params.IdempotencyKey
		}

		reportRequired := 0
		if params.ReportRequired {
			reportRequired = 1
		}
		res, err := tx.Exec(`INSERT INTO envelopes (
				id, room_uuid, from_principal_ref, from_scope_ref, from_project_uuid, to_scope_ref,
				to_principal_ref, to_project_uuid, obligation, report_required, body, task_uuid, state,
				expires_at, delivery, materialization_intent, respond_to_principal_ref, idempotency_key,
				meta, terminal_actor, terminal_at,
				created_by_principal_ref, created_by_scope_ref,
				updated_by_principal_ref, updated_by_scope_ref
			) VALUES ('', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			params.RoomUUID, params.FromPrincipalRef, params.FromScopeRef, params.FromProjectUUID, toScope,
			toPrincipal, addressee.ProjectUUID, params.Obligation, reportRequired, params.Body, params.TaskUUID, state,
			params.ExpiresAt, params.Delivery, intent, params.RespondToPrincipalRef, idempotencyKey, params.Meta,
			terminalActor, terminalAt,
			attr.PrincipalRef, scopeSQL(attr), attr.PrincipalRef, scopeSQL(attr))
		if err != nil {
			if idempotencyKey != nil && strings.Contains(err.Error(), "envelopes_idempotency_idx") {
				var id string
				if lookup := tx.QueryRow("SELECT id FROM envelopes WHERE idempotency_key=? AND COALESCE(to_principal_ref,'')=COALESCE(?,'')", idempotencyKey, toPrincipal).Scan(&id); lookup == nil {
					return nil, &EnvelopeKeyConflict{Key: *params.IdempotencyKey, ExistingID: id}
				}
			}
			return nil, fmt.Errorf("failed to create envelope: %w", err)
		}
		rowID, err := res.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("failed to read envelope row id: %w", err)
		}
		envelope, err := scanEnvelope(tx.QueryRow("SELECT "+envelopeColumns+" FROM envelopes WHERE rowid = ?", rowID))
		if err != nil {
			return nil, fmt.Errorf("failed to read created envelope: %w", err)
		}
		// group_id equals the FIRST envelope's own id, so a single addressee
		// groups with itself and a fan-out shares one waitable handle.
		if groupID == "" {
			groupID = envelope.ID
		}
		if _, err := tx.Exec("UPDATE envelopes SET group_id = ? WHERE uuid = ?", groupID, envelope.UUID); err != nil {
			return nil, fmt.Errorf("failed to stamp envelope group: %w", err)
		}
		envelope.GroupID = &groupID

		if params.Obligation != domain.EnvelopeObligationNone {
			if _, err := upsertRoomMemberTx(tx, ew, attr, params.RoomUUID, RoomMemberSeed{
				MemberRef:          addresseeMemberRef(addressee),
				MemberPrincipalRef: addressee.PrincipalRef,
				Scoped:             strings.TrimSpace(addressee.ScopeRef) != "",
				Source:             domain.RoomMemberSourceAddressed,
			}); err != nil {
				return nil, err
			}
		}

		payload := envelopeEventPayload(envelope)
		if _, err := logEnvelopeEvent(tx, ew, attr, envelope.UUID, "envelope.created", envelope.ETag, payload); err != nil {
			return nil, err
		}
		if params.Obligation == domain.EnvelopeObligationNote {
			if _, err := logEnvelopeEvent(tx, ew, attr, envelope.UUID, "envelope.acked", envelope.ETag, map[string]interface{}{
				"state": string(domain.EnvelopeStateAcked), "reason": "note_recorded", "room_uuid": envelope.RoomUUID,
			}); err != nil {
				return nil, err
			}
		}
		created = append(created, *envelope)
	}

	if err := touchRoomActivity(tx, params.RoomUUID); err != nil {
		return nil, err
	}
	return created, nil
}

func (rs *RoomStore) dispatchCreated(created []domain.Envelope, attr attribution.Attribution) {
	for index := range created {
		webhooks.DispatchEnvelopeEvent(rs.store.db, created[index], "envelope.created", envelopeEventPayload(&created[index]), attr.PrincipalRef)
	}
}

func (rs *RoomStore) validateScopedDischargesTx(tx *sql.Tx, params EnvelopeCreateParams) ([]*domain.Envelope, []*domain.Envelope, error) {
	if len(params.DischargeEnvelopeIDs) == 0 {
		return nil, nil, &EnvelopeDischargeInvalidError{Reason: "explicit set must not be empty"}
	}
	allowedCounterparties := map[string]bool{}
	for _, addressee := range params.Addressees {
		key := addressee.ScopeRef
		if key == "" {
			key = addressee.PrincipalRef
		}
		allowedCounterparties[key] = true
	}
	seen := map[string]bool{}
	seenUUID := map[string]bool{}
	open := make([]*domain.Envelope, 0, len(params.DischargeEnvelopeIDs))
	ended := []*domain.Envelope{}
	for _, raw := range params.DischargeEnvelopeIDs {
		selector := strings.TrimSpace(raw)
		if selector == "" || seen[selector] {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: selector, Reason: "empty or duplicate envelope id"}
		}
		seen[selector] = true
		envelope, err := getEnvelopeSelectorTx(tx, selector)
		if err != nil {
			return nil, nil, err
		}
		if seenUUID[envelope.UUID] {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "empty or duplicate envelope id"}
		}
		seenUUID[envelope.UUID] = true
		if envelope.RoomUUID != params.RoomUUID {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "foreign room"}
		}
		if envelope.Obligation != domain.EnvelopeObligationReplyRequired {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "must be reply_required"}
		}
		if params.FromScopeRef != nil {
			if envelope.ToScopeRef == nil || *envelope.ToScopeRef != *params.FromScopeRef {
				return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "addressed to another scope"}
			}
		} else if envelope.ToScopeRef != nil || envelope.ToPrincipalRef == nil || *envelope.ToPrincipalRef != params.FromPrincipalRef {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "addressed to another principal"}
		}
		counterparty := envelope.FromPrincipalRef
		if envelope.FromScopeRef != nil {
			counterparty = *envelope.FromScopeRef
		}
		if !allowedCounterparties[counterparty] {
			return nil, nil, &EnvelopeDischargeInvalidError{Envelope: envelope.ID, Reason: "sender is not a reply addressee"}
		}
		if domain.IsEnvelopeTerminal(envelope.State) {
			ended = append(ended, envelope)
		} else {
			open = append(open, envelope)
		}
	}
	return open, ended, nil
}

// AckSenderObligationsWithAttribution is the reply-is-ack rule: saying into a
// room with --to X acks every PENDING or PRESENTED reply_required envelope in
// that room addressed to the replier's own scope and sent from X's scope. Both
// sides match on the SCOPE, never on a principal: a member IS a scope and its
// principal is attribution only, so a say that carried an --as disagreeing with
// the seat can never silently break the ack (T-07628). Only a scope-less party
// — a human such as agent:lance, who has no scope — matches by principal.
// Sibling envelopes in a fan-out group addressed to OTHER scopes are untouched,
// and a deferred envelope is deliberately excluded so `defer` before replying
// really does exclude it.
func (rs *RoomStore) AckSenderObligationsWithAttribution(attr attribution.Attribution, roomUUID, replierScopeRef, replierPrincipalRef, counterpartyScopeRef, counterpartyPrincipalRef, dischargedBy string) ([]domain.Envelope, error) {
	if err := requireAttribution(attr); err != nil {
		return nil, err
	}
	clauses := []string{
		"room_uuid = ?",
		"obligation = 'reply_required'",
		"state IN ('pending', 'presented')",
		"report_required = 0",
	}
	args := []interface{}{roomUUID}
	clauses, args = appendEnvelopeParty(clauses, args, "from", counterpartyScopeRef, counterpartyPrincipalRef)
	clauses, args = appendEnvelopeParty(clauses, args, "to", replierScopeRef, replierPrincipalRef)

	candidates, err := rs.queryEnvelopes(context.Background(), "SELECT "+envelopeColumns+" FROM envelopes WHERE "+
		strings.Join(clauses, " AND ")+" ORDER BY "+envelopeSeqSQL, args...)
	if err != nil {
		return nil, err
	}
	acked := make([]domain.Envelope, 0, len(candidates))
	for index := range candidates {
		updated, err := rs.DisposeEnvelopeWithAttribution(attr, candidates[index].UUID, EnvelopeDisposition{
			State:        domain.EnvelopeStateAcked,
			Reason:       "reply",
			DischargedBy: dischargedBy,
		}, 0)
		if err != nil {
			return nil, err
		}
		if updated != nil {
			acked = append(acked, *updated)
		}
	}
	return acked, nil
}

func addresseeMemberRef(addressee EnvelopeAddressee) string {
	if ref := strings.TrimSpace(addressee.ScopeRef); ref != "" {
		return ref
	}
	return addressee.PrincipalRef
}

// dischargingEnvelopeID selects the reply addressed to the original sender.
// A scope is the address; attribution must not redirect a scoped reply.
func dischargingEnvelopeID(created []domain.Envelope, original *domain.Envelope) (string, error) {
	match := ""
	for _, reply := range created {
		addressed := false
		if original.FromScopeRef != nil {
			addressed = reply.ToScopeRef != nil && *reply.ToScopeRef == *original.FromScopeRef
		} else {
			addressed = reply.ToScopeRef == nil && reply.ToPrincipalRef != nil && *reply.ToPrincipalRef == original.FromPrincipalRef
		}
		if addressed {
			if match != "" {
				return "", fmt.Errorf("multiple discharging envelopes for %s", original.ID)
			}
			match = reply.ID
		}
	}
	if match == "" {
		return "", fmt.Errorf("no discharging envelope for %s", original.ID)
	}
	return match, nil
}
