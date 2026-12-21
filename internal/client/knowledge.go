package client

import (
	"context"
	"net/http"
)

// KnowledgeTrigger says when a runbook applies. Every key is optional and all
// given keys must match; an empty trigger always matches.
type KnowledgeTrigger struct {
	CheckTypes            []string `json:"checkTypes,omitempty"`
	FailureReasonContains []string `json:"failureReasonContains,omitempty"`
	Labels                []string `json:"labels,omitempty"`
	On                    string   `json:"on,omitempty"`
}

// Knowledge is one knowledge entry: a context, a note or a runbook about the
// organization, a check group or a check.
type Knowledge struct {
	UID         string            `json:"uid"`
	ScopeType   string            `json:"scopeType"`
	ScopeUID    string            `json:"scopeUid"`
	Kind        string            `json:"kind"`
	Title       *string           `json:"title"`
	Body        string            `json:"body"`
	Fields      map[string]any    `json:"fields"`
	Trigger     *KnowledgeTrigger `json:"trigger"`
	Status      string            `json:"status"`
	AuthorType  string            `json:"authorType"`
	AuthorUID   *string           `json:"authorUid"`
	AuthorName  string            `json:"authorName"`
	ValidatedAt *string           `json:"validatedAt"`
	ValidatedBy *string           `json:"validatedBy"`
	Unverified  bool              `json:"unverified"`
	Version     int               `json:"version"`
	CanEdit     bool              `json:"canEdit"`
	CreatedAt   string            `json:"createdAt"`
	UpdatedAt   string            `json:"updatedAt"`
}

// CreateKnowledge creates a knowledge entry.
func (c *Client) CreateKnowledge(ctx context.Context, body Payload) (*Knowledge, error) {
	var out Knowledge

	return &out, c.do(ctx, http.MethodPost, c.orgPath("knowledge"), body, &out)
}

// GetKnowledge reads a knowledge entry by uid.
func (c *Client) GetKnowledge(ctx context.Context, uid string) (*Knowledge, error) {
	var out Knowledge

	return &out, c.do(ctx, http.MethodGet, c.orgPath("knowledge", uid), nil, &out)
}

// UpdateKnowledge patches a knowledge entry. The server keeps what the body
// omits: fields (when present) replace the whole set, and an empty `fields`
// or `trigger` object clears it.
func (c *Client) UpdateKnowledge(ctx context.Context, uid string, body Payload) (*Knowledge, error) {
	var out Knowledge

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("knowledge", uid), body, &out)
}

// DeleteKnowledge deletes a knowledge entry.
func (c *Client) DeleteKnowledge(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("knowledge", uid), nil, nil)
}
