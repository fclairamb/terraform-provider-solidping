package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*statusPageKioskTokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*statusPageKioskTokenResource)(nil)
	_ resource.ResourceWithImportState = (*statusPageKioskTokenResource)(nil)
)

// keptUnlessRotatingToken is the plan modifier of the token: the plaintext is
// shown once at mint and never read back, so it is kept from the state —
// unless a rotation is planned, in which case it stays unknown so the
// provider can write the new token.
type keptUnlessRotatingToken struct{}

func (keptUnlessRotatingToken) Description(_ context.Context) string {
	return "value is kept from the state, unless the token is rotated"
}

func (m keptUnlessRotatingToken) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessRotatingToken) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.State.Raw.IsNull() {
		return
	}

	var plannedRotate, stateRotate types.Bool

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotate_token"), &plannedRotate)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rotate_token"), &stateRotate)...)

	if !plannedRotate.IsNull() && plannedRotate.ValueBool() && !stateRotate.ValueBool() {
		return
	}

	resp.PlanValue = req.StateValue
}

type statusPageKioskTokenResource struct {
	api *client.Client
}

type statusPageKioskTokenModel struct {
	ID            types.String `tfsdk:"id"`
	StatusPageUID types.String `tfsdk:"status_page_uid"`
	Token         types.String `tfsdk:"token"`
	HasKioskToken types.Bool   `tfsdk:"has_kiosk_token"`
	RotateToken   types.Bool   `tfsdk:"rotate_token"`
}

func newStatusPageKioskTokenResource() resource.Resource { return &statusPageKioskTokenResource{} }

func (r *statusPageKioskTokenResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_status_page_kiosk_token"
}

func (r *statusPageKioskTokenResource) Schema(
	_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The kiosk (TV mode) token of a status page: one long-lived, revocable, per-page " +
			"secret granting read-only view of exactly that page. It turns a `private` page into " +
			"\"unlisted for this one screen\" and opens a password-locked page without the unlock cookie.\n\n" +
			"A page holds at most one token. The plaintext token is shown **once**, at creation or rotation: it " +
			"lives in the state and is never read back from the server. Rotating revokes the old token immediately. " +
			"Importing cannot recover the token (the server stores only its hash): set `rotate_token = true` after " +
			"importing to mint a new one.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the status page.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_page_uid": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "UID of the status page. Changing it replaces the resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"token": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Plaintext token to append to the TV's URL as `?kiosk=`, shown once at " +
					"creation or rotation. Null after an import until the token is rotated.",
				PlanModifiers: []planmodifier.String{keptUnlessRotatingToken{}},
			},
			"has_kiosk_token": schema.BoolAttribute{
				Computed: true,
				MarkdownDescription: "Whether the page carries a kiosk token. Always `true` in state: a token " +
					"revoked out of band removes the resource from the state on the next refresh.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"rotate_token": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Set to `true` to revoke the current token and mint a new one on the next " +
					"apply. The flag stays `true` after the rotation; set it back to `false` and to `true` again " +
					"to rotate a second time.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *statusPageKioskTokenResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *statusPageKioskTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan statusPageKioskTokenModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	minted, err := r.api.GenerateStatusPageKioskToken(ctx, plan.StatusPageUID.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "generate the kiosk token of the status page", err)

		return
	}

	plan.ID = plan.StatusPageUID
	plan.Token = types.StringValue(minted.Token)
	plan.HasKioskToken = types.BoolValue(minted.HasKioskToken)

	// The token is fresh at creation: a rotate_token = true in the same
	// configuration is a no-op, stored as documented.
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusPageKioskTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state statusPageKioskTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	page, err := r.api.GetStatusPage(ctx, state.StatusPageUID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the status page", err)

		return
	}

	// Revoked out of band: there is nothing left to manage.
	if !page.HasKioskToken {
		resp.State.RemoveResource(ctx)

		return
	}

	state.HasKioskToken = types.BoolValue(page.HasKioskToken)

	// The plaintext token is never served again; it stays as recorded in the
	// state (null after an import).
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *statusPageKioskTokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state statusPageKioskTokenModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// The only mutable attribute is rotate_token: Terraform only calls Update
	// for its false -> true transition.
	if plan.RotateToken.ValueBool() && !state.RotateToken.ValueBool() {
		minted, err := r.api.GenerateStatusPageKioskToken(ctx, state.StatusPageUID.ValueString())
		if err != nil {
			addAPIError(&resp.Diagnostics, "rotate the kiosk token of the status page", err)

			return
		}

		state.Token = types.StringValue(minted.Token)
	}

	state.RotateToken = plan.RotateToken

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *statusPageKioskTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state statusPageKioskTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.RevokeStatusPageKioskToken(ctx, state.StatusPageUID.ValueString())
	if client.IsNotFound(err) {
		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "revoke the kiosk token of the status page", err)

		return
	}
}

func (r *statusPageKioskTokenResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")
	if len(parts) > 2 || parts[len(parts)-1] == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `org/statusPageUid`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 2 && !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
		return
	}

	uid := parts[len(parts)-1]

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_page_uid"), uid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), uid)...)
}
