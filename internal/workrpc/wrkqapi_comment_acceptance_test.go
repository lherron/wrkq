//go:build wrkq_local

package workrpc_test

// wrkqapi_comment_acceptance_test.go — wrkq.comment.add and wrkq.comment.list
// over the real JSON-RPC stdio surface (T-04424 P2; docs/wrkq-wrkf-rpc.md §6.2).

import (
	"reflect"
	"testing"
)

// TestWrkqCommentAdd_ReturnsWrkqComment verifies that wrkq.comment.add returns
// a WrkqComment DTO with required camelCase fields and no DB column leaks.
func TestWrkqCommentAdd_ReturnsWrkqComment(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping subprocess in short mode")
	}
	dbPath := migratedDB(t)
	taskID, _ := createTaskRPC(t, dbPath, "Comment Host Task")

	af := p2Run(t, dbPath,
		mkRPC("a1", "wrkq.comment.add", map[string]any{"task": taskID, "body": "This is a smoke-test comment."}),
	)
	result := p2ResultOrFail(t, af[1], "wrkq.comment.add must return WrkqComment")
	for _, key := range []string{"uuid", "id", "task", "body", "createdAt"} {
		p2AssertStr(t, result, key)
	}
	p2AssertEtag(t, result)
	p2AssertAbsent(t, result, "created_at")
	p2AssertAbsent(t, result, "updated_at")
}

// TestWrkqCommentAdd_UnknownTask_NotFound verifies that commenting on a
// non-existent task returns WRKQ_NOT_FOUND.
func TestWrkqCommentAdd_UnknownTask_NotFound(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping subprocess in short mode")
	}
	frames := p2Run(t, migratedDB(t),
		mkRPC("a1", "wrkq.comment.add", map[string]any{"task": "T-99999999", "body": "Comment on ghost task"}),
	)
	if code := p2ErrCode(frames[1]); code != "WRKQ_NOT_FOUND" {
		t.Errorf("comment on unknown task: want WRKQ_NOT_FOUND, got %q", code)
	}
}

func TestWrkqCommentAdd_ReceiptPresence(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping subprocess in short mode")
	}
	dbPath := migratedDB(t)
	taskID, _ := createTaskRPC(t, dbPath, "Receipt Probe Host")
	const key = "legacy-comment-key"
	const probeBody = "comment receipt presence probe"
	legacy := map[string]any{"task": taskID, "body": "Existing comment", "idempotencyKey": key}

	frames := p2Run(t, dbPath,
		mkRPC("add", "wrkq.comment.add", legacy),
		mkRPC("occupied", "wrkq.comment.add", map[string]any{"body": probeBody, "idempotencyKey": key}),
		mkRPC("unused", "wrkq.comment.add", map[string]any{"body": probeBody, "idempotencyKey": "unused-comment-key"}),
		mkRPC("replay", "wrkq.comment.add", legacy),
		mkRPC("list", "wrkq.comment.list", map[string]any{"task": taskID}),
	)
	if p2ErrCode(frames[2]) != "WRKQ_CONFLICT" || p2ErrDataField(frames[2], "idempotencyKey") != key {
		t.Fatalf("occupied key: want keyed WRKQ_CONFLICT, got %v", frames[2])
	}
	if p2ErrCode(frames[3]) != "WRKQ_VALIDATION" || !reflect.DeepEqual(p2ErrDataField(frames[3], "fields"), []any{"task", "container"}) {
		t.Fatalf("unused key: want missing-parent WRKQ_VALIDATION, got %v", frames[3])
	}
	first := p2ResultOrFail(t, frames[1], "original comment")
	replay := p2ResultOrFail(t, frames[4], "exact legacy replay")
	if !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay changed the original comment: got %v, want %v", replay, first)
	}
	listed := p2ResultOrFail(t, frames[5], "list comments after probes")
	if items, _ := listed["items"].([]any); len(items) != 1 {
		t.Fatalf("want one comment after both probes, got %v", listed)
	}
}

// TestWrkqCommentList_ReturnsItems verifies that wrkq.comment.list returns the
// added comments in "items".
func TestWrkqCommentList_ReturnsItems(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping subprocess in short mode")
	}
	dbPath := migratedDB(t)
	taskID, _ := createTaskRPC(t, dbPath, "Comment List Host")

	frames := p2Run(t, dbPath,
		mkRPC("a1", "wrkq.comment.add", map[string]any{"task": taskID, "body": "Comment 1"}),
		mkRPC("a2", "wrkq.comment.add", map[string]any{"task": taskID, "body": "Comment 2"}),
		mkRPC("l1", "wrkq.comment.list", map[string]any{"task": taskID}),
	)
	result := p2ResultOrFail(t, frames[3], "wrkq.comment.list must return items")
	p2AssertHasItems(t, result, "wrkq.comment.list")
	if items, _ := result["items"].([]any); len(items) < 2 {
		t.Errorf("expected ≥ 2 comments, got %d", len(items))
	}
}
