package client

import (
	"context"
	"net/http"
)

// TranslationEntry is one language entry of a status update. The API validates
// that the entry is complete (title required; body required while the main
// bodyMarkdown is non-empty) and rejects the status page's own language as a
// key.
type TranslationEntry struct {
	Title string  `json:"title"`
	Body  *string `json:"body,omitempty"`
}

// StatusUpdate is a post on a status page (incident timeline, maintenance
// notice, ...). The optional UIDs are nil when the update is not linked: the
// response omits them once they are cleared.
type StatusUpdate struct {
	UID                    string                      `json:"uid"`
	StatusPageUID          string                      `json:"statusPageUid"`
	SectionUID             *string                     `json:"sectionUid"`
	CheckUID               *string                     `json:"checkUid"`
	IncidentUID            *string                     `json:"incidentUid"`
	IncidentPublicationUID *string                     `json:"incidentPublicationUid"`
	Title                  string                      `json:"title"`
	BodyMarkdown           string                      `json:"bodyMarkdown"`
	LinkURL                *string                     `json:"linkUrl"`
	Kind                   string                      `json:"kind"`
	PublishedAt            string                      `json:"publishedAt"`
	AuthorUID              string                      `json:"authorUid"`
	Translations           map[string]TranslationEntry `json:"translations"`
	CreatedAt              string                      `json:"createdAt"`
	UpdatedAt              string                      `json:"updatedAt"`
}

// CreateStatusUpdate creates a status update. The PATCH endpoint of this
// resource is presence-aware: see UpdateStatusUpdate.
func (c *Client) CreateStatusUpdate(ctx context.Context, body Payload) (*StatusUpdate, error) {
	var out StatusUpdate

	return &out, c.do(ctx, http.MethodPost, c.orgPath("status-updates"), body, &out)
}

// GetStatusUpdate reads a status update.
func (c *Client) GetStatusUpdate(ctx context.Context, uid string) (*StatusUpdate, error) {
	var out StatusUpdate

	return &out, c.do(ctx, http.MethodGet, c.orgPath("status-updates", uid), nil, &out)
}

// UpdateStatusUpdate patches a status update.
//
// The handler probes the raw JSON, so the semantics are presence-aware:
//   - sectionUid / checkUid / incidentUid: omitted = unchanged, null = clear,
//     "" = validation error;
//   - linkUrl: omitted = unchanged, null or "" = clear;
//   - translations: omitted = unchanged, null or {} = clear, otherwise the
//     whole map is replaced.
func (c *Client) UpdateStatusUpdate(ctx context.Context, uid string, body Payload) (*StatusUpdate, error) {
	var out StatusUpdate

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("status-updates", uid), body, &out)
}

// DeleteStatusUpdate deletes a status update (a soft delete on the server).
func (c *Client) DeleteStatusUpdate(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("status-updates", uid), nil, nil)
}
