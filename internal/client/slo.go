package client

import (
	"context"
	"net/http"
)

// SLO is a service level objective, scoped to one check or one check group.
type SLO struct {
	UID                string  `json:"uid"`
	Name               string  `json:"name"`
	Slug               string  `json:"slug"`
	CheckUID           *string `json:"checkUid"`
	CheckGroupUID      *string `json:"checkGroupUid"`
	CheckName          string  `json:"checkName"`
	CheckGroupName     string  `json:"checkGroupName"`
	TargetPct          float64 `json:"targetPct"`
	Timezone           string  `json:"timezone"`
	ExcludeMaintenance bool    `json:"excludeMaintenance"`
	Enabled            bool    `json:"enabled"`
	Burning            bool    `json:"burning"`
	CreatedAt          string  `json:"createdAt"`
	UpdatedAt          string  `json:"updatedAt"`
}

// SLOAlertPolicy is one of the two burn-rate alert policies every SLO owns.
// The policies are built-in (fast/slow): they are created with the SLO, can
// only be patched and can never be deleted.
type SLOAlertPolicy struct {
	UID                string  `json:"uid"`
	SLOUID             string  `json:"sloUid"`
	Kind               string  `json:"kind"`
	Enabled            bool    `json:"enabled"`
	LongWindowSeconds  int64   `json:"longWindowSeconds"`
	ShortWindowSeconds int64   `json:"shortWindowSeconds"`
	Threshold          float64 `json:"threshold"`
	Severity           string  `json:"severity"`
	MinSamples         int64   `json:"minSamples"`
}

// CreateSLO creates an SLO.
func (c *Client) CreateSLO(ctx context.Context, body Payload) (*SLO, error) {
	var out SLO

	return &out, c.do(ctx, http.MethodPost, c.orgPath("slos"), body, &out)
}

// GetSLO reads an SLO by uid or slug.
func (c *Client) GetSLO(ctx context.Context, uidOrSlug string) (*SLO, error) {
	var out SLO

	return &out, c.do(ctx, http.MethodGet, c.orgPath("slos", uidOrSlug), nil, &out)
}

// UpdateSLO patches an SLO. Sending one of checkUid/checkGroupUid switches
// the scope: the server writes the sent column and clears the other.
func (c *Client) UpdateSLO(ctx context.Context, uid string, body Payload) (*SLO, error) {
	var out SLO

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("slos", uid), body, &out)
}

// DeleteSLO deletes an SLO.
func (c *Client) DeleteSLO(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("slos", uid), nil, nil)
}

// ListSLOAlertPolicies lists the two burn-rate policies of an SLO. Reading
// them materializes any missing policy server-side.
func (c *Client) ListSLOAlertPolicies(ctx context.Context, sloUID string) ([]SLOAlertPolicy, error) {
	var out listEnvelope[SLOAlertPolicy]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("slos", sloUID, "alert-policies"), nil, &out)
}

// UpdateSLOAlertPolicy patches one burn-rate policy. Omitted fields keep
// their value.
func (c *Client) UpdateSLOAlertPolicy(
	ctx context.Context, sloUID, policyUID string, body Payload,
) (*SLOAlertPolicy, error) {
	var out SLOAlertPolicy

	return &out, c.do(ctx, http.MethodPatch,
		c.orgPath("slos", sloUID, "alert-policies", policyUID), body, &out)
}

// ReportSchedule is a recurring availability report.
type ReportSchedule struct {
	UID             string   `json:"uid"`
	Name            string   `json:"name"`
	Frequency       string   `json:"frequency"`
	Timezone        string   `json:"timezone"`
	Recipients      []string `json:"recipients"`
	CheckUIDs       []string `json:"checkUids"`
	CheckGroupUIDs  []string `json:"checkGroupUids"`
	IncludeSlos     bool     `json:"includeSlos"`
	Enabled         bool     `json:"enabled"`
	LastPeriodStart string   `json:"lastPeriodStart"`
	LastRunAt       string   `json:"lastRunAt"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
}

// CreateReportSchedule creates a report schedule.
func (c *Client) CreateReportSchedule(ctx context.Context, body Payload) (*ReportSchedule, error) {
	var out ReportSchedule

	return &out, c.do(ctx, http.MethodPost, c.orgPath("report-schedules"), body, &out)
}

// GetReportSchedule reads a report schedule.
func (c *Client) GetReportSchedule(ctx context.Context, uid string) (*ReportSchedule, error) {
	var out ReportSchedule

	return &out, c.do(ctx, http.MethodGet, c.orgPath("report-schedules", uid), nil, &out)
}

// UpdateReportSchedule patches a report schedule. Sending `[]` for
// recipients/checkUids/checkGroupUids clears the list.
func (c *Client) UpdateReportSchedule(ctx context.Context, uid string, body Payload) (*ReportSchedule, error) {
	var out ReportSchedule

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("report-schedules", uid), body, &out)
}

// DeleteReportSchedule deletes a report schedule.
func (c *Client) DeleteReportSchedule(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("report-schedules", uid), nil, nil)
}
