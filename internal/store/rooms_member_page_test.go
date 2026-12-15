//go:build wrkq_local

package store

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lherron/wrkq/internal/db"
)

func TestMemberEnvelopePageUsesBoundedIndexedExactMemberQuery(t *testing.T) {
	database, roomStore := newMemberPageStore(t)
	seedPageRoom(t, database, "room-member", "cody@proj:primary", "agent:cody")
	seedPageRoom(t, database, "room-principal-mismatch", "cody@proj:primary", "agent:mable")
	seedPageRoom(t, database, "room-unrelated", "mable@proj:primary", "agent:mable")

	// The target rows sit further apart than the ledger walk reaches, and on
	// either side of the sequence where ids gain a digit and text order breaks.
	if _, err := database.Exec("INSERT INTO envelope_seq (id) VALUES (99500)"); err != nil {
		t.Fatalf("seed sequence: %v", err)
	}
	seedPageEnvelope(t, database, "room-member", "target-old")
	for index := 0; index <= memberEnvelopeWalkWindow/2; index++ {
		seedPageEnvelope(t, database, "room-unrelated", fmt.Sprintf("noise-%03d", index))
		seedPageEnvelope(t, database, "room-principal-mismatch", fmt.Sprintf("mismatch-%03d", index))
	}
	seedPageEnvelope(t, database, "room-member", "target-new")

	const head = 99502 + 2*(memberEnvelopeWalkWindow/2+1)
	for _, tc := range []struct {
		name          string
		before, after *int64
		limit         int
		want          []string
		moreBefore    bool
		moreAfter     bool
	}{
		{"newest", int64Pointer(1 << 62), nil, 1, []string{"target-new"}, true, false},
		{"newest, both", int64Pointer(1 << 62), nil, 2, []string{"target-old", "target-new"}, false, false},
		{"older", int64Pointer(head), nil, 1, []string{"target-old"}, false, true},
		{"before the first", int64Pointer(99501), nil, 1, nil, false, true},
		{"oldest", nil, int64Pointer(0), 1, []string{"target-old"}, false, true},
		{"oldest, both", nil, int64Pointer(0), 2, []string{"target-old", "target-new"}, false, false},
		{"newer", nil, int64Pointer(99501), 1, []string{"target-new"}, true, false},
		{"after the head", nil, int64Pointer(math.MaxInt64), 1, nil, true, false},
	} {
		page, err := roomStore.MemberEnvelopePage(context.Background(), MemberEnvelopePageParams{
			MemberRef: "cody@proj:primary", MemberPrincipalRef: "agent:cody",
			BeforeMessageSeq: tc.before, AfterMessageSeq: tc.after, Limit: tc.limit,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var bodies []string
		for _, item := range page.Items {
			bodies = append(bodies, item.Envelope.Body)
		}
		if page.HeadMessageSeq != head || !slices.Equal(bodies, tc.want) ||
			page.HasMoreBefore != tc.moreBefore || page.HasMoreAfter != tc.moreAfter {
			t.Errorf("%s: head=%d bodies=%v before=%v after=%v, want head=%d bodies=%v before=%v after=%v", tc.name,
				page.HeadMessageSeq, bodies, page.HasMoreBefore, page.HasMoreAfter, head, tc.want, tc.moreBefore, tc.moreAfter)
		}
	}

	for _, side := range []memberEnvelopeSide{memberEnvelopesBefore, memberEnvelopesAfter} {
		walk := explainPageQuery(t, database, side.walkSQL, 1, "cody@proj:primary", "agent:cody", 2, 1)
		if !strings.Contains(walk, "envelopes_message_seq_idx (<expr>>? AND <expr><?)") || strings.Contains(walk, "USE TEMP B-TREE") {
			t.Errorf("ledger walk is not a bounded range in sequence order:\n%s", walk)
		}
		rooms := explainPageQuery(t, database, side.roomsSQL, 1, "cody@proj:primary", "agent:cody", 2)
		if !strings.Contains(rooms, "COVERING INDEX envelopes_room_idx (room_uuid=?)") ||
			!strings.Contains(rooms, "room_members_observation_idx (member_ref=? AND member_principal_ref=?)") {
			t.Errorf("room query does not start from the member's rooms over a covering index:\n%s", rooms)
		}
	}
}

func explainPageQuery(t *testing.T, database *db.DB, query string, args ...interface{}) string {
	t.Helper()
	rows, err := database.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain member page: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var details []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("scan query plan: %v", err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read query plan: %v", err)
	}
	return strings.Join(details, "\n")
}

func TestMemberEnvelopePageForwardBurstDrainsEveryBoundedPage(t *testing.T) {
	database, roomStore := newMemberPageStore(t)
	seedPageRoom(t, database, "room-member", "cody@proj:primary", "agent:cody")

	for index := 1; index <= 503; index++ {
		seedPageEnvelope(t, database, "room-member", fmt.Sprintf("burst-%03d", index))
	}

	cursor := int64(0)
	seen := make([]int64, 0, 503)
	incarnation := ""
	for {
		page, err := roomStore.MemberEnvelopePage(context.Background(), MemberEnvelopePageParams{
			MemberRef: "cody@proj:primary", MemberPrincipalRef: "agent:cody",
			AfterMessageSeq: &cursor, Limit: 500, ExpectedLedgerIncarnation: incarnation,
		})
		if err != nil {
			t.Fatalf("forward page after %d: %v", cursor, err)
		}
		if incarnation == "" {
			incarnation = page.LedgerIncarnation
		}
		if page.LedgerIncarnation != incarnation {
			t.Fatalf("incarnation changed while draining: %q -> %q", incarnation, page.LedgerIncarnation)
		}
		for _, item := range page.Items {
			if item.MessageSeq <= cursor {
				t.Fatalf("non-exclusive or duplicate forward item %d after %d", item.MessageSeq, cursor)
			}
			seen = append(seen, item.MessageSeq)
			cursor = item.MessageSeq
		}
		if page.HasMoreAfter && len(page.Items) != 500 {
			t.Fatalf("non-final page = %d items, want 500", len(page.Items))
		}
		if !page.HasMoreAfter {
			break
		}
	}
	if len(seen) != 503 {
		t.Fatalf("forward drain saw %d messages, want 503", len(seen))
	}
	for index, seq := range seen {
		if want := int64(index + 1); seq != want {
			t.Fatalf("forward drain sequence[%d] = %d, want %d", index, seq, want)
		}
	}
	t.Logf("drained %d messages in bounded forward pages; final cursor=%d", len(seen), cursor)
}

func newMemberPageStore(t *testing.T) (*db.DB, *RoomStore) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "member-page.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database, New(database).Rooms
}

func seedPageRoom(t *testing.T, database *db.DB, roomUUID, memberRef, principalRef string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO rooms (
		uuid, kind, opened_by_principal_ref,
		created_by_principal_ref, updated_by_principal_ref
	) VALUES (?, 'adhoc', 'agent:clod', 'agent:clod', 'agent:clod')`, roomUUID); err != nil {
		t.Fatalf("seed room %s: %v", roomUUID, err)
	}
	if _, err := database.Exec(`INSERT INTO room_members (
		uuid, room_uuid, member_ref, member_principal_ref, scoped, source
	) VALUES (?, ?, ?, ?, 1, 'joined')`, "member-"+roomUUID, roomUUID, memberRef, principalRef); err != nil {
		t.Fatalf("seed room member %s: %v", roomUUID, err)
	}
}

func seedPageEnvelope(t *testing.T, database *db.DB, roomUUID, body string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO envelopes (
		room_uuid, from_principal_ref, obligation, body,
		created_by_principal_ref, updated_by_principal_ref
	) VALUES (?, 'agent:clod', 'none', ?, 'agent:clod', 'agent:clod')`, roomUUID, body); err != nil {
		t.Fatalf("seed envelope %s: %v", body, err)
	}
}

func int64Pointer(value int64) *int64 { return &value }
