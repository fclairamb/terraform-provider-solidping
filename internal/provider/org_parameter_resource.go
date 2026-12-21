package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*orgParameterResource)(nil)
	_ resource.ResourceWithConfigure   = (*orgParameterResource)(nil)
	_ resource.ResourceWithImportState = (*orgParameterResource)(nil)
)

// orgParameterKeyRegexp is the key rule of the API (`sp.` is reserved).
var orgParameterKeyRegexp = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

// reservedKeyPrefix rejects the `sp.` parameter keys (RE2 has no lookahead).
type reservedKeyPrefix struct{}

func (v reservedKeyPrefix) Description(_ context.Context) string {
	return "the `sp.` prefix is reserved for SolidPing's own configuration"
}

func (v reservedKeyPrefix) MarkdownDescription(_ context.Context) string {
	return v.Description(context.Background())
}

func (v reservedKeyPrefix) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if strings.HasPrefix(req.ConfigValue.ValueString(), "sp.") {
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved parameter key", v.Description(context.Background()))
	}
}

type orgParameterResource struct {
	api *client.Client
}

type orgParameterModel struct {
	ID        types.String `tfsdk:"id"`
	Key       types.String `tfsdk:"key"`
	Value     types.String `tfsdk:"value"`
	Secret    types.Bool   `tfsdk:"secret"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

func newOrgParameterResource() resource.Resource { return &orgParameterResource{} }

func (r *orgParameterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_org_parameter"
}

func (r *orgParameterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An organization-wide parameter, read by checks as `${param:key}`.\n\n" +
			"Parameters default to `secret = true`: their value is then stored encrypted and **never returned** " +
			"by the API, so it only lives in the Terraform state — out-of-band rotations are invisible to " +
			"Terraform. Use `secret = false` for plain values, which are refreshed like any other attribute.\n\n" +
			"> **Import footgun:** importing a secret parameter leaves `value` empty, and the first apply " +
			"then writes the configured value — rotating the live secret. Copy the current value into the " +
			"configuration before importing.\n\n" +
			"Deleting a parameter is not blocked, but every check referencing `${param:key}` fails on its " +
			"next run.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"key": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Name used in `${param:key}`: up to 64 lowercase letters, digits, dots, " +
					"hyphens and underscores, starting with a letter. The `sp.` prefix is reserved for SolidPing. " +
					"Changing it replaces the parameter.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(orgParameterKeyRegexp,
						"must be up to 64 lowercase letters, digits, dots, hyphens and underscores, starting with a letter"),
					reservedKeyPrefix{},
				},
			},
			"value": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				MarkdownDescription: "Value of the parameter, at most 8 KiB. Write-only when `secret` is true: " +
					"the API never returns it, so the state is the source of truth.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(8192),
				},
			},
			"secret": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the value is stored encrypted and never returned. Defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp of the last write.",
			},
		},
	}
}

func (r *orgParameterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (m *orgParameterModel) apply(param *client.OrgParameter, priorValue types.String) {
	m.ID = types.StringValue(param.Key)
	m.Key = types.StringValue(param.Key)
	m.Secret = types.BoolValue(param.Secret)
	m.UpdatedAt = types.StringValue(param.UpdatedAt)

	// A secret value is never returned: keep the prior state value (the
	// configuration is the source of truth).
	if param.Secret && !priorValue.IsNull() {
		m.Value = priorValue

		return
	}

	m.Value = types.StringValue(param.Value)
}

func (r *orgParameterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan orgParameterModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"value": plan.Value.ValueString()}
	putBool(body, "secret", plan.Secret)

	param, err := r.api.SetOrgParameter(ctx, plan.Key.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the organization parameter", err)

		return
	}

	plan.apply(param, plan.Value)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgParameterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state orgParameterModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	param, err := r.api.GetOrgParameter(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the organization parameter", err)

		return
	}

	value := state.Value

	state.apply(param, value)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *orgParameterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state orgParameterModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// PUT is an upsert: writing the value or flipping `secret` rotates it.
	body := client.Payload{"value": plan.Value.ValueString()}
	putBool(body, "secret", plan.Secret)

	param, err := r.api.SetOrgParameter(ctx, plan.Key.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the organization parameter", err)

		return
	}

	plan.apply(param, plan.Value)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgParameterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state orgParameterModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteOrgParameter(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the organization parameter", err)
	}
}

// ImportState accepts `org/key` (the org is optional). Importing a secret
// parameter loses the value; the first apply rewrites it.
func (r *orgParameterResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	parts := strings.Split(req.ID, "/")

	if len(parts) > 2 || parts[len(parts)-1] == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `org/key`, got `"+req.ID+"`.")

		return
	}

	if len(parts) == 2 && !checkImportOrg(r.api, parts[0], &resp.Diagnostics) {
		return
	}

	key := parts[len(parts)-1]

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), key)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), key)...)
}
