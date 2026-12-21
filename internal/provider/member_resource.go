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
	_ resource.Resource                = (*memberResource)(nil)
	_ resource.ResourceWithConfigure   = (*memberResource)(nil)
	_ resource.ResourceWithImportState = (*memberResource)(nil)
)

type memberResource struct {
	api *client.Client
}

type memberModel struct {
	ID                    types.String `tfsdk:"id"`
	Email                 types.String `tfsdk:"email"`
	Role                  types.String `tfsdk:"role"`
	UserUID               types.String `tfsdk:"user_uid"`
	Name                  types.String `tfsdk:"name"`
	JoinedAt              types.String `tfsdk:"joined_at"`
	CreatedAt             types.String `tfsdk:"created_at"`
	LastSessionActivityAt types.String `tfsdk:"last_session_activity_at"`
	LastTokenActivityAt   types.String `tfsdk:"last_token_activity_at"`
}

func newMemberResource() resource.Resource { return &memberResource{} }

func (r *memberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_member"
}

func (r *memberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A member of the organization: a SolidPing user with a role. The user must already " +
			"have an account on the server (invite one with `solidping_invitation` if it has not). Removing a member " +
			"from the configuration does not delete its account, only its membership of this organization.\n\n" +
			"`owner` may only be granted by an owner, and the last owner cannot be demoted or removed — the server " +
			"refuses such plans with an error. Beware of removing the member of the account the provider itself " +
			"authenticates as.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the membership (not the user).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Email of the SolidPing user. Changing it replaces the membership (the API adds members by email only).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "`owner`, `admin`, `user` or `viewer`, hierarchical in that order. Only an owner may " +
					"grant or change `owner`; `viewer` is read-only.",
				Validators: []validator.String{stringvalidator.OneOf("owner", "admin", "user", "viewer")},
			},
			"user_uid": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the user account, constant across organizations. Referenced by `solidping_team`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Display name of the user, as set by the user.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"joined_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the user joined the organization.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the membership was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_session_activity_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the member was last in the dashboard; null when never signed in. Server-managed, refreshed on read.",
			},
			"last_token_activity_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When one of the member's personal access tokens or OAuth grants was last used; null when none. Server-managed, refreshed on read.",
			},
		},
	}
}

func (r *memberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func rfc3339Ptr(value *time.Time) types.String {
	if value == nil || value.IsZero() {
		return types.StringNull()
	}

	return types.StringValue(rfc3339Sec(*value))
}

// rfc3339Sec renders a timestamp at second precision: the server answers the
// same instant with different fractional-digit counts on create and on read
// (nanoseconds on the invitation creation, microseconds on the list), and the
// state must not diff on that.
func rfc3339Sec(value time.Time) string {
	return value.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func (m *memberModel) apply(member *client.Member) {
	m.ID = types.StringValue(member.UID)
	m.Email = types.StringValue(member.Email)
	m.Role = types.StringValue(member.Role)
	m.UserUID = types.StringValue(member.UserUID)
	m.Name = optionalString(member.Name, m.Name)
	m.JoinedAt = types.StringValue(rfc3339Sec(member.JoinedAt))
	m.CreatedAt = types.StringValue(rfc3339Sec(member.CreatedAt))
	m.LastSessionActivityAt = rfc3339Ptr(member.LastSessionActivityAt)
	m.LastTokenActivityAt = rfc3339Ptr(member.LastTokenActivityAt)
}

func (r *memberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan memberModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	member, err := r.api.AddMember(ctx, client.Payload{
		"email": plan.Email.ValueString(),
		"role":  plan.Role.ValueString(),
	})
	if err != nil {
		addAPIError(&resp.Diagnostics, "add the member (the email must belong to an existing SolidPing user)", err)

		return
	}

	plan.apply(member)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *memberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state memberModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	member, err := r.api.GetMember(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the member", err)

		return
	}

	state.apply(member)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *memberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan memberModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	member, err := r.api.UpdateMember(ctx, plan.ID.ValueString(), client.Payload{"role": plan.Role.ValueString()})
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the member", err)

		return
	}

	plan.apply(member)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *memberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state memberModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.RemoveMember(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "remove the member", err)
	}
}

func (r *memberResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
