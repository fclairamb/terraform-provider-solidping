package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// TemplateInfo is the `template` projection of a check that is a template.
type TemplateInfo struct {
	Visibility      string   `json:"visibility"`
	ExpectedSecrets []string `json:"expectedSecrets"`
}

// TemplateSourceInfo is the `templateSource` projection of a check made from
// a template. `state` is only present when the check is read alone
// (`upToDate`, `behind`, or `orphan` when the template no longer exists); a
// write answer omits it.
type TemplateSourceInfo struct {
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Hash  string `json:"hash"`
	State string `json:"state"`
}

// SaveCheckAsTemplate turns an existing check into a template: an independent
// check row, disabled and labelled `solidping-template`. The source check is
// not touched.
func (c *Client) SaveCheckAsTemplate(ctx context.Context, checkUID string, body Payload) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodPost,
		c.orgPath("checks", checkUID, "template"), body, &out)
}

// SetTemplateVisibility sets who can read a template: `private`, `link` or
// `listed`. `listed` needs a super admin.
func (c *Client) SetTemplateVisibility(ctx context.Context, checkUID, visibility string) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodPut,
		c.orgPath("checks", checkUID, "template", "visibility"), Payload{"visibility": visibility}, &out)
}

// CreateCheckFromTemplate creates a check from a template (`<org>/<slug>` or
// an https URL with `document` and `hash`). The request body carries the
// ordinary create fields; `config` is merged over the template's config.
func (c *Client) CreateCheckFromTemplate(ctx context.Context, body Payload) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodPost, c.orgPath("checks", "from-template"), body, &out)
}

// DetachTemplateLink turns a linked check into an ordinary check that keeps a
// frozen copy of the template (kind `source`); the template no longer reaches it.
func (c *Client) DetachTemplateLink(ctx context.Context, checkUID string) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodDelete,
		c.orgPath("checks", checkUID, "template-link"), nil, &out)
}

// TemplateDocumentMeta is the `template` object of a template document.
type TemplateDocumentMeta struct {
	Ref             string   `json:"ref"`
	Hash            string   `json:"hash"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Type            string   `json:"type"`
	ExpectedSecrets []string `json:"expectedSecrets"`
	UpdatedAt       string   `json:"updatedAt"`
}

// TemplateDocument is a shared check template, as served by the public read
// endpoints. Raw keeps the whole document (the shape is open: version 2 plus
// a `template` object).
type TemplateDocument struct {
	Raw  map[string]any
	Meta TemplateDocumentMeta
}

// ListSharedTemplates lists the templates of the instance set to `listed`.
// This is a public endpoint: it needs no authentication. 404 when the
// operator turned template sharing off.
func (c *Client) ListSharedTemplates(ctx context.Context, q, checkType string, limit int64) ([]TemplateDocumentMeta, error) {
	query := url.Values{}

	if q != "" {
		query.Set("q", q)
	}

	if checkType != "" {
		query.Set("type", checkType)
	}

	if limit > 0 {
		query.Set("limit", strconv.FormatInt(limit, 10))
	}

	path := "/api/v1/check-templates"
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}

	var out struct {
		Data []TemplateDocumentMeta `json:"data"`
	}

	return out.Data, c.do(ctx, http.MethodGet, path, nil, &out)
}

// GetSharedTemplate reads one shared template (`link` or `listed`) as a
// template document. This is a public endpoint: it needs no authentication.
// A `private` template, an unknown slug, and everything when the operator
// turned sharing off all answer 404.
func (c *Client) GetSharedTemplate(ctx context.Context, org, slug string) (*TemplateDocument, error) {
	path := "/api/v1/orgs/" + url.PathEscape(org) + "/check-templates/" + url.PathEscape(slug)

	var raw map[string]any

	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}

	meta, err := templateMetaOf(raw)
	if err != nil {
		return nil, err
	}

	return &TemplateDocument{Raw: raw, Meta: meta}, nil
}

// templateMetaOf extracts the `template` object of a raw document.
func templateMetaOf(raw map[string]any) (TemplateDocumentMeta, error) {
	obj, ok := raw["template"].(map[string]any)
	if !ok {
		return TemplateDocumentMeta{}, fmt.Errorf("the template document has no `template` object")
	}

	meta := TemplateDocumentMeta{
		Ref:         stringOf(obj["ref"]),
		Hash:        stringOf(obj["hash"]),
		Name:        stringOf(obj["name"]),
		Description: stringOf(obj["description"]),
		Type:        stringOf(obj["type"]),
		UpdatedAt:   stringOf(obj["updatedAt"]),
	}

	if secrets, ok := obj["expectedSecrets"].([]any); ok {
		for _, s := range secrets {
			meta.ExpectedSecrets = append(meta.ExpectedSecrets, stringOf(s))
		}
	}

	if meta.Type == "" {
		if checks, ok := raw["checks"].([]any); ok && len(checks) > 0 {
			if check, ok := checks[0].(map[string]any); ok {
				meta.Type = stringOf(check["type"])
			}
		}
	}

	return meta, nil
}

// stringOf reads a JSON string that may be absent.
func stringOf(value any) string {
	s, _ := value.(string)

	return s
}
