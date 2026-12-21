package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*checkTemplateResource)(nil)
	_ resource.ResourceWithConfigure   = (*checkTemplateResource)(nil)
	_ resource.ResourceWithImportState = (*checkTemplateResource)(nil)
)

var templateSlugRegexp = regexp.MustCompile(`^[a-z0-9_-]{3,40}$`)

type checkTemplateResource struct {
	api *client.Client
}

type checkTemplateModel struct {
	ID              types.String         `tfsdk:"id"`
	Slug            types.String         `tfsdk:"slug"`
	Name            types.String         `tfsdk:"name"`
	Description     types.String         `tfsdk:"description"`
	Type            types.String         `tfsdk:"type"`
	Config          jsontypes.Normalized `tfsdk:"config"`
	Period          types.String         `tfsdk:"period"`
	SourceCheckUID  types.String         `tfsdk:"source_check_uid"`
	Visibility      types.String         `tfsdk:"visibility"`
	ExpectedSecrets types.List           `tfsdk:"expected_secrets"`
}

func newCheckTemplateResource() resource.Resource { return &checkTemplateResource{} }

func (r *checkTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_check_template"
}

func (r *checkTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A check template: a reusable check definition (type, config, period) that other " +
			"checks are created from, and that can stay linked to them.\n\n" +
			"A template is a check row the server keeps disabled and labelled `solidping-template`: it never runs " +
			"and is not monitored. Two creation paths, mutually exclusive:\n\n" +
			"- **From a definition (preferred):** set `type` and `config` (optionally `period`, `name`, `slug`, " +
			"`description`). The provider creates a short-lived scratch check from them, saves it as a template and " +
			"deletes the scratch check.\n" +
			"- **From an existing check:** set `source_check_uid`. The check is saved as a template (an independent " +
			"copy; the source keeps running). The check must not already be a template, and server-minted or " +
			"browser-sealed checks cannot become templates.\n\n" +
			"A template holds no secret: secret values written in `config` are dropped by the server, and a later " +
			"update that carries one is refused. Declared secret keys stay empty; `expected_secrets` lists the " +
			"secrets a check made from the template has to provide. Checks are created from a template with the " +
			"`template` attribute of `solidping_check`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the template check.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "URL-friendly identifier, unique in the organization. Derived by the server when " +
					"omitted (`<slug>-template` when created from a source check). Changing it replaces the template.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.RegexMatches(templateSlugRegexp,
					"must be 3 to 40 lowercase letters, digits, `_` or `-`")},
			},
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Display name. Defaults to `<name> (template)` when created from a source check, " +
					"and to the slug on the definition path.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "What the template is for. Setting it to `\"\"` clears it.",
			},
			"type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Check type: `http`, `tcp`, `dns`, ... Required on the definition path (with " +
					"`config`); taken from the source check on the `source_check_uid` path. Changing it replaces " +
					"the template.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("source_check_uid"))},
			},
			"config": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				MarkdownDescription: "Type-specific configuration, as a JSON object: `jsonencode({ url = \"https://acme.com\" })`. " +
					"Required on the definition path. Only the keys written here are compared with the server, so " +
					"defaults the server adds never show as drift. A template holds no secret: secret values are " +
					"dropped by the server (write the secrets on the checks made from the template, in their " +
					"`config_sensitive`).",
				Validators: []validator.String{templateConfigPathValidator{}},
			},
			"period": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Interval between two runs, as `HH:MM:SS` (e.g. `00:01:00`). Defaults to the " +
					"server default (one minute), or the source check's period on the `source_check_uid` path.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(periodRegexp, "must be a duration written as HH:MM:SS, e.g. 00:01:00"),
				},
			},
			"source_check_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of an existing `solidping_check` to save as a template (the check keeps " +
					"running). Conflicts with `config` (and with `type`). Changing it replaces the template.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("config"))},
			},
			"visibility": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Who can read the template: `private` (members of its organization, the " +
					"default), `link` (anyone with its address, without signing in) or `listed` (as `link`, and " +
					"returned by the public list of shared templates). `listed` needs a super admin: the API " +
					"answers 403 otherwise. The `solidping_shared_check_template(s)` data sources read `link` " +
					"and `listed` templates.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.OneOf("private", "link", "listed")},
			},
			"expected_secrets": schema.ListAttribute{
				ElementType: types.StringType,
				Computed:    true,
				MarkdownDescription: "The secrets a check made from the template has to provide: a declared secret " +
					"field (`password`) or an entry of a map secret (`secrets.PASSWORD`). Empty when the template " +
					"declares none.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// templateConfigPathValidator makes `config` required on the definition path
// (no `source_check_uid`); the conflict with `source_check_uid` is declared on
// the attribute itself.
type templateConfigPathValidator struct{}

func (v templateConfigPathValidator) Description(_ context.Context) string {
	return "config is required unless source_check_uid is set"
}

func (v templateConfigPathValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v templateConfigPathValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsUnknown() {
		return
	}

	if !req.ConfigValue.IsNull() {
		return
	}

	var source types.String

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source_check_uid"), &source)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if source.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Missing template definition",
			"`config` (with `type`) is required unless the template is created from an existing check with "+
				"`source_check_uid`.")
	}
}

func (r *checkTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// templateOverrides is the `{name, slug, description}` body of saveCheckAsTemplate.
func (m *checkTemplateModel) templateOverrides() client.Payload {
	body := client.Payload{}
	putString(body, "name", m.Name)
	putString(body, "slug", m.Slug)
	putString(body, "description", m.Description)

	return body
}

// apply copies a template check into the model. config is left to the caller.
func (m *checkTemplateModel) apply(check *client.Check) {
	m.ID = types.StringValue(check.UID)
	m.Name = types.StringValue(check.Name)
	m.Slug = types.StringValue(check.Slug)
	m.Description = optionalString(deref(check.Description), m.Description)
	m.Type = types.StringValue(check.Type)
	m.Period = types.StringValue(check.Period)

	visibility := "private"
	expected := []string{}

	if check.Template != nil {
		if check.Template.Visibility != "" {
			visibility = check.Template.Visibility
		}

		expected = check.Template.ExpectedSecrets
	}

	m.Visibility = types.StringValue(visibility)
	m.ExpectedSecrets = stringListValue(expected)
}

func stringListValue(values []string) types.List {
	if len(values) == 0 {
		return types.ListValueMust(types.StringType, []attr.Value{})
	}

	out := make([]attr.Value, len(values))
	for i, v := range values {
		out[i] = types.StringValue(v)
	}

	return types.ListValueMust(types.StringType, out)
}

// templateVisibilityOf reads the visibility a template answer carries.
func templateVisibilityOf(check *client.Check) string {
	if check.Template != nil && check.Template.Visibility != "" {
		return check.Template.Visibility
	}

	return "private"
}

func (r *checkTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan checkTemplateModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	desiredVisibility := plan.Visibility

	var tpl *client.Check

	if !plan.SourceCheckUID.IsNull() {
		var err error

		tpl, err = r.api.SaveCheckAsTemplate(ctx, plan.SourceCheckUID.ValueString(), plan.templateOverrides())
		if err != nil {
			addTemplateSaveError(&resp.Diagnostics, "save the check as a template", err)

			return
		}
	} else {
		tpl = r.createFromScratch(ctx, &plan, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	plan.apply(tpl)

	if !desiredVisibility.IsNull() && !desiredVisibility.IsUnknown() &&
		desiredVisibility.ValueString() != templateVisibilityOf(tpl) {
		updated, err := r.api.SetTemplateVisibility(ctx, tpl.UID, desiredVisibility.ValueString())
		if err != nil {
			addTemplateVisibilityError(&resp.Diagnostics, err)

			return
		}

		plan.apply(updated)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// createFromScratch runs the definition path: a disabled scratch check saved
// as a template, the scratch check deleted.
func (r *checkTemplateResource) createFromScratch(
	ctx context.Context, plan *checkTemplateModel, diags *diag.Diagnostics,
) *client.Check {
	slug := plan.Slug.ValueString()
	scratchSlug := "tf-tpl-" + randomSuffix()

	if slug != "" {
		base := slug
		if len(base) > 32 {
			base = base[:32]
		}

		scratchSlug = base + "-scratch"
	}

	name := plan.Name.ValueString()
	if name == "" {
		name = slug
	}

	// A leftover scratch check from a failed run would collide on the slug.
	_ = r.api.DeleteCheck(ctx, scratchSlug) //nolint:errcheck // absent is the expected case

	body := client.Payload{
		"type":    plan.Type.ValueString(),
		"enabled": false,
		"name":    name,
		"slug":    scratchSlug,
		"config":  decodeJSONObject(plan.Config, "config", diags),
	}

	if diags.HasError() {
		return nil
	}

	putString(body, "period", plan.Period)

	scratch, err := r.api.CreateCheck(ctx, body)
	if err != nil {
		addAPIError(diags, "create the scratch check of the template", err)

		return nil
	}

	tpl, err := r.api.SaveCheckAsTemplate(ctx, scratch.UID, plan.templateOverrides())
	if err != nil {
		addTemplateSaveError(diags, "save the scratch check as a template", err)

		if delErr := r.api.DeleteCheck(ctx, scratch.UID); delErr != nil && !client.IsNotFound(delErr) {
			diags.AddError("SolidPing API error",
				fmt.Sprintf("The scratch check `%s` could not be deleted after the failure: %s. "+
					"Delete it by hand before retrying.", scratch.Slug, delErr.Error()))
		}

		return nil
	}

	if err := r.api.DeleteCheck(ctx, scratch.UID); err != nil && !client.IsNotFound(err) {
		diags.AddError("SolidPing API error",
			fmt.Sprintf("The template was created, but its scratch check `%s` could not be deleted: %s. "+
				"Delete it by hand; it is disabled and never runs.", scratch.Slug, err.Error()))
	}

	return tpl
}

func (r *checkTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state checkTemplateModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	check, err := r.api.GetCheck(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the check template", err)

		return
	}

	if check.Template == nil {
		resp.Diagnostics.AddError("The check is no longer a template",
			fmt.Sprintf("The check `%s` the state points at is not a check template anymore (its "+
				"`solidping-template` label is gone). Re-create the template or remove it from the state.",
				state.ID.ValueString()))

		return
	}

	state.apply(check)
	// On the source path the config is not part of the declaration: leave it
	// out of the state (it would show as a perpetual removal otherwise).
	if state.SourceCheckUID.IsNull() || !state.Config.IsNull() {
		state.Config = refreshJSONAttr(state.Config, "config", check.Config, check.ConfigPrivateKeys, &resp.Diagnostics)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *checkTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state checkTemplateModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{
		"name":        plan.Name.ValueString(),
		"description": stringOrEmpty(plan.Description),
		"config":      decodeJSONObject(plan.Config, "config", &resp.Diagnostics),
	}

	if resp.Diagnostics.HasError() {
		return
	}

	putString(body, "period", plan.Period)

	tpl, err := r.api.UpdateCheck(ctx, state.ID.ValueString(), body)
	if err != nil {
		addTemplateUpdateError(&resp.Diagnostics, err)

		return
	}

	if !plan.Visibility.IsNull() && !plan.Visibility.IsUnknown() &&
		plan.Visibility.ValueString() != templateVisibilityOf(tpl) {
		updated, err := r.api.SetTemplateVisibility(ctx, tpl.UID, plan.Visibility.ValueString())
		if err != nil {
			addTemplateVisibilityError(&resp.Diagnostics, err)

			return
		}

		tpl = updated
	}

	plan.apply(tpl)
	plan.Config = refreshJSONAttr(plan.Config, "config", tpl.Config, tpl.ConfigPrivateKeys, &resp.Diagnostics)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state checkTemplateModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteCheck(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		var apiErr *client.APIError

		if errors.As(err, &apiErr) && apiErr.Code == "TEMPLATE_HAS_LINKED_CHECKS" {
			resp.Diagnostics.AddError("SolidPing API error",
				"Could not delete the check template: it still has linked checks. "+
					"Detach or delete the linked checks first (set `template_linked = false` on them, "+
					"or delete them), then delete the template.")

			return
		}

		addAPIError(&resp.Diagnostics, "delete the check template", err)
	}
}

func (r *checkTemplateResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}

// randomSuffix returns six hex characters, for scratch slugs.
func randomSuffix() string {
	buf := make([]byte, 3)

	if _, err := rand.Read(buf); err != nil {
		return "000000"
	}

	return hex.EncodeToString(buf)
}

func addTemplateSaveError(diags *diag.Diagnostics, action string, err error) {
	var apiErr *client.APIError

	if errors.As(err, &apiErr) && apiErr.Status == 409 {
		diags.AddError("SolidPing API error",
			fmt.Sprintf("Could not %s: %s. The check may already be a template, or the slug is taken.", action, err.Error()))

		return
	}

	addAPIError(diags, action, err)
}

func addTemplateUpdateError(diags *diag.Diagnostics, err error) {
	var apiErr *client.APIError

	switch {
	case errors.As(err, &apiErr) && apiErr.Code == "TEMPLATE_CANNOT_RUN":
		diags.AddError("SolidPing API error",
			"Could not update the check template: a template never runs and cannot be enabled.")
	case errors.As(err, &apiErr) && apiErr.Code == "VALIDATION_ERROR" && strings.Contains(err.Error(), "secret"):
		diags.AddError("SolidPing API error",
			"Could not update the check template: "+err.Error()+". A template holds no secret: keep the "+
				"declared secret keys of `config` empty and write the secrets on the checks made from the "+
				"template, in their `config_sensitive`.")
	default:
		addAPIError(diags, "update the check template", err)
	}
}

func addTemplateVisibilityError(diags *diag.Diagnostics, err error) {
	var apiErr *client.APIError

	if errors.As(err, &apiErr) && apiErr.Status == 403 {
		diags.AddError("SolidPing API error",
			"Could not set the template visibility: "+err.Error()+". `listed` needs a super admin "+
				"(organization admins may set `private` and `link`), and the operator may have turned "+
				"template sharing off (only going back to `private` stays possible).")

		return
	}

	addAPIError(diags, "set the template visibility", err)
}
