//go:build wrkq_local

package wrkqapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/lherron/wrkq/internal/attach"
	"github.com/lherron/wrkq/internal/cursor"
	"github.com/lherron/wrkq/internal/domain"
	"github.com/lherron/wrkq/internal/paths"
	"github.com/lherron/wrkq/internal/selectors"
	"github.com/lherron/wrkq/internal/store"
)

// nsContainerUpdate is the idempotency namespace for wrkq.container.update.
const nsContainerUpdate = "wrkq.container.update"

// ContainerCreate creates a project/directory container and returns the stable
// container DTO with server-computed path and etag.
func (a *API) ContainerCreate(ctx context.Context, p ContainerCreateParams) (*WrkqContainer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	parentUUID, slug, err := a.resolveContainerCreateTarget(p)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(slug) == "" {
		return nil, NewValidationError("container slug is required", map[string]any{"field": "slug"})
	}
	normalizedSlug, serr := paths.NormalizeSlug(slug)
	if serr != nil {
		return nil, NewValidationError(serr.Error(), map[string]any{"field": "slug"})
	}

	campaignState := strings.TrimSpace(p.CampaignState)
	if campaignState != "" && campaignState != store.CampaignStateDraft && campaignState != store.CampaignStateActive {
		return nil, NewValidationError(
			"campaignState must be draft or active",
			map[string]any{"field": "campaignState"},
		)
	}

	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	result, err := a.store.Containers.CreateWithAttribution(attr, store.ContainerCreateParams{
		Slug:          normalizedSlug,
		Title:         strings.TrimSpace(p.Title),
		ParentUUID:    parentUUID,
		Kind:          strings.TrimSpace(p.Kind),
		CampaignState: campaignState,
	})
	if err != nil {
		if campaignState != "" {
			return nil, mapCampaignStoreError(err, "")
		}
		return nil, mapContainerStoreError(err, "")
	}
	return a.loadContainer(result.UUID)
}

// ContainerShow resolves a container by path or project selector and returns its
// camelCase DTO (including the computed path). Not found → WRKQ_NOT_FOUND.
func (a *API) ContainerShow(ctx context.Context, p ContainerShowParams) (*WrkqContainer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := strings.TrimSpace(p.Path)
	if selector == "" {
		selector = strings.TrimSpace(p.Project)
	}
	if selector == "" {
		return nil, NewValidationError("container path or project is required", map[string]any{"field": "path"})
	}
	containerUUID, _, err := selectors.ResolveContainer(a.db, selector)
	if err != nil {
		// Surface the resolver's own message (e.g. "container not found: <first
		// failing segment>") rather than the full selector, so callers byte-match
		// legacy selectors.ResolveContainer (a multi-segment path errors at the
		// first missing segment, not the whole path).
		return nil, newError(CodeNotFound, err.Error(), false, struct {
			Ref  string `json:"ref,omitempty"`
			Kind string `json:"kind,omitempty"`
		}{Ref: selector, Kind: "container"}, err)
	}
	return a.loadContainer(containerUUID)
}

// ContainerUpdate patches a container's slug and/or title in place and returns the
// updated container DTO. The container's UUID, friendly ID, children, and history
// are preserved (it is an in-place UPDATE, never delete+recreate); path views
// reflect the new slug because v_container_paths is computed from the live slug.
//
// The patch surface is deliberately NARROW (T-05112 daedalus ruling): ONLY
// {slug?, title?} are accepted. Any other key (kind/parentUuid/webhookUrls/
// archive/etc.) → WRKQ_VALIDATION; those need explicit separate review. An empty
// patch → WRKQ_VALIDATION. The slug is normalized + validated server-side; an
// invalid slug → WRKQ_VALIDATION, a slug collision (unique-in-parent) → typed
// WRKQ_CONFLICT (not a raw store-error leak). A stale expectEtag → WRKQ_CONFLICT.
// The store records attribution and logs a container.updated event with the
// changed fields, bumping the etag.
func (a *API) ContainerUpdate(ctx context.Context, p ContainerUpdateParams) (*WrkqContainer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	selector := strings.TrimSpace(p.Container)
	if selector == "" {
		return nil, NewValidationError("container is required", map[string]any{"field": "container"})
	}

	// Parse + validate the patch before resolving so a malformed/overbroad patch
	// fails fast with WRKQ_VALIDATION.
	fields, err := parseContainerPatch(p.Patch)
	if err != nil {
		return nil, err
	}

	containerUUID, _, rerr := selectors.ResolveContainer(a.db, selector)
	if rerr != nil {
		return nil, NewNotFoundError(selector, "container")
	}

	var requestHash string
	if p.IdempotencyKey != "" {
		hp := p
		hp.IdempotencyKey = ""
		requestHash = canonicalRequestHash(hp)
		if raw, ok, replayErr := a.idempotentReplay(nsContainerUpdate, p.IdempotencyKey, requestHash); replayErr != nil {
			return nil, replayErr
		} else if ok {
			var dto WrkqContainer
			if uerr := json.Unmarshal(raw, &dto); uerr != nil {
				return nil, NewInternalError(uerr)
			}
			return &dto, nil
		}
	}

	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	if _, uerr := a.store.Containers.UpdateFieldsWithAttribution(attr, containerUUID, fields, p.ExpectETag); uerr != nil {
		return nil, mapContainerStoreError(uerr, selector)
	}

	dto, err := a.loadContainer(containerUUID)
	if err != nil {
		return nil, err
	}
	if p.IdempotencyKey != "" {
		if serr := a.idempotentStore(nsContainerUpdate, p.IdempotencyKey, requestHash, dto); serr != nil {
			return nil, serr
		}
	}
	return dto, nil
}

// ContainerMove mirrors the container-source branch of legacy `wrkq mv`.
// DestinationIsContainer=true moves the source into an already resolved
// destination container. Otherwise Destination is interpreted as a new path:
// resolve parent + final slug, then update slug/parent_uuid in one store update.
// DryRun performs the same validation legacy performs without mutating.
func (a *API) ContainerMove(ctx context.Context, p ContainerMoveParams) (*WrkqContainer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := strings.TrimSpace(p.Container)
	if selector == "" {
		return nil, NewValidationError("container is required", map[string]any{"field": "container"})
	}
	destination := strings.TrimSpace(p.Destination)
	if destination == "" {
		return nil, NewValidationError("destination is required", map[string]any{"field": "destination"})
	}
	containerUUID, _, rerr := selectors.ResolveContainer(a.db, selector)
	if rerr != nil {
		return nil, NewNotFoundError(selector, "container")
	}

	if p.DestinationIsContainer {
		destUUID, _, derr := selectors.ResolveContainer(a.db, destination)
		if derr != nil {
			return nil, newError(CodeNotFound, derr.Error(), false, struct {
				Ref  string `json:"ref,omitempty"`
				Kind string `json:"kind,omitempty"`
			}{Ref: destination, Kind: "container"}, derr)
		}
		if p.DryRun {
			return a.loadContainer(containerUUID)
		}
		attr, aerr := a.attributionFor(ctx, p.Actor)
		if aerr != nil {
			return nil, aerr
		}
		if _, merr := a.store.Containers.MoveWithAttribution(attr, containerUUID, &destUUID, p.ExpectETag); merr != nil {
			return nil, mapContainerStoreError(merr, selector)
		}
		return a.loadContainer(containerUUID)
	}

	parentUUID, slug, err := a.resolveContainerMoveTarget(containerUUID, destination)
	if err != nil {
		return nil, err
	}
	if err := a.checkContainerMoveConflict(containerUUID, parentUUID, slug, destination); err != nil {
		return nil, err
	}
	if p.DryRun {
		return a.loadContainer(containerUUID)
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	fields := map[string]interface{}{
		"slug":        slug,
		"parent_uuid": parentUUID,
	}
	if _, uerr := a.store.Containers.UpdateFieldsWithAttribution(attr, containerUUID, fields, p.ExpectETag); uerr != nil {
		return nil, mapContainerStoreError(uerr, selector)
	}
	return a.loadContainer(containerUUID)
}

// parseContainerPatch validates the raw container patch. Only slug and title are
// mutable; any other key (including unknown fields and immutable identity/kind/
// parent fields) returns WRKQ_VALIDATION. An empty/absent patch is rejected. The
// slug is normalized + validated; the returned field map is consumed by the store
// UPDATE (which logs the changed fields onto the container.updated event).
func parseContainerPatch(raw json.RawMessage) (map[string]interface{}, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, NewValidationError("patch is required", map[string]any{"field": "patch"})
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, NewValidationError("patch must be an object", map[string]any{"field": "patch"})
	}
	if len(keys) == 0 {
		return nil, NewValidationError("patch must change at least one field (slug or title)", map[string]any{"field": "patch"})
	}

	fields := map[string]interface{}{}
	for key, value := range keys {
		switch key {
		case "slug":
			var s string
			if err := json.Unmarshal(value, &s); err != nil {
				return nil, NewValidationError("slug must be a string", map[string]any{"field": "slug"})
			}
			normalized, serr := paths.NormalizeSlug(s)
			if serr != nil {
				return nil, NewValidationError(serr.Error(), map[string]any{"field": "slug"})
			}
			fields["slug"] = normalized
		case "title":
			var t string
			if err := json.Unmarshal(value, &t); err != nil {
				return nil, NewValidationError("title must be a string", map[string]any{"field": "title"})
			}
			fields["title"] = strings.TrimSpace(t)
		default:
			return nil, NewValidationError("unknown or immutable patch field: "+key, map[string]any{"field": key})
		}
	}
	return fields, nil
}

// ContainerList returns containers, optionally scoped to a project's children
// and including archived containers.
func (a *API) ContainerList(ctx context.Context, p ContainerListParams) (*WrkqContainerListResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	where := []string{}
	args := []any{}

	if strings.TrimSpace(p.Project) != "" {
		projectUUID, _, rerr := selectors.ResolveContainer(a.db, p.Project)
		if rerr != nil {
			return nil, NewNotFoundError(p.Project, "container")
		}
		where = append(where, "c.parent_uuid = ?")
		args = append(args, projectUUID)
	}
	if !p.IncludeArchived {
		where = append(where, "c.archived_at IS NULL")
	}

	limit := p.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	page, err := cursor.Apply(p.Cursor, cursor.ApplyOptions{
		SortFields: []string{"created_at"},
		SQLFields:  []string{"c.created_at"},
		Descending: []bool{false},
		IDField:    "c.id",
		Limit:      limit,
	})
	if err != nil {
		return nil, NewValidationError("invalid cursor", map[string]any{"field": "cursor"})
	}
	if page.WhereClause != "" {
		where = append(where, page.WhereClause)
		args = append(args, page.Params...)
	}

	query := `SELECT c.uuid, c.id, c.slug, c.title, c.description, c.specification,
		c.labels, c.campaign_state, c.kind, c.parent_uuid, c.etag,
		c.created_at, c.updated_at, c.archived_at, COALESCE(v.path, c.slug), c.short
		FROM containers c
		LEFT JOIN v_container_paths v ON v.uuid = c.uuid`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " " + page.OrderByClause
	if page.LimitClause != "" {
		query += " " + page.LimitClause
		args = append(args, *page.LimitParam)
	}

	rows, err := a.db.Query(query, args...)
	if err != nil {
		return nil, NewInternalError(err)
	}
	defer func() { _ = rows.Close() }()

	items := []WrkqContainer{}
	for rows.Next() {
		c, scanErr := scanContainerRow(rows)
		if scanErr != nil {
			return nil, NewInternalError(scanErr)
		}
		items = append(items, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, NewInternalError(err)
	}

	result := &WrkqContainerListResult{Items: items}
	if len(items) > limit {
		result.Items = items[:limit]
		anchor := result.Items[limit-1]
		next, cerr := cursor.BuildNextCursor([]string{"created_at"}, []any{anchor.createdAtRaw}, anchor.ID)
		if cerr == nil {
			result.NextCursor = next
		}
	}
	return result, nil
}

// ContainerArchive soft-archives a container and cancels every live task below
// it, named subtasks excepted. Archiving again cancels tasks added since.
func (a *API) ContainerArchive(ctx context.Context, p ContainerArchiveParams) (*WrkqContainerArchiveResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := containerMutationSelector(p.Container, p.Path, p.Project)
	if selector == "" {
		return nil, NewValidationError("container selector is required", map[string]any{"field": "container"})
	}
	containerUUID, _, err := selectors.ResolveContainer(a.db, selector)
	if err != nil {
		return nil, NewNotFoundError(selector, "container")
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	if _, err := a.store.Containers.ArchiveWithAttribution(attr, containerUUID, p.ExpectETag); err != nil {
		return nil, mapContainerStoreError(err, selector)
	}
	return &WrkqContainerArchiveResult{Archived: true}, nil
}

// ContainerRestore clears a container's archived marker and logs container.restored.
// It reopens only tasks that archiving cancelled and that are still cancelled.
func (a *API) ContainerRestore(ctx context.Context, p ContainerRestoreParams) (*WrkqContainerRestoreResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := containerMutationSelector(p.Container, p.Path, p.Project)
	if selector == "" {
		return nil, NewValidationError("container selector is required", map[string]any{"field": "container"})
	}
	containerUUID, _, err := selectors.ResolveContainer(a.db, selector)
	if err != nil {
		return nil, NewNotFoundError(selector, "container")
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}

	if err := a.store.Containers.RestoreWithAttribution(attr, containerUUID); err != nil {
		return nil, mapContainerStoreError(err, selector)
	}
	return &WrkqContainerRestoreResult{UUID: containerUUID, Restored: true}, nil
}

// ContainerDelete hard-deletes an empty container.
func (a *API) ContainerDelete(ctx context.Context, p ContainerDeleteParams) (*WrkqContainerDeleteResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := containerMutationSelector(p.Container, p.Path, p.Project)
	if selector == "" {
		return nil, NewValidationError("container selector is required", map[string]any{"field": "container"})
	}
	containerUUID, _, err := selectors.ResolveContainer(a.db, selector)
	if err != nil {
		return nil, NewNotFoundError(selector, "container")
	}
	if err := a.rejectRootContainer(containerUUID); err != nil {
		return nil, err
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	if err := a.store.Containers.DeleteWithAttribution(attr, containerUUID, p.ExpectETag); err != nil {
		return nil, mapContainerStoreError(err, selector)
	}
	return &WrkqContainerDeleteResult{Deleted: true}, nil
}

// ContainerDeleteRecursive preflights or commits a destructive container subtree
// purge. Commit compares expected impact against a fresh impact inside the store
// transaction and cleans attachment files after the DB commit.
func (a *API) ContainerDeleteRecursive(ctx context.Context, p ContainerDeleteRecursiveParams) (*WrkqContainerDeleteRecursiveResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	selector := containerMutationSelector(p.Container, p.Path, p.Project)
	if selector == "" {
		return nil, NewValidationError("container selector is required", map[string]any{"field": "container"})
	}
	containerUUID, _, err := selectors.ResolveContainer(a.db, selector)
	if err != nil {
		return nil, NewNotFoundError(selector, "container")
	}
	if err := a.rejectRootContainer(containerUUID); err != nil {
		return nil, err
	}

	dto, err := a.loadContainer(containerUUID)
	if err != nil {
		return nil, err
	}
	if p.DryRun {
		impact, ierr := a.store.Containers.DeleteRecursiveImpact(containerUUID)
		if ierr != nil {
			return nil, mapContainerStoreError(ierr, selector)
		}
		return deleteRecursiveImpactResult(dto, impact), nil
	}
	if p.Expected == nil {
		return nil, NewValidationError("expected impact is required", map[string]any{"field": "expected"})
	}
	expected := store.ContainerDeleteRecursiveImpact{
		ContainerUUID: containerUUID,
		Containers:    p.Expected.Containers,
		Tasks:         p.Expected.Tasks,
		Attachments:   p.Expected.Attachments,
		Bytes:         p.Expected.Bytes,
	}
	attr, aerr := a.attributionFor(ctx, p.Actor)
	if aerr != nil {
		return nil, aerr
	}
	result, derr := a.store.Containers.DeleteRecursiveWithAttribution(attr, containerUUID, p.ExpectETag, expected)
	if derr != nil {
		return nil, mapContainerStoreError(derr, selector)
	}
	cleanupErrors := a.cleanupRecursiveAttachmentFiles(result)
	return &WrkqContainerDeleteRecursiveResult{
		Deleted:            boolPtr(result.Deleted),
		ContainersDeleted:  int64Ptr(result.ContainersDeleted),
		TasksDeleted:       int64Ptr(result.TasksDeleted),
		AttachmentsDeleted: int64Ptr(result.AttachmentsDeleted),
		BytesFreed:         int64Ptr(result.BytesFreed),
		FileCleanupErrors:  cleanupErrors,
	}, nil
}

// loadContainer reads a container by UUID into a WrkqContainer DTO.
func (a *API) loadContainer(containerUUID string) (*WrkqContainer, error) {
	row := a.db.QueryRow(`
		SELECT c.uuid, c.id, c.slug, c.title, c.description, c.specification,
		       c.labels, c.campaign_state, c.kind, c.parent_uuid, c.etag,
		       c.created_at, c.updated_at, c.archived_at, COALESCE(v.path, c.slug), c.short
		FROM containers c
		LEFT JOIN v_container_paths v ON v.uuid = c.uuid
		WHERE c.uuid = ?`, containerUUID)
	c, err := scanContainerRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, NewNotFoundError(containerUUID, "container")
		}
		return nil, NewInternalError(err)
	}
	return c, nil
}

func (a *API) resolveContainerCreateTarget(p ContainerCreateParams) (*string, string, error) {
	slug := strings.TrimSpace(p.Slug)
	parentSelector := strings.TrimSpace(p.ParentPath)
	if parentSelector == "" {
		parentSelector = strings.TrimSpace(p.Project)
	}
	if slug != "" {
		if parentSelector == "" {
			parentSelector = strings.TrimSpace(p.Path)
		}
		if parentSelector == "" {
			return nil, slug, nil
		}
		parentUUID, _, err := selectors.ResolveContainer(a.db, parentSelector)
		if err != nil {
			return nil, "", NewNotFoundError(parentSelector, "container")
		}
		return &parentUUID, slug, nil
	}
	if strings.TrimSpace(p.Path) != "" {
		parentUUID, finalSlug, _, err := selectors.ResolveParentContainer(a.db, p.Path)
		if err != nil {
			return nil, "", NewNotFoundError(p.Path, "container")
		}
		return parentUUID, finalSlug, nil
	}
	if strings.TrimSpace(p.Title) != "" {
		slug = slugFromTitle(p.Title)
		if parentSelector == "" {
			return nil, slug, nil
		}
		parentUUID, _, err := selectors.ResolveContainer(a.db, parentSelector)
		if err != nil {
			return nil, "", NewNotFoundError(parentSelector, "container")
		}
		return &parentUUID, slug, nil
	}
	return nil, "", NewValidationError("container slug or path is required", map[string]any{"field": "slug"})
}

func (a *API) resolveContainerMoveTarget(containerUUID, dstPath string) (*string, string, error) {
	parentUUID, normalizedSlug, _, err := selectors.ResolveParentContainer(a.db, dstPath)
	if err != nil {
		dstSegments := paths.SplitPath(dstPath)
		if len(dstSegments) == 1 {
			var currentParentUUID *string
			if qerr := a.db.QueryRow("SELECT parent_uuid FROM containers WHERE uuid = ?", containerUUID).Scan(&currentParentUUID); qerr != nil && !strings.Contains(qerr.Error(), "null") {
				return nil, "", NewInternalError(fmt.Errorf("failed to get current parent: %w", qerr))
			}
			slug, serr := paths.NormalizeSlug(dstSegments[0])
			if serr != nil {
				return nil, "", NewValidationError(fmt.Sprintf("invalid destination slug %q: %s", dstSegments[0], serr.Error()), map[string]any{"field": "destination"})
			}
			return currentParentUUID, slug, nil
		}
		return nil, "", newError(CodeNotFound, err.Error(), false, struct {
			Ref  string `json:"ref,omitempty"`
			Kind string `json:"kind,omitempty"`
		}{Ref: dstPath, Kind: "container"}, err)
	}
	if parentUUID == nil {
		// A single-segment destination is top-level, which is the root
		// container's child (as ContainerCreate anchors it). The store refuses
		// a non-project there.
		rootUUID, rerr := store.RootContainerUUID(a.db)
		if rerr != nil {
			return nil, "", NewInternalError(rerr)
		}
		parentUUID = &rootUUID
	}
	return parentUUID, normalizedSlug, nil
}

func (a *API) checkContainerMoveConflict(containerUUID string, parentUUID *string, slug, dstPath string) error {
	query := `SELECT uuid FROM containers WHERE slug = ? AND `
	args := []interface{}{slug}
	if parentUUID == nil {
		query += store.RootChildClause
	} else {
		query += `parent_uuid = ?`
		args = append(args, *parentUUID)
	}
	var existingUUID string
	err := a.db.QueryRow(query, args...).Scan(&existingUUID)
	if err == nil && existingUUID != containerUUID {
		return NewConflictError(fmt.Sprintf("destination container already exists: %s", dstPath), map[string]any{"destination": dstPath})
	}
	if err != nil && err != sql.ErrNoRows {
		return NewInternalError(err)
	}
	return nil
}

func containerMutationSelector(container, path, project string) string {
	for _, value := range []string{container, path, project} {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (a *API) rejectRootContainer(containerUUID string) error {
	var kind string
	if err := a.db.QueryRow("SELECT kind FROM containers WHERE uuid = ?", containerUUID).Scan(&kind); err != nil {
		if err == sql.ErrNoRows {
			return NewNotFoundError(containerUUID, "container")
		}
		return NewInternalError(err)
	}
	if kind == string(domain.ContainerKindRoot) {
		return NewValidationError("root container cannot be deleted", map[string]any{"field": "container"})
	}
	return nil
}

func deleteRecursiveImpactResult(container *WrkqContainer, impact *store.ContainerDeleteRecursiveImpact) *WrkqContainerDeleteRecursiveResult {
	return &WrkqContainerDeleteRecursiveResult{
		Container:   container,
		Containers:  int64Ptr(impact.Containers),
		Tasks:       int64Ptr(impact.Tasks),
		Attachments: int64Ptr(impact.Attachments),
		Bytes:       int64Ptr(impact.Bytes),
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}

func boolPtr(value bool) *bool {
	return &value
}

func (a *API) cleanupRecursiveAttachmentFiles(result *store.ContainerDeleteRecursiveResult) []string {
	if strings.TrimSpace(a.attachDir) == "" || result == nil {
		return nil
	}
	errs := []string{}
	for _, attachment := range result.Attachments {
		if attachment.RelativePath == "" {
			continue
		}
		if err := attach.DeleteFile(a.attachDir, attachment.RelativePath); err != nil {
			errs = append(errs, attachment.RelativePath+": "+err.Error())
		}
	}
	for _, taskUUID := range result.TaskUUIDs {
		if err := attach.DeleteTaskDir(a.attachDir, taskUUID); err != nil {
			errs = append(errs, "tasks/"+taskUUID+": "+err.Error())
		}
	}
	return errs
}

func mapContainerStoreError(err error, selector string) error {
	if err == nil {
		return nil
	}
	var mismatch *domain.ETagMismatchError
	if errors.As(err, &mismatch) {
		return NewConflictError("container etag precondition failed", map[string]any{"currentEtag": mismatch.Actual})
	}
	var shortConflict *store.ProjectShortConflict
	if errors.As(err, &shortConflict) {
		return NewConflictError(shortConflict.Error(), map[string]any{
			"field": shortConflict.Field, "value": shortConflict.Value, "holder": shortConflict.Holder,
		})
	}
	var cause *store.ContainerCauseError
	if errors.As(err, &cause) {
		return NewValidationError(cause.Error(), map[string]any{"task": cause.TaskID, "causedBy": cause.CauseID})
	}
	var enrolled *store.CampaignDeleteBlockedError
	if errors.As(err, &enrolled) {
		return NewValidationError(enrolled.Error(), map[string]any{"container": selector, "members": campaignDiagnosticsDTO(enrolled.Members)})
	}
	var rooms *store.ContainerRoomsError
	if errors.As(err, &rooms) {
		return NewValidationError(rooms.Error(), map[string]any{"container": selector, "rooms": rooms.Rooms, "envelopes": rooms.Envelopes})
	}
	var impactMismatch *store.ContainerDeleteImpactMismatchError
	if errors.As(err, &impactMismatch) {
		return NewConflictError("container deleteRecursive impact changed", map[string]any{
			"current": map[string]any{
				"containers":  impactMismatch.Current.Containers,
				"tasks":       impactMismatch.Current.Tasks,
				"attachments": impactMismatch.Current.Attachments,
				"bytes":       impactMismatch.Current.Bytes,
			},
		})
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "not found"):
		return NewNotFoundError(selector, "container")
	case strings.Contains(lower, "foreign key"):
		return NewValidationError(
			"cannot delete campaign container with enrolled members; unenroll them first",
			map[string]any{"container": selector},
		)
	case strings.Contains(lower, "check constraint failed: slug"):
		// The schema's slug GLOB needs two leading [a-z0-9]/[a-z0-9-]
		// characters, so a one-character slug fails here. It is not a
		// collision, and retrying cannot succeed.
		return NewValidationError(
			"container slug must be at least 2 characters of a-z, 0-9 or -, starting with a-z or 0-9",
			map[string]any{"field": "slug"},
		)
	case strings.Contains(lower, "unique") || strings.Contains(lower, "constraint"):
		// A slug collision surfaces as a SQLite UNIQUE-constraint failure on
		// (parent_uuid, slug). Map it to a STABLE, implementation-free conflict
		// message + data — never leak the raw "UNIQUE constraint failed:
		// containers.parent_uuid, containers.slug" store/SQLite text.
		return NewConflictError("container slug already exists in parent", nil)
	case strings.Contains(lower, "not empty") ||
		strings.Contains(lower, "invalid") ||
		strings.Contains(lower, "required") ||
		strings.Contains(lower, "must ") ||
		strings.Contains(lower, "cannot be deleted") ||
		strings.Contains(lower, "only project containers"):
		return NewValidationError(msg, nil)
	default:
		return NewInternalError(err)
	}
}

// scanContainerRow scans a container row (column order matches the queries
// above) into a WrkqContainer DTO.
func scanContainerRow(s rowScanner) (*WrkqContainer, error) {
	var (
		containerUUID, id, slug, kind, path  string
		title                                sql.NullString
		description                          string
		specification, labels, campaignState sql.NullString
		parentUUID, archivedAt, short        sql.NullString
		etag                                 int64
		createdAt, updatedAt                 string
	)
	if err := s.Scan(
		&containerUUID, &id, &slug, &title, &description, &specification, &labels,
		&campaignState, &kind, &parentUUID, &etag,
		&createdAt, &updatedAt, &archivedAt, &path, &short,
	); err != nil {
		return nil, err
	}
	return &WrkqContainer{
		UUID:          containerUUID,
		ID:            id,
		Slug:          slug,
		Short:         nullStringPtr(short),
		Title:         title.String,
		Description:   description,
		Specification: nullStringPtr(specification),
		Labels:        parseLabels(labels.String),
		CampaignState: nullStringPtr(campaignState),
		Kind:          kind,
		ParentUUID:    parentUUID.String,
		Path:          path,
		ETag:          etag,
		CreatedAt:     toRFC3339(createdAt),
		UpdatedAt:     toRFC3339(updatedAt),
		ArchivedAt:    toRFC3339(archivedAt.String),
		createdAtRaw:  createdAt,
	}, nil
}
