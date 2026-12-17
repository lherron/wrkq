//go:build wrkq_local

package wrkqapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/lherron/wrkq/internal/store"
)

func TestCommentAddRollsBackWhenCreatedEventCannotBeWritten(t *testing.T) {
	api, s, database := newWebhookAPI(t)
	actorUUID := "00000000-0000-4000-8000-0000000000a0"

	container, err := s.Containers.Create(actorUUID, store.ContainerCreateParams{Slug: "proj", Kind: "project"})
	if err != nil {
		t.Fatalf("create container: %v", err)
	}
	task, err := s.Tasks.Create(actorUUID, store.CreateParams{
		Slug: "atomic-comment", Title: "Atomic comment", ProjectUUID: container.UUID, State: "open", Priority: 2,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	if _, err := database.Exec(`
		CREATE TRIGGER reject_comment_created
		BEFORE INSERT ON event_log
		WHEN NEW.event_type = 'comment.created'
		BEGIN
			SELECT RAISE(ABORT, 'forced comment event failure');
		END
	`); err != nil {
		t.Fatalf("create event failure trigger: %v", err)
	}

	if _, err := api.CommentAdd(context.Background(), CommentAddParams{Task: task.ID, Body: "must roll back"}); err == nil {
		t.Error("CommentAdd succeeded when comment.created could not be written")
	}

	var commentCount, eventCount int
	if err := database.QueryRow("SELECT COUNT(*) FROM comments WHERE task_uuid = ? AND body = ?", task.UUID, "must roll back").Scan(&commentCount); err != nil {
		t.Fatalf("count comments: %v", err)
	}
	if err := database.QueryRow("SELECT COUNT(*) FROM event_log WHERE event_type = 'comment.created' AND resource_type = 'comment'").Scan(&eventCount); err != nil {
		t.Fatalf("count comment events: %v", err)
	}
	if commentCount != 0 || eventCount != 0 {
		t.Fatalf("comment/event transaction was not rolled back: comments=%d events=%d", commentCount, eventCount)
	}
}

func TestCommentAddDispatchesLegacyWebhookProjection(t *testing.T) {
	api, s, _ := newWebhookAPI(t)
	sink := newWebhookSink(t)
	actorUUID := "00000000-0000-4000-8000-0000000000a0"

	container, err := s.Containers.Create(actorUUID, store.ContainerCreateParams{Slug: "proj", Kind: "project"})
	if err != nil {
		t.Fatalf("create container: %v", err)
	}
	task, err := s.Tasks.Create(actorUUID, store.CreateParams{
		Slug: "comment-hook", Title: "Comment hook", ProjectUUID: container.UUID, State: "open", Priority: 2,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	urls, err := json.Marshal([]string{sink.server.URL + "/hook/{ticket_id}"})
	if err != nil {
		t.Fatalf("marshal webhook URLs: %v", err)
	}
	if _, err := s.Containers.UpdateFields(actorUUID, container.UUID, map[string]any{"webhook_urls": string(urls)}, 0); err != nil {
		t.Fatalf("set webhook_urls: %v", err)
	}

	if _, err := api.CommentAdd(context.Background(), CommentAddParams{Task: task.ID, Body: "notify compatibility consumer"}); err != nil {
		t.Fatalf("CommentAdd: %v", err)
	}
	payload, ok := sink.get(task.ID)
	if !ok {
		t.Fatalf("comment add did not dispatch a task webhook for %s", task.ID)
	}
	if payload.Event != "comment_added" {
		t.Fatalf("webhook event = %q, want comment_added", payload.Event)
	}
}

func TestCommentPurgeReservesID(t *testing.T) {
	api, s := newMonitorAPI(t)
	project := createProjectEventContainer(t, s, "reserve", "project", nil)
	ctx := context.Background()
	add := CommentAddParams{Container: project.ID, Actor: "agent:author", Body: "first"}
	c, err := api.CommentAdd(ctx, add)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.CommentDelete(ctx, CommentDeleteParams{ID: c.ID, Mode: "purge", Actor: add.Actor}); err != nil {
		t.Fatal(err)
	}
	replacement, err := api.CommentAdd(ctx, add)
	if err != nil || replacement.ID == c.ID {
		t.Fatalf("purged %s reused: %+v %v", c.ID, replacement, err)
	}
}

func TestCommentUpdateHistoryAndResume(t *testing.T) {
	api, s, db := newWebhookAPI(t)
	project := createProjectEventContainer(t, s, "edits", "project", nil)
	task := createTimelineTask(t, s, project.UUID, "thought", "open", "")
	ctx := context.Background()
	const actor = "agent:author"
	c, err := api.CommentAdd(ctx, CommentAddParams{Task: task.ID, Actor: actor, Body: "first", Meta: map[string]any{"image": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	q := ContainerTimelineViewParams{Container: project.UUID, Types: []string{"comment"}, EntriesOnly: true, Tail: true, Since: "1h"}
	page, err := api.ContainerTimelineView(ctx, q)
	if err != nil || len(page.Entries) != 1 || page.NextCursor == "" {
		t.Fatalf("initial page %+v %v", page, err)
	}
	q.Cursor = page.NextCursor
	body := "second"
	edit := CommentUpdateParams{ID: c.ID, Actor: actor, IfMatch: c.ETag, Body: &body, IdempotencyKey: "edit"}
	refuse := func(p CommentUpdateParams, code string) {
		t.Helper()
		_, err := api.CommentUpdate(ctx, p)
		if e, ok := err.(*DomainError); !ok || e.Code() != code {
			t.Fatalf("want %s got %v", code, err)
		}
	}
	other := edit
	other.Actor = "agent:reader"
	refuse(other, CodeForbidden)
	blank := " "
	bad := edit
	bad.Body = &blank
	refuse(bad, CodeValidation)
	second, err := api.CommentUpdate(ctx, edit)
	if err != nil || second.UpdatedAt == "" || second.Meta["image"] != "a" || second.CreatedAt != c.CreatedAt || second.ETag != c.ETag+1 {
		t.Fatalf("edit %+v %v", second, err)
	}
	page, err = api.ContainerTimelineView(ctx, q)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Comment == nil || page.Entries[0].Comment.Body != body {
		t.Fatalf("resume %+v %v", page, err)
	}
	clear := map[string]any{}
	changed := edit
	changed.Meta = &clear
	refuse(changed, CodeConflict)
	changed.IdempotencyKey = ""
	refuse(changed, CodeConflict)
	changed.IfMatch = second.ETag
	changed.Body = nil
	third, err := api.CommentUpdate(ctx, changed)
	if err != nil || len(third.Meta) != 0 || third.Body != body {
		t.Fatalf("clear %+v %v", third, err)
	}
	replay, err := api.CommentUpdate(ctx, edit)
	if err != nil || replay.ETag != second.ETag || replay.Meta["image"] != "a" {
		t.Fatalf("replay %+v %v", replay, err)
	}
	var history string
	err = db.QueryRow(`SELECT group_concat(old, ',') FROM (SELECT json_extract(payload,'$.previous_body') || ':' || json_extract(payload,'$.previous_meta.image') AS old FROM event_log WHERE resource_uuid=? AND event_type='comment.updated' ORDER BY id)`, c.UUID).Scan(&history)
	if err != nil || history != "first:a,second:a" {
		t.Fatalf("history %s %v", history, err)
	}
	if _, err := api.CommentDelete(ctx, CommentDeleteParams{ID: c.ID, Actor: actor}); err != nil {
		t.Fatal(err)
	}
	refuse(changed, CodeNotFound)
}
