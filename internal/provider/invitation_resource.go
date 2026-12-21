package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*invitationResource)(nil)
	_ resource.ResourceWithConfigure   = (*invitationResource)(nil)
	_ resource.ResourceWithImportState = (*invitationResource)(nil)
)

type invitationResource struct {
	api *client.Client
}

type invitationModel struct {
	ID        types.String `tfsdk:"id"`
	Email     types.String `tfsdk:"email"`
	Role      types.String `tfsdk:"role"`
	ExpiresIn types.String `tfsdk:"expires_in"`
	InviteURL types.String `tfsdk:"invite_url"`
	ExpiresAt types.String `tfsdk:"expires_at"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func newInvitationResource() resource.Resource { return &invitationResource{} }

func (r *invitationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invitation"
}

func (r *invitationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A pending invitation to join the organization. The invitee opens `invite_url` (emailed " +
			"too, when mail delivery is enabled) and either creates an account or joins with an existing one.\n\n" +
			"An invitation cannot be updated: changing `email`, `role` or `expires_in` revokes it and creates a new " +
			"one. Once accepted, the invitation disappears from the server and the resource is removed from the state " +
			"on the next read — the membership itself is managed with `solidping_member`. `invite_url` carries the " +
			"secret invitation token: it is shown once at creation and kept in the state, and the API never returns " +
			"it again (imports cannot restore it).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the invitation.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Email the invitation is addressed to. Changing it re-invites.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Role granted on acceptance: `admin`, `user` or `viewer` (never `owner`). " +
					"The server defaults to `user`. Changing it re-invites.",
				Validators: []validator.String{stringvalidator.OneOf("admin", "user", "viewer")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"expires_in": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Invitation lifetime: `1h`, `6h`, `12h`, `24h`, `48h` or `1w`. " +
					"The server defaults to `24h`. Changing it re-invites.",
				Validators: []validator.String{stringvalidator.OneOf("1h", "6h", "12h", "24h", "48h", "1w")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"invite_url": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "The invite link, carrying the secret invitation token. Shown once at creation and " +
					"kept in the state; the API never returns it again, so an import cannot restore it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"expires_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the invitation expires.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the invitation was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *invitationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *invitationModel) payload() client.Payload {
	body := client.Payload{"email": m.Email.ValueString()}

	putString(body, "role", m.Role)
	putString(body, "expiresIn", m.ExpiresIn)

	return body
}

func (m *invitationModel) applyCreation(invite *client.InviteCreation) {
	m.ID = types.StringValue(invite.UID)
	m.Email = types.StringValue(invite.Email)
	m.Role = types.StringValue(invite.Role)
	m.InviteURL = types.StringValue(invite.InviteURL)
	m.ExpiresAt = types.StringValue(rfc3339Sec(invite.ExpiresAt))

	if m.ExpiresIn.IsNull() || m.ExpiresIn.IsUnknown() {
		// The list endpoint does not expose expiresIn: read it back from the
		// expiry date as the enum value it was created with.
		m.ExpiresIn = types.StringValue(closestExpiresIn(time.Until(invite.ExpiresAt)))
	} else {
		m.ExpiresIn = types.StringValue(m.ExpiresIn.ValueString())
	}

	// createdAt is missing from the creation response: the expiry date minus
	// the chosen lifetime reproduces it.
	createdAt := invite.ExpiresAt.Add(-expiresInDuration(m.ExpiresIn.ValueString()))
	m.CreatedAt = types.StringValue(rfc3339Sec(createdAt))
}

// expiresInSeconds are the lifetimes the API accepts.
var expiresInSeconds = map[string]time.Duration{
	"1h":  1 * time.Hour,
	"6h":  6 * time.Hour,
	"12h": 12 * time.Hour,
	"24h": 24 * time.Hour,
	"48h": 48 * time.Hour,
	"1w":  7 * 24 * time.Hour,
}

func expiresInDuration(value string) time.Duration {
	if d, ok := expiresInSeconds[value]; ok {
		return d
	}

	return 24 * time.Hour
}

// closestExpiresIn maps a lifetime to the enum value it was created with.
func closestExpiresIn(d time.Duration) string {
	best := "24h"

	var bestDiff time.Duration

	first := true

	for value, limit := range expiresInSeconds {
		diff := (d - limit).Abs()

		if first || diff < bestDiff {
			best, bestDiff, first = value, diff, false
		}
	}

	return best
}

func (r *invitationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan invitationModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	invite, err := r.api.CreateInvitation(ctx, plan.payload())
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the invitation", err)

		return
	}

	plan.applyCreation(invite)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *invitationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state invitationModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	invites, err := r.api.ListInvitations(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the invitations", err)

		return
	}

	for _, invite := range invites {
		if invite.UID == state.ID.ValueString() {
			state.Email = types.StringValue(invite.Email)
			state.Role = types.StringValue(invite.Role)
			state.ExpiresAt = types.StringValue(rfc3339Sec(invite.ExpiresAt))
			state.CreatedAt = types.StringValue(rfc3339Sec(invite.CreatedAt))

			// The list does not expose expiresIn: read it back from the
			// lifetime the invitation was created with.
			state.ExpiresIn = types.StringValue(closestExpiresIn(invite.ExpiresAt.Sub(invite.CreatedAt)))

			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

			return
		}
	}

	// Accepted or revoked: gone from the server.
	resp.State.RemoveResource(ctx)
}

func (r *invitationResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Invitations cannot be updated",
		"Every configurable attribute of solidping_invitation triggers a replacement; this update should never happen.",
	)
}

func (r *invitationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state invitationModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.DeleteInvitation(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "revoke the invitation", err)
	}
}

func (r *invitationResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
