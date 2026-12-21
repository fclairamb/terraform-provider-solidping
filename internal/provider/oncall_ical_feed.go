package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// icalFeedURLModifier plans the feed URL of an on-call schedule. The server
// shows it only when the feed is enabled or rotated, so the state keeps it:
// it is null while the feed is off, unknown when the apply enables or rotates
// the feed, and the state value otherwise.
type icalFeedURLModifier struct{}

func (icalFeedURLModifier) Description(_ context.Context) string {
	return "kept from the state, unless the feed is enabled, disabled or rotated"
}

func (m icalFeedURLModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (icalFeedURLModifier) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	var enabled, priorEnabled types.Bool

	var rotation, priorRotation types.String

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("ical_enabled"), &enabled)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("ical_rotation"), &rotation)...)

	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("ical_enabled"), &priorEnabled)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("ical_rotation"), &priorRotation)...)
	}

	switch {
	case enabled.IsUnknown():
		resp.PlanValue = types.StringUnknown()
	case !enabled.ValueBool():
		resp.PlanValue = types.StringNull()
	case !priorEnabled.ValueBool(), !rotation.Equal(priorRotation):
		resp.PlanValue = types.StringUnknown()
	default:
		resp.PlanValue = req.StateValue
	}
}

// syncICalFeed enables, rotates or disables the feed of the schedule so that
// it matches the plan, and records the URL. prior is nil on creation.
func (r *onCallScheduleResource) syncICalFeed(
	ctx context.Context, plan, prior *onCallScheduleModel, diags *diag.Diagnostics,
) {
	want := plan.ICalEnabled.ValueBool()
	had := prior != nil && prior.ICalEnabled.ValueBool()
	uid := plan.ID.ValueString()

	var (
		feed *client.ICalFeed
		err  error
	)

	switch {
	case plan.ICalEnabled.IsNull() || plan.ICalEnabled.IsUnknown():
		// Not configured: whatever the server has stays.
		plan.ICalEnabled = types.BoolValue(had)

		if prior != nil {
			plan.ICalFeedURL = prior.ICalFeedURL
		} else {
			plan.ICalFeedURL = types.StringNull()
		}

		return
	case want && !had:
		feed, err = r.api.EnableOnCallICalFeed(ctx, uid)
	case want && !plan.ICalRotation.Equal(prior.ICalRotation):
		feed, err = r.api.RotateOnCallICalFeed(ctx, uid)
	case !want && had:
		err = r.api.DisableOnCallICalFeed(ctx, uid)
	}

	if err != nil {
		addAPIError(diags, "update the iCal feed of the on-call schedule", err)

		return
	}

	plan.ICalEnabled = types.BoolValue(want)

	switch {
	case feed != nil:
		plan.ICalFeedURL = types.StringValue(r.api.Endpoint() + feed.URL)
	case !want:
		plan.ICalFeedURL = types.StringNull()
	default:
		plan.ICalFeedURL = prior.ICalFeedURL
	}
}
