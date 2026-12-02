package store

import (
	"database/sql"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/events"
)

// TaskWriter stages task mutations and their events inside a single writer transaction.
type TaskWriter struct {
	tasks   *TaskStore
	tx      *sql.Tx
	events  *events.Writer
	via     string
	pending []pendingWebhook
}

// WithTaskTransaction takes the owner writer lock before calling fn. Any staged
// webhooks are dispatched only after the whole transaction commits.
func (ts *TaskStore) WithTaskTransaction(via string, fn func(*sql.Tx, *TaskWriter) error) error {
	if via == "" {
		via = "cli"
	}
	w := TaskWriter{tasks: ts, via: via}
	err := ts.store.withTx(func(tx *sql.Tx, ew *events.Writer) error {
		w.tx, w.events = tx, ew
		return fn(tx, &w)
	})
	if err == nil {
		dispatchTaskWebhooks(ts.store.db, w.pending)
	}
	return err
}

// Update stages a task field edit and its webhook.
func (w *TaskWriter) Update(attr attribution.Attribution, taskUUID string, fields map[string]any, ifMatch int64, precondition func(*sql.Tx) error) (int64, error) {
	if err := requireAttribution(attr); err != nil {
		return 0, err
	}
	return w.tasks.updateFieldsTx(w.tx, w.events, attr, taskUUID, fields, ifMatch, w.via, precondition, &w.pending)
}

// CreateInbox supplies the default project when task creation finds no projects.
func (w *TaskWriter) CreateInbox(attr attribution.Attribution) (string, error) {
	result, err := createContainerTx(w.tx, w.events, attr, ContainerCreateParams{
		Slug: "inbox", Title: "Inbox", Kind: "project",
	})
	if err != nil {
		return "", err
	}
	return result.UUID, nil
}
