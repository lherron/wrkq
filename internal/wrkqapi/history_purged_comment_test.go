//go:build wrkq_local

package wrkqapi

import (
	"context"
	"testing"

	"github.com/lherron/wrkq/internal/store"
)

// A task's history keeps the events of comments that no longer exist, both those
// purged with a comment.purged event and those removed before such events were
// recorded, and never shows another task's.
func TestHistoryListViewKeepsRemovedCommentEvents(t *testing.T) {
	a, s := newMonitorAPI(t)
	project := seedMonitorProject(t, s)
	ctx := context.Background()
	task := func(slug string) string {
		created, err := s.Tasks.Create(monitorSystemActor, store.CreateParams{Slug: slug, Title: slug, ProjectUUID: project, State: "open", Priority: 3})
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	comment := func(taskID string) string {
		added, err := a.CommentAdd(ctx, CommentAddParams{Task: taskID, Body: "gone soon"})
		if err != nil {
			t.Fatal(err)
		}
		return added.ID
	}
	target, other := task("target"), task("other")
	comment(other)
	legacy := comment(target)
	if _, err := a.db.Exec("DELETE FROM comments WHERE id = ?", legacy); err != nil {
		t.Fatal(err)
	}
	purged := comment(target)
	if _, err := a.CommentDelete(ctx, CommentDeleteParams{ID: purged, Mode: "purge"}); err != nil {
		t.Fatal(err)
	}
	comment(target)

	want := []string{"comment.created", "comment.purged", "comment.created", "comment.created", "task.created"}
	var got []string
	params := HistoryListViewParams{Target: target, Limit: 2}
	for {
		page, err := a.HistoryListView(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			got = append(got, item.EventType)
			if item.TaskID != target {
				t.Errorf("event %d (%s) has task_id %q, want %s", item.ID, item.EventType, item.TaskID, target)
			}
		}
		if page.NextCursor == "" {
			break
		}
		params.Cursor = page.NextCursor
	}
	if len(got) != len(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %v, want %v", got, want)
		}
	}
}
