package client

import (
	"context"
	"net/http"
)

// --- Integration identities ---

// IntegrationIdentity is one organization member's identity mapping on an
// integration (e.g. their Slack user id on the connected workspace). The
// members the integration has no mapping for are reported with a `notFound`
// status and no external id.
type IntegrationIdentity struct {
	UserUID     string `json:"userUid"`
	Email       string `json:"email"`
	Name        string `json:"name,omitempty"`
	Status      string `json:"status"`
	ExternalID  string `json:"externalId,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Source      string `json:"source,omitempty"`
}

// ListIntegrationIdentities returns every organization member together with
// their identity status on one integration. A pure read: it never calls out to
// the provider.
func (c *Client) ListIntegrationIdentities(ctx context.Context, integrationUID string) ([]IntegrationIdentity, error) {
	var out struct {
		Data []IntegrationIdentity `json:"data"`
	}

	if err := c.do(ctx, http.MethodGet, c.orgPath("integrations", integrationUID, "identities"), nil, &out); err != nil {
		return nil, err
	}

	return out.Data, nil
}

// SetIntegrationIdentity records an administrator's manual mapping between a
// member and a workspace user. The external id may be claimed by at most one
// member per integration (409 otherwise). Admin only.
func (c *Client) SetIntegrationIdentity(
	ctx context.Context, integrationUID, userUID string, body Payload,
) (*IntegrationIdentity, error) {
	var out IntegrationIdentity

	path := c.orgPath("integrations", integrationUID, "identities", userUID)
	if err := c.do(ctx, http.MethodPut, path, body, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// DeleteIntegrationIdentity clears a member's mapping on an integration.
// Idempotent: a mapping that is already gone still answers 204.
func (c *Client) DeleteIntegrationIdentity(ctx context.Context, integrationUID, userUID string) error {
	path := c.orgPath("integrations", integrationUID, "identities", userUID)

	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
