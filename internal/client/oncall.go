package client

import (
	"context"
	"net/http"
)

// --- Escalation policies ---

// EscalationTarget is one target of an escalation step. TargetUID is empty
// (nil) for the `all_admins` type.
type EscalationTarget struct {
	UID       string  `json:"uid"`
	Type      string  `json:"type"`
	TargetUID *string `json:"targetUid"`
	Position  int64   `json:"position"`
}

// EscalationStep is one level of an escalation policy: the policy waits
// DelaySeconds then notifies Targets.
type EscalationStep struct {
	UID          string             `json:"uid"`
	Position     int64              `json:"position"`
	DelaySeconds int64              `json:"delaySeconds"`
	Targets      []EscalationTarget `json:"targets"`
}

// EscalationPolicy is the full detail of an escalation policy, steps included.
// The light list (`GET /escalation-policies`) omits steps but has StepCount.
type EscalationPolicy struct {
	UID                string           `json:"uid"`
	Name               string           `json:"name"`
	Description        *string          `json:"description"`
	RepeatMax          int64            `json:"repeatMax"`
	RepeatAfterSeconds *int64           `json:"repeatAfterSeconds"`
	Steps              []EscalationStep `json:"steps,omitempty"`
	StepCount          int64            `json:"stepCount"`
	CreatedAt          string           `json:"createdAt"`
	UpdatedAt          string           `json:"updatedAt"`
}

// CreateEscalationPolicy creates an escalation policy.
func (c *Client) CreateEscalationPolicy(ctx context.Context, body Payload) (*EscalationPolicy, error) {
	var out EscalationPolicy

	return &out, c.do(ctx, http.MethodPost, c.orgPath("escalation-policies"), body, &out)
}

// GetEscalationPolicy reads an escalation policy (steps included).
func (c *Client) GetEscalationPolicy(ctx context.Context, uid string) (*EscalationPolicy, error) {
	var out EscalationPolicy

	return &out, c.do(ctx, http.MethodGet, c.orgPath("escalation-policies", uid), nil, &out)
}

// UpdateEscalationPolicy patches an escalation policy. A non-nil `steps` in
// the body replaces the whole step list (positions are renumbered by the
// server, and step/target uids are regenerated).
func (c *Client) UpdateEscalationPolicy(ctx context.Context, uid string, body Payload) (*EscalationPolicy, error) {
	var out EscalationPolicy

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("escalation-policies", uid), body, &out)
}

// DeleteEscalationPolicy deletes an escalation policy. A 409 means an open
// incident still references it (checks and check groups merely assigned the
// policy do not block the deletion).
func (c *Client) DeleteEscalationPolicy(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("escalation-policies", uid), nil, nil)
}

// --- On-call schedules ---

// OnCallSchedule is a rotation schedule. UserUIDs is ordered: it is the
// rotation order. HandoffWeekday (0=Monday..6=Sunday) is only set for the
// `weekly` rotation type.
type OnCallSchedule struct {
	UID            string   `json:"uid"`
	Name           string   `json:"name"`
	Description    *string  `json:"description"`
	Timezone       string   `json:"timezone"`
	RotationType   string   `json:"rotationType"`
	HandoffTime    string   `json:"handoffTime"`
	HandoffWeekday *int64   `json:"handoffWeekday,omitempty"`
	StartAt        string   `json:"startAt"`
	ICalEnabled    bool     `json:"icalEnabled"`
	UserUIDs       []string `json:"userUids,omitempty"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// CreateOnCallSchedule creates an on-call schedule.
func (c *Client) CreateOnCallSchedule(ctx context.Context, body Payload) (*OnCallSchedule, error) {
	var out OnCallSchedule

	return &out, c.do(ctx, http.MethodPost, c.orgPath("on-call-schedules"), body, &out)
}

// GetOnCallSchedule reads an on-call schedule.
func (c *Client) GetOnCallSchedule(ctx context.Context, uid string) (*OnCallSchedule, error) {
	var out OnCallSchedule

	return &out, c.do(ctx, http.MethodGet, c.orgPath("on-call-schedules", uid), nil, &out)
}

// UpdateOnCallSchedule patches an on-call schedule. A non-nil `userUids`
// rewrites the whole roster (an empty list clears it).
func (c *Client) UpdateOnCallSchedule(ctx context.Context, uid string, body Payload) (*OnCallSchedule, error) {
	var out OnCallSchedule

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("on-call-schedules", uid), body, &out)
}

// DeleteOnCallSchedule deletes an on-call schedule (no in-use guard: the
// references it leaves behind dangle, like maintenance windows).
func (c *Client) DeleteOnCallSchedule(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("on-call-schedules", uid), nil, nil)
}

// ICalFeed is the secret feed of a schedule. The URL is relative to the
// server root; the secret is shown only by enable and rotate.
type ICalFeed struct {
	Secret string `json:"secret"`
	URL    string `json:"url"`
}

// EnableOnCallICalFeed turns the iCal feed of a schedule on with a new secret
// (a feed that is already on gets a new URL, like a rotation).
func (c *Client) EnableOnCallICalFeed(ctx context.Context, uid string) (*ICalFeed, error) {
	var out ICalFeed

	return &out, c.do(ctx, http.MethodPost, c.orgPath("on-call-schedules", uid, "ical-feed", "enable"), nil, &out)
}

// RotateOnCallICalFeed replaces the secret of the feed: the old URL stops working.
func (c *Client) RotateOnCallICalFeed(ctx context.Context, uid string) (*ICalFeed, error) {
	var out ICalFeed

	return &out, c.do(ctx, http.MethodPost, c.orgPath("on-call-schedules", uid, "ical-feed", "rotate"), nil, &out)
}

// DisableOnCallICalFeed turns the iCal feed off: its URL answers 410 from then on.
func (c *Client) DisableOnCallICalFeed(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodPost, c.orgPath("on-call-schedules", uid, "ical-feed", "disable"), nil, nil)
}

// Endpoint is the server root the client talks to.
func (c *Client) Endpoint() string { return c.endpoint }

// --- On-call schedule overrides ---

// OnCallOverride is a temporary roster override of a schedule. The wire
// format is PascalCase (the handler serializes the model struct directly),
// while the create request is lowercase.
type OnCallOverride struct {
	UID          string  `json:"UID"`
	ScheduleUID  string  `json:"ScheduleUID"`
	UserUID      string  `json:"UserUID"`
	StartAt      string  `json:"StartAt"`
	EndAt        string  `json:"EndAt"`
	Reason       *string `json:"Reason"`
	CreatedByUID *string `json:"CreatedByUID"`
	CreatedAt    string  `json:"CreatedAt"`
}

// CreateOnCallOverride creates an override on a schedule.
func (c *Client) CreateOnCallOverride(ctx context.Context, scheduleUID string, body Payload) (*OnCallOverride, error) {
	var out OnCallOverride

	return &out, c.do(ctx, http.MethodPost,
		c.orgPath("on-call-schedules", scheduleUID, "overrides"), body, &out)
}

// ListOnCallOverrides lists the overrides of a schedule (there is no
// get-by-uid endpoint: reads find the override in this list).
func (c *Client) ListOnCallOverrides(ctx context.Context, scheduleUID string) ([]OnCallOverride, error) {
	var out listEnvelope[OnCallOverride]

	err := c.do(ctx, http.MethodGet,
		c.orgPath("on-call-schedules", scheduleUID, "overrides"), nil, &out)

	return out.Data, err
}

// DeleteOnCallOverride deletes an override (a hard delete).
func (c *Client) DeleteOnCallOverride(ctx context.Context, scheduleUID, overrideUID string) error {
	return c.do(ctx, http.MethodDelete,
		c.orgPath("on-call-schedules", scheduleUID, "overrides", overrideUID), nil, nil)
}

// OrgMember is one member of the organization. It exists so callers (the
// acceptance tests, future resources) can resolve a user uid.
type OrgMember struct {
	UID     string `json:"uid"`
	UserUID string `json:"userUid"`
	Email   string `json:"email"`
	Role    string `json:"role"`
}

// ListOrgMembers lists the members of the organization.
func (c *Client) ListOrgMembers(ctx context.Context) ([]OrgMember, error) {
	var out listEnvelope[OrgMember]

	err := c.do(ctx, http.MethodGet, c.orgPath("members"), nil, &out)

	return out.Data, err
}
