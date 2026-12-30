package rpccli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lherron/wrkq/internal/render"
	"github.com/lherron/wrkq/internal/style"
	"github.com/spf13/cobra"
)

// Rendering for wrkc. The human modes are transcript-shaped rather than
// table-shaped: a room is a conversation, and a table of bodies is unreadable.
// Machine modes reuse the shared renderer so --json/--ndjson/--yaml behave
// exactly as they do in wrkq.

func renderWrkcSayResult(cmd *cobra.Command, result roomSayResultWire, flags promiseOutputFlags) error {
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, false)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	renderer := render.NewRenderer(out, render.Options{Porcelain: stable})
	switch mode {
	case "json", "yaml":
		if mode == "yaml" {
			return renderer.RenderYAML(result)
		}
		return renderer.RenderJSON(result)
	case "ndjson":
		items := make([]interface{}, 0, len(result.Envelopes))
		for index := range result.Envelopes {
			items = append(items, result.Envelopes[index])
		}
		return renderer.RenderNDJSON(items)
	case "raw":
		ids := make([]string, 0, len(result.Envelopes))
		for _, envelope := range result.Envelopes {
			ids = append(ids, envelope.ID)
		}
		return renderer.RenderList(ids)
	}

	lines := []string{}
	for _, envelope := range result.Envelopes {
		target := "(log entry)"
		if envelope.To != nil {
			target = envelopePartyLabel(*envelope.To)
		}
		lines = append(lines, fmt.Sprintf("%s → %s in %s [%s]",
			envelope.ID, target, result.Room.Key, envelope.Obligation))
	}
	if len(result.Envelopes) > 1 {
		lines = append(lines, "group: "+result.GroupID)
	}
	if len(result.Acked) > 0 {
		lines = append(lines, "acked by this reply: "+strings.Join(result.Acked, ", "))
	}
	if result.RecordedCommentID != nil {
		lines = append(lines, "recorded as comment "+*result.RecordedCommentID)
	}
	return renderer.RenderList(lines)
}

func renderWrkcWithdrawResult(cmd *cobra.Command, result envelopeWithdrawResultWire, flags promiseOutputFlags) error {
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, false)
	if err != nil {
		return err
	}
	renderer := render.NewRenderer(cmd.OutOrStdout(), render.Options{Porcelain: stable})
	switch mode {
	case "json":
		return renderer.RenderJSON(result)
	case "yaml":
		return renderer.RenderYAML(result)
	case "ndjson":
		items := make([]interface{}, 0, len(result.Withdrawn)+len(result.Refused))
		for index := range result.Withdrawn {
			items = append(items, result.Withdrawn[index])
		}
		for index := range result.Refused {
			items = append(items, result.Refused[index])
		}
		return renderer.RenderNDJSON(items)
	case "raw":
		lines := make([]string, 0, len(result.Withdrawn)+len(result.Refused))
		for _, envelope := range result.Withdrawn {
			lines = append(lines, envelope.ID)
		}
		for _, refusal := range result.Refused {
			lines = append(lines, refusal.EnvelopeID+" refused:"+refusal.Reason)
		}
		return renderer.RenderList(lines)
	}
	lines := make([]string, 0, len(result.Withdrawn)+len(result.Refused))
	for _, envelope := range result.Withdrawn {
		lines = append(lines, envelope.ID+" withdrawn")
	}
	for _, refusal := range result.Refused {
		line := refusal.EnvelopeID + " refused: " + refusal.Reason
		if refusal.Presentation != nil && refusal.Presentation.RuntimeID != nil {
			line += " (presented by " + *refusal.Presentation.RuntimeID + ")"
		}
		lines = append(lines, line)
	}
	return renderer.RenderList(lines)
}

func renderWrkcRoomSingleton(cmd *cobra.Command, raw json.RawMessage, flags promiseOutputFlags, identity *wrkcAdhocIdentity) error {
	var room roomWire
	if err := json.Unmarshal(raw, &room); err != nil {
		return err
	}
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, false)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	renderer := render.NewRenderer(out, render.Options{Porcelain: stable})
	switch mode {
	case "json":
		return renderer.RenderJSON(room)
	case "yaml":
		return renderer.RenderYAML(room)
	case "ndjson":
		return renderer.RenderNDJSON([]interface{}{room})
	case "raw":
		return renderer.RenderList([]string{room.Key})
	case "tsv":
		headers, rows := wrkcRoomTable([]roomWire{room}, wrkcIdentityMap(room, identity), false)
		return renderer.RenderTSV(headers, rows)
	}
	return renderer.RenderList(wrkcRoomDetailLines(room, identity))
}

func wrkcRoomDetailLines(room roomWire, identity *wrkcAdhocIdentity) []string {
	// work and activity are PROJECTIONS, printed as information. Neither can
	// refuse a say, so neither is followed by a "way out" hint.
	lines := []string{
		"room: " + room.Key,
		"kind: " + room.Kind,
		"work: " + room.Work,
		"activity: " + room.Activity,
	}
	if len(room.Labels) > 0 {
		lines = append(lines, "labels: "+strings.Join(room.Labels, ", ")+" (affects `wrkc ls` only)")
	}
	if room.ID != nil {
		lines = append(lines, "id: "+*room.ID)
	}
	if room.Kind == "adhoc" && identity != nil {
		lines = append(lines, "members: "+strings.Join(identity.Members, ", "))
	}
	if room.WorkRef != nil {
		lines = append(lines, "work_ref: "+room.WorkRef.Type+":"+room.WorkRef.ID+" ("+room.WorkRef.Path+")")
	}
	for _, link := range room.Links {
		lines = append(lines, "linked ("+link.Relation+"): "+link.Key)
	}
	if room.Kind != "adhoc" || identity == nil {
		lines = append(lines, fmt.Sprintf("members: %d", room.MemberCount))
	}
	if room.OpenSubtaskCount > 0 {
		lines = append(lines, fmt.Sprintf("subtasks open: %d", room.OpenSubtaskCount))
	}
	lines = append(lines,
		fmt.Sprintf("messages: %d", room.MessageCount),
		"last_activity: "+style.FormatLocalTimestamp(room.LastActivityAt),
		"opened_by: "+room.OpenedByPrincipalRef,
		fmt.Sprintf("etag: %d", room.ETag),
	)
	return lines
}

func renderWrkcRooms(cmd *cobra.Command, rooms []roomWire, identities map[string]wrkcAdhocIdentity, sentFailed int, flags promiseOutputFlags) error {
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, true)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	renderer := render.NewRenderer(out, render.Options{Porcelain: stable})
	switch mode {
	case "json":
		return renderer.RenderJSON(rooms)
	case "yaml":
		return renderer.RenderYAML(rooms)
	case "ndjson":
		items := make([]interface{}, 0, len(rooms))
		for index := range rooms {
			items = append(items, rooms[index])
		}
		return renderer.RenderNDJSON(items)
	case "raw":
		keys := make([]string, 0, len(rooms))
		for _, room := range rooms {
			keys = append(keys, room.Key)
		}
		return renderer.RenderList(keys)
	}
	headers, rows := wrkcRoomTable(rooms, identities, mode != "tsv")
	if mode == "tsv" {
		return renderer.RenderTSV(headers, rows)
	}
	if _, err := fmt.Fprintf(out, "sent, failed: %d\n\n", sentFailed); err != nil {
		return err
	}
	return renderer.RenderTable(headers, rows)
}

func wrkcRoomTable(rooms []roomWire, identities map[string]wrkcAdhocIdentity, localTimes bool) ([]string, [][]string) {
	headers := []string{"Room", "Kind", "Work", "Activity", "Members", "Messages", "Last activity", "Last"}
	rows := make([][]string, 0, len(rooms))
	for _, room := range rooms {
		members := fmt.Sprint(room.MemberCount)
		last := ""
		if room.Kind == "adhoc" {
			identity := identities[room.Key]
			members = strings.Join(identity.Members, ", ")
			last = identity.Last
		}
		lastActivityAt := room.LastActivityAt
		if localTimes {
			lastActivityAt = style.FormatLocalTimestamp(lastActivityAt)
		}
		work := room.Work
		if room.OpenSubtaskCount > 0 {
			work += fmt.Sprintf("; %d subtasks open", room.OpenSubtaskCount)
		}
		rows = append(rows, []string{
			room.Key, room.Kind, work, room.Activity, members,
			fmt.Sprint(room.MessageCount), lastActivityAt, last,
		})
	}
	return headers, rows
}

func wrkcIdentityMap(room roomWire, identity *wrkcAdhocIdentity) map[string]wrkcAdhocIdentity {
	if identity == nil {
		return nil
	}
	return map[string]wrkcAdhocIdentity{room.Key: *identity}
}

// renderWrkcEnvelopes renders a set of envelopes. `singleton` is the SHAPE
// decision, not a count: a singleton verb (show, defer) renders a bare object in
// JSON while a list verb (log, inbox, ack) stays array-shaped even when it
// happens to hold one row. Callers must not infer it from len().
func renderWrkcEnvelopes(cmd *cobra.Command, envelopes []envelopeWire, flags promiseOutputFlags, singleton bool) error {
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, !singleton)
	if err != nil {
		return err
	}
	return renderWrkcEnvelopesMode(cmd, envelopes, mode, stable, singleton)
}

func renderWrkcEnvelopesMode(cmd *cobra.Command, envelopes []envelopeWire, mode string, stable, singleton bool) error {
	out := cmd.OutOrStdout()
	renderer := render.NewRenderer(out, render.Options{Porcelain: stable})
	switch mode {
	case "json":
		if singleton && len(envelopes) == 1 {
			return renderer.RenderJSON(envelopes[0])
		}
		return renderer.RenderJSON(envelopes)
	case "yaml":
		return renderer.RenderYAML(envelopes)
	case "ndjson":
		items := make([]interface{}, 0, len(envelopes))
		for index := range envelopes {
			items = append(items, envelopes[index])
		}
		return renderer.RenderNDJSON(items)
	case "raw":
		ids := make([]string, 0, len(envelopes))
		for _, envelope := range envelopes {
			ids = append(ids, envelope.ID)
		}
		return renderer.RenderList(ids)
	case "tsv":
		headers, rows := wrkcEnvelopeTable(envelopes, false)
		return renderer.RenderTSV(headers, rows)
	case "table":
		headers, rows := wrkcEnvelopeTable(envelopes, true)
		return renderer.RenderTable(headers, rows)
	}
	lines := []string{}
	for index, envelope := range envelopes {
		if index > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, wrkcEnvelopeTranscriptLines(envelope)...)
	}
	return renderer.RenderList(lines)
}

func wrkcEnvelopeTable(envelopes []envelopeWire, localTimes bool) ([]string, [][]string) {
	headers := []string{"ID", "Room", "From", "To", "Obligation", "State", "Created"}
	rows := make([][]string, 0, len(envelopes))
	for _, envelope := range envelopes {
		target := ""
		if envelope.To != nil {
			target = envelopePartyLabel(*envelope.To)
		}
		createdAt := envelope.CreatedAt
		if localTimes {
			createdAt = style.FormatLocalTimestamp(createdAt)
		}
		rows = append(rows, []string{
			envelope.ID, envelope.RoomKey, envelopePartyLabel(envelope.From), target,
			envelope.Obligation, envelopeStateLabel(envelope), createdAt,
		})
	}
	return headers, rows
}

func renderWrkcTranscript(cmd *cobra.Command, view roomLogViewWire, identity *wrkcAdhocIdentity) error {
	renderer := render.NewRenderer(cmd.OutOrStdout(), render.Options{})
	lines := []string{
		fmt.Sprintf("%s (%s · %s · %d messages)", view.Room.Key, view.Room.Kind, view.Room.Activity, view.Room.MessageCount),
	}
	if view.Room.Kind == "adhoc" && identity != nil {
		lines = append(lines, "members: "+strings.Join(identity.Members, ", "))
	}
	if len(view.Items) == 0 {
		// Say so rather than printing a bare header. A room with no traffic is
		// an ordinary state, not a failure, and an empty body reads like one.
		lines = append(lines, "", "no messages yet — say into this room to start it")
	}
	for _, envelope := range view.Items {
		lines = append(lines, "")
		lines = append(lines, wrkcEnvelopeTranscriptLines(envelope)...)
	}
	return renderer.RenderList(lines)
}

func wrkcEnvelopeTranscriptLines(envelope envelopeWire) []string {
	header := fmt.Sprintf("[%s] %s", style.FormatLocalTimestamp(envelope.CreatedAt), envelopePartyLabel(envelope.From))
	if envelope.To == nil {
		header += " → (log entry)"
	} else {
		header += " → " + envelopePartyLabel(*envelope.To)
	}
	header += "  " + envelope.Obligation + "/" + envelopeStateLabel(envelope) + "  " + envelope.ID
	lines := []string{header}
	if envelope.DeferReason != nil {
		deferred := "  deferred: " + *envelope.DeferReason
		if envelope.RetryAt != nil {
			deferred += " (retry " + style.FormatLocalTimestamp(*envelope.RetryAt) + ")"
		}
		lines = append(lines, deferred)
	}
	if envelope.Reason != nil {
		lines = append(lines, "  reason: "+*envelope.Reason)
	}
	for _, line := range strings.Split(strings.TrimRight(envelope.Body, "\n"), "\n") {
		lines = append(lines, "  "+line)
	}
	return lines
}

func renderWrkcEnvelopeDetail(cmd *cobra.Command, envelope envelopeWire) error {
	lines := []string{
		"envelope: " + envelope.ID,
		"room: " + envelope.RoomKey + " (" + envelope.RoomKind + ")",
		"from: " + envelopePartyLabel(envelope.From),
		"reply_to: " + envelopeReplyToLabel(envelope),
	}
	if envelope.To != nil {
		lines = append(lines, "to: "+envelopePartyLabel(*envelope.To))
	} else {
		lines = append(lines, "to: (log entry — nobody is presented)")
	}
	lines = append(lines,
		"obligation: "+envelope.Obligation,
		"state: "+envelopeStateLabel(envelope),
		"delivery: "+envelope.Delivery,
	)
	if envelope.ReportRequired {
		lines = append(lines, "report_required: true")
	}
	if envelope.Pull {
		lines = append(lines, "pull: true (waits until the recipient checks its mail)")
	}
	if envelope.ExpiresAt != nil {
		lines = append(lines, "expires_at: "+style.FormatLocalTimestamp(*envelope.ExpiresAt))
	}
	if envelope.GroupID != nil {
		lines = append(lines, "group: "+*envelope.GroupID)
	}
	if envelope.TaskID != nil {
		lines = append(lines, "task: "+*envelope.TaskID)
	}
	if envelope.DeferReason != nil {
		lines = append(lines, "defer_reason: "+*envelope.DeferReason)
	}
	if envelope.Reason != nil {
		lines = append(lines, "reason: "+*envelope.Reason)
	}
	if envelope.RetryAt != nil {
		lines = append(lines, "retry_at: "+style.FormatLocalTimestamp(*envelope.RetryAt))
	}
	if envelope.RetryPromiseID != nil {
		lines = append(lines, "retry_promise: "+*envelope.RetryPromiseID)
	}
	if envelope.TerminalActor != nil {
		lines = append(lines, "terminal_actor: "+*envelope.TerminalActor)
	}
	if envelope.MaterializationIntent != nil {
		lines = append(lines, "materialization_intent: "+*envelope.MaterializationIntent)
	}
	if envelope.IdempotencyKey != nil {
		lines = append(lines, "idempotency_key: "+*envelope.IdempotencyKey)
	}
	for _, presentation := range envelope.PresentedTo {
		lines = append(lines, "presented: "+presentation.MemberRef+" at "+style.FormatLocalTimestamp(presentation.PresentedAt)+
			presentationSuffix(presentation))
	}
	lines = append(lines, fmt.Sprintf("etag: %d", envelope.ETag), "", "body:")
	for _, line := range strings.Split(strings.TrimRight(envelope.Body, "\n"), "\n") {
		lines = append(lines, "  "+line)
	}
	return render.NewRenderer(cmd.OutOrStdout(), render.Options{}).RenderList(lines)
}

func presentationSuffix(presentation envelopePresentationWire) string {
	parts := []string{}
	if presentation.Node != nil {
		parts = append(parts, "node="+*presentation.Node)
	}
	if presentation.Generation != nil {
		parts = append(parts, "gen="+*presentation.Generation)
	}
	if presentation.RuntimeID != nil {
		parts = append(parts, "runtime="+*presentation.RuntimeID)
	}
	// HRC's own class for how the delivery landed; wrkq prints it and never
	// interprets it.
	if presentation.DeliveryOutcome != nil {
		parts = append(parts, "delivery="+*presentation.DeliveryOutcome)
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " ") + ")"
}

// wrkcInboxEnvelopeLines prints the sender as its replyTo token — the exact
// --to that answers the envelope. A bare name in its place would resolve by the
// room's shape and could address a seat that never asked (T-07638).
func wrkcInboxEnvelopeLines(items []envelopeWire) []string {
	lines := make([]string, 0, len(items))
	for _, envelope := range items {
		lines = append(lines, "  "+envelope.ID+"  "+envelopeReplyToLabel(envelope)+
			"  ["+envelope.State+"]  "+wrkcFirstLine(envelope.Body))
	}
	return lines
}

// envelopeReplyToLabel is the server-named reply hint, with the sender label as
// the fallback for a ledger read that predates the field.
func envelopeReplyToLabel(envelope envelopeWire) string {
	if strings.TrimSpace(envelope.ReplyTo) != "" {
		return envelope.ReplyTo
	}
	return envelopePartyLabel(envelope.From)
}

func renderWrkcInbox(cmd *cobra.Command, view envelopeInboxViewWire) error {
	scope := view.PrincipalRef
	if view.ScopeRef != nil {
		scope = *view.ScopeRef
	}
	lines := []string{"inbox for " + scope}
	total := 0
	// Every group here is a live obligation that gates this turn: there is no
	// room projection that excuses one (T-07642 reverted the closed-room
	// carve-out). Terminal work is annotated as CONTEXT — the seat that asked
	// may have moved on — and answering it is an ordinary say.
	for _, group := range view.Groups {
		total += len(group.Items)
		heading := group.Room.Key + " (" + group.Room.Kind + ")"
		if group.Room.Work == "terminal" {
			heading += " — work terminal; replying still works"
		}
		lines = append(lines, "", heading)
		lines = append(lines, wrkcInboxEnvelopeLines(group.Items)...)
	}
	if total == 0 {
		lines = append(lines, "", "no standing obligations")
	}
	if len(view.Deferred) > 0 {
		lines = append(lines, "", "deferred")
		for _, envelope := range view.Deferred {
			retry := "no retry armed"
			if envelope.RetryAt != nil {
				retry = "retry " + style.FormatLocalTimestamp(*envelope.RetryAt)
			}
			reason := ""
			if envelope.DeferReason != nil {
				reason = " — " + *envelope.DeferReason
			}
			lines = append(lines, "  "+envelope.ID+"  "+envelope.RoomKey+"  ("+retry+")"+reason)
		}
	}
	if len(view.Failed) > 0 {
		lines = append(lines, "", "failed")
		for _, envelope := range view.Failed {
			lines = append(lines, "  "+envelope.ID+"  "+envelope.RoomKey+"  "+envelopeStateLabel(envelope)+"  "+wrkcFirstLine(envelope.Body))
		}
	}
	if len(view.SentFailed) > 0 {
		lines = append(lines, "", "sent, failed")
		for _, envelope := range view.SentFailed {
			target := ""
			if envelope.To != nil {
				target = "  → " + envelopePartyLabel(*envelope.To)
			}
			lines = append(lines, "  "+envelope.ID+"  "+envelope.RoomKey+target+"  "+envelopeStateLabel(envelope))
		}
	}
	if len(view.SentExpired)+len(view.SentWithdrawn) > 0 {
		lines = append(lines, "", "sent, expired or withdrawn")
		for _, envelope := range append(view.SentExpired, view.SentWithdrawn...) {
			target := ""
			if envelope.To != nil {
				target = "  → " + envelopePartyLabel(*envelope.To)
			}
			lines = append(lines, "  "+envelope.ID+"  "+envelope.RoomKey+target+"  "+envelope.State)
		}
	}
	if line := wrkcRecentNotesLine(view.RecentNotes); line != "" {
		lines = append(lines, "", line)
	}
	return render.NewRenderer(cmd.OutOrStdout(), render.Options{}).RenderList(lines)
}

// wrkcRecentNotesLine is the inbox's one pointer at `wrkc notes`; notes have no
// read state, so it reports a window, not an unread count.
func wrkcRecentNotesLine(count int) string {
	switch count {
	case 0:
		return ""
	case 1:
		return "1 note in the last 24h: wrkc notes"
	}
	return fmt.Sprintf("%d notes in the last 24h: wrkc notes", count)
}

// sentEnvelopeRow is one sent-* line of the interactive inbox as data
// (T-09880): enough to recognise and follow up the envelope, never its body.
// `wrkc show` reads the full record.
type sentEnvelopeRow struct {
	Section       string  `json:"section,omitempty"`
	ID            string  `json:"id"`
	Room          string  `json:"room"`
	To            *string `json:"to"`
	Obligation    string  `json:"obligation"`
	State         string  `json:"state"`
	FailureReason *string `json:"failureReason"`
	FailureDetail *string `json:"failureDetail,omitempty"`
	TaskID        *string `json:"taskId"`
	CreatedAt     string  `json:"createdAt"`
}

// inboxJSONView is the --json inbox: obligations (groups, deferred, failed)
// keep full envelopes, the sent-* sections are summary rows.
type inboxJSONView struct {
	ScopeRef      *string                  `json:"scopeRef,omitempty"`
	PrincipalRef  string                   `json:"principalRef"`
	Groups        []envelopeInboxGroupWire `json:"groups"`
	Deferred      []envelopeWire           `json:"deferred"`
	Failed        []envelopeWire           `json:"failed"`
	SentFailed    []sentEnvelopeRow        `json:"sentFailed"`
	SentExpired   []sentEnvelopeRow        `json:"sentExpired"`
	SentWithdrawn []sentEnvelopeRow        `json:"sentWithdrawn"`
	RecentNotes   int                      `json:"recentNotes"`
}

func sentEnvelopeRows(envelopes []envelopeWire, section string) []sentEnvelopeRow {
	rows := make([]sentEnvelopeRow, 0, len(envelopes))
	for _, envelope := range envelopes {
		row := sentEnvelopeRow{
			Section: section, ID: envelope.ID, Room: envelope.RoomKey, Obligation: envelope.Obligation,
			State: envelope.State, FailureReason: envelope.FailureReason, FailureDetail: envelope.FailureDetail,
			TaskID: envelope.TaskID, CreatedAt: envelope.CreatedAt,
		}
		if envelope.To != nil {
			to := envelopePartyLabel(*envelope.To)
			row.To = &to
		}
		rows = append(rows, row)
	}
	return rows
}

func wrkcInboxJSON(view envelopeInboxViewWire) inboxJSONView {
	return inboxJSONView{
		ScopeRef: view.ScopeRef, PrincipalRef: view.PrincipalRef,
		Groups: view.Groups, Deferred: view.Deferred, Failed: view.Failed,
		SentFailed:    sentEnvelopeRows(view.SentFailed, ""),
		SentExpired:   sentEnvelopeRows(view.SentExpired, ""),
		SentWithdrawn: sentEnvelopeRows(view.SentWithdrawn, ""),
		RecentNotes:   view.RecentNotes,
	}
}

// renderWrkcInboxNDJSON streams the obligations as full envelopes, then one
// summary row per sent-* line, each naming its section.
func renderWrkcInboxNDJSON(cmd *cobra.Command, obligations []envelopeWire, view envelopeInboxViewWire, stable bool) error {
	items := make([]interface{}, 0, len(obligations)+len(view.SentFailed)+len(view.SentExpired)+len(view.SentWithdrawn))
	for index := range obligations {
		items = append(items, obligations[index])
	}
	for _, rows := range [][]sentEnvelopeRow{
		sentEnvelopeRows(view.SentFailed, "sentFailed"),
		sentEnvelopeRows(view.SentExpired, "sentExpired"),
		sentEnvelopeRows(view.SentWithdrawn, "sentWithdrawn"),
	} {
		for index := range rows {
			items = append(items, rows[index])
		}
	}
	return render.NewRenderer(cmd.OutOrStdout(), render.Options{Porcelain: stable}).RenderNDJSON(items)
}

func envelopeStateLabel(envelope envelopeWire) string {
	if envelope.State == "failed" && envelope.FailureReason != nil {
		label := "failed (" + *envelope.FailureReason + ")"
		if envelope.FailureDetail != nil {
			label += ": " + *envelope.FailureDetail
		}
		return label
	}
	return envelope.State
}

func renderWrkcMembers(cmd *cobra.Command, view roomMembersViewWire, flags promiseOutputFlags) error {
	mode, stable, err := resolvePromiseOutputMode(cmd, flags, true)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	renderer := render.NewRenderer(out, render.Options{Porcelain: stable})
	switch mode {
	case "json":
		return renderer.RenderJSON(view)
	case "yaml":
		return renderer.RenderYAML(view)
	case "ndjson":
		items := make([]interface{}, 0, len(view.Items))
		for index := range view.Items {
			items = append(items, view.Items[index])
		}
		return renderer.RenderNDJSON(items)
	case "raw":
		refs := make([]string, 0, len(view.Items))
		for _, member := range view.Items {
			refs = append(refs, member.MemberRef)
		}
		return renderer.RenderList(refs)
	}
	headers := []string{"Member", "Principal", "Source", "Joined", "Left", "LastPresented"}
	rows := make([][]string, 0, len(view.Items))
	for _, member := range view.Items {
		joinedAt := member.JoinedAt
		left := ""
		if member.LeftAt != nil {
			left = *member.LeftAt
		}
		attendance := ""
		if member.Attendance != nil {
			attendance = member.Attendance.PresentedAt + presentationSuffix(*member.Attendance)
		} else if !member.Scoped {
			// Scope-less members are never presented through a runtime, so an
			// empty attendance here is a fact about them, not a gap.
			attendance = "(scope-less)"
		}
		if mode != "tsv" {
			joinedAt = style.FormatLocalTimestamp(joinedAt)
			if left != "" {
				left = style.FormatLocalTimestamp(left)
			}
			if member.Attendance != nil {
				attendance = style.FormatLocalTimestamp(member.Attendance.PresentedAt) + presentationSuffix(*member.Attendance)
			}
		}
		rows = append(rows, []string{
			member.MemberRef, member.MemberPrincipalRef, member.Source,
			joinedAt, left, attendance,
		})
	}
	if mode == "tsv" {
		return renderer.RenderTSV(headers, rows)
	}
	return renderer.RenderTable(headers, rows)
}

func envelopePartyLabel(party envelopePartyWire) string {
	if party.ScopeRef != nil && *party.ScopeRef != "" {
		return *party.ScopeRef
	}
	return party.PrincipalRef
}

func wrkcFirstLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			if len(trimmed) > 72 {
				return trimmed[:69] + "..."
			}
			return trimmed
		}
	}
	return ""
}
