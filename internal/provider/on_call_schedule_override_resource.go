package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*onCallOverrideResource)(nil)
	_ resource.ResourceWithConfigure   = (*onCallOverrideResource)(nil)
	_ resource.ResourceWithImportState = (*onCallOverrideResource)(nil)
)

type onCallOverrideResource struct {
	api *client.Client
}

type onCallOverrideModel struct {
	ID           types.String      `tfsdk:"id"`
	ScheduleUID  types.String      `tfsdk:"schedule_uid"`
	UserUID      types.String      `tfsdk:"user_uid"`
	StartAt      timetypes.RFC3339 `tfsdk:"start_at"`
	EndAt        timetypes.RFC3339 `tfsdk:"end_at"`
	Reason       types.String      `tfsdk:"reason"`
	CreatedByUID types.String      `tfsdk:"created_by_uid"`
}

func newOnCallOverrideResource() resource.Resource { return &onCallOverrideResource{} }

func (r *onCallOverrideResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_on_call_schedule_override"
}

func (r *onCallOverrideResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A temporary override of an on-call schedule: one user takes the page for a " +
			"fixed window, whatever the rotation says.\n\n" +
			"The API has no update endpoint: every attribute replaces the override, so a change to any of them " +
			"recreates it (with a new uid).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the override.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"schedule_uid": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "UID of the on-call schedule to override. Changing it replaces the override.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_uid": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "UID of the user who takes over. Must be an active member of the organization. " +
					"Changing it replaces the override.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"start_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Required:            true,
				MarkdownDescription: "Start of the override, as an RFC 3339 timestamp. Changing it replaces the override.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"end_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Required:            true,
				MarkdownDescription: "End of the override, as an RFC 3339 timestamp. Changing it replaces the override.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{overrideWindowValidator{}},
			},
			"reason": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Why the rotation is overridden. Changing it replaces the override.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"created_by_uid": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the user who created the override (server-set).",
			},
		},
	}
}

// overrideWindowInvalid tells whether the end of the override window is not
// strictly after its start.
func overrideWindowInvalid(start, end timetypes.RFC3339) bool {
	startTime, d1 := start.ValueRFC3339Time()
	endTime, d2 := end.ValueRFC3339Time()

	if d1.HasError() || d2.HasError() {
		return false
	}

	return !endTime.After(startTime)
}

// overrideWindowValidator checks that `end_at` is after `start_at`.
type overrideWindowValidator struct{}

func (v overrideWindowValidator) Description(_ context.Context) string {
	return "end_at must be after start_at"
}

func (v overrideWindowValidator) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v overrideWindowValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var startAt timetypes.RFC3339

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("start_at"), &startAt)...)

	if resp.Diagnostics.HasError() || startAt.IsNull() || startAt.IsUnknown() {
		return
	}

	if overrideWindowInvalid(startAt, timetypes.RFC3339{StringValue: req.ConfigValue}) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid override window",
			"`end_at` must be after `start_at`.")
	}
}

func (r *onCallOverrideResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *onCallOverrideResource) payload(plan *onCallOverrideModel) client.Payload {
	body := client.Payload{
		"userUid": plan.UserUID.ValueString(),
		"startAt": plan.StartAt.ValueString(),
		"endAt":   plan.EndAt.ValueString(),
	}

	putString(body, "reason", plan.Reason)

	return body
}

// findOverride reads the schedule's overrides and locates the resource's one.
func (r *onCallOverrideResource) findOverride(
	ctx context.Context, scheduleUID, overrideUID string, diags *diag.Diagnostics,
) *client.OnCallOverride {
	overrides, err := r.api.ListOnCallOverrides(ctx, scheduleUID)
	if err != nil {
		addAPIError(diags, "read the overrides of the on-call schedule", err)

		return nil
	}

	if i := slices.IndexFunc(overrides, func(o client.OnCallOverride) bool {
		return strings.EqualFold(o.UID, overrideUID)
	}); i >= 0 {
		return &overrides[i]
	}

	return nil
}

func (m *onCallOverrideModel) apply(override *client.OnCallOverride) {
	m.ID = types.StringValue(override.UID)
	m.ScheduleUID = types.StringValue(override.ScheduleUID)
	m.UserUID = types.StringValue(override.UserUID)
	m.StartAt = rfc3339OrNull(override.StartAt, m.StartAt)
	m.EndAt = rfc3339OrNull(override.EndAt, m.EndAt)
	m.Reason = optionalString(deref(override.Reason), m.Reason)
	m.CreatedByUID = types.StringValue(deref(override.CreatedByUID))
}

func (r *onCallOverrideResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan onCallOverrideModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	override, err := r.api.CreateOnCallOverride(ctx, plan.ScheduleUID.ValueString(), r.payload(&plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the on-call override", err)

		return
	}

	plan.apply(override)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *onCallOverrideResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state onCallOverrideModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	override := r.findOverride(ctx, state.ScheduleUID.ValueString(), state.ID.ValueString(), &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if override == nil {
		resp.State.RemoveResource(ctx)

		return
	}

	state.apply(override)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *onCallOverrideResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Every writable attribute forces replacement: the framework never calls
	// Update. This is a safety net that should never run.
	resp.Diagnostics.AddError("Unexpected update",
		"An on-call override cannot be updated in place; every attribute change replaces it. This is a bug.")
}

func (r *onCallOverrideResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state onCallOverrideModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteOnCallOverride(ctx, state.ScheduleUID.ValueString(), state.ID.ValueString()); err != nil &&
		!client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the on-call override", err)
	}
}

// ImportState accepts `org/scheduleUid/overrideUid` (the org is optional).
func (r *onCallOverrideResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		resp.Diagnostics.AddError("Invalid import ID",
			"Expected `org/scheduleUid/overrideUid`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 3 {
		if !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
			return
		}

		parts = parts[1:]
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("schedule_uid"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
