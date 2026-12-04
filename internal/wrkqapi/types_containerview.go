package wrkqapi

import "github.com/lherron/wrkq/internal/webhooksub"

// ContainerCatViewParams selects the container to project.
type ContainerCatViewParams struct {
	Container string `json:"container,omitempty"`
	Path      string `json:"path,omitempty"`
}

// WrkqContainerCatView is the server-owned COMPATIBILITY read model for
// `wrkq container cat` (T-05090 / list-view ruling). It preserves the legacy
// snake_case fields, including friendly parent_id, sort_index, webhook_urls,
// and actor slugs. It includes campaign_state for campaigns and root for
// top-level projects with a registered checkout root.
type WrkqContainerCatView struct {
	Short         *string                   `json:"short,omitempty"`
	ID            string                    `json:"id"`
	UUID          string                    `json:"uuid"`
	Slug          string                    `json:"slug"`
	Title         string                    `json:"title"`
	Description   string                    `json:"description"`
	Kind          string                    `json:"kind"`
	CampaignState *string                   `json:"campaign_state,omitempty"`
	ParentID      *string                   `json:"parent_id,omitempty"`
	ParentUUID    *string                   `json:"parent_uuid,omitempty"`
	ParentPath    *string                   `json:"parent_path,omitempty"`
	Path          string                    `json:"path"`
	Root          *string                   `json:"root,omitempty"`
	WebhookURLs   []webhooksub.Subscription `json:"webhook_urls,omitempty"`
	SortIndex     int                       `json:"sort_index"`
	Etag          int64                     `json:"etag"`
	CreatedAt     string                    `json:"created_at"`
	UpdatedAt     string                    `json:"updated_at"`
	ArchivedAt    *string                   `json:"archived_at,omitempty"`
	CreatedBy     string                    `json:"created_by"`
	UpdatedBy     string                    `json:"updated_by"`
	Promises      []WrkqPromise             `json:"promises"`
}
