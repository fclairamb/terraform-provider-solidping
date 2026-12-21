package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure = (*sharedCheckTemplatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*sharedCheckTemplateDataSource)(nil)
)

// --- solidping_shared_check_templates ---

type sharedCheckTemplatesDataSource struct {
	api *client.Client
}

type sharedTemplateMetaModel struct {
	Ref             types.String `tfsdk:"ref"`
	Hash            types.String `tfsdk:"hash"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Type            types.String `tfsdk:"type"`
	ExpectedSecrets types.List   `tfsdk:"expected_secrets"`
	UpdatedAt       types.String `tfsdk:"updated_at"`
}

type sharedCheckTemplatesDataModel struct {
	ID        types.String              `tfsdk:"id"`
	Q         types.String              `tfsdk:"q"`
	Type      types.String              `tfsdk:"type"`
	Limit     types.Int64               `tfsdk:"limit"`
	Templates []sharedTemplateMetaModel `tfsdk:"templates"`
}

func newSharedCheckTemplatesDataSource() datasource.DataSource {
	return &sharedCheckTemplatesDataSource{}
}

func (d *sharedCheckTemplatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_check_templates"
}

func (d *sharedCheckTemplatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The check templates of this SolidPing instance that are shared with everyone: " +
			"the ones whose `visibility` is `listed` on a `solidping_check_template`. This is public data, read " +
			"without signing in. 404 with an error when the operator turned template sharing off.\n\n" +
			"Each entry carries the hash of the template's type, config and period: a check created with the " +
			"`template` attribute of `solidping_check` reports its own hash in `template_source`, to compare.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("Internal identifier of this data source (`shared-check-templates`)."),
			"q": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Only the templates whose name, slug or description matches this text " +
					"(case-insensitive).",
			},
			"type": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Only the templates of this check type (`http`, `tcp`, ...).",
			},
			"limit": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "At most this many templates (the server defaults to 50, at most 200).",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"templates": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "The shared templates, as template document metadata.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"ref":         computedString("Address of the template, as `<org>/<slug>`."),
						"hash":        computedString("Hash of the template's type, config and period."),
						"name":        computedString("Display name of the template."),
						"description": computedString("What the template is for."),
						"type":        computedString("Check type the checks made from it run."),
						"expected_secrets": schema.ListAttribute{
							ElementType:         types.StringType,
							Computed:            true,
							MarkdownDescription: "The secrets a check made from the template has to provide.",
						},
						"updated_at": computedString("When the template was last updated (RFC 3339)."),
					},
				},
			},
		},
	}
}

func (d *sharedCheckTemplatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *sharedCheckTemplatesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data sharedCheckTemplatesDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	list, err := d.api.ListSharedTemplates(ctx, data.Q.ValueString(), data.Type.ValueString(), data.Limit.ValueInt64())
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the shared check templates", err)

		return
	}

	data.ID = types.StringValue("shared-check-templates")
	data.Templates = make([]sharedTemplateMetaModel, 0, len(list))
	fillSharedTemplateMetas(&data.Templates, list)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// fillSharedTemplateMetas converts the metadata entries into model elements.
func fillSharedTemplateMetas(out *[]sharedTemplateMetaModel, list []client.TemplateDocumentMeta) {
	for i := range list {
		entry := sharedTemplateMetaModel{
			Ref:         types.StringValue(list[i].Ref),
			Hash:        types.StringValue(list[i].Hash),
			Name:        types.StringValue(list[i].Name),
			Description: optionalString(list[i].Description, types.StringNull()),
			Type:        types.StringValue(list[i].Type),
			UpdatedAt:   optionalString(list[i].UpdatedAt, types.StringNull()),
		}

		entry.ExpectedSecrets = stringListValue(list[i].ExpectedSecrets)

		*out = append(*out, entry)
	}
}

// --- solidping_shared_check_template ---

type sharedCheckTemplateDataSource struct {
	api *client.Client
}

type sharedCheckTemplateDataModel struct {
	ID              types.String         `tfsdk:"id"`
	Org             types.String         `tfsdk:"org"`
	Slug            types.String         `tfsdk:"slug"`
	Document        jsontypes.Normalized `tfsdk:"document"`
	Ref             types.String         `tfsdk:"ref"`
	Hash            types.String         `tfsdk:"hash"`
	Name            types.String         `tfsdk:"name"`
	Description     types.String         `tfsdk:"description"`
	Type            types.String         `tfsdk:"type"`
	ExpectedSecrets types.List           `tfsdk:"expected_secrets"`
	UpdatedAt       types.String         `tfsdk:"updated_at"`
}

func newSharedCheckTemplateDataSource() datasource.DataSource {
	return &sharedCheckTemplateDataSource{}
}

func (d *sharedCheckTemplateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shared_check_template"
}

func (d *sharedCheckTemplateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Read one shared check template as a template document: a template of this instance " +
			"whose `visibility` is `link` or `listed`, addressed by its organization and slug. This is public " +
			"data, read without signing in. A `private` template, an unknown slug, and everything when the " +
			"operator turned template sharing off all answer 404.\n\n" +
			"`document` holds the whole export document (version 2): its `checks` entry is what a check made " +
			"from the template gets as its base, and its `template` object carries the hash. Feed the document " +
			"and the hash to the `template`, `template_document` and `template_hash` attributes of " +
			"`solidping_check` to create a check from a template of another instance.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("Internal identifier of this data source (`<org>/<slug>`)."),
			"org": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Slug of the organization the template belongs to (as in its `ref`).",
			},
			"slug": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Slug of the template.",
			},
			"document": schema.StringAttribute{
				CustomType:          jsontypes.NormalizedType{},
				Computed:            true,
				MarkdownDescription: "The whole template document, as a JSON object. Read it with `jsondecode`.",
			},
			"ref":         computedString("Address of the template, as `<org>/<slug>`."),
			"hash":        computedString("Hash of the template's type, config and period."),
			"name":        computedString("Display name of the template."),
			"description": computedString("What the template is for."),
			"type":        computedString("Check type the checks made from it run."),
			"expected_secrets": schema.ListAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "The secrets a check made from the template has to provide.",
			},
			"updated_at": computedString("When the template was last updated (RFC 3339)."),
		},
	}
}

func (d *sharedCheckTemplateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *sharedCheckTemplateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data sharedCheckTemplateDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	doc, err := d.api.GetSharedTemplate(ctx, data.Org.ValueString(), data.Slug.ValueString())
	if err != nil {
		addSharedTemplateReadError(&resp.Diagnostics, err)

		return
	}

	meta := doc.Meta

	data.ID = types.StringValue(data.Org.ValueString() + "/" + data.Slug.ValueString())
	data.Document = encodeJSONObject(doc.Raw, &resp.Diagnostics)
	data.Ref = types.StringValue(meta.Ref)
	data.Hash = types.StringValue(meta.Hash)
	data.Name = types.StringValue(meta.Name)
	data.Description = optionalString(meta.Description, types.StringNull())
	data.Type = types.StringValue(meta.Type)
	data.ExpectedSecrets = stringListValue(meta.ExpectedSecrets)
	data.UpdatedAt = optionalString(meta.UpdatedAt, types.StringNull())

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// addSharedTemplateReadError surfaces the 404 the public read answers for a
// private template, an unknown slug and sharing turned off alike.
func addSharedTemplateReadError(diags *diag.Diagnostics, err error) {
	if client.IsNotFound(err) {
		diags.AddError("Shared check template not found",
			"The template was not found as a shared template. It may be `private` (set its `visibility` to "+
				"`link` or `listed` on the `solidping_check_template`), the slug or organization may be wrong, "+
				"or the operator of the server may have turned template sharing off.")

		return
	}

	addAPIError(diags, "read the shared check template", err)
}
