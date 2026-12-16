package client

import (
	"context"
	"net/http"
)

// CheckChannel is one notification connection bound to a check (an
// integration/channel of the organization that receives the check's incident
// notifications).
type CheckChannel struct {
	UID       string `json:"uid"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	IsDefault bool   `json:"isDefault"`
}

// ListCheckChannels returns the channels the check notifies.
func (c *Client) ListCheckChannels(ctx context.Context, checkUIDOrSlug string) ([]CheckChannel, error) {
	var out struct {
		Data []CheckChannel `json:"data"`
	}

	err := c.do(ctx, http.MethodGet,
		c.orgPath("checks", checkUIDOrSlug, "integrations"), nil, &out)

	return out.Data, err
}

// SetCheckChannels replaces the whole set of channels the check notifies.
// connectionUIDs accepts channel UIDs; every one must be notify-capable
// (webhook, email, chat integrations — not e.g. kubernetes event sources).
func (c *Client) SetCheckChannels(ctx context.Context, checkUIDOrSlug string, connectionUIDs []string) error {
	if connectionUIDs == nil {
		connectionUIDs = []string{}
	}

	body := Payload{"connectionUids": connectionUIDs}

	return c.do(ctx, http.MethodPut,
		c.orgPath("checks", checkUIDOrSlug, "integrations"), body, nil)
}
