//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lherron/wrkq/internal/attribution"
	"github.com/lherron/wrkq/internal/causedby"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/id"
	"github.com/lherron/wrkq/internal/paths"
	"github.com/lherron/wrkq/internal/selectors"
	"github.com/lherron/wrkq/internal/store"
)

const nsTaskCreate = "wrkq.task.create"

// TaskCreate creates a task and returns the WrkqTask DTO. It enforces mandatory
// idempotency when an idempotencyKey is supplied (§8.2).
func (a *API) TaskCreate(ctx context.Context, p TaskCreateParams) (*WrkqTask, error) {
	if err := validateCreateTitle(ctx, p.Title); err != nil {
		return nil, err
	}
	var hash string
	if p.IdempotencyKey != "" {
		hash = ordinaryCreateHash(p)
	}
	return taskWriteWithReceipt(a, nsTaskCreate, p.IdempotencyKey, hash, nil,
		func(tx *sql.Tx, writer *store.TaskWriter) (*WrkqTask, error) {
			attr, err := a.attributionFor(ctx, p.PrincipalRef)
			if err != nil {
				return nil, err
			}
			return a.createTaskTx(ctx, tx, writer, attr, p)
		})
}

func ordinaryCreateHash(p TaskCreateParams) string {
	p.IdempotencyKey = ""
	return canonicalRequestHash(p)
}

func validateCreateTitle(ctx context.Context, title string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		return NewValidationError("title is required", map[string]any{
			"field":    "title",
			"expected": "non-empty string",
		})
	}
	return nil
}

func (a *API) createTaskTx(ctx context.Context, tx *sql.Tx, writer *store.TaskWriter, attr attribution.Attribution, p TaskCreateParams) (*WrkqTask, error) {
	var projectUUID, slug string
	var subtaskOwnerUUID *string
	var err error
	if p.SubtaskOwner != "" {
		if p.Kind == "workstream" {
			return nil, NewValidationError("workstream cannot be a named subtask", map[string]any{"field": "kind"})
		}
		if p.Path != "" || p.Project != "" || p.ParentTask != "" || p.Campaign != "" {
			return nil, NewValidationError("subtaskOwner refuses path, project, parentTask and campaign", nil)
		}
		ownerUUID, ownerID, e := selectors.ResolveTask(tx, p.SubtaskOwner)
		if e != nil {
			return nil, NewNotFoundError(p.SubtaskOwner, "task")
		}
		if !id.IsTask(ownerID + "." + p.Slug) {
			return nil, NewValidationError("invalid subtask slug", map[string]any{"field": "slug"})
		}
		subtaskOwnerUUID = &ownerUUID
		slug = p.Slug
	} else {
		if p.Slug != "" {
			return nil, NewValidationError("slug requires subtaskOwner", nil)
		}
		projectUUID, slug, err = a.resolveCreateTarget(ctx, tx, writer, p)
		if err != nil {
			return nil, err
		}
	}

	state := domain.StateOpen
	if strings.TrimSpace(p.State) != "" {
		parsed, perr := domain.ParseState(p.State)
		if perr != nil {
			return nil, NewValidationError(perr.Error(), map[string]any{"field": "state"})
		}
		state = parsed
	}
	if p.Kind != "" {
		if kerr := domain.ValidateTaskKind(p.Kind); kerr != nil {
			return nil, NewValidationError(kerr.Error(), map[string]any{"field": "kind"})
		}
	}
	if strings.TrimSpace(p.Resolution) != "" {
		if rerr := domain.ValidateResolution(p.Resolution); rerr != nil {
			return nil, NewValidationError(rerr.Error(), map[string]any{"field": "resolution"})
		}
	}
	if strings.TrimSpace(p.ForceUUID) != "" {
		if uerr := domain.ValidateUUID(p.ForceUUID); uerr != nil {
			return nil, NewValidationError(uerr.Error(), map[string]any{"field": "forceUuid"})
		}
	}
	var riskClass *string
	if strings.TrimSpace(p.RiskClass) != "" {
		trimmed := strings.TrimSpace(p.RiskClass)
		if rerr := domain.ValidateTaskRiskClass(trimmed); rerr != nil {
			return nil, NewValidationError(rerr.Error(), map[string]any{"field": "riskClass"})
		}
		riskClass = &trimmed
	}
	priority := p.Priority
	if priority == 0 {
		priority = 3
	}
	if verr := domain.ValidatePriority(priority); verr != nil {
		return nil, NewValidationError(verr.Error(), map[string]any{"field": "priority"})
	}

	var parentTaskUUID *string
	if strings.TrimSpace(p.ParentTask) != "" {
		uuid, _, rerr := selectors.ResolveTask(tx, p.ParentTask)
		if rerr != nil {
			return nil, NewNotFoundError(p.ParentTask, "task")
		}
		parentTaskUUID = &uuid
	}
	// Normalized exactly as task.update does, so a bare agent slug works here too.
	var assigneePrincipalRef *string
	if assignee := strings.TrimSpace(p.AssigneePrincipalRef); assignee != "" {
		principalRef, err := attribution.NormalizeCompat(assignee)
		if err != nil {
			return nil, NewValidationError(err.Error(), map[string]any{"field": "assigneePrincipalRef"})
		}
		assigneePrincipalRef = &principalRef
	}
	requesterPrincipalRef, requesterScopeRef, rqerr := resolveRequester(p.RequesterPrincipalRef, p.RequesterScopeRef)
	if rqerr != nil {
		return nil, rqerr
	}
	meta, merr := taskMetaString(p.Meta, p.MetaRaw)
	if merr != nil {
		return nil, merr
	}

	covers, cerr := validateCoversOn(tx, p.Kind, p.Covers)
	if cerr != nil {
		return nil, cerr
	}

	var causedByRefs []store.CausedByRef
	if len(p.CausedBy) > 0 {
		refs, cerr := causedby.ResolveTokens(tx, p.CausedBy, "")
		if cerr != nil {
			return nil, NewValidationError(cerr.Error(), map[string]any{"field": "causedBy"})
		}
		causedByRefs = refs
	}

	// Campaign ENROLMENT at create time. Resolution is deliberately the same
	// selectors.ResolveContainer the task-update path uses, with no project
	// constraint: a campaign may enroll a task resident in any project.
	var campaignUUID *string
	if strings.TrimSpace(p.Campaign) != "" {
		uuid, _, cerr := selectors.ResolveContainer(tx, p.Campaign)
		if cerr != nil {
			return nil, NewNotFoundError(p.Campaign, "campaign")
		}
		campaignUUID = &uuid
	}

	result, err := writer.Create(attr, store.CreateParams{
		UUID:                  p.ForceUUID,
		Slug:                  slug,
		Title:                 p.Title,
		Description:           p.Description,
		Specification:         p.Specification,
		ProjectUUID:           projectUUID,
		State:                 state,
		Priority:              priority,
		Kind:                  p.Kind,
		Covers:                covers,
		ParentTaskUUID:        parentTaskUUID,
		SubtaskOwnerUUID:      subtaskOwnerUUID,
		AssigneePrincipalRef:  assigneePrincipalRef,
		RequesterPrincipalRef: requesterPrincipalRef,
		RequesterScopeRef:     requesterScopeRef,
		RequestedByProjectID:  optionalTrimmedString(p.RequestedByProjectID),
		AssignedProjectID:     optionalTrimmedString(p.AssignedProjectID),
		Resolution:            optionalTrimmedString(p.Resolution),
		Labels:                labelsString(p.Labels),
		Meta:                  meta,
		DueAt:                 p.DueAt,
		StartAt:               p.StartAt,
		RiskClass:             riskClass,
		CausedBy:              causedByRefs,
		CampaignUUID:          campaignUUID,
	})
	if err != nil {
		if isUniqueViolation(err) {
			// Never leak "UNIQUE constraint failed: tasks.project_uuid, tasks.slug":
			// name the colliding task and the two ways forward.
			where := strings.TrimSpace(p.Path)
			if where == "" {
				where = slug
			}
			return nil, NewConflictError(fmt.Sprintf(
				"a task with slug %q already exists at %s; pick another slug, or inspect the existing task with: wrkq cat %s",
				slug, where, where), map[string]any{"slug": slug})
		}
		return nil, mapStoreError(err, "")
	}

	return loadTaskOn(ctx, tx, result.UUID)
}

// resolveCreateTarget resolves the destination project UUID and task slug for a
// create request from its path/project selectors (or defaults).
func (a *API) resolveCreateTarget(ctx context.Context, tx *sql.Tx, writer *store.TaskWriter, p TaskCreateParams) (projectUUID, slug string, err error) {
	switch {
	case strings.TrimSpace(p.Path) != "":
		parentUUID, finalSlug, _, rerr := selectors.ResolveParentContainer(tx, p.Path)
		if rerr != nil {
			// The missing thing is the parent container, not the task path being
			// created: name the parent so the caller creates the right thing.
			return "", "", NewNotFoundError(parentContainerPath(p.Path), "container")
		}
		slug = finalSlug
		if parentUUID != nil {
			projectUUID = *parentUUID
		} else {
			var matchesProject bool
			if err := tx.QueryRowContext(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM containers
					WHERE slug = ? AND kind = 'project'
					  AND parent_uuid = (SELECT uuid FROM containers WHERE kind = 'root')
				)`, slug).Scan(&matchesProject); err != nil {
				return "", "", NewInternalError(err)
			}
			if matchesProject {
				return "", "", NewValidationError(fmt.Sprintf(
					"Bare task path %q matches an existing project. Use --project %s without a path or specify a full task path such as %s/task-slug.",
					p.Path, slug, slug), map[string]any{"field": "path", "project": slug})
			}
			projectUUID, err = a.defaultProjectUUID(ctx, tx, writer)
			if err != nil {
				return "", "", err
			}
		}
	case strings.TrimSpace(p.Project) != "":
		uuid, _, rerr := selectors.ResolveContainer(tx, p.Project)
		if rerr != nil {
			return "", "", NewNotFoundError(p.Project, "container")
		}
		projectUUID = uuid
		slug = slugFromTitle(p.Title)
	default:
		projectUUID, err = a.defaultProjectUUID(ctx, tx, writer)
		if err != nil {
			return "", "", err
		}
		slug = slugFromTitle(p.Title)
	}
	return projectUUID, slug, nil
}

// defaultProjectUUID returns the first project container. Tasks cannot live
// directly under the root container, so when no project exists yet (e.g. a
// freshly migrated database) a default "inbox" project is auto-created.
func (a *API) defaultProjectUUID(ctx context.Context, tx *sql.Tx, writer *store.TaskWriter) (string, error) {
	var uuid string
	err := tx.QueryRow("SELECT uuid FROM containers WHERE kind = 'project' ORDER BY id LIMIT 1").Scan(&uuid)
	if err == nil {
		return uuid, nil
	}
	if err != sql.ErrNoRows {
		return "", NewInternalError(err)
	}
	attr, aerr := a.attributionFor(ctx, "")
	if aerr != nil {
		return "", aerr
	}
	uuid, err = writer.CreateInbox(attr)
	if err != nil {
		return "", mapStoreError(err, "")
	}
	return uuid, nil
}

func slugFromTitle(title string) string {
	if slug, err := paths.NormalizeSlug(title); err == nil && slug != "" {
		return slug
	}
	return "task"
}

func taskMetaString(meta map[string]any, metaRaw string) (*string, error) {
	metaRaw = strings.TrimSpace(metaRaw)
	if metaRaw == "" {
		return metaString(meta), nil
	}
	if metaRaw == "null" {
		return nil, nil
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(metaRaw), &parsed); err != nil {
		return nil, NewValidationError("invalid meta JSON: "+err.Error(), map[string]any{"field": "metaRaw"})
	}
	if parsed == nil {
		return nil, nil
	}
	return &metaRaw, nil
}

// parentContainerPath is the container part of a task create path
// ("proj/inbox/slug" -> "proj/inbox"); a bare slug is returned unchanged.
func parentContainerPath(taskPath string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(taskPath), "/")
	if i := strings.LastIndex(trimmed, "/"); i > 0 {
		return trimmed[:i]
	}
	return trimmed
}

func isUniqueViolation(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique constraint failed")
}
