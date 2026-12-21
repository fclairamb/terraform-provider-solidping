package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*agentTokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*agentTokenResource)(nil)
	_ resource.ResourceWithImportState = (*agentTokenResource)(nil)
)

// keptUnlessReplaced is the plan modifier of the token and its scopes: they
// are shown once, at creation, and never read back from the server. The state
// value is kept, unless the resource is being replaced (the planned `name`
// differs), in which case the value stays unknown for the new token.
type keptUnlessReplaced struct{}

func (keptUnlessReplaced) Description(_ context.Context) string {
	return "value is kept from the state, unless the resource is replaced"
}

func (m keptUnlessReplaced) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessReplaced) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if replacing(ctx, req.Plan, req.State, &resp.Diagnostics) {
		return
	}

	resp.PlanValue = req.StateValue
}

// keptUnlessReplacedSet is keptUnlessReplaced for the scopes set.
type keptUnlessReplacedSet struct{}

func (keptUnlessReplacedSet) Description(_ context.Context) string {
	return "value is kept from the state, unless the resource is replaced"
}

func (m keptUnlessReplacedSet) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessReplacedSet) PlanModifySet(
	ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse,
) {
	if replacing(ctx, req.Plan, req.State, &resp.Diagnostics) {
		return
	}

	resp.PlanValue = req.StateValue
}

// replacing tells whether a replacement is planned: the planned `name` or
// `channel_uid` then differs from the state ones (both force replace).
func replacing(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, diags *diag.Diagnostics) bool {
	for _, attr := range []string{"name", "channel_uid"} {
		var planValue, stateValue types.String

		diags.Append(plan.GetAttribute(ctx, path.Root(attr), &planValue)...)
		diags.Append(state.GetAttribute(ctx, path.Root(attr), &stateValue)...)

		if diags.HasError() {
			return true
		}

		if !planValue.Equal(stateValue) {
			return true
		}
	}

	return false
}

type agentTokenResource struct {
	api *client.Client
}

type agentTokenModel struct {
	ID           types.String `tfsdk:"id"`
	ChannelUID   types.String `tfsdk:"channel_uid"`
	Name         types.String `tfsdk:"name"`
	Token        types.String `tfsdk:"token"`
	Scopes       types.Set    `tfsdk:"scopes"`
	MCPURL       types.String `tfsdk:"mcp_url"`
	CreatedAt    types.String `tfsdk:"created_at"`
	LastActiveAt types.String `tfsdk:"last_active_at"`
}

func newAgentTokenResource() resource.Resource { return &agentTokenResource{} }

func (r *agentTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_token"
}

func (r *agentTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An MCP token of an AI agent (A2A) integration channel, the credential an " +
			"external AI agent uses to reach the organization through the Model Context Protocol endpoint. " +
			"Creating the first token provisions the agent's service account; the token carries the " +
			"`mcp:read` and `knowledge:write` scopes.\n\n" +
			"The token is shown **once**, at creation: it lives in the state and is never read back from the " +
			"server. Importing a token loses it and its scopes (the API cannot return them): they stay null " +
			"in the state until the token is replaced.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the token.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"channel_uid": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "UID of the AI agent (A2A) integration channel the token belongs to. " +
					"Changing it replaces the token.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Display name of the token (two tokens of the same channel may share a name). " +
					"Changing it replaces the token: the old one is revoked and a new secret is minted, because " +
					"the API has no update endpoint.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"token": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The MCP token, shown once at creation. Imported tokens have no token value.",
				PlanModifiers:       []planmodifier.String{keptUnlessReplaced{}},
			},
			"scopes": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Scopes of the token: `mcp:read` and `knowledge:write`. Imported tokens have no scopes.",
				PlanModifiers:       []planmodifier.Set{keptUnlessReplacedSet{}},
			},
			"mcp_url": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "URL of the MCP endpoint the agent connects to.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation date of the token (RFC 3339).",
			},
			"last_active_at": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Date the token was last used (RFC 3339), null until the agent calls in. " +
					"Refreshed from the server; it never causes a plan diff.",
			},
		},
	}
}

func (r *agentTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *agentTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentTokenModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	token, err := r.api.CreateAgentToken(ctx, plan.ChannelUID.ValueString(),
		client.Payload{"name": plan.Name.ValueString()})
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the agent token", err)

		return
	}

	plan.ID = types.StringValue(token.UID)
	plan.Name = types.StringValue(token.Name)
	plan.Token = types.StringValue(token.Token)
	plan.MCPURL = types.StringValue(token.MCPURL)
	plan.CreatedAt = types.StringValue(token.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))
	plan.LastActiveAt = types.StringNull()

	value, d := types.SetValueFrom(ctx, types.StringType, token.Scopes)
	resp.Diagnostics.Append(d...)

	plan.Scopes = value

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *agentTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	list, err := r.api.ListAgentTokens(ctx, state.ChannelUID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the agent tokens", err)

		return
	}

	for _, token := range list.Data {
		if token.UID != state.ID.ValueString() {
			continue
		}

		state.Name = types.StringValue(token.Name)
		state.MCPURL = types.StringValue(list.MCPURL)
		state.CreatedAt = types.StringValue(token.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))

		if token.LastActiveAt != nil {
			state.LastActiveAt = types.StringValue(token.LastActiveAt.UTC().Format("2006-01-02T15:04:05Z"))
		} else {
			state.LastActiveAt = types.StringNull()
		}

		// The token and its scopes are never returned again: they stay as
		// recorded in the state.
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

		return
	}

	// The token was revoked out of band.
	resp.State.RemoveResource(ctx)
}

func (r *agentTokenResource) Update(_ context.Context, _ resource.UpdateRequest, _ *resource.UpdateResponse) {
	// Unreachable: every configurable attribute forces replace. The resource
	// is only replaced (delete, then create), never updated.
}

func (r *agentTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.RevokeAgentToken(ctx, state.ChannelUID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "revoke the agent token", err)
	}
}

// ImportState accepts `org/channelUid/tokenUid` (the org is optional). The
// secret and the scopes cannot be recovered: they stay null until the token
// is replaced (a `name` change forces replace).
func (r *agentTokenResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		resp.Diagnostics.AddError("Invalid import ID",
			"Expected `org/channelUid/tokenUid`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 3 {
		if !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
			return
		}

		parts = parts[1:]
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("channel_uid"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
