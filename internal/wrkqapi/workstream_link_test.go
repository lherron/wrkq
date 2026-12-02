//go:build wrkq_local

package wrkqapi

import (
	"context"
	"reflect"
	"testing"
)

func TestLinkedCreateRollsBackTaskCoverageAndEventsOnReceiptFailure(t *testing.T) {
	a := newAttributionAPI(t, "agent:seed")
	ctx := context.Background()
	ws, err := a.TaskCreate(ctx, TaskCreateParams{Title: "Workstream", Kind: "workstream"})
	if err != nil {
		t.Fatal(err)
	}
	before := updateReplayCount(t, a, "SELECT count(*) FROM event_log")
	if _, err := a.db.Exec(`CREATE TRIGGER fail_create_receipt BEFORE INSERT ON wrkq_rpc_idempotency
		WHEN NEW.namespace = 'wrkq.task.create' BEGIN SELECT RAISE(ABORT, 'receipt failure'); END`); err != nil {
		t.Fatal(err)
	}
	p := TaskCreateLinkedParams{
		TaskCreateParams: TaskCreateParams{Title: "Linked task"},
		WorkstreamID:     ws.ID,
		IdempotencyKey:   "linked-receipt",
	}
	if _, err := a.TaskCreateLinked(ctx, p); err == nil {
		t.Fatal("linked create succeeded despite receipt failure")
	}
	after, err := a.TaskShow(ctx, TaskShowParams{Task: ws.ID})
	if err != nil || !reflect.DeepEqual(after, ws) {
		t.Fatalf("workstream changed after rollback: %+v, %v", after, err)
	}
	if count := updateReplayCount(t, a, "SELECT count(*) FROM tasks"); count != 1 {
		t.Errorf("task count = %d, want only the workstream", count)
	}
	if count := updateReplayCount(t, a, "SELECT count(*) FROM event_log"); count != before {
		t.Errorf("event count = %d, want %d", count, before)
	}
	if count := updateReplayCount(t, a, "SELECT count(*) FROM wrkq_rpc_idempotency"); count != 0 {
		t.Errorf("receipt count = %d, want none", count)
	}
	if _, err := a.db.Exec("DROP TRIGGER fail_create_receipt"); err != nil {
		t.Fatal(err)
	}
	result, err := a.TaskCreateLinked(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if result.Workstream.ETag != ws.ETag+1 || !reflect.DeepEqual(result.Workstream.Covers.Tasks, []string{result.Task.ID}) {
		t.Fatalf("retry produced wrong coverage: %+v", result.Workstream)
	}
}
