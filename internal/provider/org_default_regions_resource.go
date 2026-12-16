package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*orgDefaultRegionsResource)(nil)
	_ resource.ResourceWithConfigure   = (*orgDefaultRegionsResource)(nil)
	_ resource.ResourceWithImportState = (*orgDefaultRegionsResource)(nil)
)

type orgDefaultRegionsResource struct {
	api *client.Client
}

type orgDefaultRegionsModel struct {
	ID        types.String `tfsdk:"id"`
	Regions   types.List   `tfsdk:"regions"`
	Inherited types.List   `tfsdk:"inherited"`
}

func newOrgDefaultRegionsResource() resource.Resource { return &orgDefaultRegionsResource{} }

func (r *orgDefaultRegionsResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_org_default_regions"
}

func (r *orgDefaultRegionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The regions a check created without `regions` runs from, for the provider's " +
			"organization. There is one per organization: declare it once. Existing checks keep their regions. " +
			"Destroying it puts the organization back on the inherited default. Org admins only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The organization slug.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"regions": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Cloud regions, and private locations as `@slug`. An empty list puts the " +
					"organization on the inherited default.",
				Validators: []validator.List{listvalidator.UniqueValues()},
			},
			"inherited": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "What applies when `regions` is empty: the server's default regions, else " +
					"every cloud region.",
			},
		},
	}
}

func (r *orgDefaultRegionsResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *orgDefaultRegionsModel) apply(org string, regions *client.OrgDefaultRegions, diags *diag.Diagnostics) {
	m.ID = types.StringValue(org)

	values := regions.Regions
	if values == nil {
		values = []string{}
	}

	list, d := types.ListValueFrom(context.Background(), types.StringType, values)
	diags.Append(d...)
	m.Regions = list

	inherited := regions.Inherited
	if inherited == nil {
		inherited = []string{}
	}

	list, d = types.ListValueFrom(context.Background(), types.StringType, inherited)
	diags.Append(d...)
	m.Inherited = list
}

func (r *orgDefaultRegionsResource) set(ctx context.Context, plan *orgDefaultRegionsModel, diags *diag.Diagnostics) {
	var regions []string

	diags.Append(plan.Regions.ElementsAs(ctx, &regions, false)...)

	if diags.HasError() {
		return
	}

	out, err := r.api.SetOrgDefaultRegions(ctx, regions)
	if err != nil {
		addAPIError(diags, "set the default regions", err)

		return
	}

	plan.apply(r.api.Org(), out, diags)
}

func (r *orgDefaultRegionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan orgDefaultRegionsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.set(ctx, &plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgDefaultRegionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state orgDefaultRegionsModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	out, err := r.api.GetOrgDefaultRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the default regions", err)

		return
	}

	state.apply(r.api.Org(), out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *orgDefaultRegionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan orgDefaultRegionsModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.set(ctx, &plan, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgDefaultRegionsResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if _, err := r.api.SetOrgDefaultRegions(ctx, nil); err != nil {
		addAPIError(&resp.Diagnostics, "reset the default regions", err)
	}
}

// ImportState accepts the organization slug, which must be the provider's.
func (r *orgDefaultRegionsResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if !checkImportOrg(r.api, req.ID, &resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
