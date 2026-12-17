//go:build wrkq_local

package wrkqapi

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/store"
)

// These tests hold the rules that protect stored conversations and attachment
// bytes: a delete never destroys a room, a purge leaves no bytes behind, and an
// upload touches nothing but its own file.

func newStoredBytesFixture(t *testing.T) (*roomFixture, string) {
	t.Helper()
	f := newRoomFixture(t)
	root := t.TempDir()
	f.api.attachDir = filepath.Join(root, "attach")
	f.api.attachMaxMB = 1
	return f, root
}

func upload(api *API, task, filename, actor, body string) (*WrkqAttachment, error) {
	result, err := api.AttachmentAddBytes(context.Background(), AttachmentAddBytesParams{
		Task: task, Filename: filename, Actor: actor, Final: true,
		Content: base64.StdEncoding.EncodeToString([]byte(body)),
	})
	if err != nil {
		return nil, err
	}
	return result.Attachment, nil
}

// storedFiles lists every file under root, staging files included.
func storedFiles(t *testing.T, root string) []string {
	t.Helper()
	files := []string{}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			rel, _ := filepath.Rel(root, path)
			files = append(files, rel)
		}
		return err
	}); err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return files
}

func (f *roomFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.s.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestDeletesNeverDestroyARoom(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		seed func(*testing.T, *roomFixture)
		del  func(*roomFixture) error
	}{
		{
			name: "purge of a parent whose nested subtask has one",
			seed: func(t *testing.T, f *roomFixture) {
				f.nestTasks(t)
				f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "keep me", PrincipalRef: "agent:clod"})
			},
			del: func(f *roomFixture) error {
				_, err := f.api.TaskDelete(ctx, TaskDeleteParams{Task: "proj/top", Mode: "purge"})
				return err
			},
		},
		{
			name: "delete of an empty project that has one",
			seed: func(t *testing.T, f *roomFixture) {
				if _, err := f.s.Containers.Create(monitorSystemActor, store.ContainerCreateParams{Slug: "empty", Kind: "project"}); err != nil {
					t.Fatal(err)
				}
				f.say(t, RoomSayParams{Ref: "empty", Body: "keep me", PrincipalRef: "agent:clod"})
			},
			del: func(f *roomFixture) error {
				_, err := f.api.ContainerDelete(ctx, ContainerDeleteParams{Path: "empty"})
				return err
			},
		},
		{
			name: "recursive delete over a task that has one",
			seed: func(t *testing.T, f *roomFixture) {
				f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "keep me", PrincipalRef: "agent:clod"})
			},
			del: func(f *roomFixture) error {
				_, err := f.api.store.Containers.DeleteRecursiveWithAttribution(attribution.Attribution{PrincipalRef: "agent:clod"}, f.proj, 0, f.impact())
				return mapContainerStoreError(err, "proj")
			},
		},
		{
			name: "recursive delete over a campaign that has one",
			seed: func(t *testing.T, f *roomFixture) {
				f.say(t, RoomSayParams{Ref: f.campaignPath, Body: "keep me", PrincipalRef: "agent:clod"})
			},
			del: func(f *roomFixture) error {
				_, err := f.api.store.Containers.DeleteRecursiveWithAttribution(attribution.Attribution{PrincipalRef: "agent:clod"}, f.proj, 0, f.impact())
				return mapContainerStoreError(err, "proj")
			},
		},
		{
			name: "preview of a recursive delete, so that nobody confirms it first",
			seed: func(t *testing.T, f *roomFixture) {
				f.say(t, RoomSayParams{Ref: f.loneTaskID, Body: "keep me", PrincipalRef: "agent:clod"})
			},
			del: func(f *roomFixture) error {
				_, err := f.api.ContainerDeleteRecursive(ctx, ContainerDeleteRecursiveParams{Path: "proj", DryRun: true})
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRoomFixture(t)
			tc.seed(t, f)
			_ = assertDomainCode(t, CodeValidation, tc.del(f))
			if got := f.count(t, "SELECT COUNT(*) FROM envelopes WHERE body = 'keep me'"); got != 1 {
				t.Fatalf("envelopes = %d, want the conversation kept", got)
			}
			if got := f.count(t, "SELECT COUNT(*) FROM tasks"); got < 3 {
				t.Fatalf("a refused delete removed tasks: %d left", got)
			}
		})
	}
}

// nestTasks makes lone a subtask of mid, and mid a subtask of top.
func (f *roomFixture) nestTasks(t *testing.T) {
	t.Helper()
	parent := ""
	for _, slug := range []string{"top", "mid"} {
		task, err := f.s.Tasks.Create(monitorSystemActor, store.CreateParams{Slug: slug, Title: slug, ProjectUUID: f.proj, State: "open", Priority: 2})
		if err != nil {
			t.Fatal(err)
		}
		if parent != "" {
			f.setParent(t, task.UUID, parent)
		}
		parent = task.UUID
	}
	f.setParent(t, f.loneTaskUUID, parent)
}

func (f *roomFixture) setParent(t *testing.T, child, parent string) {
	t.Helper()
	if _, err := f.s.DB().Exec("UPDATE tasks SET parent_task_uuid = ?, kind = 'subtask' WHERE uuid = ?", parent, child); err != nil {
		t.Fatal(err)
	}
}

// impact is the current delete impact, read without the room check, so the commit
// itself has to refuse.
func (f *roomFixture) impact() store.ContainerDeleteRecursiveImpact {
	var containers, tasks int64
	_ = f.s.DB().QueryRow("SELECT COUNT(*) FROM containers WHERE uuid = ? OR parent_uuid = ?", f.proj, f.proj).Scan(&containers)
	_ = f.s.DB().QueryRow("SELECT COUNT(*) FROM tasks").Scan(&tasks)
	return store.ContainerDeleteRecursiveImpact{ContainerUUID: f.proj, Containers: containers, Tasks: tasks}
}

func TestPurgeRemovesTheBytesOfEveryTaskItDeletes(t *testing.T) {
	ctx := context.Background()
	t.Run("parent and nested subtasks", func(t *testing.T) {
		f, root := newStoredBytesFixture(t)
		f.nestTasks(t)
		for _, task := range []string{"proj/top", "proj/mid", f.loneTaskID, f.memberTaskID} {
			if _, err := upload(f.api, task, "notes.txt", "agent:clod", task); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := f.api.TaskDelete(ctx, TaskDeleteParams{Task: "proj/top", Mode: "purge"}); err != nil {
			t.Fatal(err)
		}
		if got, want := storedFiles(t, root), []string{"attach/tasks/" + f.memberTaskUUID + "/notes.txt"}; !slices.Equal(got, want) {
			t.Fatalf("files = %v, want only the surviving task's %v", got, want)
		}
	})
	t.Run("recursive container delete, with the counts its caller saw", func(t *testing.T) {
		f, root := newStoredBytesFixture(t)
		if _, err := upload(f.api, f.residentTaskID, "notes.txt", "agent:clod", "four"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.DB().Exec("UPDATE tasks SET campaign_uuid = NULL"); err != nil {
			t.Fatal(err)
		}
		del := func(expected *ContainerDeleteRecursiveExpected) error {
			_, err := f.api.ContainerDeleteRecursive(ctx, ContainerDeleteRecursiveParams{Path: f.campaignPath, Expected: expected})
			return err
		}
		_ = assertDomainCode(t, CodeValidation, del(nil))
		_ = assertDomainCode(t, CodeConflict, del(&ContainerDeleteRecursiveExpected{Containers: 1, Tasks: 1}))
		if len(storedFiles(t, root)) != 1 {
			t.Fatal("a refused delete removed bytes")
		}
		if err := del(&ContainerDeleteRecursiveExpected{Containers: 1, Tasks: 1, Attachments: 1, Bytes: 4}); err != nil {
			t.Fatal(err)
		}
		if got := storedFiles(t, root); len(got) != 0 {
			t.Fatalf("files left after the delete: %v", got)
		}
	})
	t.Run("removed attachment", func(t *testing.T) {
		f, root := newStoredBytesFixture(t)
		attachment, err := upload(f.api, f.loneTaskID, "notes.txt", "agent:clod", "bytes")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.api.AttachmentRemove(ctx, AttachmentRemoveParams{ID: attachment.ID}); err != nil {
			t.Fatal(err)
		}
		if got := storedFiles(t, root); len(got) != 0 {
			t.Fatalf("files left after attach rm: %v", got)
		}
	})
}

func TestRefusedUploadsLeaveNothingAndTouchNothing(t *testing.T) {
	ctx := context.Background()
	f, root := newStoredBytesFixture(t)
	if _, err := upload(f.api, f.memberTaskID, "keep.txt", "agent:clod", "victim"); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(source, []byte("from a path"), 0o600); err != nil {
		t.Fatal(err)
	}
	anonymous := New(f.s.DB(), nil, "", f.api.attachDir, 1)
	victim := "attach/tasks/" + f.memberTaskUUID + "/keep.txt"
	check := func(t *testing.T, code string, err error) {
		t.Helper()
		_ = assertDomainCode(t, code, err)
		if got := storedFiles(t, root); !slices.Equal(got, []string{victim}) {
			t.Fatalf("files = %v, want only %s", got, victim)
		}
		if body, _ := os.ReadFile(filepath.Join(root, victim)); string(body) != "victim" {
			t.Fatalf("another attachment's bytes = %q", body)
		}
	}
	add := func(api *API, filename string) error {
		_, err := api.AttachmentAdd(ctx, AttachmentAddParams{Task: f.loneTaskID, Path: source, Filename: filename})
		return err
	}
	for _, name := range []string{"../../../outside.txt", "../" + f.memberTaskUUID + "/keep.txt", "..", "a/b.txt", `a\b.txt`, "a\x00b"} {
		t.Run("filename "+name, func(t *testing.T) {
			_, err := upload(f.api, f.loneTaskID, name, "agent:clod", "attacker")
			check(t, CodeValidation, err)
			check(t, CodeValidation, add(f.api, name))
		})
	}
	t.Run("no caller identity", func(t *testing.T) {
		_, err := upload(anonymous, f.loneTaskID, "orphan.txt", "", "orphan")
		check(t, CodeValidation, err)
		check(t, CodeValidation, add(anonymous, "orphan.txt"))
	})
	t.Run("over the size limit", func(t *testing.T) {
		big := string(make([]byte, 1024*1024+1))
		_, err := upload(f.api, f.loneTaskID, "big.bin", "agent:clod", big)
		check(t, CodeValidation, err)
	})
	t.Run("chunk out of order", func(t *testing.T) {
		first, err := f.api.AttachmentAddBytes(ctx, AttachmentAddBytesParams{Task: f.loneTaskID, Filename: "parts.txt", Content: "YQ=="})
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.api.AttachmentAddBytes(ctx, AttachmentAddBytesParams{UploadID: first.UploadID, Seq: 2, Content: "Yg==", Final: true})
		check(t, CodeValidation, err)
	})
	t.Run("name differing only by case keeps the first file", func(t *testing.T) {
		_, err := upload(f.api, f.memberTaskID, "KEEP.txt", "agent:clod", "other")
		if body, _ := os.ReadFile(filepath.Join(root, victim)); string(body) != "victim" {
			t.Fatalf("another attachment's bytes = %q (upload: %v)", body, err)
		}
	})
}

func TestSimultaneousUploadsOfOneNameKeepTheWinnersBytes(t *testing.T) {
	ctx := context.Background()
	f, root := newStoredBytesFixture(t)
	const clients = 8
	ids := make([]string, clients)
	for i := range ids {
		begun, err := f.api.AttachmentAddBytes(ctx, AttachmentAddBytesParams{Task: f.loneTaskID, Filename: "same.txt", Content: "YQ=="})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = begun.UploadID
	}
	var group sync.WaitGroup
	committed := make([]bool, clients)
	for i, id := range ids {
		group.Go(func() {
			result, err := f.api.AttachmentAddBytes(ctx, AttachmentAddBytesParams{UploadID: id, Seq: 1, Content: "Yg==", Final: true})
			committed[i] = err == nil && result.Committed
		})
	}
	group.Wait()
	winners := 0
	for _, won := range committed {
		if won {
			winners++
		}
	}
	if rows := f.count(t, "SELECT COUNT(*) FROM attachments"); winners != 1 || rows != 1 {
		t.Fatalf("winners = %d, rows = %d, want 1 and 1", winners, rows)
	}
	want := "attach/tasks/" + f.loneTaskUUID + "/same.txt"
	if got := storedFiles(t, root); !slices.Equal(got, []string{want}) {
		t.Fatalf("files = %v, want only %s", got, want)
	}
	if body, _ := os.ReadFile(filepath.Join(root, want)); string(body) != "ab" {
		t.Fatalf("stored bytes = %q, want ab", body)
	}
}

func TestCallerNoAttachmentDirectory(t *testing.T) {
	f, root := newStoredBytesFixture(t)
	f.api.attachDir = ""
	t.Chdir(root)
	_, err := upload(f.api, f.loneTaskID, "empty.txt", "agent:cody", "hello")
	if e, ok := err.(Error); !ok || e.Code() != CodeValidation || len(storedFiles(t, root)) != 0 {
		t.Fatalf("missing directory: %v", err)
	}
}

func TestCallerUploadReplay(t *testing.T) {
	f, root := newStoredBytesFixture(t)
	ctx := context.Background()
	p := AttachmentAddBytesParams{Task: f.loneTaskID, Filename: "test.txt", Actor: "agent:cody", Final: true, Content: "QUJD", IdempotencyKey: "upload"}
	first, err := f.api.AttachmentAddBytes(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"REVG", "QUJDRA==", ""} {
		p.Content = content
		_, err = f.api.AttachmentAddBytes(ctx, p)
		if e, ok := err.(Error); !ok || e.Code() != CodeConflict || e.Retryable() {
			t.Errorf("different content %q: %v", content, err)
		}
	}
	p.Content = "QUJD"
	same, err := f.api.AttachmentAddBytes(ctx, p)
	if err != nil || same.Attachment.ID != first.Attachment.ID {
		t.Fatalf("same content: %v", err)
	}
	p.Content, p.Final = "QQ==", false
	for _, suffix := range []string{"QkM=", "QkQ="} {
		begin, err := f.api.AttachmentAddBytes(ctx, p)
		if err != nil || begin.Committed {
			t.Fatalf("premature replay: %+v %v", begin, err)
		}
		end, err := f.api.AttachmentAddBytes(ctx, AttachmentAddBytesParams{UploadID: begin.UploadID, Seq: 1, Final: true, Content: suffix})
		if suffix == "QkM=" {
			if err != nil || !end.Committed || end.Attachment.ID != first.Attachment.ID {
				t.Fatalf("rechunked replay: %v", err)
			}
		} else if e, ok := err.(Error); !ok || e.Code() != CodeConflict || e.Retryable() {
			t.Errorf("changed suffix: %v", err)
		}
	}
	files := storedFiles(t, root)
	if len(files) != 1 {
		t.Fatal(files)
	}
	if b, err := os.ReadFile(filepath.Join(root, files[0])); err != nil || string(b) != "ABC" {
		t.Fatalf("stored %q: %v", b, err)
	}
}
