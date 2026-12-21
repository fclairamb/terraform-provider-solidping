package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = (*systemRegionsResource)(nil)
	_ resource.ResourceWithConfigure   = (*systemRegionsResource)(nil)
	_ resource.ResourceWithImportState = (*systemRegionsResource)(nil)
)

// systemRegionSlugRegexp is the slug rule of the API.
var systemRegionSlugRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

type systemRegionsResource struct {
	api *client.Client
}

type systemRegionsModel struct {
	ID             types.String `tfsdk:"id"`
	Regions        types.List   `tfsdk:"regions"`
	DefaultRegions types.Set    `tfsdk:"default_regions"`
	ManagedByEnv   types.Bool   `tfsdk:"managed_by_env"`
}

type systemRegionModel struct {
	Slug  types.String `tfsdk:"slug"`
	Name  types.String `tfsdk:"name"`
	Emoji types.String `tfsdk:"emoji"`
}

var systemRegionObjType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"slug":  types.StringType,
		"name":  types.StringType,
		"emoji": types.StringType,
	},
}

func newSystemRegionsResource() resource.Resource { return &systemRegionsResource{} }

func (r *systemRegionsResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_system_regions"
}

func (r *systemRegionsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The cloud region list of a self-hosted instance and the regions a check " +
			"created without regions runs from. There is one per instance: declare it once. Super admin " +
			"only. Destroying it changes nothing: the last state stays on the server.\n\n" +
			"When `managed_by_env` is true the `SP_REGIONS` environment variable owns the list — the server " +
			"rewrites it at every boot, and the provider refuses to write it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Always `system`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"regions": schema.ListNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"slug": schema.StringAttribute{
							Required: true,
							MarkdownDescription: "Slug of the region: up to 63 lowercase letters, digits, dots, " +
								"hyphens and underscores, starting with a letter or a digit. Unique, and it " +
								"cannot be removed while checks, jobs or workers still use it.",
							Validators: []validator.String{
								stringvalidator.RegexMatches(systemRegionSlugRegexp,
									"must be up to 63 lowercase letters, digits, dots, hyphens and underscores, "+
										"starting with a letter or a digit"),
							},
						},
						"name": schema.StringAttribute{
							Optional: true,
							Computed: true,
							MarkdownDescription: "Display name; falls back to the slug when unset. It cannot be " +
								"cleared once set: omit it to keep the stored name (`\"\"` is refused).",
							PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
							Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"emoji": schema.StringAttribute{
							Optional: true,
							Computed: true,
							MarkdownDescription: "Emoji shown with the region; empty when unset. It cannot be " +
								"cleared once set: omit it to keep the stored emoji (`\"\"` is refused).",
							PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
							Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
						},
					},
				},
				MarkdownDescription: "The cloud regions, in the order they are shown.",
			},
			"default_regions": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Regions a check created without regions runs from; every value must " +
					"name a region of `regions`.",
			},
			"managed_by_env": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the `SP_REGIONS` environment variable owns the region list.",
			},
		},
	}
}

func (r *systemRegionsResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *systemRegionsModel) apply(config *client.SystemRegionConfig, diags *diag.Diagnostics) {
	m.ID = types.StringValue("system")
	m.ManagedByEnv = types.BoolValue(config.ManagedByEnv)

	regions := make([]systemRegionModel, 0, len(config.Regions))

	for i := range config.Regions {
		regions = append(regions, systemRegionModel{
			Slug:  types.StringValue(config.Regions[i].Slug),
			Name:  types.StringValue(config.Regions[i].Name),
			Emoji: types.StringValue(config.Regions[i].Emoji),
		})
	}

	list, d := types.ListValueFrom(context.Background(), systemRegionObjType, regions)
	diags.Append(d...)
	m.Regions = list

	defaults := config.DefaultRegions
	if defaults == nil {
		defaults = []string{}
	}

	set, d := types.SetValueFrom(context.Background(), types.StringType, defaults)
	diags.Append(d...)
	m.DefaultRegions = set
}

// set refuses to write when the region list is owned by the environment,
// then replaces the configuration (PUT). Returns whether it wrote.
func (r *systemRegionsResource) set(ctx context.Context, plan *systemRegionsModel, diags *diag.Diagnostics) {
	current, err := r.api.GetSystemRegions(ctx)
	if err != nil {
		addAPIError(diags, "read the system regions", err)

		return
	}

	if current.ManagedByEnv {
		diags.AddError("Region list managed by the environment",
			"SP_REGIONS is set on the server: it rewrites the region list at every boot, so Terraform "+
				"refuses to write it. Clear SP_REGIONS to manage the list with Terraform.")

		return
	}

	var regions []systemRegionModel

	diags.Append(plan.Regions.ElementsAs(ctx, &regions, false)...)

	if diags.HasError() {
		return
	}

	// The server keeps the stored name and emoji when the PUT omits them;
	// an empty string resets them (the name falls back to the slug). Send
	// both fields every time.
	apiRegions := make([]client.SystemRegion, 0, len(regions))

	for i := range regions {
		apiRegions = append(apiRegions, client.SystemRegion{
			Slug:  regions[i].Slug.ValueString(),
			Name:  stringOrEmpty(regions[i].Name),
			Emoji: stringOrEmpty(regions[i].Emoji),
		})
	}

	var defaults []string

	diags.Append(plan.DefaultRegions.ElementsAs(ctx, &defaults, false)...)

	if diags.HasError() {
		return
	}

	if defaults == nil {
		defaults = []string{}
	}

	out, err := r.api.SetSystemRegions(ctx, client.Payload{"regions": apiRegions, "defaultRegions": defaults})
	if err != nil {
		addAPIError(diags, "set the system regions", err)

		return
	}

	plan.apply(out, diags)
}

func (r *systemRegionsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemRegionsModel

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

func (r *systemRegionsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemRegionsModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	out, err := r.api.GetSystemRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the system regions", err)

		return
	}

	state.apply(out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemRegionsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan systemRegionsModel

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

// Delete is a no-op: there is nothing to reset the instance to, the last
// state stays on the server.
func (r *systemRegionsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState accepts `system`, the ID of the one instance-wide regions
// configuration.
func (r *systemRegionsResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if req.ID != "system" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `system`, got `"+req.ID+"`.")

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), "system")...)
}
