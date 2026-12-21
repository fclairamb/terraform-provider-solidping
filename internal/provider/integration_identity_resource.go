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
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*integrationIdentityResource)(nil)
	_ resource.ResourceWithConfigure   = (*integrationIdentityResource)(nil)
	_ resource.ResourceWithImportState = (*integrationIdentityResource)(nil)
)

type integrationIdentityResource struct {
	api *client.Client
}

type integrationIdentityModel struct {
	ID             types.String `tfsdk:"id"`
	IntegrationUID types.String `tfsdk:"integration_uid"`
	UserUID        types.String `tfsdk:"user_uid"`
	ExternalID     types.String `tfsdk:"external_id"`
	DisplayName    types.String `tfsdk:"display_name"`
	Status         types.String `tfsdk:"status"`
	Source         types.String `tfsdk:"source"`
	Email          types.String `tfsdk:"email"`
	Name           types.String `tfsdk:"name"`
}

func newIntegrationIdentityResource() resource.Resource { return &integrationIdentityResource{} }

func (r *integrationIdentityResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_integration_identity"
}

func (r *integrationIdentityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Maps an organization member to their identity on an integration — their Slack user id " +
			"on the connected workspace, for instance — so channel alerts can mention them (`<@id>`) instead of paging. " +
			"The mapping is written by an administrator; a re-run of the auto-match never overwrites it.\n\n" +
			"Identities are only available on Slack integrations (created by installing the SolidPing Slack app, " +
			"never by the API) and on Discord integrations in bot mode. The `external_id` may be claimed by at most " +
			"one member per integration: a mapping to a workspace user another member already owns answers 409. " +
			"Removing the resource clears the mapping, it never touches the member itself.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the member (same as `user_uid`).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"integration_uid": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "UID of the integration. Identities are only supported on Slack integrations and " +
					"Discord integrations in bot mode (`settings` carrying both `guild_id` and `channel_id`). " +
					"Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_uid": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "UID of the organization member (the member's user uid, not the membership uid). " +
					"The member must already exist; this resource does not manage members. Changing it replaces the resource.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"external_id": schema.StringAttribute{
				MarkdownDescription: "Workspace user id to map the member to (a Slack user id, rendered as `<@id>` " +
					"in mentions). Claimed by at most one member per integration: mapping a workspace user another " +
					"member already owns fails with 409.",
				Required: true,
			},
			"display_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Display name shown for the member's workspace identity. Removing it clears it on the server.",
			},
			"status": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Identity status of the member on this integration: `matched` (the member has a " +
					"mapping — always the case for a managed one), `notFound` or `ambiguous`. `notFound` means the " +
					"member's email resolved to nobody in the workspace; `ambiguous` means the auto-match collided " +
					"with another member and wrote nothing.",
			},
			"source": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "How the mapping was set: `manual` (an administrator picked it — this resource) or " +
					"`auto` (the email auto-match). A manual mapping is never overwritten by a re-sync.",
			},
			"email": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Email of the organization member.",
			},
			"name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Name of the organization member, when it is set.",
			},
		},
	}
}

func (r *integrationIdentityResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *integrationIdentityResource) payload(plan *integrationIdentityModel) client.Payload {
	body := client.Payload{"externalId": plan.ExternalID.ValueString()}
	putString(body, "displayName", plan.DisplayName)

	return body
}

// findIdentity reads the integration's identity list and locates the member's
// entry. It returns nil (without a diagnostic) when the member has no mapping.
func (r *integrationIdentityResource) findIdentity(
	ctx context.Context, integrationUID, userUID string, diags *diag.Diagnostics,
) *client.IntegrationIdentity {
	identities, err := r.api.ListIntegrationIdentities(ctx, integrationUID)
	if err != nil {
		// The API answers 404 for an integration that no longer exists: treat
		// it like a cleared mapping so Read drops the resource from state.
		if client.IsNotFound(err) {
			return nil
		}

		addAPIError(diags, "read the identities of the integration", err)

		return nil
	}

	if i := slices.IndexFunc(identities, func(id client.IntegrationIdentity) bool {
		return strings.EqualFold(id.UserUID, userUID)
	}); i >= 0 {
		return &identities[i]
	}

	return nil
}

func (m *integrationIdentityModel) apply(identity *client.IntegrationIdentity) {
	m.ID = types.StringValue(identity.UserUID)
	m.UserUID = types.StringValue(identity.UserUID)
	m.Email = types.StringValue(identity.Email)
	m.Status = types.StringValue(identity.Status)
	m.Source = types.StringValue(identity.Source)
	m.ExternalID = types.StringValue(identity.ExternalID)
	m.DisplayName = optionalString(identity.DisplayName, m.DisplayName)
	m.Name = optionalString(identity.Name, m.Name)
}

func (r *integrationIdentityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan integrationIdentityModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	identity, err := r.api.SetIntegrationIdentity(
		ctx, plan.IntegrationUID.ValueString(), plan.UserUID.ValueString(), r.payload(&plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the integration identity", err)

		return
	}

	plan.apply(identity)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *integrationIdentityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state integrationIdentityModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	identity := r.findIdentity(
		ctx, state.IntegrationUID.ValueString(), state.UserUID.ValueString(), &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	// A member without a mapping (status `notFound`) means it was cleared out
	// of band, or the integration was deleted: drop the resource from the
	// state either way.
	if identity == nil || identity.Status == "notFound" {
		resp.State.RemoveResource(ctx)

		return
	}

	state.apply(identity)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *integrationIdentityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan integrationIdentityModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	identity, err := r.api.SetIntegrationIdentity(
		ctx, plan.IntegrationUID.ValueString(), plan.UserUID.ValueString(), r.payload(&plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the integration identity", err)

		return
	}

	plan.apply(identity)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *integrationIdentityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state integrationIdentityModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Idempotent on the server; a 404 means the integration (or the mapping)
	// is already gone.
	err := r.api.DeleteIntegrationIdentity(
		ctx, state.IntegrationUID.ValueString(), state.UserUID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the integration identity", err)
	}
}

// ImportState accepts `org/integrationUid/userUid` (the org is optional).
func (r *integrationIdentityResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
		resp.Diagnostics.AddError("Invalid import ID",
			"Expected `org/integrationUid/userUid`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 3 {
		if !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
			return
		}

		parts = parts[1:]
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("integration_uid"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_uid"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
