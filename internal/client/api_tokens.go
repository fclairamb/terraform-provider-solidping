package client

import (
	"context"
	"net/http"
)

// APIToken is one entry of the caller's own token list for an organization
// (`GET /api/v1/orgs/{org}/tokens`). The list carries every token of the
// caller — personal access tokens (`Type == "pat"`) and live sessions
// (`refresh`) — and never the token values themselves.
type APIToken struct {
	UID        string   `json:"uid"`
	Type       string   `json:"type,omitempty"`
	Name       string   `json:"name,omitempty"`
	OrgSlug    string   `json:"orgSlug,omitempty"`
	CreatedAt  string   `json:"createdAt,omitempty"`
	LastUsedAt string   `json:"lastUsedAt,omitempty"`
	ExpiresAt  string   `json:"expiresAt,omitempty"`
	Scopes     []string `json:"scopes,omitempty"`
}

// APITokenCreated is the answer of `POST /api/v1/orgs/{org}/tokens`. The
// token value is shown once and never read back.
type APITokenCreated struct {
	UID       string `json:"uid"`
	Token     string `json:"token"`
	Name      string `json:"name"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// CreateAPIToken creates a personal access token for the organization.
// An empty `scopes` (or a missing one) mints a full-access token.
func (c *Client) CreateAPIToken(ctx context.Context, body Payload) (*APITokenCreated, error) {
	var out APITokenCreated

	return &out, c.do(ctx, http.MethodPost, c.orgPath("tokens"), body, &out)
}

// ListAPITokens returns the caller's own tokens for the organization.
func (c *Client) ListAPITokens(ctx context.Context) ([]APIToken, error) {
	var out struct {
		Data []APIToken `json:"data"`
	}

	err := c.do(ctx, http.MethodGet, c.orgPath("tokens"), nil, &out)

	return out.Data, err
}

// RevokeAPIToken deletes one of the caller's tokens by uid. The route has no
// organization in its path; it answers `404` once the token is gone.
func (c *Client) RevokeAPIToken(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/auth/tokens/"+uid, nil, nil)
}
