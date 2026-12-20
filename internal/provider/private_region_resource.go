package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*privateRegionResource)(nil)
	_ resource.ResourceWithConfigure   = (*privateRegionResource)(nil)
	_ resource.ResourceWithImportState = (*privateRegionResource)(nil)
)

// privateRegionSlugRegexp is stricter than the server's rule (2-30 lowercase
// letters, digits and hyphens): slugs start with a letter.
var privateRegionSlugRegexp = regexp.MustCompile(`^[a-z][a-z0-9-]{1,29}$`)

type privateRegionResource struct {
	api *client.Client
}

type privateRegionModel struct {
	ID                   types.String      `tfsdk:"id"`
	Slug                 types.String      `tfsdk:"slug"`
	Name                 types.String      `tfsdk:"name"`
	Emoji                types.String      `tfsdk:"emoji"`
	Region               types.String      `tfsdk:"region"`
	State                types.String      `tfsdk:"state"`
	AgentCount           types.Int64       `tfsdk:"agent_count"`
	OnlineAgentCount     types.Int64       `tfsdk:"online_agent_count"`
	Capabilities         types.Map         `tfsdk:"capabilities"`
	KeyMode              types.String      `tfsdk:"key_mode"`
	RegionKeyRecipient   types.String      `tfsdk:"region_key_recipient"`
	RegionKeyFingerprint types.String      `tfsdk:"region_key_fingerprint"`
	RegionKeyCreatedAt   timetypes.RFC3339 `tfsdk:"region_key_created_at"`
	AgentsWithRegionKey  types.Int64       `tfsdk:"agents_with_region_key"`
	ChecksNeedingReseal  types.Int64       `tfsdk:"checks_needing_reseal"`
	RegionKeyClassic     types.Bool        `tfsdk:"region_key_classic"`
}

func newPrivateRegionResource() resource.Resource { return &privateRegionResource{} }

func (r *privateRegionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_region"
}

func (r *privateRegionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A private region: a location agents run checks from, addressed as `@slug` in the " +
			"`regions` of a check. Agents are enrolled into it separately (see the dashboard); deleting a region " +
			"with enrolled agents fails until they are revoked.\n\n" +
			"The operational fields (`state`, agent counts, capabilities) are informational: they are refreshed " +
			"but never planned against.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Slug of the region.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "URL-friendly identifier of the region: 2-30 lowercase letters, digits and " +
					"hyphens, starting with a letter. Changing it replaces the region.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(privateRegionSlugRegexp,
						"must be 2-30 lowercase letters, digits and hyphens, starting with a letter"),
				},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name. Defaults to the slug; it cannot be cleared once set.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"emoji": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Emoji shown with the region (defaults to 🏠); it cannot be cleared once set.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Region reference used in checks: `@<slug>`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Operational state of the region (`empty`, `active`, ...).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"agent_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of agents enrolled in the region.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"online_agent_count": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of agents currently online in the region.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"capabilities": schema.MapAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Capability support per agent capability (`unknown`, `supported`, ...).",
				PlanModifiers:       []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"key_mode": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Region key distribution mode: `perAgent` or `shared`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region_key_recipient": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Public recipient (`age1pq1…`) of the shared region key, when one is set.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region_key_fingerprint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Fingerprint of the shared region key, when one is set.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region_key_created_at": schema.StringAttribute{
				Computed:            true,
				CustomType:          timetypes.RFC3339Type{},
				MarkdownDescription: "When the shared region key was set, when one is set.",
			},
			"agents_with_region_key": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of active agents advertising the current shared region key.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"checks_needing_reseal": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Number of sealed checks in the region not sealed to the current shared region key.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"region_key_classic": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "True when the shared region key is a classic (non-post-quantum) X25519 key.",
			},
		},
	}
}

func (r *privateRegionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *privateRegionModel) apply(ctx context.Context, region *client.PrivateRegion, diags *diag.Diagnostics) {
	m.ID = types.StringValue(region.Slug)
	m.Slug = types.StringValue(region.Slug)
	m.Name = types.StringValue(region.Name)
	m.Emoji = types.StringValue(region.Emoji)
	m.Region = types.StringValue(region.Region)
	m.State = types.StringValue(region.State)
	m.AgentCount = types.Int64Value(region.AgentCount)
	m.OnlineAgentCount = types.Int64Value(region.OnlineAgentCount)
	m.KeyMode = types.StringValue(region.KeyMode)
	m.AgentsWithRegionKey = types.Int64Value(region.AgentsWithRegionKey)
	m.ChecksNeedingReseal = types.Int64Value(region.ChecksNeedingReseal)
	m.RegionKeyClassic = types.BoolValue(region.RegionKeyClassic)

	if region.RegionKey != nil {
		m.RegionKeyRecipient = types.StringValue(region.RegionKey.Recipient)
		m.RegionKeyFingerprint = types.StringValue(region.RegionKey.Fingerprint)
		m.RegionKeyCreatedAt = timetypes.NewRFC3339TimeValue(region.RegionKey.CreatedAt)
	} else {
		m.RegionKeyRecipient = types.StringNull()
		m.RegionKeyFingerprint = types.StringNull()
		m.RegionKeyCreatedAt = timetypes.NewRFC3339Null()
	}

	capabilities := region.Capabilities
	if capabilities == nil {
		capabilities = map[string]string{}
	}

	value, d := types.MapValueFrom(ctx, types.StringType, capabilities)
	diags.Append(d...)

	m.Capabilities = value
}

func (r *privateRegionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan privateRegionModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"slug": plan.Slug.ValueString()}
	putString(body, "name", plan.Name)
	putString(body, "emoji", plan.Emoji)

	_, err := r.api.CreatePrivateRegion(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the private region", err)

		return
	}

	// The create answer omits the operational fields (capabilities, key mode)
	// the list carries: re-read before storing the state.
	regions, err := r.api.ListPrivateRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the private regions", err)

		return
	}

	for i := range regions {
		if regions[i].Slug == plan.Slug.ValueString() {
			plan.apply(ctx, &regions[i], &resp.Diagnostics)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

			return
		}
	}

	addAPIError(&resp.Diagnostics, "read the private region", fmt.Errorf("region %q not found after creation", plan.Slug.ValueString()))
}

func (r *privateRegionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateRegionModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	regions, err := r.api.ListPrivateRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the private regions", err)

		return
	}

	for i := range regions {
		if regions[i].Slug != state.Slug.ValueString() {
			continue
		}

		state.apply(ctx, &regions[i], &resp.Diagnostics)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)

		return
	}

	// No GET-by-slug endpoint: the region is gone when it is absent from the list.
	resp.State.RemoveResource(ctx)
}

func (r *privateRegionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state privateRegionModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// PATCH only carries name and emoji; omitted fields are unchanged.
	body := client.Payload{}
	putString(body, "name", plan.Name)
	putString(body, "emoji", plan.Emoji)

	region, err := r.api.UpdatePrivateRegion(ctx, state.Slug.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the private region", err)

		return
	}

	plan.apply(ctx, region, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *privateRegionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateRegionModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.DeletePrivateRegion(ctx, state.Slug.ValueString())
	if err != nil && !client.IsNotFound(err) {
		if client.IsConflict(err) {
			err = fmt.Errorf("%w (revoke the region's agents first)", err)
		}

		addAPIError(&resp.Diagnostics, "delete the private region", err)
	}
}

func (r *privateRegionResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) > 2 || parts[len(parts)-1] == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `org/slug`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 2 && !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
		return
	}

	slug := parts[len(parts)-1]

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), slug)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), slug)...)
}
