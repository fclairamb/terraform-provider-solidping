package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*sloResource)(nil)
	_ resource.ResourceWithConfigure   = (*sloResource)(nil)
	_ resource.ResourceWithImportState = (*sloResource)(nil)
)

type sloResource struct {
	api *client.Client
}

type sloModel struct {
	ID                 types.String  `tfsdk:"id"`
	Name               types.String  `tfsdk:"name"`
	Slug               types.String  `tfsdk:"slug"`
	CheckUID           types.String  `tfsdk:"check_uid"`
	CheckGroupUID      types.String  `tfsdk:"check_group_uid"`
	TargetPct          types.Float64 `tfsdk:"target_pct"`
	Timezone           types.String  `tfsdk:"timezone"`
	ExcludeMaintenance types.Bool    `tfsdk:"exclude_maintenance"`
	Enabled            types.Bool    `tfsdk:"enabled"`
	AlertPolicy        types.Set     `tfsdk:"alert_policy"`
}

// alertPolicyElement is one `alert_policy` entry: the tuning of one of the
// two built-in burn-rate policies, keyed by kind.
type alertPolicyElement struct {
	Kind               types.String  `tfsdk:"kind"`
	Enabled            types.Bool    `tfsdk:"enabled"`
	LongWindowSeconds  types.Int64   `tfsdk:"long_window_seconds"`
	ShortWindowSeconds types.Int64   `tfsdk:"short_window_seconds"`
	Threshold          types.Float64 `tfsdk:"threshold"`
	Severity           types.String  `tfsdk:"severity"`
	MinSamples         types.Int64   `tfsdk:"min_samples"`
}

var alertPolicyAttrTypes = map[string]attr.Type{
	"kind":                 types.StringType,
	"enabled":              types.BoolType,
	"long_window_seconds":  types.Int64Type,
	"short_window_seconds": types.Int64Type,
	"threshold":            types.Float64Type,
	"severity":             types.StringType,
	"min_samples":          types.Int64Type,
}

func newSLOResource() resource.Resource { return &sloResource{} }

func (r *sloResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_slo"
}

func (r *sloResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A service level objective (SLO) measuring the error budget of one check or one check " +
			"group, with its two built-in burn-rate alert policies.\n\n" +
			"~> **The scope cannot be cleared, only switched.** An SLO always watches exactly one check or one check " +
			"group: writing the other `check_uid`/`check_group_uid` moves the SLO, removing both is not possible.\n\n" +
			"~> **`alert_policy` is either fully managed or unmanaged.** The two policies (`fast`, `slow`) are created " +
			"by the server with the SLO and can be tuned but never created or deleted. Omitting the block leaves them " +
			"unmanaged (out-of-band tuning never shows as drift); writing it reconciles the listed kinds on every " +
			"apply. Import leaves the block unmanaged until you write it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the SLO.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name.",
			},
			"slug": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "URL-friendly identifier, unique in the organization. Derived from `name` when omitted.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"check_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of the check the SLO measures. Exactly one of `check_uid` and `check_group_uid` " +
					"must be set; writing the other one switches the scope.",
				Validators: []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("check_group_uid"))},
			},
			"check_group_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of the check group the SLO measures. Exactly one of `check_uid` and " +
					"`check_group_uid` must be set; writing the other one switches the scope.",
				Validators: []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("check_uid"))},
			},
			"target_pct": schema.Float64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Availability target in percent (0 excluded, 100 included). Defaults to 99.9.",
				Validators:          []validator.Float64{targetPctValidator{}},
				PlanModifiers:       []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
			},
			"timezone": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "IANA timezone the error budget resets in. Defaults to `UTC`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"exclude_maintenance": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Exclude maintenance windows from the measurement. Defaults to true.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the SLO is measured. Defaults to true.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"alert_policy": schema.SetNestedAttribute{
				Optional: true,
				Validators: []validator.Set{
					setvalidator.SizeAtMost(2),
					alertPolicyKindDuplicateValidator{},
				},
				MarkdownDescription: "Tuning of the built-in burn-rate alert policies, keyed by `kind` (`fast`, " +
					"`slow`). Each listed policy is patched with the fields you write; fields left out keep their " +
					"server value in state but are never patched (they only follow the server once written here).\n\n" +
					"Defaults (SRE workbook): fast = 1h window / 5m short window / 14.4x threshold / `critical`; " +
					"slow = 6h / 30m / 6x / `warning`. Both start disabled with `min_samples = 3`. Omitting the " +
					"attribute leaves the policies unmanaged; removing it later does not reset them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"kind": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Which built-in policy to tune: `fast` or `slow`.",
							Validators:          []validator.String{stringvalidator.OneOf("fast", "slow")},
						},
						"enabled": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Whether the policy pages. Defaults to false.",
							PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
						},
						"long_window_seconds": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Long window in seconds (1 to 604800). Must be >= `short_window_seconds`.",
							Validators:          []validator.Int64{int64validator.AtLeast(1), int64validator.AtMost(604800)},
							PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
						},
						"short_window_seconds": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Short window in seconds (at least 1). Must be <= `long_window_seconds`.",
							Validators:          []validator.Int64{int64validator.AtLeast(1)},
							PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
						},
						"threshold": schema.Float64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Burn rate over the two windows that opens an incident (above 0).",
							Validators:          []validator.Float64{float64validator.AtLeast(0.0001)},
							PlanModifiers:       []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
						},
						"severity": schema.StringAttribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Severity of the incidents the policy opens.",
							Validators:          []validator.String{stringvalidator.OneOf("critical", "warning")},
							PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
						},
						"min_samples": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Minimum number of samples in each window before the policy evaluates.",
							Validators:          []validator.Int64{int64validator.AtLeast(1)},
							PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
						},
					},
				},
			},
		},
	}
}

func (r *sloResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the create/update body. On update the scope attributes are
// sent only when they changed: the server writes the sent side and clears the
// other, so re-sending the unchanged side would be harmless but sending
// nothing preserves the scope when only other fields change.
func (r *sloResource) payload(plan, state *sloModel) client.Payload {
	body := client.Payload{}

	putString(body, "name", plan.Name)
	putString(body, "slug", plan.Slug)

	if state == nil {
		// Create: send exactly the non-null side of the scope.
		putString(body, "checkUid", plan.CheckUID)
		putString(body, "checkGroupUid", plan.CheckGroupUID)
	} else {
		if !plan.CheckUID.IsNull() && !plan.CheckUID.Equal(state.CheckUID) {
			putString(body, "checkUid", plan.CheckUID)
		}

		if !plan.CheckGroupUID.IsNull() && !plan.CheckGroupUID.Equal(state.CheckGroupUID) {
			putString(body, "checkGroupUid", plan.CheckGroupUID)
		}
	}

	putFloat64(body, "targetPct", plan.TargetPct)
	putString(body, "timezone", plan.Timezone)
	putBool(body, "excludeMaintenance", plan.ExcludeMaintenance)
	putBool(body, "enabled", plan.Enabled)

	return body
}

// apply copies the server answer into the model. `burning`, `checkName` and
// `checkGroupName` are live state and are deliberately left out.
func (m *sloModel) apply(slo *client.SLO) {
	m.ID = types.StringValue(slo.UID)
	m.Name = types.StringValue(slo.Name)
	m.Slug = types.StringValue(slo.Slug)
	m.CheckUID = optionalRefString(slo.CheckUID)
	m.CheckGroupUID = optionalRefString(slo.CheckGroupUID)
	m.TargetPct = types.Float64Value(slo.TargetPct)
	m.Timezone = types.StringValue(slo.Timezone)
	m.ExcludeMaintenance = types.BoolValue(slo.ExcludeMaintenance)
	m.Enabled = types.BoolValue(slo.Enabled)
}

// optionalRefString maps an optional API *string to state. The API clears a
// scope side by nulling it, and exactly-one-of guarantees the prior value is
// never null when the server still returns one, so a null answer maps to null.
func optionalRefString(server *string) types.String {
	if server == nil || *server == "" {
		return types.StringNull()
	}

	return types.StringValue(*server)
}

// applyAlertPolicies builds the `alert_policy` state set. A null prior set
// means the attribute is unmanaged: the server policies are left untouched and
// the attribute stays null.
func applyAlertPolicies(prior types.Set, server []client.SLOAlertPolicy, diags *diag.Diagnostics) types.Set {
	if prior.IsNull() || prior.IsUnknown() {
		return types.SetNull(types.ObjectType{AttrTypes: alertPolicyAttrTypes})
	}

	if server == nil {
		return prior
	}

	byKind := map[string]*client.SLOAlertPolicy{}
	for i := range server {
		byKind[server[i].Kind] = &server[i]
	}

	var priorElements []alertPolicyElement

	diags.Append(prior.ElementsAs(context.Background(), &priorElements, false)...)
	if diags.HasError() {
		return prior
	}

	elems := make([]attr.Value, 0, len(priorElements))

	for _, p := range priorElements {
		pol, ok := byKind[p.Kind.ValueString()]
		if !ok {
			diags.AddError("Missing alert policy",
				fmt.Sprintf("The server returned no `%s` alert policy for this SLO.", p.Kind.ValueString()))

			return prior
		}

		obj, d := types.ObjectValue(alertPolicyAttrTypes, map[string]attr.Value{
			"kind":                 p.Kind,
			"enabled":              types.BoolValue(pol.Enabled),
			"long_window_seconds":  types.Int64Value(pol.LongWindowSeconds),
			"short_window_seconds": types.Int64Value(pol.ShortWindowSeconds),
			"threshold":            types.Float64Value(pol.Threshold),
			"severity":             types.StringValue(pol.Severity),
			"min_samples":          types.Int64Value(pol.MinSamples),
		})
		diags.Append(d...)
		if diags.HasError() {
			return prior
		}

		elems = append(elems, obj)
	}

	set, d := types.SetValue(types.ObjectType{AttrTypes: alertPolicyAttrTypes}, elems)
	diags.Append(d...)

	if diags.HasError() {
		return prior
	}

	return set
}

// syncAlertPolicies patches the policies listed in the plan `alert_policy`
// block with the fields that differ from the server. Unchanged fields are
// omitted: retuning windows/threshold clears the hysteresis anchor
// server-side, so an identical PATCH would reset it for nothing.
func (r *sloResource) syncAlertPolicies(ctx context.Context, sloUID string, plan types.Set, diags *diag.Diagnostics) {
	if plan.IsNull() || plan.IsUnknown() {
		return
	}

	var desired []alertPolicyElement

	diags.Append(plan.ElementsAs(ctx, &desired, false)...)
	if diags.HasError() {
		return
	}

	policies, err := r.api.ListSLOAlertPolicies(ctx, sloUID)
	if err != nil {
		addAPIError(diags, "read the alert policies of the SLO", err)

		return
	}

	byKind := map[string]*client.SLOAlertPolicy{}
	for i := range policies {
		byKind[policies[i].Kind] = &policies[i]
	}

	for _, d := range desired {
		pol, ok := byKind[d.Kind.ValueString()]
		if !ok {
			diags.AddError("Missing alert policy",
				fmt.Sprintf("The server returned no `%s` alert policy for this SLO.", d.Kind.ValueString()))

			continue
		}

		body := client.Payload{}

		if !d.Enabled.IsNull() && !d.Enabled.IsUnknown() && d.Enabled.ValueBool() != pol.Enabled {
			body["enabled"] = d.Enabled.ValueBool()
		}

		if !d.LongWindowSeconds.IsNull() && !d.LongWindowSeconds.IsUnknown() && d.LongWindowSeconds.ValueInt64() != pol.LongWindowSeconds {
			body["longWindowSeconds"] = d.LongWindowSeconds.ValueInt64()
		}

		if !d.ShortWindowSeconds.IsNull() && !d.ShortWindowSeconds.IsUnknown() && d.ShortWindowSeconds.ValueInt64() != pol.ShortWindowSeconds {
			body["shortWindowSeconds"] = d.ShortWindowSeconds.ValueInt64()
		}

		if !d.Threshold.IsNull() && !d.Threshold.IsUnknown() && d.Threshold.ValueFloat64() != pol.Threshold {
			body["threshold"] = d.Threshold.ValueFloat64()
		}

		if !d.Severity.IsNull() && !d.Severity.IsUnknown() && d.Severity.ValueString() != pol.Severity {
			body["severity"] = d.Severity.ValueString()
		}

		if !d.MinSamples.IsNull() && !d.MinSamples.IsUnknown() && d.MinSamples.ValueInt64() != pol.MinSamples {
			body["minSamples"] = d.MinSamples.ValueInt64()
		}

		if len(body) == 0 {
			continue
		}

		if _, err := r.api.UpdateSLOAlertPolicy(ctx, sloUID, pol.UID, body); err != nil {
			addAPIError(diags, fmt.Sprintf("update the `%s` alert policy of the SLO", d.Kind.ValueString()), err)
		}
	}
}

// readAlertPolicies refreshes a managed `alert_policy` from the server.
func (r *sloResource) readAlertPolicies(
	ctx context.Context, sloUID string, prior types.Set, diags *diag.Diagnostics,
) types.Set {
	if prior.IsNull() || prior.IsUnknown() {
		return prior
	}

	policies, err := r.api.ListSLOAlertPolicies(ctx, sloUID)
	if err != nil {
		addAPIError(diags, "read the alert policies of the SLO", err)

		return prior
	}

	return applyAlertPolicies(prior, policies, diags)
}
func (r *sloResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sloModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(&plan, nil)

	slo, err := r.api.CreateSLO(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the SLO", err)

		return
	}

	r.syncAlertPolicies(ctx, slo.UID, plan.AlertPolicy, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.apply(slo)
	plan.AlertPolicy = r.readAlertPolicies(ctx, slo.UID, plan.AlertPolicy, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sloResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sloModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	slo, err := r.api.GetSLO(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the SLO", err)

		return
	}

	prior := state.AlertPolicy
	state.apply(slo)
	state.AlertPolicy = r.readAlertPolicies(ctx, state.ID.ValueString(), prior, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sloResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sloModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(&plan, &state)

	slo, err := r.api.UpdateSLO(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the SLO", err)

		return
	}

	r.syncAlertPolicies(ctx, slo.UID, plan.AlertPolicy, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.apply(slo)
	plan.AlertPolicy = r.readAlertPolicies(ctx, slo.UID, plan.AlertPolicy, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sloResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sloModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteSLO(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the SLO", err)
	}
}

func (r *sloResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
