package client

import (
	"context"
	"net/http"
	"time"
)

// Severity classifies the incidents of the organization.
type Severity struct {
	UID         string   `json:"uid"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Channels    []string `json:"channels"`
	IsDefault   bool     `json:"isDefault"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// CreateSeverity creates a severity. A slug must be sent (the server does not
// derive one from the name).
func (c *Client) CreateSeverity(ctx context.Context, body Payload) (*Severity, error) {
	var out Severity

	return &out, c.do(ctx, http.MethodPost, c.orgPath("severities"), body, &out)
}

// GetSeverity reads a severity by uid or slug.
func (c *Client) GetSeverity(ctx context.Context, uidOrSlug string) (*Severity, error) {
	var out Severity

	return &out, c.do(ctx, http.MethodGet, c.orgPath("severities", uidOrSlug), nil, &out)
}

// UpdateSeverity patches a severity. An empty description clears it; the slug
// can be changed in place.
func (c *Client) UpdateSeverity(ctx context.Context, uid string, body Payload) (*Severity, error) {
	var out Severity

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("severities", uid), body, &out)
}

// DeleteSeverity deletes a severity. It fails with a 409 while it is the
// default of the organization.
func (c *Client) DeleteSeverity(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("severities", uid), nil, nil)
}

// TeamMember is one user of a team.
type TeamMember struct {
	UserUID   string `json:"userUid"`
	Email     string `json:"email"`
	CreatedAt string `json:"createdAt"`
}

// TeamLink grants a team access to an entity (a check group today).
type TeamLink struct {
	UID        string `json:"uid"`
	EntityType string `json:"entityType"`
	EntityUID  string `json:"entityUid"`
	EntityName string `json:"entityName"`
	EntitySlug string `json:"entitySlug"`
	Access     string `json:"access"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

// Team groups organization members and grants them access to entities.
type Team struct {
	UID         string       `json:"uid"`
	Slug        string       `json:"slug"`
	Name        string       `json:"name"`
	Description *string      `json:"description"`
	Members     []TeamMember `json:"members"`
	Links       []TeamLink   `json:"links"`
	CreatedAt   string       `json:"createdAt"`
	UpdatedAt   string       `json:"updatedAt"`
}

// CreateTeam creates a team. The slug is derived from the name when omitted.
func (c *Client) CreateTeam(ctx context.Context, body Payload) (*Team, error) {
	var out Team

	return &out, c.do(ctx, http.MethodPost, c.orgPath("teams"), body, &out)
}

// GetTeam reads a team by uid or slug, with its members and links.
func (c *Client) GetTeam(ctx context.Context, uidOrSlug string) (*Team, error) {
	var out Team

	return &out, c.do(ctx, http.MethodGet, c.orgPath("teams", uidOrSlug), nil, &out)
}

// UpdateTeam patches a team. An empty description clears it.
func (c *Client) UpdateTeam(ctx context.Context, uid string, body Payload) (*Team, error) {
	var out Team

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("teams", uid), body, &out)
}

// DeleteTeam deletes a team, its memberships and its links.
func (c *Client) DeleteTeam(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("teams", uid), nil, nil)
}

// AddTeamMember adds a user to a team (idempotent).
func (c *Client) AddTeamMember(ctx context.Context, team, userUID string) error {
	return c.do(ctx, http.MethodPut, c.orgPath("teams", team, "members", userUID), Payload{}, nil)
}

// RemoveTeamMember removes a user from a team.
func (c *Client) RemoveTeamMember(ctx context.Context, team, userUID string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("teams", team, "members", userUID), nil, nil)
}

// PutTeamLink upserts a link of a team. entityUid accepts a uid or a slug.
func (c *Client) PutTeamLink(ctx context.Context, team string, body Payload) error {
	return c.do(ctx, http.MethodPut, c.orgPath("teams", team, "links"), body, nil)
}

// DeleteTeamLink removes a link of a team.
func (c *Client) DeleteTeamLink(ctx context.Context, team, entityType, entityUID string) error {
	return c.do(ctx, http.MethodDelete,
		c.orgPath("teams", team, "links", entityType, entityUID), nil, nil)
}

// EventFeed is an Atom feed of the organization's events, read with a secret
// shown once at creation.
type EventFeed struct {
	UID              string   `json:"uid"`
	Name             string   `json:"name"`
	EventTypes       []string `json:"eventTypes"`
	CreatedByUserUID string   `json:"createdByUserUid"`
	CreatedAt        string   `json:"createdAt"`
	RotatedAt        string   `json:"rotatedAt"`
}

// EventFeedSecretResponse is the answer of the create and rotate endpoints:
// the secret and the feed URL are shown once, never again.
type EventFeedSecretResponse struct {
	EventFeed
	Secret string `json:"secret"`
	Path   string `json:"path"`
	URL    string `json:"url"`
}

// ListEventFeeds lists the event feeds of the organization (no secret).
func (c *Client) ListEventFeeds(ctx context.Context) ([]EventFeed, error) {
	var out struct {
		Data     []EventFeed `json:"data"`
		MaxFeeds int         `json:"maxFeeds"`
	}

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("event-feeds"), nil, &out)
}

// CreateEventFeed creates a feed. The response carries the secret and URL,
// shown once.
func (c *Client) CreateEventFeed(ctx context.Context, body Payload) (*EventFeedSecretResponse, error) {
	var out EventFeedSecretResponse

	return &out, c.do(ctx, http.MethodPost, c.orgPath("event-feeds"), body, &out)
}

// RotateEventFeed revokes the current secret and returns a new one.
func (c *Client) RotateEventFeed(ctx context.Context, uid string) (*EventFeedSecretResponse, error) {
	var out EventFeedSecretResponse

	return &out, c.do(ctx, http.MethodPost, c.orgPath("event-feeds", uid, "rotate"), nil, &out)
}

// DeleteEventFeed deletes a feed. Its URL answers 410 from then on.
func (c *Client) DeleteEventFeed(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("event-feeds", uid), nil, nil)
}

// OrgParameter is an organization-wide `${param:KEY}` value. Secret values
// are never returned by the API.
type OrgParameter struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Secret    bool   `json:"secret"`
	UpdatedAt string `json:"updatedAt"`
}

// ListOrgParameters lists the parameters (secret values, like the single
// read, are omitted).
func (c *Client) ListOrgParameters(ctx context.Context) ([]OrgParameter, error) {
	var out listEnvelope[OrgParameter]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("parameters"), nil, &out)
}

// GetOrgParameter reads one parameter. The value is absent when it is secret.
func (c *Client) GetOrgParameter(ctx context.Context, key string) (*OrgParameter, error) {
	var out OrgParameter

	return &out, c.do(ctx, http.MethodGet, c.orgPath("parameters", key), nil, &out)
}

// SetOrgParameter creates or rotates a parameter (PUT is an upsert).
func (c *Client) SetOrgParameter(ctx context.Context, key string, body Payload) (*OrgParameter, error) {
	var out OrgParameter

	return &out, c.do(ctx, http.MethodPut, c.orgPath("parameters", key), body, &out)
}

// DeleteOrgParameter deletes a parameter. Checks referencing `${param:KEY}`
// fail on their next run.
func (c *Client) DeleteOrgParameter(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("parameters", key), nil, nil)
}

// RegionKey is the public half of a private region's shared sealing key.
type RegionKey struct {
	Recipient   string    `json:"recipient"`
	Fingerprint string    `json:"fingerprint"`
	CreatedAt   time.Time `json:"createdAt"`
}

// PrivateRegion is a private location agents run checks from. Its endpoints
// live in the agents part of the API (they are absent from the OpenAPI file).
type PrivateRegion struct {
	Slug                string            `json:"slug"`
	Name                string            `json:"name"`
	Emoji               string            `json:"emoji"`
	Region              string            `json:"region"`
	AgentCount          int64             `json:"agentCount"`
	OnlineAgentCount    int64             `json:"onlineAgentCount"`
	State               string            `json:"state"`
	Capabilities        map[string]string `json:"capabilities"`
	KeyMode             string            `json:"keyMode"`
	RegionKey           *RegionKey        `json:"regionKey,omitempty"`
	AgentsWithRegionKey int64             `json:"agentsWithRegionKey"`
	ChecksNeedingReseal int64             `json:"checksNeedingReseal"`
	RegionKeyClassic    bool              `json:"regionKeyClassic"`
}

// ListPrivateRegions lists the private regions of the organization.
func (c *Client) ListPrivateRegions(ctx context.Context) ([]PrivateRegion, error) {
	var out listEnvelope[PrivateRegion]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("private-regions"), nil, &out)
}

// CreatePrivateRegion creates a private region. The slug must be sent (the
// server does not derive one from the name).
func (c *Client) CreatePrivateRegion(ctx context.Context, body Payload) (*PrivateRegion, error) {
	var out PrivateRegion

	return &out, c.do(ctx, http.MethodPost, c.orgPath("private-regions"), body, &out)
}

// UpdatePrivateRegion patches the display name and the emoji. Omitted fields
// are unchanged; they cannot be cleared.
func (c *Client) UpdatePrivateRegion(ctx context.Context, slug string, body Payload) (*PrivateRegion, error) {
	var out PrivateRegion

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("private-regions", slug), body, &out)
}

// DeletePrivateRegion deletes a private region. It fails with a 409 while
// agents are still enrolled in it.
func (c *Client) DeletePrivateRegion(ctx context.Context, slug string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("private-regions", slug), nil, nil)
}

// SetRegionKey sets or rotates a private region's shared key with the given
// hybrid age recipient. With force false the server refuses (409
// REGION_KEY_NOT_DISTRIBUTED) while active agents do not advertise the key.
func (c *Client) SetRegionKey(ctx context.Context, slug, recipient string, force bool) (*RegionKey, error) {
	body := Payload{"recipient": recipient}
	if force {
		body["force"] = true
	}

	var out RegionKey

	return &out, c.do(ctx, http.MethodPut, c.orgPath("private-regions", slug, "region-key"), body, &out)
}

// DeleteRegionKey removes a private region's shared key, putting it back on a
// key per agent.
func (c *Client) DeleteRegionKey(ctx context.Context, slug string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("private-regions", slug, "region-key"), nil, nil)
}

// AgentEnrollmentToken is a freshly minted one-shot token for enrolling an
// agent into a private region. Token is returned only by
// MintAgentEnrollmentToken; the API never reads it back (only its hash is
// stored).
type AgentEnrollmentToken struct {
	UID       string    `json:"uid"`
	Token     string    `json:"token"`
	Region    string    `json:"region"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// MintAgentEnrollmentToken mints a one-shot agent enrollment token for a
// private region. The regionSlug is the raw private-region slug; expiresIn is
// an optional Go duration (server default 24h, max 30d).
func (c *Client) MintAgentEnrollmentToken(ctx context.Context, body Payload) (*AgentEnrollmentToken, error) {
	var out AgentEnrollmentToken

	return &out, c.do(ctx, http.MethodPost, c.orgPath("agent-enrollment-tokens"), body, &out)
}
