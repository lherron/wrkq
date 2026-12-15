package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/lherron/wrkq/internal/domain"
)

// CollaborationCursorInvalidError fences a follow-up page from a replacement
// collaboration ledger. No rows from the new incarnation accompany this error.
type CollaborationCursorInvalidError struct {
	Expected string
	Current  string
}

func (e *CollaborationCursorInvalidError) Error() string {
	return "cursor_invalid: collaboration ledger incarnation changed"
}

// memberEnvelopeWalkWindow bounds the ledger rows read in sequence order before
// the query switches to the member's own rooms. A seat with a lot of mail fills
// a page inside the window; a seat with little mail pays at most the window.
const memberEnvelopeWalkWindow = 1000

// memberEnvelopeSide is one direction away from an exclusive sequence boundary.
// Both of its queries pick the nearest envelopes in rooms the exact
// member+principal currently belongs to, nearest first, as rowids.
type memberEnvelopeSide struct {
	forward bool
	// walkSQL follows the global sequence index as far as a second, inclusive
	// bound. Its cost is the number of ledger rows crossed.
	walkSQL string
	// roomsSQL reads the member's rooms from a covering index. Its cost is the
	// member's own mail, whatever the size of the ledger.
	roomsSQL string
}

var (
	memberEnvelopesBefore = newMemberEnvelopeSide(false, "<", ">=", "DESC")
	memberEnvelopesAfter  = newMemberEnvelopeSide(true, ">", "<=", "ASC")
)

func newMemberEnvelopeSide(forward bool, boundaryOp, farOp, order string) memberEnvelopeSide {
	// Order by the integer, never by id: text order breaks when ids gain a digit.
	const seq = "CAST(SUBSTR(e.id, 4) AS INTEGER)"
	const member = "m.member_ref = ?2 AND m.member_principal_ref = ?3 AND m.left_at IS NULL"
	tail := " ORDER BY " + seq + " " + order + " LIMIT ?4"
	return memberEnvelopeSide{
		forward: forward,
		walkSQL: `SELECT e.rowid
	FROM envelopes e INDEXED BY envelopes_message_seq_idx
	CROSS JOIN room_members m INDEXED BY room_members_observation_idx
	WHERE ` + seq + " " + boundaryOp + " ?1 AND " + seq + " " + farOp + " ?5 AND " + member + `
	  AND m.room_uuid = e.room_uuid` + tail,
		roomsSQL: `SELECT e.rowid
	FROM room_members m INDEXED BY room_members_observation_idx
	CROSS JOIN envelopes e INDEXED BY envelopes_room_idx
	WHERE ` + member + ` AND e.room_uuid = m.room_uuid
	  AND ` + seq + " " + boundaryOp + " ?1" + tail,
	}
}

var memberEnvelopeRowsSQL = "SELECT CAST(SUBSTR(e.id, 4) AS INTEGER) AS seq, " +
	qualifySQLColumns(envelopeColumns, "e") + `
	FROM envelopes e WHERE e.rowid IN (SELECT value FROM json_each(?)) ORDER BY seq`

// MemberEnvelopePageParams selects one bounded direction over the global
// collaboration envelope sequence. The API validates cursor shape and limit;
// the store accepts the exact normalized member address + principal pair.
type MemberEnvelopePageParams struct {
	MemberRef                 string
	MemberPrincipalRef        string
	BeforeMessageSeq          *int64
	AfterMessageSeq           *int64
	Limit                     int
	ExpectedLedgerIncarnation string
}

// MemberEnvelopePageItem couples the immutable ledger sequence to its envelope.
type MemberEnvelopePageItem struct {
	MessageSeq int64
	Envelope   domain.Envelope
}

// MemberEnvelopePage is transactionally consistent repository output.
type MemberEnvelopePage struct {
	LedgerIncarnation string
	HeadMessageSeq    int64
	HasMoreBefore     bool
	HasMoreAfter      bool
	Items             []MemberEnvelopePageItem
}

// MemberEnvelopePage reads incarnation, head, availability, and at most limit
// exact-member rows, in global sequence order across rooms, in one read
// transaction.
func (rs *RoomStore) MemberEnvelopePage(ctx context.Context, params MemberEnvelopePageParams) (*MemberEnvelopePage, error) {
	if (params.BeforeMessageSeq == nil) == (params.AfterMessageSeq == nil) {
		return nil, fmt.Errorf("member envelope page requires exactly one cursor direction")
	}
	if params.Limit < 1 || params.Limit > 500 {
		return nil, fmt.Errorf("member envelope page limit must be between 1 and 500")
	}
	if strings.TrimSpace(params.MemberRef) == "" || strings.TrimSpace(params.MemberPrincipalRef) == "" {
		return nil, fmt.Errorf("member envelope page requires exact member and principal refs")
	}
	conn, err := rs.store.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire collaboration page connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN DEFERRED"); err != nil {
		return nil, fmt.Errorf("failed to begin collaboration page transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()

	result := &MemberEnvelopePage{Items: []MemberEnvelopePageItem{}}
	if err := conn.QueryRowContext(ctx,
		"SELECT incarnation FROM collaboration_ledger_meta WHERE singleton = 1").
		Scan(&result.LedgerIncarnation); err != nil {
		return nil, fmt.Errorf("failed to read collaboration ledger incarnation: %w", err)
	}
	if params.ExpectedLedgerIncarnation != "" && params.ExpectedLedgerIncarnation != result.LedgerIncarnation {
		return nil, &CollaborationCursorInvalidError{
			Expected: params.ExpectedLedgerIncarnation,
			Current:  result.LedgerIncarnation,
		}
	}
	if err := conn.QueryRowContext(ctx, "SELECT COALESCE(MAX(id), 0) FROM envelope_seq").
		Scan(&result.HeadMessageSeq); err != nil {
		return nil, fmt.Errorf("failed to read collaboration ledger head: %w", err)
	}

	pick := func(side memberEnvelopeSide, boundary int64, limit int) ([]int64, error) {
		return pickMemberEnvelopes(ctx, conn, side, boundary, result.HeadMessageSeq,
			params.MemberRef, params.MemberPrincipalRef, limit)
	}
	// The availability probe includes the boundary itself, which the page excludes.
	var rowIDs, beyond []int64
	if params.BeforeMessageSeq != nil {
		boundary := *params.BeforeMessageSeq
		if rowIDs, err = pick(memberEnvelopesBefore, boundary, params.Limit+1); err != nil {
			return nil, err
		}
		if beyond, err = pick(memberEnvelopesAfter, boundary-1, 1); err != nil {
			return nil, err
		}
		result.HasMoreBefore, result.HasMoreAfter = len(rowIDs) > params.Limit, len(beyond) > 0
	} else {
		boundary := *params.AfterMessageSeq
		if rowIDs, err = pick(memberEnvelopesAfter, boundary, params.Limit+1); err != nil {
			return nil, err
		}
		// Saturate: the inclusive probe's bound must not wrap at the maximum cursor.
		if beyond, err = pick(memberEnvelopesBefore, max(boundary, boundary+1), 1); err != nil {
			return nil, err
		}
		result.HasMoreAfter, result.HasMoreBefore = len(rowIDs) > params.Limit, len(beyond) > 0
	}
	if len(rowIDs) > params.Limit {
		rowIDs = rowIDs[:params.Limit]
	}
	if result.Items, err = readMemberEnvelopes(ctx, conn, rowIDs); err != nil {
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return nil, fmt.Errorf("failed to commit collaboration page transaction: %w", err)
	}
	committed = true
	return result, nil
}

// pickMemberEnvelopes returns the rowids of up to limit envelopes nearest the
// exclusive boundary. It walks a bounded window of the ledger first, and reads
// the member's rooms only when the window neither fills the limit nor reaches
// the end of the ledger.
func pickMemberEnvelopes(ctx context.Context, conn *sql.Conn, side memberEnvelopeSide, boundary, head int64, memberRef, principalRef string, limit int) ([]int64, error) {
	far := min(boundary, head+1) - memberEnvelopeWalkWindow
	reachesEnd := far <= 1
	if side.forward {
		far = min(boundary, head) + memberEnvelopeWalkWindow
		reachesEnd = far >= head
		if reachesEnd {
			far = math.MaxInt64
		}
	}
	picked, err := queryRowIDs(ctx, conn, side.walkSQL, boundary, memberRef, principalRef, limit, far)
	if err != nil || reachesEnd || len(picked) == limit {
		return picked, err
	}
	return queryRowIDs(ctx, conn, side.roomsSQL, boundary, memberRef, principalRef, limit)
}

func queryRowIDs(ctx context.Context, conn *sql.Conn, query string, args ...interface{}) ([]int64, error) {
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query member envelopes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rowIDs []int64
	for rows.Next() {
		var rowID int64
		if err := rows.Scan(&rowID); err != nil {
			return nil, fmt.Errorf("failed to scan member envelopes: %w", err)
		}
		rowIDs = append(rowIDs, rowID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate member envelopes: %w", err)
	}
	return rowIDs, nil
}

// readMemberEnvelopes materializes the picked rows in ascending sequence order.
func readMemberEnvelopes(ctx context.Context, conn *sql.Conn, rowIDs []int64) ([]MemberEnvelopePageItem, error) {
	items := make([]MemberEnvelopePageItem, 0, len(rowIDs))
	if len(rowIDs) == 0 {
		return items, nil
	}
	picked, err := json.Marshal(rowIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to encode member envelope rows: %w", err)
	}
	rows, err := conn.QueryContext(ctx, memberEnvelopeRowsSQL, string(picked))
	if err != nil {
		return nil, fmt.Errorf("failed to query member envelope page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		item := MemberEnvelopePageItem{}
		destinations := append([]interface{}{&item.MessageSeq}, envelopeScanDestinations(&item.Envelope)...)
		if err := rows.Scan(destinations...); err != nil {
			return nil, fmt.Errorf("failed to scan member envelope page: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate member envelope page: %w", err)
	}
	return items, nil
}
