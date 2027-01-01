package store

import (
	"database/sql"
	"fmt"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/events"
	"github.com/lherron/wrkq/internal/taskmember"
	"github.com/lherron/wrkq/internal/webhooks"
)

// Move moves a task to a different container and logs task.moved events.
// Returns the new etag on success.
func (ts *TaskStore) Move(actorUUID, taskUUID, newProjectUUID string, ifMatch int64) (int64, error) {
	return ts.MoveWithAttribution(ts.store.attributionFromActorUUID(actorUUID), taskUUID, newProjectUUID, ifMatch)
}

// MoveWithAttribution moves a task using canonical principal attribution.
func (ts *TaskStore) MoveWithAttribution(attr attribution.Attribution, taskUUID, newProjectUUID string, ifMatch int64) (int64, error) {
	return ts.MoveWithViaAttribution(attr, taskUUID, newProjectUUID, ifMatch, "cli")
}

// MoveWithViaAttribution moves a task subtree and records the ingress surface.
func (ts *TaskStore) MoveWithViaAttribution(attr attribution.Attribution, taskUUID, newProjectUUID string, ifMatch int64, via string) (int64, error) {
	return ts.MoveToPath(attr, taskUUID, MoveTarget{ProjectUUID: newProjectUUID}, ifMatch, via)
}

// MoveTarget is where a task goes. Slug renames the task on the way; empty
// keeps its slug. OverwriteUUID names a task to purge first, in the same
// transaction, so a refused move never loses it.
type MoveTarget struct {
	ProjectUUID   string
	Slug          string
	OverwriteUUID string
}

// MoveToPath moves and optionally renames a task. A change of container takes
// its resident children along; a rename in place is a plain field update.
func (ts *TaskStore) MoveToPath(attr attribution.Attribution, taskUUID string, target MoveTarget, ifMatch int64, via string) (int64, error) {
	if err := requireAttribution(attr); err != nil {
		return 0, err
	}
	if via == "" {
		via = "cli"
	}
	var newETag int64
	var pending []pendingWebhook
	var purged *purgedTask
	err := ts.store.withTx(func(tx *sql.Tx, ew *events.Writer) error {
		if target.OverwriteUUID != "" {
			var err error
			if purged, err = purgeTaskTx(tx, ew, attr, target.OverwriteUUID, 0); err != nil {
				return err
			}
		}
		if target.Slug != "" {
			var currentProjectUUID string
			if err := tx.QueryRow("SELECT project_uuid FROM tasks WHERE uuid = ?", taskUUID).Scan(&currentProjectUUID); err != nil {
				if err == sql.ErrNoRows {
					return fmt.Errorf("task not found: %s", taskUUID)
				}
				return fmt.Errorf("failed to get task: %w", err)
			}
			if currentProjectUUID == target.ProjectUUID {
				var err error
				newETag, err = ts.updateFieldsTx(tx, ew, attr, taskUUID, map[string]any{
					"slug": target.Slug, "project_uuid": target.ProjectUUID,
				}, ifMatch, via, nil, &pending)
				return err
			}
		}
		var err error
		newETag, err = moveTaskTx(tx, ew, attr, taskUUID, target, ifMatch, via, &pending)
		return err
	})
	if err != nil {
		return newETag, err
	}
	if purged != nil {
		webhooks.DispatchTaskInfoEvent(ts.store.db, purged.webhookInfo, purged.webhookCtx)
	}
	dispatchTaskWebhooks(ts.store.db, pending)
	return newETag, nil
}

func moveTaskTx(tx *sql.Tx, ew *events.Writer, attr attribution.Attribution, taskUUID string, target MoveTarget, ifMatch int64, via string, pending *[]pendingWebhook) (int64, error) {
	newProjectUUID := target.ProjectUUID
	var newETag int64
	err := func() error {
		var owner sql.NullString
		if err := tx.QueryRow("SELECT subtask_owner_uuid FROM tasks WHERE uuid=?", taskUUID).Scan(&owner); err != nil {
			return err
		}
		if owner.Valid {
			return fmt.Errorf("named subtasks cannot move independently; move the owner")
		}
		type moveTask struct {
			uuid             string
			slug             string
			oldProjectUUID   string
			oldContainerPath string
		}

		var root moveTask
		var currentETag int64
		var parentTaskUUID sql.NullString
		err := tx.QueryRow(`
			SELECT t.uuid, t.etag, t.project_uuid, t.parent_task_uuid, COALESCE(cp.path, '')
			FROM tasks t
			LEFT JOIN v_container_paths cp ON cp.uuid = t.project_uuid
			WHERE t.uuid = ?
		`, taskUUID).Scan(&root.uuid, &currentETag, &root.oldProjectUUID, &parentTaskUUID, &root.oldContainerPath)
		if err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("task not found: %s", taskUUID)
			}
			return fmt.Errorf("failed to get task: %w", err)
		}

		if err := checkETag(currentETag, ifMatch); err != nil {
			return err
		}

		if parentTaskUUID.Valid && root.oldProjectUUID != newProjectUUID {
			var parentProjectUUID string
			err := tx.QueryRow("SELECT project_uuid FROM tasks WHERE uuid = ?", parentTaskUUID.String).Scan(&parentProjectUUID)
			if err != nil {
				return fmt.Errorf("failed to load parent task: %w", err)
			}
			if parentProjectUUID == root.oldProjectUUID {
				return fmt.Errorf("cannot move subtask across containers independently; move the root task instead")
			}
		}

		rows, err := tx.Query(`
			WITH RECURSIVE subtree(uuid, project_uuid) AS (
				SELECT uuid, project_uuid FROM tasks WHERE uuid = ?
				UNION ALL
				SELECT t.uuid, t.project_uuid
				  FROM tasks t
				  JOIN subtree s ON t.parent_task_uuid = s.uuid
				 WHERE t.project_uuid = s.project_uuid AND `+taskmember.Filter("t", false)+`
			)
			SELECT t.uuid, t.slug, t.project_uuid, COALESCE(cp.path, '')
			  FROM tasks t
			  JOIN subtree s ON s.uuid = t.uuid
			  LEFT JOIN v_container_paths cp ON cp.uuid = t.project_uuid
			 ORDER BY CASE WHEN t.uuid = ? THEN 0 ELSE 1 END, t.id
		`, taskUUID, taskUUID)
		if err != nil {
			return fmt.Errorf("failed to load task subtree: %w", err)
		}
		moveSet := []moveTask{}
		for rows.Next() {
			var mt moveTask
			if err := rows.Scan(&mt.uuid, &mt.slug, &mt.oldProjectUUID, &mt.oldContainerPath); err != nil {
				_ = rows.Close()
				return fmt.Errorf("failed to scan task subtree: %w", err)
			}
			moveSet = append(moveSet, mt)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("failed to close task subtree rows: %w", err)
		}
		if len(moveSet) == 0 {
			return fmt.Errorf("task not found: %s", taskUUID)
		}

		allAlreadyInTarget := true
		for _, mt := range moveSet {
			if mt.oldProjectUUID != newProjectUUID {
				allAlreadyInTarget = false
				break
			}
		}
		if allAlreadyInTarget {
			moveUUIDs := make([]string, 0, len(moveSet))
			for _, mt := range moveSet {
				moveUUIDs = append(moveUUIDs, mt.uuid)
			}
			if err := validateEffectiveMembershipTx(tx, campaignValidation{taskUUIDs: moveUUIDs, move: true}); err != nil {
				return err
			}
			newETag = currentETag
			return nil
		}

		moveUUIDs := make([]string, 0, len(moveSet))
		for _, mt := range moveSet {
			moveUUIDs = append(moveUUIDs, mt.uuid)
			slug := mt.slug
			if mt.uuid == taskUUID && target.Slug != "" {
				slug = target.Slug
			}
			if _, err := tx.Exec("UPDATE tasks SET project_uuid = ?, slug = ? WHERE uuid = ?", newProjectUUID, slug, mt.uuid); err != nil {
				return fmt.Errorf("failed to stage task move: %w", err)
			}
		}
		if err := validateEffectiveMembershipTx(tx, campaignValidation{
			taskUUIDs: moveUUIDs, residentAdmission: true, move: true,
		}); err != nil {
			return err
		}

		var newContainerPath string
		_ = tx.QueryRow("SELECT path FROM v_container_paths WHERE uuid = ?", newProjectUUID).Scan(&newContainerPath)

		for _, mt := range moveSet {
			if _, err := tx.Exec(`
					UPDATE tasks
					SET etag = etag + 1,
						updated_by_principal_ref = ?,
						updated_by_scope_ref = ?
					WHERE uuid = ?
				`, attr.PrincipalRef, scopeSQL(attr), mt.uuid); err != nil {
				return fmt.Errorf("failed to move task: %w", err)
			}

			var taskETag int64
			if err := tx.QueryRow("SELECT etag FROM tasks WHERE uuid = ?", mt.uuid).Scan(&taskETag); err != nil {
				return fmt.Errorf("failed to read moved task etag: %w", err)
			}
			if mt.uuid == taskUUID {
				newETag = taskETag
			}
			payload := map[string]interface{}{
				"oldContainerUuid": mt.oldProjectUUID,
				"newContainerUuid": newProjectUUID,
				"oldContainerPath": mt.oldContainerPath,
				"newContainerPath": newContainerPath,
				"old_project_uuid": mt.oldProjectUUID,
				"new_project_uuid": newProjectUUID,
			}
			if mt.uuid != taskUUID {
				payload["cascadeRootTaskUuid"] = taskUUID
			}
			changed := []string{"container_path", "project_uuid"}
			changes := map[string]webhooks.Change{
				"container_path": {From: mt.oldContainerPath, To: newContainerPath},
				"project_uuid":   {From: mt.oldProjectUUID, To: newProjectUUID},
			}
			if mt.uuid == taskUUID && target.Slug != "" && target.Slug != mt.slug {
				payload["old_slug"] = mt.slug
				payload["slug"] = target.Slug
				changed = append(changed, "slug")
				changes["slug"] = webhooks.Change{From: mt.slug, To: target.Slug}
			}
			meta, err := logTaskEvent(tx, ew, attr, mt.uuid, "task.moved", &taskETag, payload)
			if err != nil {
				return err
			}
			*pending = append(*pending, pendingWebhook{
				taskUUID: mt.uuid,
				ctx: webhooks.EventContext{
					Metadata:     meta,
					Event:        "moved",
					PrincipalRef: attr.PrincipalRef,
					Via:          via,
					Transition:   nil,
					Changed:      changed,
					Changes:      changes,
				},
			})
		}
		return nil
	}()
	return newETag, err
}
