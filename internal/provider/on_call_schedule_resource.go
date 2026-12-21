package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*onCallScheduleResource)(nil)
	_ resource.ResourceWithConfigure   = (*onCallScheduleResource)(nil)
	_ resource.ResourceWithImportState = (*onCallScheduleResource)(nil)
)

var handoffTimeRegexp = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

type onCallScheduleResource struct {
	api *client.Client
}

type onCallScheduleModel struct {
	ID             types.String      `tfsdk:"id"`
	Name           types.String      `tfsdk:"name"`
	Description    types.String      `tfsdk:"description"`
	Timezone       types.String      `tfsdk:"timezone"`
	RotationType   types.String      `tfsdk:"rotation_type"`
	HandoffTime    types.String      `tfsdk:"handoff_time"`
	HandoffWeekday types.Int64       `tfsdk:"handoff_weekday"`
	StartAt        timetypes.RFC3339 `tfsdk:"start_at"`
	UserUIDs       types.List        `tfsdk:"user_uids"`
	ICalEnabled    types.Bool        `tfsdk:"ical_enabled"`
	ICalRotation   types.String      `tfsdk:"ical_rotation"`
	ICalFeedURL    types.String      `tfsdk:"ical_feed_url"`
}

func newOnCallScheduleResource() resource.Resource { return &onCallScheduleResource{} }

func (r *onCallScheduleResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_on_call_schedule"
}

func (r *onCallScheduleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An on-call schedule: a rotation over an ordered list of users, handing off every day " +
			"or every week.\n\n" +
			"The users are referenced by uid (the rotation follows the order of `user_uids`); the empty list " +
			"clears the roster. The rotation type replaces the schedule when changed: SolidPing cannot switch " +
			"a weekly schedule to daily in place.\n\n" +
			"The iCal feed URL embeds a secret the server shows once, when the feed is enabled or rotated: it " +
			"lives in the state. After an import of a schedule whose feed is on, `ical_feed_url` is empty: " +
			"change `ical_rotation` to get a new URL.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the schedule.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the schedule.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "What the schedule rotates for. Removing it clears the description.",
			},
			"timezone": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "IANA name of the time zone the handoffs happen in, e.g. `Europe/Paris`.",
			},
			"rotation_type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`daily` or `weekly`. Changing it replaces the schedule.",
				Validators:          []validator.String{stringvalidator.OneOf("daily", "weekly")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"handoff_time": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Local time of the handoff, as `HH:MM` (24h).",
				Validators:          []validator.String{handoffTimeValidator{}},
			},
			"handoff_weekday": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Day of the weekly handoff, 0 = Monday to 6 = Sunday. Only for `weekly`. " +
					"Once set it cannot be cleared by the API: omitting it keeps the server value.",
				Validators:    []validator.Int64{int64validator.Between(0, 6)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"start_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Required:            true,
				MarkdownDescription: "When the rotation starts, as an RFC 3339 timestamp.",
			},
			"user_uids": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "UIDs of the on-call users, in rotation order. Every uid must be an active " +
					"member of the organization.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"ical_enabled": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Publish the schedule as an iCal feed calendars can subscribe to. Turning it " +
					"off makes the URL answer `410`. Omitted: the feed stays as it is.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"ical_rotation": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Any value: changing it while the feed is on gives the feed a new URL and " +
					"revokes the old one.",
			},
			"ical_feed_url": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "URL of the iCal feed while it is on. Anyone with it can read the schedule.",
				PlanModifiers:       []planmodifier.String{icalFeedURLModifier{}},
			},
		},
	}
}

// handoffTimeValidator enforces the strict `HH:MM` 24h format.
type handoffTimeValidator struct{}

func (v handoffTimeValidator) Description(_ context.Context) string {
	return "handoff_time must be HH:MM (24h)"
}

func (v handoffTimeValidator) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v handoffTimeValidator) ValidateString(
	_ context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if !handoffTimeRegexp.MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid handoff time",
			"`handoff_time` must be a 24h `HH:MM` time, e.g. `09:30`, got `"+req.ConfigValue.ValueString()+"`.")
	}
}

func (r *onCallScheduleResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// userUIDsPayload returns the planned roster, or nil when unknown or null
// (an omitted key leaves the roster untouched); an empty list is the clear.
func userUIDsPayload(ctx context.Context, list types.List, diags *diag.Diagnostics) []string {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}

	var uids []string

	diags.Append(list.ElementsAs(ctx, &uids, false)...)

	if diags.HasError() {
		return nil
	}

	if uids == nil {
		uids = []string{}
	}

	return uids
}

func (r *onCallScheduleResource) payload(ctx context.Context, plan *onCallScheduleModel, diags *diag.Diagnostics) client.Payload {
	body := client.Payload{
		"name":         plan.Name.ValueString(),
		"timezone":     plan.Timezone.ValueString(),
		"rotationType": plan.RotationType.ValueString(),
		"handoffTime":  plan.HandoffTime.ValueString(),
		"startAt":      plan.StartAt.ValueString(),
	}

	// An empty string clears the description.
	body["description"] = stringOrEmpty(plan.Description)

	putInt(body, "handoffWeekday", plan.HandoffWeekday)

	if uids := userUIDsPayload(ctx, plan.UserUIDs, diags); uids != nil {
		body["userUids"] = uids
	}

	return body
}

// applyUserUIDs reads the server roster into the `user_uids` list, keeping
// the configured order (it is the rotation order).
func applyUserUIDs(ctx context.Context, uids []string, diags *diag.Diagnostics) types.List {
	if uids == nil {
		uids = []string{}
	}

	v, d := types.ListValueFrom(ctx, types.StringType, uids)
	diags.Append(d...)

	return v
}

func (m *onCallScheduleModel) apply(ctx context.Context, schedule *client.OnCallSchedule, diags *diag.Diagnostics) {
	m.ID = types.StringValue(schedule.UID)
	m.Name = types.StringValue(schedule.Name)
	m.Description = optionalString(deref(schedule.Description), m.Description)
	m.Timezone = types.StringValue(schedule.Timezone)
	m.RotationType = types.StringValue(schedule.RotationType)
	m.HandoffTime = types.StringValue(schedule.HandoffTime)
	m.StartAt = rfc3339OrNull(schedule.StartAt, m.StartAt)
	m.UserUIDs = applyUserUIDs(ctx, schedule.UserUIDs, diags)
	m.ICalEnabled = types.BoolValue(schedule.ICalEnabled)

	if !schedule.ICalEnabled {
		m.ICalFeedURL = types.StringNull()
	}

	if schedule.HandoffWeekday == nil {
		m.HandoffWeekday = types.Int64Null()
	} else {
		m.HandoffWeekday = types.Int64Value(*schedule.HandoffWeekday)
	}
}

func (r *onCallScheduleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan onCallScheduleModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	schedule, err := r.api.CreateOnCallSchedule(ctx, r.payload(ctx, &plan, &resp.Diagnostics))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the on-call schedule", err)

		return
	}

	enabled := plan.ICalEnabled

	plan.apply(ctx, schedule, &resp.Diagnostics)
	plan.ICalEnabled = enabled
	r.syncICalFeed(ctx, &plan, nil, &resp.Diagnostics)

	// The schedule exists even when the feed failed: keep it in the state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *onCallScheduleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state onCallScheduleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	schedule, err := r.api.GetOnCallSchedule(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the on-call schedule", err)

		return
	}

	state.apply(ctx, schedule, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *onCallScheduleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state onCallScheduleModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	schedule, err := r.api.UpdateOnCallSchedule(ctx, state.ID.ValueString(), r.payload(ctx, &plan, &resp.Diagnostics))
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the on-call schedule", err)

		return
	}

	enabled := plan.ICalEnabled

	plan.apply(ctx, schedule, &resp.Diagnostics)
	plan.ICalEnabled = enabled
	r.syncICalFeed(ctx, &plan, &state, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *onCallScheduleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state onCallScheduleModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteOnCallSchedule(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the on-call schedule", err)
	}
}

func (r *onCallScheduleResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
