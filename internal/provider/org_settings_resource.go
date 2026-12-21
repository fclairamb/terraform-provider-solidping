package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*orgSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*orgSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*orgSettingsResource)(nil)
)

type orgSettingsResource struct {
	api *client.Client
}

type orgSettingsModel struct {
	ID                               types.String `tfsdk:"id"`
	RegistrationEmailPattern         types.String `tfsdk:"registration_email_pattern"`
	SessionMaxDurationSeconds        types.Int64  `tfsdk:"session_max_duration_seconds"`
	DefaultEscalationPolicyUID       types.String `tfsdk:"default_escalation_policy_uid"`
	TracerouteOnFailure              types.Bool   `tfsdk:"traceroute_on_failure"`
	AvailabilityExcludeMaintenance   types.Bool   `tfsdk:"availability_exclude_maintenance"`
	ReminderIntervalSeconds          types.Int64  `tfsdk:"reminder_interval_seconds"`
	StatusPageAllowedEmbedOrigins    types.Set    `tfsdk:"status_page_allowed_embed_origins"`
	RequireTwoFactor                 types.Bool   `tfsdk:"require_two_factor"`
	RequireTwoFactorEnforcedByServer types.Bool   `tfsdk:"require_two_factor_enforced_by_server"`
	MembersWithoutTwoFactor          types.Int64  `tfsdk:"members_without_two_factor"`
	InheritingCheckCount             types.Int64  `tfsdk:"inheriting_check_count"`
	AuditRetentionDays               types.Int64  `tfsdk:"audit_retention_days"`
	AuditRetentionEffectiveDays      types.Int64  `tfsdk:"audit_retention_effective_days"`
	AuditRetentionSource             types.String `tfsdk:"audit_retention_source"`
	AuditRetentionDefaultDays        types.Int64  `tfsdk:"audit_retention_default_days"`
	AuditRetentionMaxDays            types.Int64  `tfsdk:"audit_retention_max_days"`
}

func newOrgSettingsResource() resource.Resource { return &orgSettingsResource{} }

func (r *orgSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_org_settings"
}

func (r *orgSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The settings of the provider's organization. There is one per organization: " +
			"declare it once.\n\n" +
			"Creating the resource takes the settings over, destroying it only removes it from the state: " +
			"the settings keep their last value. An attribute left out of the configuration keeps the value " +
			"the server has, except `session_max_duration_seconds`, `default_escalation_policy_uid` and " +
			"`audit_retention_days`, which are cleared when left out. Org admins only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The organization slug.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registration_email_pattern": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Regular expression: a user who signs up with a matching email joins the " +
					"organization. `\"\"` turns it off.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"session_max_duration_seconds": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "Longest a session of a member lasts, in seconds. Omitted: the server " +
					"default.",
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"default_escalation_policy_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Escalation policy of the checks that have none of their own, through " +
					"their group or themselves. Omitted: those checks notify their channels only.",
			},
			"traceroute_on_failure": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Capture a traceroute when a network failure opens an incident, for the " +
					"checks whose `traceroute_on_failure` is `inherit`. Defaults to `true`.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"availability_exclude_maintenance": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Leave the results recorded during a maintenance window out of the " +
					"availability of the dashboard, the API, the badges and the uptime report. Status pages and " +
					"SLOs have their own setting. Defaults to `true`.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"reminder_interval_seconds": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Reminder interval of the checks that set none: `0` turns reminders off, " +
					"otherwise 900 to 86400 seconds. Defaults to `0`.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Validators: []validator.Int64{int64validator.Any(
					int64validator.OneOf(0), int64validator.Between(900, 86400))},
			},
			"status_page_allowed_embed_origins": schema.SetAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Origins allowed to embed the public status pages in a frame, such as " +
					"`https://intranet.acme.com` or `https://*.acme.com`. At most 20. Empty: only SolidPing itself.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.SizeAtMost(20)},
			},
			"require_two_factor": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Require a second factor (an authenticator app or a passkey) from every " +
					"member. Turning it on fails when the token's user has none, and emails the members who have " +
					"none. It cannot be turned off while the server enforces it.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"require_two_factor_enforced_by_server": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the server requires a second factor in every organization.",
			},
			"members_without_two_factor": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "How many members have no second factor.",
			},
			"inheriting_check_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "How many checks use `default_escalation_policy_uid`.",
			},
			"audit_retention_days": schema.Int64Attribute{
				Optional: true,
				MarkdownDescription: "How long the organization keeps its audit events, in days, beyond " +
					"the server window. Owners only. Must be above `audit_retention_default_days` and at " +
					"most `audit_retention_max_days`, so a server that keeps every event for ever or " +
					"allows no raise refuses it. Omitted: the server window applies. Lowering it makes " +
					"older events eligible at the server's next daily sweep, which cannot be undone.",
				Validators: []validator.Int64{int64validator.AtLeast(1)},
			},
			"audit_retention_effective_days": schema.Int64Attribute{
				Computed: true,
				MarkdownDescription: "The audit retention in force: `audit_retention_days` when the " +
					"organization raised it, else the server window.",
			},
			"audit_retention_source": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "`organization` when the organization raised the audit retention, " +
					"`server` when the server window applies.",
			},
			"audit_retention_default_days": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "The server window, in days: the lowest audit retention an owner may set.",
			},
			"audit_retention_max_days": schema.Int64Attribute{
				Computed: true,
				MarkdownDescription: "The highest audit retention an owner may set, in days. Equal to " +
					"`audit_retention_default_days` when nothing can be raised.",
			},
		},
	}
}

func (r *orgSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the PATCH body. The two-factor requirement is only sent when
// it changes: the server checks the caller's own second factor on each write.
// The audit retention is only sent when it is configured, or as zero when the
// attribute is removed after having been set: the server refuses the field
// from a non-owner, so an omitted attribute must leave it out entirely (not
// send zero on every write). The session duration is always sent: zero clears
// the override, as an empty policy UID clears theirs.
func (m *orgSettingsModel) payload(ctx context.Context, prior *orgSettingsModel, diags *diag.Diagnostics) client.Payload {
	body := client.Payload{
		"sessionMaxDurationSeconds":  int64(0),
		"defaultEscalationPolicyUid": stringOrEmpty(m.DefaultEscalationPolicyUID),
	}

	putInt(body, "sessionMaxDurationSeconds", m.SessionMaxDurationSeconds)
	putString(body, "registrationEmailPattern", m.RegistrationEmailPattern)
	putBool(body, "tracerouteOnFailure", m.TracerouteOnFailure)
	putBool(body, "availabilityExcludeMaintenance", m.AvailabilityExcludeMaintenance)
	putInt(body, "reminderIntervalSeconds", m.ReminderIntervalSeconds)
	putStringSet(ctx, body, "statusPageAllowedEmbedOrigins", m.StatusPageAllowedEmbedOrigins, diags)

	switch {
	case !m.AuditRetentionDays.IsNull() && !m.AuditRetentionDays.IsUnknown():
		body["auditRetentionDays"] = m.AuditRetentionDays.ValueInt64()
	case prior != nil && !prior.AuditRetentionDays.IsNull():
		body["auditRetentionDays"] = int64(0)
	}

	if !m.RequireTwoFactor.IsNull() && !m.RequireTwoFactor.IsUnknown() &&
		(prior == nil || !m.RequireTwoFactor.Equal(prior.RequireTwoFactor)) {
		body["requireTwoFactor"] = m.RequireTwoFactor.ValueBool()
	}

	return body
}

func (m *orgSettingsModel) apply(org string, settings *client.OrgSettings, diags *diag.Diagnostics) {
	m.ID = types.StringValue(org)
	m.RegistrationEmailPattern = types.StringValue(settings.RegistrationEmailPattern)
	m.SessionMaxDurationSeconds = types.Int64PointerValue(settings.SessionMaxDurationSeconds)
	m.DefaultEscalationPolicyUID = types.StringPointerValue(settings.DefaultEscalationPolicyUID)

	if settings.DefaultEscalationPolicyUID != nil && *settings.DefaultEscalationPolicyUID == "" {
		m.DefaultEscalationPolicyUID = types.StringNull()
	}

	m.TracerouteOnFailure = types.BoolValue(settings.TracerouteOnFailure)
	m.AvailabilityExcludeMaintenance = types.BoolValue(settings.AvailabilityExcludeMaintenance)
	m.ReminderIntervalSeconds = types.Int64Value(settings.ReminderIntervalSeconds)
	m.RequireTwoFactor = types.BoolValue(settings.RequireTwoFactor)
	m.RequireTwoFactorEnforcedByServer = types.BoolValue(settings.RequireTwoFactorEnforcedByServer)
	m.MembersWithoutTwoFactor = types.Int64Value(settings.MembersWithoutTwoFactor)
	m.InheritingCheckCount = types.Int64Value(settings.InheritingCheckCount)
	m.AuditRetentionEffectiveDays = types.Int64Value(settings.AuditRetentionDays)
	m.AuditRetentionSource = types.StringValue(settings.AuditRetentionSource)
	m.AuditRetentionDefaultDays = types.Int64Value(settings.AuditRetentionDefaultDays)
	m.AuditRetentionMaxDays = types.Int64Value(settings.AuditRetentionMaxDays)
	if settings.AuditRetentionSource == "organization" {
		m.AuditRetentionDays = types.Int64Value(settings.AuditRetentionDays)
	} else {
		m.AuditRetentionDays = types.Int64Null()
	}

	origins := settings.StatusPageAllowedEmbedOrigins
	if origins == nil {
		origins = []string{}
	}

	set, d := types.SetValueFrom(context.Background(), types.StringType, origins)
	diags.Append(d...)
	m.StatusPageAllowedEmbedOrigins = set
}

func (r *orgSettingsResource) write(
	ctx context.Context, plan *orgSettingsModel, prior *orgSettingsModel, action string, diags *diag.Diagnostics,
) {
	body := plan.payload(ctx, prior, diags)
	if diags.HasError() {
		return
	}

	settings, err := r.api.UpdateOrgSettings(ctx, body)
	if err != nil {
		addAPIError(diags, action, err)

		return
	}

	plan.apply(r.api.Org(), settings, diags)
}

func (r *orgSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan orgSettingsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.api.GetOrgSettings(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the organization settings", err)

		return
	}

	var prior orgSettingsModel

	prior.apply(r.api.Org(), current, &resp.Diagnostics)
	r.write(ctx, &plan, &prior, "update the organization settings", &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state orgSettingsModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	settings, err := r.api.GetOrgSettings(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the organization settings", err)

		return
	}

	state.apply(r.api.Org(), settings, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *orgSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state orgSettingsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &plan, &state, "update the organization settings", &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the settings: an organization always has some.
func (r *orgSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState accepts the organization slug, which must be the provider's.
func (r *orgSettingsResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if !checkImportOrg(r.api, req.ID, &resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
