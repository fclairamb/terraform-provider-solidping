package client

import (
	"context"
	"net/http"
)

// OrgSettings are the organization-wide settings. The session duration and
// the default escalation policy are omitted when unset. The audit log
// retention comes with the window it is measured against (Source, DefaultDays
// and MaxDays).
type OrgSettings struct {
	RegistrationEmailPattern         string   `json:"registrationEmailPattern"`
	SessionMaxDurationSeconds        *int64   `json:"sessionMaxDurationSeconds"`
	DefaultEscalationPolicyUID       *string  `json:"defaultEscalationPolicyUid"`
	InheritingCheckCount             int64    `json:"inheritingCheckCount"`
	TracerouteOnFailure              bool     `json:"tracerouteOnFailure"`
	AvailabilityExcludeMaintenance   bool     `json:"availabilityExcludeMaintenance"`
	ReminderIntervalSeconds          int64    `json:"reminderIntervalSeconds"`
	StatusPageAllowedEmbedOrigins    []string `json:"statusPageAllowedEmbedOrigins"`
	RequireTwoFactor                 bool     `json:"requireTwoFactor"`
	RequireTwoFactorEnforcedByServer bool     `json:"requireTwoFactorEnforcedByServer"`
	MembersWithoutTwoFactor          int64    `json:"membersWithoutTwoFactor"`
	AuditRetentionDays               int64    `json:"auditRetentionDays"`
	AuditRetentionSource             string   `json:"auditRetentionSource"`
	AuditRetentionDefaultDays        int64    `json:"auditRetentionDefaultDays"`
	AuditRetentionMaxDays            int64    `json:"auditRetentionMaxDays"`
}

// GetOrgSettings reads the organization settings.
func (c *Client) GetOrgSettings(ctx context.Context) (*OrgSettings, error) {
	var out OrgSettings

	return &out, c.do(ctx, http.MethodGet, c.orgPath("settings"), nil, &out)
}

// UpdateOrgSettings patches the organization settings. Omitted fields are
// unchanged; an empty pattern, a zero session duration, an empty policy UID
// and a zero audit retention clear their setting.
func (c *Client) UpdateOrgSettings(ctx context.Context, body Payload) (*OrgSettings, error) {
	var out OrgSettings

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("settings"), body, &out)
}

// OrgDefaultRegions are the regions a check created without regions runs
// from: Regions when set, else Inherited.
type OrgDefaultRegions struct {
	Regions   []string `json:"regions"`
	Inherited []string `json:"inherited"`
}

// GetOrgDefaultRegions reads the organization's default regions.
func (c *Client) GetOrgDefaultRegions(ctx context.Context) (*OrgDefaultRegions, error) {
	var out OrgDefaultRegions

	return &out, c.do(ctx, http.MethodGet, c.orgPath("regions", "defaults"), nil, &out)
}

// SetOrgDefaultRegions replaces the default regions. An empty list puts the
// organization back on the inherited default.
func (c *Client) SetOrgDefaultRegions(ctx context.Context, regions []string) (*OrgDefaultRegions, error) {
	var out OrgDefaultRegions

	if regions == nil {
		regions = []string{}
	}

	return &out, c.do(ctx, http.MethodPut, c.orgPath("regions", "defaults"), Payload{"regions": regions}, &out)
}
