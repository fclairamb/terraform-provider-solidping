package client

import (
	"context"
	"encoding/json"
	"net/http"
)

// Payload is a JSON request body. Maps (rather than structs) let callers send
// an explicit `null`, which several PATCH endpoints read as "clear this field".
type Payload map[string]any

// Check is a monitoring check.
type Check struct {
	UID                 string            `json:"uid"`
	Name                string            `json:"name"`
	Slug                string            `json:"slug"`
	Description         *string           `json:"description"`
	Type                string            `json:"type"`
	Config              map[string]any    `json:"config"`
	ConfigPrivateKeys   []string          `json:"configPrivateKeys"`
	Enabled             bool              `json:"enabled"`
	Period              string            `json:"period"`
	Regions             []string          `json:"regions"`
	Placement           string            `json:"placement"`
	RegionCount         *int64            `json:"regionCount"`
	Labels              map[string]string `json:"labels"`
	CheckGroupUID       *string           `json:"checkGroupUid"`
	EscalationPolicyUID *string           `json:"escalationPolicyUid"`
	Status              string            `json:"status"`

	DegradedEnabled         bool            `json:"degradedEnabled"`
	DegradedFailures        int64           `json:"degradedFailures"`
	DegradedFailuresWindow  int64           `json:"degradedFailuresWindow"`
	DegradedSlow            int64           `json:"degradedSlow"`
	DegradedSlowWindow      int64           `json:"degradedSlowWindow"`
	SlowThresholdMs         int64           `json:"slowThresholdMs"`
	FailQuorum              json.RawMessage `json:"failQuorum"`
	FlapBackoffFactor       int64           `json:"flapBackoffFactor"`
	FlappingWindowSeconds   int64           `json:"flappingWindowSeconds"`
	MaxRecoveryMultiplier   int64           `json:"maxRecoveryMultiplier"`
	RegionPool              []string        `json:"regionPool"`
	RegionSpread            *string         `json:"regionSpread"`
	ReminderIntervalSeconds *int64          `json:"reminderIntervalSeconds"`
	TracerouteOnFailure     string          `json:"tracerouteOnFailure"`
}

// CreateCheck creates a check.
func (c *Client) CreateCheck(ctx context.Context, body Payload) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodPost, c.orgPath("checks"), body, &out)
}

// GetCheck reads a check by uid or slug.
func (c *Client) GetCheck(ctx context.Context, uidOrSlug string) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodGet, c.orgPath("checks", uidOrSlug), nil, &out)
}

// UpdateCheck patches a check.
func (c *Client) UpdateCheck(ctx context.Context, uid string, body Payload) (*Check, error) {
	var out Check

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("checks", uid), body, &out)
}

// DeleteCheck deletes a check.
func (c *Client) DeleteCheck(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("checks", uid), nil, nil)
}

// DependencyCheckRef is the parentCheck/childCheck object of a dependency edge.
type DependencyCheckRef struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// Dependency is one edge between two checks (child -> parent, "depends on").
type Dependency struct {
	UID         string             `json:"uid"`
	ParentCheck DependencyCheckRef `json:"parentCheck"`
	Kind        string             `json:"kind"`
	Description string             `json:"description"`
}

// DependencyWarning is an advisory the API attaches to a dependency (e.g. the
// confirmation margin of a hard dependency is too short).
type DependencyWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ListCheckDependencies returns the child's outgoing edges (dependsOn) and any
// advisory warnings the API attached to them. The dependedOnBy half of the
// response is intentionally ignored.
func (c *Client) ListCheckDependencies(ctx context.Context, childUIDOrSlug string) ([]Dependency, []DependencyWarning, error) {
	var out struct {
		Data struct {
			DependsOn []Dependency        `json:"dependsOn"`
			Warnings  []DependencyWarning `json:"warnings"`
		} `json:"data"`
	}

	err := c.do(ctx, http.MethodGet,
		c.orgPath("checks", childUIDOrSlug, "dependencies"), nil, &out)

	return out.Data.DependsOn, out.Data.Warnings, err
}

// CreateCheckDependency adds a dependency edge. parentCheckUid accepts a uid or a slug.
func (c *Client) CreateCheckDependency(ctx context.Context, childUIDOrSlug string, body Payload) (*Dependency, error) {
	var out Dependency

	return &out, c.do(ctx, http.MethodPost,
		c.orgPath("checks", childUIDOrSlug, "dependencies"), body, &out)
}

// UpdateCheckDependency patches kind/description of an edge. description omitted = unchanged,
// "" = clear.
func (c *Client) UpdateCheckDependency(ctx context.Context, childUIDOrSlug, edgeUID string, body Payload) (*Dependency, error) {
	var out Dependency

	return &out, c.do(ctx, http.MethodPatch,
		c.orgPath("checks", childUIDOrSlug, "dependencies", edgeUID), body, &out)
}

// DeleteCheckDependency removes a dependency edge.
func (c *Client) DeleteCheckDependency(ctx context.Context, childUIDOrSlug, edgeUID string) error {
	return c.do(ctx, http.MethodDelete,
		c.orgPath("checks", childUIDOrSlug, "dependencies", edgeUID), nil, nil)
}

// Channel is a notification channel.
type Channel struct {
	UID                 string         `json:"uid"`
	Type                string         `json:"type"`
	Name                string         `json:"name"`
	Slug                string         `json:"slug"`
	Enabled             bool           `json:"enabled"`
	IsDefault           bool           `json:"isDefault"`
	Settings            map[string]any `json:"settings"`
	SettingsPrivateKeys []string       `json:"settingsPrivateKeys"`
}

// CreateChannel creates a channel.
func (c *Client) CreateChannel(ctx context.Context, body Payload) (*Channel, error) {
	var out Channel

	return &out, c.do(ctx, http.MethodPost, c.orgPath("channels"), body, &out)
}

// GetChannel reads a channel by uid (settings included).
func (c *Client) GetChannel(ctx context.Context, uid string) (*Channel, error) {
	var out Channel

	return &out, c.do(ctx, http.MethodGet, c.orgPath("channels", uid), nil, &out)
}

// ListChannels lists the channels of the organization (settings omitted).
func (c *Client) ListChannels(ctx context.Context) ([]Channel, error) {
	var out listEnvelope[Channel]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("channels"), nil, &out)
}

// UpdateChannel patches a channel.
func (c *Client) UpdateChannel(ctx context.Context, uid string, body Payload) (*Channel, error) {
	var out Channel

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("channels", uid), body, &out)
}

// DeleteChannel deletes a channel.
func (c *Client) DeleteChannel(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("channels", uid), nil, nil)
}

// StatusPageSettings holds the settings sections the provider manages. Other
// server-stored keys (branding, theme, availability) are deliberately absent so
// a write never round-trips them.
type StatusPageSettings struct {
	Subscriptions *SubscriptionsSettings `json:"subscriptions,omitempty"`
	Availability  *AvailabilitySettings  `json:"availability,omitempty"`
	Theme         map[string]any         `json:"theme,omitempty"`
}

// AvailabilitySettings are the thresholds of the availability bars; a nil
// value uses the platform default.
type AvailabilitySettings struct {
	ThresholdUp        *float64 `json:"thresholdUp,omitempty"`
	ThresholdDegraded  *float64 `json:"thresholdDegraded,omitempty"`
	ExcludeMaintenance *bool    `json:"excludeMaintenance,omitempty"`
}

// SubscriptionsSettings is the page's visitor-subscription widget (email and
// RSS/Atom). The widget is shown by default: a nil section and Hidden=false
// both mean "shown"; only Hidden=true removes it.
type SubscriptionsSettings struct {
	Hidden bool `json:"hidden,omitempty"`
}

// StatusPage is the header of a status page (sections are separate).
type StatusPage struct {
	UID                     string             `json:"uid"`
	Name                    string             `json:"name"`
	Slug                    string             `json:"slug"`
	Description             string             `json:"description"`
	Visibility              string             `json:"visibility"`
	HasPassword             bool               `json:"hasPassword"`
	HideBranding            bool               `json:"hideBranding"`
	IsDefault               bool               `json:"isDefault"`
	Enabled                 bool               `json:"enabled"`
	ShowAvailability        bool               `json:"showAvailability"`
	ShowResponseTime        bool               `json:"showResponseTime"`
	HistoryPeriod           string             `json:"historyPeriod"`
	Language                string             `json:"language"`
	AutoPublish             bool               `json:"autoPublish"`
	AutoPublishDelaySeconds int64              `json:"autoPublishDelaySeconds"`
	PublishDegraded         bool               `json:"publishDegraded"`
	AutoResolve             string             `json:"autoResolve"`
	CustomCSS               *string            `json:"customCss"`
	CustomDomain            *string            `json:"customDomain"`
	RefreshIntervalSeconds  int64              `json:"refreshIntervalSeconds"`
	MaintenancePastDays     int64              `json:"maintenancePastDays"`
	MaintenanceUpcomingDays int64              `json:"maintenanceUpcomingDays"`
	Settings                StatusPageSettings `json:"settings"`
}

// CreateStatusPage creates a status page.
func (c *Client) CreateStatusPage(ctx context.Context, body Payload) (*StatusPage, error) {
	var out StatusPage

	return &out, c.do(ctx, http.MethodPost, c.orgPath("status-pages"), body, &out)
}

// GetStatusPage reads a status page by uid or slug.
func (c *Client) GetStatusPage(ctx context.Context, uidOrSlug string) (*StatusPage, error) {
	var out StatusPage

	return &out, c.do(ctx, http.MethodGet, c.orgPath("status-pages", uidOrSlug), nil, &out)
}

// UpdateStatusPage patches a status page.
func (c *Client) UpdateStatusPage(ctx context.Context, uid string, body Payload) (*StatusPage, error) {
	var out StatusPage

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("status-pages", uid), body, &out)
}

// DeleteStatusPage deletes a status page.
func (c *Client) DeleteStatusPage(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("status-pages", uid), nil, nil)
}

// StatusPageSubscriber is a subscriber of a status page: an email address
// (public double opt-in) or an operator-registered webhook/Slack endpoint. The
// `Endpoint` of an endpoint subscriber is a MASKED hint: the real URL is stored
// encrypted and never returned.
type StatusPageSubscriber struct {
	UID          string  `json:"uid"`
	Email        *string `json:"email"`
	Channel      string  `json:"channel"`
	Endpoint     string  `json:"endpoint"`
	FailureCount int64   `json:"failureCount"`
	Disabled     bool    `json:"disabled"`
	Scope        string  `json:"scope"`
	IncidentUID  string  `json:"incidentUid"`
	Confirmed    bool    `json:"confirmed"`
	CreatedAt    string  `json:"createdAt"`
}

// StatusPageEndpointSubscriber is the response of an endpoint-subscription
// create: the signing secret is echoed exactly once, here.
type StatusPageEndpointSubscriber struct {
	StatusPageSubscriber
	SigningSecret string `json:"signingSecret"`
}

// ListStatusPageSubscribers lists the subscribers of a status page.
func (c *Client) ListStatusPageSubscribers(ctx context.Context, pageUID string) ([]StatusPageSubscriber, error) {
	var out listEnvelope[StatusPageSubscriber]

	path := c.orgPath("status-pages", pageUID, "subscribers")

	return out.Data, c.do(ctx, http.MethodGet, path, nil, &out)
}

// CreateStatusPageEndpointSubscriber registers a webhook or Slack delivery for
// a status page.
func (c *Client) CreateStatusPageEndpointSubscriber(
	ctx context.Context, pageUID string, body Payload,
) (*StatusPageEndpointSubscriber, error) {
	var out struct {
		Data StatusPageEndpointSubscriber `json:"data"`
	}

	path := c.orgPath("status-pages", pageUID, "subscribers", "endpoints")

	return &out.Data, c.do(ctx, http.MethodPost, path, body, &out)
}

// DeleteStatusPageSubscriber removes a subscriber from a status page.
func (c *Client) DeleteStatusPageSubscriber(ctx context.Context, pageUID, uid string) error {
	path := c.orgPath("status-pages", pageUID, "subscribers", uid)

	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// SectionSelector is the dynamic-membership rule of a section.
type SectionSelector struct {
	All           bool              `json:"all,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	CheckGroupUID string            `json:"checkGroupUid,omitempty"`
}

// StatusPageSection is a section of a status page.
type StatusPageSection struct {
	UID      string           `json:"uid"`
	Name     string           `json:"name"`
	Slug     string           `json:"slug"`
	Position int64            `json:"position"`
	Selector *SectionSelector `json:"selector"`
	Settings SectionSettings  `json:"settings"`
}

// SectionSettings are the display settings of a status page section.
type SectionSettings struct {
	Columns            int64 `json:"columns"`
	CollapsedByDefault bool  `json:"collapsedByDefault"`
}

// ListStatusPageSections lists the sections of a page.
func (c *Client) ListStatusPageSections(ctx context.Context, pageUID string) ([]StatusPageSection, error) {
	var out listEnvelope[StatusPageSection]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("status-pages", pageUID, "sections"), nil, &out)
}

// CreateStatusPageSection creates a section.
func (c *Client) CreateStatusPageSection(ctx context.Context, pageUID string, body Payload) (*StatusPageSection, error) {
	var out StatusPageSection

	return &out, c.do(ctx, http.MethodPost, c.orgPath("status-pages", pageUID, "sections"), body, &out)
}

// GetStatusPageSection reads a section.
func (c *Client) GetStatusPageSection(ctx context.Context, pageUID, uid string) (*StatusPageSection, error) {
	var out StatusPageSection

	return &out, c.do(ctx, http.MethodGet, c.orgPath("status-pages", pageUID, "sections", uid), nil, &out)
}

// UpdateStatusPageSection patches a section.
func (c *Client) UpdateStatusPageSection(
	ctx context.Context, pageUID, uid string, body Payload,
) (*StatusPageSection, error) {
	var out StatusPageSection

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("status-pages", pageUID, "sections", uid), body, &out)
}

// DeleteStatusPageSection deletes a section.
func (c *Client) DeleteStatusPageSection(ctx context.Context, pageUID, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("status-pages", pageUID, "sections", uid), nil, nil)
}

// StatusPageResource is one component shown in a section.
type StatusPageResource struct {
	UID               string `json:"uid"`
	CheckUID          string `json:"checkUid"`
	CheckGroupUID     string `json:"checkGroupUid"`
	PublicName        string `json:"publicName"`
	Explanation       string `json:"explanation"`
	AutoPublish       *bool  `json:"autoPublish"`
	ManagedBySelector bool   `json:"managedBySelector"`
	Position          int64  `json:"position"`
}

// ListStatusPageResources lists the resources of a section.
func (c *Client) ListStatusPageResources(ctx context.Context, pageUID, sectionUID string) ([]StatusPageResource, error) {
	var out listEnvelope[StatusPageResource]

	path := c.orgPath("status-pages", pageUID, "sections", sectionUID, "resources")

	return out.Data, c.do(ctx, http.MethodGet, path, nil, &out)
}

// CreateStatusPageResource adds a resource to a section.
func (c *Client) CreateStatusPageResource(
	ctx context.Context, pageUID, sectionUID string, body Payload,
) (*StatusPageResource, error) {
	var out StatusPageResource

	path := c.orgPath("status-pages", pageUID, "sections", sectionUID, "resources")

	return &out, c.do(ctx, http.MethodPost, path, body, &out)
}

// UpdateStatusPageResource patches a resource of a section.
func (c *Client) UpdateStatusPageResource(ctx context.Context, pageUID, sectionUID, uid string, body Payload) error {
	path := c.orgPath("status-pages", pageUID, "sections", sectionUID, "resources", uid)

	return c.do(ctx, http.MethodPatch, path, body, nil)
}

// DeleteStatusPageResource removes a resource from a section.
func (c *Client) DeleteStatusPageResource(ctx context.Context, pageUID, sectionUID, uid string) error {
	path := c.orgPath("status-pages", pageUID, "sections", sectionUID, "resources", uid)

	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// ReorderStatusPageResources sets the order of the resources of a section.
func (c *Client) ReorderStatusPageResources(ctx context.Context, pageUID, sectionUID string, uids []string) error {
	path := c.orgPath("status-pages", pageUID, "sections", sectionUID, "resources", "reorder")

	return c.do(ctx, http.MethodPost, path, Payload{"uids": uids}, nil)
}

// MaintenanceWindow is a planned maintenance.
type MaintenanceWindow struct {
	UID           string `json:"uid"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	StartAt       string `json:"startAt"`
	EndAt         string `json:"endAt"`
	Recurrence    string `json:"recurrence"`
	RecurrenceEnd string `json:"recurrenceEnd"`

	StatusPageUIDs    []string `json:"statusPageUids"`
	NotifySubscribers bool     `json:"notifySubscribers"`
}

// MaintenanceWindowCheck links a window to a check or a check group.
type MaintenanceWindowCheck struct {
	UID           string `json:"uid"`
	CheckUID      string `json:"checkUid"`
	CheckGroupUID string `json:"checkGroupUid"`
}

// CreateMaintenanceWindow creates a maintenance window.
func (c *Client) CreateMaintenanceWindow(ctx context.Context, body Payload) (*MaintenanceWindow, error) {
	var out MaintenanceWindow

	return &out, c.do(ctx, http.MethodPost, c.orgPath("maintenance-windows"), body, &out)
}

// GetMaintenanceWindow reads a maintenance window.
func (c *Client) GetMaintenanceWindow(ctx context.Context, uid string) (*MaintenanceWindow, error) {
	var out MaintenanceWindow

	return &out, c.do(ctx, http.MethodGet, c.orgPath("maintenance-windows", uid), nil, &out)
}

// UpdateMaintenanceWindow patches a maintenance window.
func (c *Client) UpdateMaintenanceWindow(ctx context.Context, uid string, body Payload) (*MaintenanceWindow, error) {
	var out MaintenanceWindow

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("maintenance-windows", uid), body, &out)
}

// DeleteMaintenanceWindow deletes a maintenance window.
func (c *Client) DeleteMaintenanceWindow(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("maintenance-windows", uid), nil, nil)
}

// ListMaintenanceWindowChecks lists the checks and check groups of a window.
func (c *Client) ListMaintenanceWindowChecks(ctx context.Context, uid string) ([]MaintenanceWindowCheck, error) {
	var out listEnvelope[MaintenanceWindowCheck]

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("maintenance-windows", uid, "checks"), nil, &out)
}

// SetMaintenanceWindowChecks replaces the checks and check groups of a window.
func (c *Client) SetMaintenanceWindowChecks(ctx context.Context, uid string, checkUIDs, groupUIDs []string) error {
	body := Payload{"checkUids": checkUIDs, "checkGroupUids": groupUIDs}

	return c.do(ctx, http.MethodPut, c.orgPath("maintenance-windows", uid, "checks"), body, nil)
}

// CheckGroup groups checks.
type CheckGroup struct {
	UID                 string           `json:"uid"`
	Name                string           `json:"name"`
	Slug                string           `json:"slug"`
	Description         *string          `json:"description"`
	SortOrder           int64            `json:"sortOrder"`
	CheckCount          int64            `json:"checkCount"`
	Status              string           `json:"status"`
	MemberStatusCounts  map[string]int64 `json:"memberStatusCounts"`
	EscalationPolicyUID *string          `json:"escalationPolicyUid"`
	ParentUID           *string          `json:"parentUid"`
}

// CreateCheckGroup creates a check group.
func (c *Client) CreateCheckGroup(ctx context.Context, body Payload) (*CheckGroup, error) {
	var out CheckGroup

	return &out, c.do(ctx, http.MethodPost, c.orgPath("check-groups"), body, &out)
}

// GetCheckGroup reads a check group by uid or slug.
func (c *Client) GetCheckGroup(ctx context.Context, uidOrSlug string) (*CheckGroup, error) {
	var out CheckGroup

	return &out, c.do(ctx, http.MethodGet, c.orgPath("check-groups", uidOrSlug), nil, &out)
}

// UpdateCheckGroup patches a check group.
func (c *Client) UpdateCheckGroup(ctx context.Context, uid string, body Payload) (*CheckGroup, error) {
	var out CheckGroup

	return &out, c.do(ctx, http.MethodPatch, c.orgPath("check-groups", uid), body, &out)
}

// DeleteCheckGroup deletes a check group.
func (c *Client) DeleteCheckGroup(ctx context.Context, uid string) error {
	return c.do(ctx, http.MethodDelete, c.orgPath("check-groups", uid), nil, nil)
}

// Region is a region checks can run from.
type Region struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

// ListRegions lists the regions available to the organization.
func (c *Client) ListRegions(ctx context.Context) ([]Region, error) {
	var out struct {
		Data []Region `json:"data"`
	}

	return out.Data, c.do(ctx, http.MethodGet, c.orgPath("regions"), nil, &out)
}
