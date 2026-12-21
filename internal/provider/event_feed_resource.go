package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*eventFeedResource)(nil)
	_ resource.ResourceWithConfigure   = (*eventFeedResource)(nil)
	_ resource.ResourceWithImportState = (*eventFeedResource)(nil)
)

// keptUnlessRotating is the plan modifier of the secret and the URL: it keeps
// the state value (they are never read back), unless a rotation is planned, in
// which case it stays unknown so the provider can write the new values.
type keptUnlessRotating struct{}

func (keptUnlessRotating) Description(_ context.Context) string {
	return "value is kept from the state, unless the secret is rotated"
}

func (m keptUnlessRotating) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessRotating) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.State.Raw.IsNull() {
		return
	}

	var plannedRotate, stateRotate types.Bool

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotate_secret"), &plannedRotate)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rotate_secret"), &stateRotate)...)

	if !plannedRotate.IsNull() && plannedRotate.ValueBool() && !stateRotate.ValueBool() {
		return
	}

	resp.PlanValue = req.StateValue
}

// eventFeedScopes are the event types a feed can subscribe to.
var eventFeedScopes = []string{
	"incident.*", "check.created", "check.updated", "check.deleted",
	"status_update.*", "maintenance_window.*",
}

type eventFeedResource struct {
	api *client.Client
}

type eventFeedModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	EventTypes   types.Set    `tfsdk:"event_types"`
	Secret       types.String `tfsdk:"secret"`
	URL          types.String `tfsdk:"url"`
	RotateSecret types.Bool   `tfsdk:"rotate_secret"`
}

func newEventFeedResource() resource.Resource { return &eventFeedResource{} }

func (r *eventFeedResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_feed"
}

func (r *eventFeedResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An Atom feed of the organization's events, consumed by an external system.\n\n" +
			"The feed URL embeds a secret shown **once**, at creation or rotation: it lives in the state, and " +
			"is never read back from the server. Rotating revokes the old URL (it answers `410` from then on) " +
			"and issues a new one.\n\n" +
			"Importing a feed loses the secret and URL (the API cannot return them): set " +
			"`rotate_secret = true` after importing to mint a new URL. The feed fields are immutable — " +
			"changing `name` or `event_types` replaces the feed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the feed.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Display name. Changing it replaces the feed (the API has no update endpoint). " +
					"An organization holds at most 10 feeds.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 100)},
			},
			"event_types": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Event types the feed carries: `incident.*`, `check.created`, `check.updated`, " +
					"`check.deleted`, `status_update.*`, `maintenance_window.*`. Defaults to the incidents and the " +
					"check lifecycle. Changing it replaces the feed.",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
					setplanmodifier.RequiresReplace(),
				},
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(eventFeedScopes...)),
				},
			},
			"secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret token embedded in the feed URL, shown once at creation or rotation.",
				PlanModifiers:       []planmodifier.String{keptUnlessRotating{}},
			},
			"url": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Full URL of the Atom feed. Sensitive: it carries the secret in its path.",
				PlanModifiers:       []planmodifier.String{keptUnlessRotating{}},
			},
			"rotate_secret": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Set to `true` to revoke the current secret and mint a new one on the next " +
					"apply. The flag stays `true` after the rotation; set it back to `false` and to `true` again " +
					"to rotate a second time.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *eventFeedResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *eventFeedModel) apply(ctx context.Context, feed *client.EventFeedSecretResponse, diags *diag.Diagnostics) {
	m.ID = types.StringValue(feed.UID)
	m.Name = types.StringValue(feed.Name)
	m.Secret = types.StringValue(feed.Secret)
	m.URL = types.StringValue(feed.URL)

	value, d := types.SetValueFrom(ctx, types.StringType, feed.EventTypes)
	diags.Append(d...)

	m.EventTypes = value
}

func (r *eventFeedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventFeedModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"name": plan.Name.ValueString()}
	putStringSet(ctx, body, "eventTypes", plan.EventTypes, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	feed, err := r.api.CreateEventFeed(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the event feed", err)

		return
	}

	plan.apply(ctx, feed, &resp.Diagnostics)

	// The secret is fresh at creation: a rotate_secret = true in the same
	// configuration is a no-op, stored as documented.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *eventFeedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eventFeedModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	feeds, err := r.api.ListEventFeeds(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the event feeds", err)

		return
	}

	for i := range feeds {
		if feeds[i].UID == state.ID.ValueString() {
			value, d := types.SetValueFrom(ctx, types.StringType, feeds[i].EventTypes)
			resp.Diagnostics.Append(d...)

			state.Name = types.StringValue(feeds[i].Name)
			state.EventTypes = value

			// The name and event types are immutable; the secret and URL stay as
			// recorded in the state (the list never returns them).
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

			return
		}
	}

	resp.State.RemoveResource(ctx)
}

func (r *eventFeedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state eventFeedModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// The name and event types are immutable: Terraform only calls Update for
	// rotate_secret transitions.
	if plan.RotateSecret.ValueBool() && !state.RotateSecret.ValueBool() {
		feed, err := r.api.RotateEventFeed(ctx, state.ID.ValueString())
		if err != nil {
			addAPIError(&resp.Diagnostics, "rotate the event feed secret", err)

			return
		}

		state.Secret = types.StringValue(feed.Secret)
		state.URL = types.StringValue(feed.URL)
	}

	// rotate_secret stays true after the rotation, so the false -> true cycle
	// rotates again.
	state.RotateSecret = plan.RotateSecret

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *eventFeedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eventFeedModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteEventFeed(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the event feed", err)
	}
}

func (r *eventFeedResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
