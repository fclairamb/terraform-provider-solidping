package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = (*statusPageEndpointSubscriberResource)(nil)
	_ resource.ResourceWithConfigure   = (*statusPageEndpointSubscriberResource)(nil)
	_ resource.ResourceWithImportState = (*statusPageEndpointSubscriberResource)(nil)
)

type statusPageEndpointSubscriberResource struct {
	api *client.Client
}

type statusPageEndpointSubscriberModel struct {
	ID            types.String      `tfsdk:"id"`
	StatusPageUID types.String      `tfsdk:"status_page_uid"`
	Channel       types.String      `tfsdk:"channel"`
	URL           types.String      `tfsdk:"url"`
	SigningSecret types.String      `tfsdk:"signing_secret"`
	Scope         types.String      `tfsdk:"scope"`
	IncidentUID   types.String      `tfsdk:"incident_uid"`
	Endpoint      types.String      `tfsdk:"endpoint"`
	Confirmed     types.Bool        `tfsdk:"confirmed"`
	Disabled      types.Bool        `tfsdk:"disabled"`
	FailureCount  types.Int64       `tfsdk:"failure_count"`
	CreatedAt     timetypes.RFC3339 `tfsdk:"created_at"`
}

func newStatusPageEndpointSubscriberResource() resource.Resource {
	return &statusPageEndpointSubscriberResource{}
}

func (r *statusPageEndpointSubscriberResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_status_page_endpoint_subscriber"
}

func (r *statusPageEndpointSubscriberResource) Schema(
	_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A webhook or Slack delivery of a status page: the operator-side way to subscribe " +
			"an endpoint to the page's incidents and notices. The public email double opt-in of visitors is " +
			"not operator configuration and is not managed here.\n\n" +
			"-> The `url` and `signing_secret` are credentials: they are stored encrypted server-side, shown " +
			"once (the secret, in the create response) or never (the URL), and live in the Terraform state. " +
			"API responses carry only a masked `endpoint` hint.\n\n" +
			"-> The API has no update endpoint: every attribute change replaces the subscriber. Importing one " +
			"loses `url` and `signing_secret` (the API cannot return them): the next plan replaces the " +
			"subscriber with the values of the configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the subscriber.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_page_uid": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "UID of the status page the endpoint is subscribed to. Changing it replaces the subscriber.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"channel": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Delivery channel: `webhook` or `slack`. Changing it replaces the subscriber.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf("webhook", "slack")},
			},
			"url": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				MarkdownDescription: "Delivery URL. Must be `https` and must not point at a loopback or private " +
					"host; a `slack` subscription must be an incoming-webhook URL on `hooks.slack.com`. A URL may " +
					"be subscribed once per page. The URL is stored encrypted and never returned (responses " +
					"carry the masked `endpoint` only), so it lives in the state. Changing it replaces the " +
					"subscriber.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"signing_secret": schema.StringAttribute{
				Optional:  true,
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Secret the webhook deliveries are signed with (HMAC-SHA256 in " +
					"`X-SP-Signature`; see the server documentation for the exact scheme). Supply your own when " +
					"the receiver already verifies a known secret, or omit it and SolidPing generates one. " +
					"Either way it is echoed exactly once, in the create response, and never readable again: " +
					"it lives in the state. Importing loses it — the next plan replaces the subscriber with " +
					"the configured (or a fresh) secret.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"scope": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "What the endpoint receives: `page` (every notice of the page, the default) " +
					"or `incident` (one incident only, which requires `incident_uid`). Changing it replaces the " +
					"subscriber.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.OneOf("page", "incident")},
			},
			"incident_uid": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UID of the incident the endpoint is scoped to, required when `scope` is `incident`. Changing it replaces the subscriber.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"endpoint": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "MASKED delivery URL, as the API returns it: scheme and host, then the first " +
					"four characters of the last path segment. Enough to tell two webhooks apart, useless to " +
					"steal — the full URL is never returned.",
			},
			"confirmed": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the subscription is confirmed. An endpoint registered by an operator is born confirmed.",
			},
			"disabled": schema.BoolAttribute{
				Computed: true,
				MarkdownDescription: "Whether repeated delivery failures tripped the circuit breaker. A success resets " +
					"`failure_count` and re-enables the delivery.",
			},
			"failure_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Consecutive delivery failures; reset by a success.",
			},
			"created_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
				MarkdownDescription: "Creation time, as an RFC 3339 timestamp.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *statusPageEndpointSubscriberResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// apply copies the readable subscriber fields into the model. The `url` and
// `signing_secret` of the state are never touched: the API never returns them.
func (m *statusPageEndpointSubscriberModel) apply(_ context.Context, sub *client.StatusPageSubscriber) {
	m.ID = types.StringValue(sub.UID)
	m.Channel = types.StringValue(sub.Channel)
	m.Endpoint = types.StringValue(sub.Endpoint)
	m.Confirmed = types.BoolValue(sub.Confirmed)
	m.Disabled = types.BoolValue(sub.Disabled)
	m.FailureCount = types.Int64Value(sub.FailureCount)
	m.Scope = types.StringValue(sub.Scope)
	m.IncidentUID = optionalString(sub.IncidentUID, m.IncidentUID)
	m.CreatedAt = rfc3339OrNull(sub.CreatedAt, m.CreatedAt)
}

func (r *statusPageEndpointSubscriberResource) Create(
	ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse,
) {
	var plan statusPageEndpointSubscriberModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{
		"channel": plan.Channel.ValueString(),
		"url":     plan.URL.ValueString(),
	}

	putString(body, "signingSecret", plan.SigningSecret)
	putString(body, "scope", plan.Scope)
	putString(body, "incidentUid", plan.IncidentUID)

	sub, err := r.api.CreateStatusPageEndpointSubscriber(ctx, plan.StatusPageUID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the status page endpoint subscriber", err)

		return
	}

	plan.apply(ctx, &sub.StatusPageSubscriber)
	plan.SigningSecret = types.StringValue(sub.SigningSecret)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageEndpointSubscriberResource) Read(
	ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse,
) {
	var state statusPageEndpointSubscriberModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	subs, err := r.api.ListStatusPageSubscribers(ctx, state.StatusPageUID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the subscribers of the status page", err)

		return
	}

	for i := range subs {
		if subs[i].UID != state.ID.ValueString() {
			continue
		}

		state.apply(ctx, &subs[i])
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

		return
	}

	resp.State.RemoveResource(ctx)
}

func (r *statusPageEndpointSubscriberResource) Update(
	_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse,
) {
	// Every writable attribute forces replacement: the framework never calls
	// Update. This is a safety net that should never run.
	resp.Diagnostics.AddError("Unexpected update",
		"A status page endpoint subscriber cannot be updated in place; every attribute change replaces it. This is a bug.")
}

func (r *statusPageEndpointSubscriberResource) Delete(
	ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse,
) {
	var state statusPageEndpointSubscriberModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.DeleteStatusPageSubscriber(
		ctx, state.StatusPageUID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the status page endpoint subscriber", err)
	}
}

// ImportState accepts `org/statusPageUid/subscriberUid` (the org is optional).
func (r *statusPageEndpointSubscriberResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		resp.Diagnostics.AddError("Invalid import ID",
			"Expected `org/statusPageUid/subscriberUid`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 3 {
		if !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
			return
		}

		parts = parts[1:]
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_page_uid"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
