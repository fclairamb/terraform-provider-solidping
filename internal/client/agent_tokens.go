package client

import (
	"context"
	"net/http"
	"time"
)

// AgentTokenCreated is a new agent token of an AI agent (A2A) integration,
// shown once.
type AgentTokenCreated struct {
	UID       string    `json:"uid"`
	Name      string    `json:"name"`
	Token     string    `json:"token"`
	Scopes    []string  `json:"scopes"`
	MCPURL    string    `json:"mcpUrl"`
	CreatedAt time.Time `json:"createdAt"`
}

// AgentToken is an agent token as listed (the secret is never returned again).
type AgentToken struct {
	UID          string     `json:"uid"`
	Name         string     `json:"name"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
}

// AgentTokenList is the agent tokens of an AI agent (A2A) integration.
type AgentTokenList struct {
	Data   []AgentToken `json:"data"`
	MCPURL string       `json:"mcpUrl"`
}

// CreateAgentToken creates an agent token of an AI agent (A2A) integration.
// The token is shown once.
func (c *Client) CreateAgentToken(ctx context.Context, channelUID string, body Payload) (*AgentTokenCreated, error) {
	var out AgentTokenCreated

	return &out, c.do(ctx, http.MethodPost,
		c.orgPath("channels", channelUID, "agent-tokens"), body, &out)
}

// ListAgentTokens lists the agent tokens of an AI agent (A2A) integration.
func (c *Client) ListAgentTokens(ctx context.Context, channelUID string) (*AgentTokenList, error) {
	var out AgentTokenList

	return &out, c.do(ctx, http.MethodGet,
		c.orgPath("channels", channelUID, "agent-tokens"), nil, &out)
}

// RevokeAgentToken revokes an agent token of an AI agent (A2A) integration.
func (c *Client) RevokeAgentToken(ctx context.Context, channelUID, tokenUID string) error {
	return c.do(ctx, http.MethodDelete,
		c.orgPath("channels", channelUID, "agent-tokens", tokenUID), nil, nil)
}
