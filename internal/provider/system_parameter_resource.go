package provider

import (
	"context"
	"encoding/json"
	"regexp"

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
	_ resource.Resource                = (*systemParameterResource)(nil)
	_ resource.ResourceWithConfigure   = (*systemParameterResource)(nil)
	_ resource.ResourceWithImportState = (*systemParameterResource)(nil)
)

// systemParameterKeyRegexp is the key rule of the API. The server validates
// more (reserved keys, per-key value validators): it has the final word.
var systemParameterKeyRegexp = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

type systemParameterResource struct {
	api *client.Client
}

type systemParameterModel struct {
	ID        types.String `tfsdk:"id"`
	Key       types.String `tfsdk:"key"`
	Value     types.String `tfsdk:"value"`
	Secret    types.Bool   `tfsdk:"secret"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

func newSystemParameterResource() resource.Resource { return &systemParameterResource{} }

func (r *systemParameterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_system_parameter"
}

func (r *systemParameterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A server-wide parameter of a self-hosted instance, read by checks as " +
			"${param:key}. Super admin only: this configures SolidPing itself, not an organization.\n\n" +
			"The provider always writes the value as a JSON string; values of other types written by other " +
			"tools come back as their JSON encoding and show as drift.\n\n" +
			"When `secret = true` the server stores the value encrypted and answers every read with the mask " +
			"`\"******\"`, so the Terraform state is the source of truth — out-of-band rotations are " +
			"invisible to Terraform.\n\n" +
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
					"hyphens and underscores, starting with a letter. Reserved keys and per-key value rules are " +
					"enforced by the server. Changing it replaces the parameter.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(systemParameterKeyRegexp,
						"must be up to 64 lowercase letters, digits, dots, hyphens and underscores, starting with a letter"),
				},
			},
			"value": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				MarkdownDescription: "Value of the parameter, sent to the API as a JSON string and at most " +
					"8 KiB. Write-only when `secret` is true: the API answers with the mask, so the state is " +
					"the source of truth.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(8192),
				},
			},
			"secret": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether the value is stored encrypted and every read answers with the " +
					"mask `\"******\"`. Defaults to `false`. Flipping it rewrites the value.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp of the last write.",
			},
		},
	}
}

func (r *systemParameterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// apply maps an API parameter to the model. A secret value comes back as the
// mask "******": the prior state value is the source of truth, and on import
// (no prior value) it stays unknown so the first apply writes the
// configured one.
func (m *systemParameterModel) apply(param *client.SystemParameter, priorValue types.String) {
	m.ID = types.StringValue(param.Key)
	m.Key = types.StringValue(param.Key)
	m.Secret = types.BoolValue(param.Secret)
	m.UpdatedAt = types.StringValue(param.UpdatedAt)

	if param.Secret {
		if !priorValue.IsNull() {
			m.Value = priorValue
		} else {
			m.Value = types.StringNull()
		}

		return
	}

	m.Value = types.StringValue(parameterValueString(param.Value))
}

// parameterValueString renders a value the server returned. Values the
// provider wrote are strings; values of other JSON types (written by other
// tools) come back as their JSON encoding.
func parameterValueString(value any) string {
	if s, ok := value.(string); ok {
		return s
	}

	if value == nil {
		return ""
	}

	enc, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(enc)
}

func (r *systemParameterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan systemParameterModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"value": plan.Value.ValueString()}
	putBool(body, "secret", plan.Secret)

	param, err := r.api.SetSystemParameter(ctx, plan.Key.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the system parameter", err)

		return
	}

	plan.apply(param, plan.Value)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemParameterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state systemParameterModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	param, err := r.api.GetSystemParameter(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the system parameter", err)

		return
	}

	value := state.Value

	state.apply(param, value)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *systemParameterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state systemParameterModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// PUT is an upsert: writing the value or flipping `secret` rotates it.
	body := client.Payload{"value": plan.Value.ValueString()}
	putBool(body, "secret", plan.Secret)

	param, err := r.api.SetSystemParameter(ctx, plan.Key.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the system parameter", err)

		return
	}

	plan.apply(param, plan.Value)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *systemParameterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state systemParameterModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteSystemParameter(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the system parameter", err)
	}
}

// ImportState accepts the bare parameter key: system parameters are
// instance-wide, there is no organization part. A secret value is lost on
// import; the first apply rewrites it.
func (r *systemParameterResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", "Expected the parameter key, got `"+req.ID+"`.")

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), req.ID)...)
}
