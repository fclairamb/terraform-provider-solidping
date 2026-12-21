package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// checkFromTemplatePath reports whether the configuration creates the check
// from a template (a `template` reference or a `template_document`).
func checkFromTemplatePath(ctx context.Context, cfg *tfsdk.Config, diags *diag.Diagnostics) bool {
	var tpl types.String
	var doc jsontypes.Normalized

	diags.Append(cfg.GetAttribute(ctx, path.Root("template"), &tpl)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("template_document"), &doc)...)

	if diags.HasError() {
		return false
	}

	return !tpl.IsNull() || !doc.IsNull()
}

// checkTypeRequiredValidator keeps `type` required unless the check is
// created from a template (the type then comes from the template).
type checkTypeRequiredValidator struct{}

func (v checkTypeRequiredValidator) Description(_ context.Context) string {
	return "type is required unless the check is created from a template"
}

func (v checkTypeRequiredValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkTypeRequiredValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var diags diag.Diagnostics

	if checkFromTemplatePath(ctx, &req.Config, &diags) || diags.HasError() {
		resp.Diagnostics.Append(diags...)

		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Missing check type",
		"`type` is required unless the check is created from a template (with `template` or `template_document`).")
}

// checkConfigRequiredValidator keeps `config` required unless the check is
// created from a template (the config is then merged over the template's).
type checkConfigRequiredValidator struct{}

func (v checkConfigRequiredValidator) Description(_ context.Context) string {
	return "config is required unless the check is created from a template"
}

func (v checkConfigRequiredValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkConfigRequiredValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var diags diag.Diagnostics

	if checkFromTemplatePath(ctx, &req.Config, &diags) || diags.HasError() {
		resp.Diagnostics.Append(diags...)

		return
	}

	resp.Diagnostics.AddAttributeError(req.Path, "Missing check config",
		"`config` is required unless the check is created from a template (with `template` or `template_document`).")
}

// isTemplateDocumentURL tells whether a `template` value is an https URL of a
// template document, rather than an `<org>/<slug>` reference.
func isTemplateDocumentURL(ref string) bool {
	return strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://")
}

// checkTemplateRefValidator refuses an `<org>/<slug>` reference together with
// a `template_document`, and a URL reference without its document and hash.
type checkTemplateRefValidator struct{}

func (v checkTemplateRefValidator) Description(_ context.Context) string {
	return "a template URL needs template_document and template_hash, and an org/slug reference conflicts with template_document"
}

func (v checkTemplateRefValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkTemplateRefValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var doc jsontypes.Normalized
	var hash types.String

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("template_document"), &doc)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("template_hash"), &hash)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if isTemplateDocumentURL(req.ConfigValue.ValueString()) {
		if doc.IsNull() || hash.IsNull() {
			resp.Diagnostics.AddAttributeError(req.Path, "Missing template document",
				"A `template` URL needs its document and hash: set `template_document` and `template_hash` "+
					"(the answers of the `solidping_shared_check_template` data source of the serving instance).")
		}

		return
	}

	if !doc.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Conflicting template sources",
			"`template_document` goes with a `template` URL (or alone, as a pasted document), not with an "+
				"`<org>/<slug>` reference: use the `template` attribute alone for a template of this instance.")
	}
}

// checkTemplateDocumentValidator requires `template_hash` with
// `template_document`, and refuses it with an `<org>/<slug>` reference.
type checkTemplateDocumentValidator struct{}

func (v checkTemplateDocumentValidator) Description(_ context.Context) string {
	return "template_document requires template_hash and conflicts with an org/slug template reference"
}

func (v checkTemplateDocumentValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkTemplateDocumentValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var tpl types.String
	var hash types.String

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("template"), &tpl)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("template_hash"), &hash)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if hash.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Missing template hash",
			"`template_document` needs `template_hash`: the server verifies the hash against the document "+
				"it receives.")
	}

	if !tpl.IsNull() && !tpl.IsUnknown() && !isTemplateDocumentURL(tpl.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Conflicting template sources",
			"`template_document` goes with a `template` URL (or alone, as a pasted document), not with an "+
				"`<org>/<slug>` reference: use the `template` attribute alone for a template of this instance.")
	}
}

// checkTemplateHashValidator requires `template_document` with `template_hash`.
type checkTemplateHashValidator struct{}

func (v checkTemplateHashValidator) Description(_ context.Context) string {
	return "template_hash requires template_document"
}

func (v checkTemplateHashValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v checkTemplateHashValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var doc jsontypes.Normalized

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("template_document"), &doc)...)

	if doc.IsNull() {
		resp.Diagnostics.AddAttributeError(req.Path, "Missing template document",
			"`template_hash` goes with `template_document`: the server verifies the hash against the "+
				"document it receives.")
	}
}

// addTemplateCreateFields adds the template fields of a create-from-template
// body: `template` (or `document`+`hash`) and `linked`.
func addTemplateCreateFields(body client.Payload, plan *checkModel, diags *diag.Diagnostics) {
	if !plan.Template.IsNull() && !plan.Template.IsUnknown() {
		body["template"] = plan.Template.ValueString()
	}

	if !plan.TemplateDocument.IsNull() && !plan.TemplateDocument.IsUnknown() {
		body["document"] = decodeJSONObject(plan.TemplateDocument, "template_document", diags)
	}

	putString(body, "hash", plan.TemplateHash)
	putBool(body, "linked", plan.TemplateLinked)
}

// applyTemplateAttrs copies the template projections of a check into the
// model. `template_source` keeps the `state` the prior value carried when the
// server answer has none (write answers omit it): the provider does not
// refresh the state of the link, which the server recomputes on its own.
func applyTemplateAttrs(
	ctx context.Context, m *checkModel, server *client.TemplateSourceInfo, prior types.Object, diags *diag.Diagnostics,
) {
	linked := false
	if server != nil {
		linked = server.Kind == "linked"
	}

	m.TemplateLinked = types.BoolValue(linked)
	m.TemplateSource = applyTemplateSource(ctx, server, prior, diags)
}

// applyTemplateSource builds the `template_source` value from a server read.
func applyTemplateSource(
	ctx context.Context, server *client.TemplateSourceInfo, prior types.Object, diags *diag.Diagnostics,
) types.Object {
	if server == nil {
		return types.ObjectNull(templateSourceObjectType.AttrTypes)
	}

	state := types.StringValue(server.State)

	if server.State == "" && !prior.IsNull() && !prior.IsUnknown() {
		var before templateSourceModel

		diags.Append(prior.As(ctx, &before, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return types.ObjectNull(templateSourceObjectType.AttrTypes)
		}

		state = before.State
	}

	value, d := types.ObjectValue(templateSourceObjectType.AttrTypes, map[string]attr.Value{
		"kind":  types.StringValue(server.Kind),
		"ref":   types.StringValue(server.Ref),
		"hash":  types.StringValue(server.Hash),
		"state": state,
	})
	diags.Append(d...)

	return value
}
