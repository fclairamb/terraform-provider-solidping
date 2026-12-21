package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	eschema "github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ ephemeral.EphemeralResource              = (*agentEnrollmentTokenEphemeralResource)(nil)
	_ ephemeral.EphemeralResourceWithConfigure = (*agentEnrollmentTokenEphemeralResource)(nil)
)

// agentEnrollmentTokenEphemeralResource mints a one-shot enrollment token for a
// private region. It is an ephemeral resource: the token is returned to the
// configuration (e.g. to a write-only attribute) but never written to the
// plan or state by the provider.
type agentEnrollmentTokenEphemeralResource struct {
	api *client.Client
}

type agentEnrollmentTokenModel struct {
	RegionSlug types.String      `tfsdk:"region_slug"`
	ExpiresIn  types.String      `tfsdk:"expires_in"`
	UID        types.String      `tfsdk:"uid"`
	Token      types.String      `tfsdk:"token"`
	Region     types.String      `tfsdk:"region"`
	ExpiresAt  timetypes.RFC3339 `tfsdk:"expires_at"`
}

func newAgentEnrollmentTokenEphemeralResource() ephemeral.EphemeralResource {
	return &agentEnrollmentTokenEphemeralResource{}
}

func (r *agentEnrollmentTokenEphemeralResource) Metadata(
	_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_agent_enrollment_token"
}

func (r *agentEnrollmentTokenEphemeralResource) Schema(
	_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse,
) {
	resp.Schema = eschema.Schema{
		MarkdownDescription: "Mints a one-shot agent enrollment token bound to a private region.\n\n" +
			"This is an **ephemeral resource**: it is opened at plan/apply time and its result is never " +
			"saved in the Terraform state or plan. Pass `token` to a write-only attribute (for example a " +
			"Kubernetes Secret's write-only data attribute) or another ephemeral context to store it " +
			"where the agent can read it.\n\n" +
			"The token is shown only once, enrolls a single agent, and expires after `expires_in` " +
			"(server default 24h, maximum 30d). Opening the resource again mints a new token; tokens are " +
			"not revoked on close.",
		Attributes: map[string]eschema.Attribute{
			"region_slug": eschema.StringAttribute{
				Required: true,
				MarkdownDescription: "Slug of the private region the agent will be enrolled into " +
					"(without the `@` prefix). The returned `region` is the `@<slug>` reference.\n\n" +
					"Reference the region's computed `id` (e.g. `solidping_private_region.dc1.id`) rather " +
					"than its `slug` when creating the region in the same configuration: the ephemeral " +
					"resource is opened during plan when this value is known, before the region exists.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(privateRegionSlugRegexp,
						"must be 2-30 lowercase letters, digits and hyphens, starting with a letter"),
				},
			},
			"expires_in": eschema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Lifetime of the token as a Go duration string (e.g. `1h`, `24h`). " +
					"Defaults to the server's 24h; the server caps it at 30 days.",
			},
			"uid": eschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the minted enrollment token (can be used to revoke it).",
			},
			"token": eschema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The one-shot enrollment token (`spe_…`). Shown only when opened.",
			},
			"region": eschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Region reference the token enrolls into (`@<slug>`).",
			},
			"expires_at": eschema.StringAttribute{
				Computed:            true,
				CustomType:          timetypes.RFC3339Type{},
				MarkdownDescription: "When the token expires (RFC 3339).",
			},
		},
	}
}

func (r *agentEnrollmentTokenEphemeralResource) Configure(
	_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *agentEnrollmentTokenEphemeralResource) Open(
	ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse,
) {
	var model agentEnrollmentTokenModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"regionSlug": model.RegionSlug.ValueString()}
	putString(body, "expiresIn", model.ExpiresIn)

	minted, err := r.api.MintAgentEnrollmentToken(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "mint the agent enrollment token", err)

		return
	}

	model.UID = types.StringValue(minted.UID)
	model.Token = types.StringValue(minted.Token)
	model.Region = types.StringValue(minted.Region)
	model.ExpiresAt = timetypes.NewRFC3339TimeValue(minted.ExpiresAt)

	resp.Diagnostics.Append(resp.Result.Set(ctx, &model)...)
}
