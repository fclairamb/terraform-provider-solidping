package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure = (*escalationPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*onCallScheduleDataSource)(nil)
)

// lookupUID is the single lookup attribute of the on-call data sources: those
// objects have no slug, so they are addressed by uid only.
func lookupUID(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 100)},
	}
}

// --- solidping_escalation_policy ---

type escalationPolicyDataSource struct {
	api *client.Client
}

type escalationPolicyDataModel struct {
	ID                 types.String `tfsdk:"id"`
	UID                types.String `tfsdk:"uid"`
	Name               types.String `tfsdk:"name"`
	Description        types.String `tfsdk:"description"`
	RepeatMax          types.Int64  `tfsdk:"repeat_max"`
	RepeatAfterSeconds types.Int64  `tfsdk:"repeat_after_seconds"`
	StepCount          types.Int64  `tfsdk:"step_count"`
}

func newEscalationPolicyDataSource() datasource.DataSource { return &escalationPolicyDataSource{} }

func (d *escalationPolicyDataSource) Metadata(
	_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_escalation_policy"
}

func (d *escalationPolicyDataSource) Schema(
	_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing escalation policy by `uid`. " +
			"Escalation policies have no slug, so uid is the only key.",
		Attributes: map[string]schema.Attribute{
			"id":                   computedString("UID of the escalation policy."),
			"uid":                  lookupUID("UID of the escalation policy."),
			"name":                 computedString("Display name."),
			"description":          computedString("What the policy is for."),
			"repeat_max":           computedInt64("How many times the step list repeats."),
			"repeat_after_seconds": computedInt64("Delay before the list repeats."),
			"step_count":           computedInt64("Number of steps in the policy (0: a silent policy)."),
		},
	}
}

func (d *escalationPolicyDataSource) Configure(
	_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse,
) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *escalationPolicyDataSource) Read(
	ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse,
) {
	var data escalationPolicyDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := d.api.GetEscalationPolicy(ctx, data.UID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the escalation policy `"+data.UID.ValueString()+"`", err)

		return
	}

	data.ID = types.StringValue(policy.UID)
	data.UID = types.StringValue(policy.UID)
	data.Name = types.StringValue(policy.Name)
	data.Description = types.StringValue(deref(policy.Description))
	data.RepeatMax = types.Int64Value(policy.RepeatMax)

	if policy.RepeatAfterSeconds == nil {
		data.RepeatAfterSeconds = types.Int64Null()
	} else {
		data.RepeatAfterSeconds = types.Int64Value(*policy.RepeatAfterSeconds)
	}

	data.StepCount = types.Int64Value(policy.StepCount)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// --- solidping_on_call_schedule ---

type onCallScheduleDataSource struct {
	api *client.Client
}

type onCallScheduleDataModel struct {
	ID             types.String      `tfsdk:"id"`
	UID            types.String      `tfsdk:"uid"`
	Name           types.String      `tfsdk:"name"`
	Description    types.String      `tfsdk:"description"`
	Timezone       types.String      `tfsdk:"timezone"`
	RotationType   types.String      `tfsdk:"rotation_type"`
	HandoffTime    types.String      `tfsdk:"handoff_time"`
	HandoffWeekday types.Int64       `tfsdk:"handoff_weekday"`
	StartAt        timetypes.RFC3339 `tfsdk:"start_at"`
	UserUIDs       types.List        `tfsdk:"user_uids"`
	ICalEnabled    types.Bool        `tfsdk:"ical_enabled"`
}

func newOnCallScheduleDataSource() datasource.DataSource { return &onCallScheduleDataSource{} }

func (d *onCallScheduleDataSource) Metadata(
	_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_on_call_schedule"
}

func (d *onCallScheduleDataSource) Schema(
	_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing on-call schedule by `uid`. " +
			"On-call schedules have no slug, so uid is the only key.",
		Attributes: map[string]schema.Attribute{
			"id":              computedString("UID of the schedule."),
			"uid":             lookupUID("UID of the on-call schedule."),
			"name":            computedString("Display name."),
			"description":     computedString("What the schedule rotates for."),
			"timezone":        computedString("IANA name of the time zone the handoffs happen in."),
			"rotation_type":   computedString("`daily` or `weekly`."),
			"handoff_time":    computedString("Local time of the handoff, as `HH:MM`."),
			"handoff_weekday": computedInt64("Day of the weekly handoff, 0 = Monday to 6 = Sunday."),
			"start_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
				MarkdownDescription: "When the rotation starts, as an RFC 3339 timestamp.",
			},
			"user_uids": schema.ListAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "UIDs of the on-call users, in rotation order.",
			},
			"ical_enabled": computedBool("Whether the iCal feed of the schedule is enabled."),
		},
	}
}

func (d *onCallScheduleDataSource) Configure(
	_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse,
) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *onCallScheduleDataSource) Read(
	ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse,
) {
	var data onCallScheduleDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	schedule, err := d.api.GetOnCallSchedule(ctx, data.UID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the on-call schedule `"+data.UID.ValueString()+"`", err)

		return
	}

	data.ID = types.StringValue(schedule.UID)
	data.UID = types.StringValue(schedule.UID)
	data.Name = types.StringValue(schedule.Name)
	data.Description = types.StringValue(deref(schedule.Description))
	data.Timezone = types.StringValue(schedule.Timezone)
	data.RotationType = types.StringValue(schedule.RotationType)
	data.HandoffTime = types.StringValue(schedule.HandoffTime)
	data.StartAt = timetypes.NewRFC3339ValueMust(schedule.StartAt)
	data.UserUIDs = applyUserUIDs(ctx, schedule.UserUIDs, &resp.Diagnostics)
	data.ICalEnabled = types.BoolValue(schedule.ICalEnabled)

	if schedule.HandoffWeekday == nil {
		data.HandoffWeekday = types.Int64Null()
	} else {
		data.HandoffWeekday = types.Int64Value(*schedule.HandoffWeekday)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// computedInt64 is a computed int64 attribute of a data source.
func computedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, MarkdownDescription: description}
}
