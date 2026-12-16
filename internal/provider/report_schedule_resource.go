package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*reportScheduleResource)(nil)
	_ resource.ResourceWithConfigure   = (*reportScheduleResource)(nil)
	_ resource.ResourceWithImportState = (*reportScheduleResource)(nil)
)

// emailRegexp is a permissive address shape; the server validates the
// recipient with mail.ParseAddress.
var emailRegexp = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

type reportScheduleResource struct {
	api *client.Client
}

type reportScheduleModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Frequency       types.String `tfsdk:"frequency"`
	Timezone        types.String `tfsdk:"timezone"`
	Recipients      types.Set    `tfsdk:"recipients"`
	CheckUIDs       types.Set    `tfsdk:"check_uids"`
	CheckGroupUIDs  types.Set    `tfsdk:"check_group_uids"`
	IncludeSlos     types.Bool   `tfsdk:"include_slos"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	LastRunAt       types.String `tfsdk:"last_run_at"`
	LastPeriodStart types.String `tfsdk:"last_period_start"`
}

func newReportScheduleResource() resource.Resource { return &reportScheduleResource{} }

func (r *reportScheduleResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_report_schedule"
}

func (r *reportScheduleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A recurring availability report, sent by email to a list of recipients and covering " +
			"the checks, check groups (and optionally SLOs) you list.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the report schedule.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name.",
			},
			"frequency": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "How often the report is sent: `weekly` or `monthly`. Defaults to `monthly`.",
				Validators:          []validator.String{stringvalidator.OneOf("weekly", "monthly")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"timezone": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "IANA timezone the schedule runs in. Defaults to `UTC`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"recipients": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				MarkdownDescription: "Email addresses the report is sent to (at most 50). Set — even to `[]` — to " +
					"reconcile the list exactly; omitting the attribute leaves it untouched. The addresses are " +
					"sensitive: they are personal data.",
				Validators: []validator.Set{
					setvalidator.SizeAtMost(50),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(
						emailRegexp, "must be an email address")),
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"check_uids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "UIDs of the checks covered by the report. Set — even to `[]` — to reconcile " +
					"the list exactly; omitting the attribute leaves it untouched.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"check_group_uids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "UIDs of the check groups covered by the report. Set — even to `[]` — to " +
					"reconcile the list exactly; omitting the attribute leaves it untouched.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"include_slos": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Include the SLOs of the covered checks and groups in the report. Defaults to true.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the report is sent. Defaults to true.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"last_run_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Time of the last run (RFC 3339), empty before the first run.",
			},
			"last_period_start": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Start of the period the last run covered (RFC 3339), empty before the first run.",
			},
		},
	}
}

func (r *reportScheduleResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the create/update body. The three sets are sent whenever
// they are known: an empty set writes `[]`, which the API reads as "clear".
func (r *reportScheduleResource) payload(
	ctx context.Context, plan *reportScheduleModel, diags *diag.Diagnostics,
) client.Payload {
	body := client.Payload{}

	putString(body, "name", plan.Name)
	putString(body, "frequency", plan.Frequency)
	putString(body, "timezone", plan.Timezone)
	putBool(body, "includeSlos", plan.IncludeSlos)
	putBool(body, "enabled", plan.Enabled)

	putStringSet(ctx, body, "recipients", plan.Recipients, diags)
	putStringSet(ctx, body, "checkUids", plan.CheckUIDs, diags)
	putStringSet(ctx, body, "checkGroupUids", plan.CheckGroupUIDs, diags)

	return body
}

// apply copies the server answer into the model.
func (m *reportScheduleModel) apply(
	ctx context.Context, rs *client.ReportSchedule, diags *diag.Diagnostics,
) {
	m.ID = types.StringValue(rs.UID)
	m.Name = types.StringValue(rs.Name)
	m.Frequency = types.StringValue(rs.Frequency)
	m.Timezone = types.StringValue(rs.Timezone)
	m.IncludeSlos = types.BoolValue(rs.IncludeSlos)
	m.Enabled = types.BoolValue(rs.Enabled)

	if rs.LastRunAt == "" {
		m.LastRunAt = types.StringNull()
	} else {
		m.LastRunAt = types.StringValue(rs.LastRunAt)
	}

	if rs.LastPeriodStart == "" {
		m.LastPeriodStart = types.StringNull()
	} else {
		m.LastPeriodStart = types.StringValue(rs.LastPeriodStart)
	}

	m.Recipients = stringSetOrNull(ctx, rs.Recipients, m.Recipients, diags)
	m.CheckUIDs = stringSetOrNull(ctx, rs.CheckUIDs, m.CheckUIDs, diags)
	m.CheckGroupUIDs = stringSetOrNull(ctx, rs.CheckGroupUIDs, m.CheckGroupUIDs, diags)
}

// stringSetOrNull maps an API string list to a state set. An empty answer
// keeps the prior set only when it was already null (or still unknown);
// otherwise the list was cleared out of band and the empty set is reported as
// drift.
func stringSetOrNull(
	ctx context.Context, server []string, prior types.Set, diags *diag.Diagnostics,
) types.Set {
	if len(server) == 0 {
		if prior.IsNull() || prior.IsUnknown() {
			return types.SetNull(types.StringType)
		}

		set, d := types.SetValue(types.StringType, []attr.Value{})
		diags.Append(d...)

		if diags.HasError() {
			return prior
		}

		return set
	}

	set, d := types.SetValueFrom(ctx, types.StringType, server)
	diags.Append(d...)

	if diags.HasError() {
		return prior
	}

	return set
}

func (r *reportScheduleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan reportScheduleModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	rs, err := r.api.CreateReportSchedule(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the report schedule", err)

		return
	}

	plan.apply(ctx, rs, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *reportScheduleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state reportScheduleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	rs, err := r.api.GetReportSchedule(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the report schedule", err)

		return
	}

	state.apply(ctx, rs, &resp.Diagnostics)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *reportScheduleResource) Update(
	ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	var plan, state reportScheduleModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	rs, err := r.api.UpdateReportSchedule(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the report schedule", err)

		return
	}

	plan.apply(ctx, rs, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *reportScheduleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state reportScheduleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteReportSchedule(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the report schedule", err)
	}
}

func (r *reportScheduleResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
