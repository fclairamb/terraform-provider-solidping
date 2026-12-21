package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// OrgProfile is the name, slug and logo of an organization, as answered by
// `PATCH /api/v1/orgs/{org}`, the logo upload and delete, and the
// `organization` field of `GET /api/v1/auth/me`.
type OrgProfile struct {
	UID     string  `json:"uid"`
	Slug    string  `json:"slug"`
	Name    string  `json:"name"`
	LogoURL *string `json:"logoUrl"`
}

// CurrentUser is the answer of `GET /api/v1/auth/me`.
type CurrentUser struct {
	User struct {
		UID   string `json:"uid"`
		Email string `json:"email"`
	} `json:"user"`
	Organization *OrgProfile `json:"organization"`
}

// GetCurrentUser reads the signed-in user and the profile of the organization
// the client is bound to. It is the only read of the organization profile:
// there is no `GET /api/v1/orgs/{org}`.
func (c *Client) GetCurrentUser(ctx context.Context) (*CurrentUser, error) {
	var out CurrentUser

	if err := c.do(ctx, http.MethodGet, "/api/v1/auth/me", nil, &out); err != nil {
		return nil, err
	}

	if out.Organization == nil {
		return nil, fmt.Errorf("GET /api/v1/auth/me answered no organization")
	}

	return &out, nil
}

// UpdateOrgProfile patches the organization profile. Omitted keys are left
// untouched; `logoUrl` set to null or "" clears the logo. Renaming the slug
// moves every URL of the organization and invalidates org-scoped tokens, so
// the provider never sends one.
func (c *Client) UpdateOrgProfile(ctx context.Context, body Payload) (*OrgProfile, error) {
	var out OrgProfile

	path := "/api/v1/orgs/" + url.PathEscape(c.org)

	return &out, c.do(ctx, http.MethodPatch, path, body, &out)
}

// UploadOrgLogo uploads an image (multipart field `logo`) as the organization
// logo. The server accepts PNG, JPEG, WebP, GIF and SVG images up to 1 MB and
// points logo_url at the `/pub/assets/{uid}` path of the stored file. A
// previously uploaded logo is retired by the server.
func (c *Client) UploadOrgLogo(ctx context.Context, filename, contentType string, data []byte) (*OrgProfile, error) {
	var out OrgProfile

	body := &multipartBody{field: "logo", filename: filename, contentType: contentType, data: data}

	rawBody, contentTypeHeader, err := body.build()
	if err != nil {
		return nil, err
	}

	path := c.orgPath("logo")

	resp, err := c.send(ctx, http.MethodPost, path, contentTypeHeader, rawBody)
	if err != nil {
		return nil, err
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := readLimited(resp.Body, path)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, decodeError(resp.StatusCode, raw)
	}

	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s %s: decoding response: %w", http.MethodPost, path, err)
	}

	return &out, nil
}

// DeleteOrgLogo removes the organization logo; an uploaded image is retired
// with it, so its public URL stops resolving.
func (c *Client) DeleteOrgLogo(ctx context.Context) (*OrgProfile, error) {
	var out OrgProfile

	return &out, c.do(ctx, http.MethodDelete, c.orgPath("logo"), nil, &out)
}
