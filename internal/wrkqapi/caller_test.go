//go:build wrkq_local

package wrkqapi

import (
	"context"
	"testing"
)

func TestCallerFindTaskFilters(t *testing.T) {
	f := newRoomFixture(t)
	for _, p := range []FindListViewParams{
		{Assignee: "agent:cody"}, {ParentTask: f.loneTaskID}, {RequestedByProjectID: "proj"}, {AssignedProjectID: "proj"},
		{CausedBy: f.loneTaskID}, {AckPending: true}, {DueBefore: "2031-01-01"}, {DueAfter: "2027-01-01"},
	} {
		r, err := f.api.FindListView(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range r.Items {
			if item.Type != "task" || p.DueBefore != "" {
				t.Errorf("filter %+v leaked %s", p, item.ID)
				break
			}
		}
	}
}

func TestCallerListLabels(t *testing.T) {
	f := newRoomFixture(t)
	if _, err := f.s.DB().Exec(`UPDATE tasks SET labels='["a","b"]' WHERE uuid=?`, f.loneTaskUUID); err != nil {
		t.Fatal(err)
	}
	r, err := f.api.TaskList(context.Background(), TaskListParams{Labels: []string{"a", "b", "b"}})
	if err != nil || len(r.Items) != 1 || r.Items[0].ID != f.loneTaskID {
		t.Fatalf("labels: %+v %v", r, err)
	}
}

func TestCallerContainerComment(t *testing.T) {
	f := newRoomFixture(t)
	ctx := context.Background()
	c, err := f.api.CommentAdd(ctx, CommentAddParams{Actor: "agent:cody", Container: f.campaignPath, Body: "note"})
	if err != nil {
		t.Fatal(err)
	}
	shown, err := f.api.CommentShow(ctx, CommentShowParams{ID: c.ID})
	if err != nil || shown.Container == "" || shown.Container != c.Container {
		t.Errorf("show: %+v %v", shown, err)
	}
	deleted, err := f.api.CommentDelete(ctx, CommentDeleteParams{ID: c.ID, Actor: "agent:cody"})
	if err != nil || deleted.Container != c.Container {
		t.Errorf("delete: %+v %v", deleted, err)
	}
}
