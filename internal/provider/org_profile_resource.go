package provider

import (
	"context"
	"encoding/base64"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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

// base64Std is the encoding `filebase64(...)` produces.
var base64Std = base64.StdEncoding

var (
	_ resource.Resource                     = (*orgProfileResource)(nil)
	_ resource.ResourceWithConfigure        = (*orgProfileResource)(nil)
	_ resource.ResourceWithImportState      = (*orgProfileResource)(nil)
	_ resource.ResourceWithConfigValidators = (*orgProfileResource)(nil)
)

type orgProfileResource struct {
	api *client.Client
}

type orgProfileModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Slug                types.String `tfsdk:"slug"`
	LogoURL             types.String `tfsdk:"logo_url"`
	LogoFileBase64      types.String `tfsdk:"logo_file_base64"`
	LogoFileContentType types.String `tfsdk:"logo_file_content_type"`
}

func newOrgProfileResource() resource.Resource { return &orgProfileResource{} }

func (r *orgProfileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_org_profile"
}

func (r *orgProfileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The profile of the provider's organization: display name and logo. " +
			"There is one per organization: declare it once.\n\n" +
			"Creating the resource takes the profile over, destroying it only removes it from the state: " +
			"the name and the logo keep their last value. The logo is either `logo_url` or an upload through " +
			"`logo_file_base64` (never both). Owner only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The organization slug.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Display name shown across the dashboard and the public status pages. " +
					"1 to 100 characters, not blank. Omitted: the name is left as the server has it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:    []validator.String{stringvalidator.LengthBetween(1, 100)},
			},
			"slug": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "URL slug of the organization (3-20 lowercase alphanumeric characters and " +
					"hyphens). Not managed by this resource: renaming it moves every URL of the organization, " +
					"including the public status pages and badges pasted elsewhere, and invalidates the " +
					"organization-scoped token this provider talks with (probed on 0.73.0: a personal access " +
					"token cannot even carry the rename out — the server applies it, then answers an error). " +
					"Rename the organization from the dashboard, as a person.",
			},
			"logo_url": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Logo of the organization: an absolute `http(s)` URL of at most 2048 " +
					"characters, or the `/pub/assets/{uid}` path of an image uploaded with `logo_file_base64`. " +
					"Set it to `\"\"` to remove the logo (an uploaded image is retired with it, so its public " +
					"path stops resolving). Omitted: the logo is left as the server has it, and the attribute " +
					"shows what is set.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), logoURLUploadModifier{}},
				Validators: []validator.String{
					stringvalidator.LengthAtMost(2048),
					stringvalidator.ConflictsWith(path.MatchRoot("logo_file_base64")),
				},
			},
			"logo_file_base64": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base64-encoded bytes of a logo to upload, e.g. " +
					"`filebase64(\"logo.png\")`. The server accepts PNG, JPEG, WebP, GIF and SVG images up to " +
					"1 MB, and `logo_url` then holds the `/pub/assets/{uid}` path it serves the image at. Each " +
					"upload produces a new path, so replacing the value re-uploads. The bytes are never read " +
					"back: import them with `logo_url` instead.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(1398104), // 1 MB in base64
					stringvalidator.ConflictsWith(path.MatchRoot("logo_url")),
				},
			},
			"logo_file_content_type": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Content type of `logo_file_base64`: one of `image/png`, `image/jpeg`, " +
					"`image/webp`, `image/gif`, `image/svg+xml`.",
				Validators: []validator.String{stringvalidator.OneOf(
					"image/png", "image/jpeg", "image/webp", "image/gif", "image/svg+xml")},
			},
		},
	}
}

func (r *orgProfileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *orgProfileResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		// An upload needs its content type: the server decides from the part
		// header whether the image is acceptable.
		resourcevalidator.RequiredTogether(
			path.MatchRoot("logo_file_base64"),
			path.MatchRoot("logo_file_content_type"),
		),
	}
}

// logoIsUploaded tells whether a server logo URL points at an uploaded asset
// rather than an external image.
func logoIsUploaded(logoURL string) bool {
	const prefix = "/pub/assets/"

	return len(logoURL) > len(prefix) && logoURL[:len(prefix)] == prefix
}

// logoURLUploadModifier recomputes logo_url whenever the logo comes from an
// upload: each upload mints a new /pub/assets/{uid} path, and a stale value
// carried over by UseStateForUnknown (say, the "" of a logo the resource just
// cleared, or the path of the image it replaces) would clash with the fresh
// path the upload answers.
type logoURLUploadModifier struct{}

var _ planmodifier.String = logoURLUploadModifier{}

func (m logoURLUploadModifier) Description(_ context.Context) string {
	return "Recomputed when the logo is uploaded."
}

func (m logoURLUploadModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m logoURLUploadModifier) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	var upload, contentType, stateUpload, stateContentType types.String

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("logo_file_base64"), &upload)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("logo_file_content_type"), &contentType)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("logo_file_base64"), &stateUpload)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("logo_file_content_type"), &stateContentType)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if upload.IsNull() {
		return // the logo is managed by logo_url, or not managed at all
	}

	// The same image is already uploaded and served: keep its path, no diff
	// and no re-upload. Otherwise (a create, new bytes, or a logo that went
	// away out-of-band) the plan waits for the fresh path of the new upload.
	if !stateUpload.IsNull() && stateUpload.Equal(upload) && stateContentType.Equal(contentType) &&
		logoIsUploaded(req.StateValue.ValueString()) {
		resp.PlanValue = req.StateValue

		return
	}

	resp.PlanValue = types.StringUnknown()
}

// write brings the profile from the server to the plan: name, then logo. With
// prior nil (a create) every configured change is applied; otherwise a change
// is applied when the plan differs from the state the refresh just read.
func (r *orgProfileResource) write(
	ctx context.Context, plan *orgProfileModel, prior *orgProfileModel, action string, diags *diag.Diagnostics,
) {
	current, err := r.api.GetCurrentUser(ctx)
	if err != nil {
		addAPIError(diags, action, err)

		return
	}

	org := current.Organization

	if !plan.Name.IsNull() && !plan.Name.IsUnknown() &&
		(prior == nil || !plan.Name.Equal(prior.Name)) {
		if _, err := r.api.UpdateOrgProfile(ctx, client.Payload{"name": plan.Name.ValueString()}); err != nil {
			addAPIError(diags, "update the organization name", err)

			return
		}
	}

	// The logo: an upload wins over logo_url, which the config validators
	// already forbid combining with it.
	switch {
	case !plan.LogoFileBase64.IsNull():
		uploadChanged := prior == nil ||
			!plan.LogoFileBase64.Equal(prior.LogoFileBase64) ||
			!plan.LogoFileContentType.Equal(prior.LogoFileContentType)

		if !uploadChanged && logoIsUploaded(deref(org.LogoURL)) {
			break // the same image is already the logo of the organization
		}

		data, err := base64Std.DecodeString(plan.LogoFileBase64.ValueString())
		if err != nil {
			diags.AddError("Invalid logo_file_base64", "The value must be base64-encoded image bytes: "+err.Error())

			return
		}

		if _, err := r.api.UploadOrgLogo(ctx, "logo."+plan.LogoFileContentType.ValueString()[6:],
			plan.LogoFileContentType.ValueString(), data); err != nil {
			addAPIError(diags, "upload the organization logo", err)

			return
		}

	case !plan.LogoURL.IsNull() && !plan.LogoURL.IsUnknown():
		value := plan.LogoURL.ValueString()

		switch {
		case value == "":
			if deref(org.LogoURL) != "" {
				if _, err := r.api.DeleteOrgLogo(ctx); err != nil {
					addAPIError(diags, "remove the organization logo", err)

					return
				}
			}

		case org.LogoURL == nil || *org.LogoURL != value:
			if _, err := r.api.UpdateOrgProfile(ctx, client.Payload{"logoUrl": value}); err != nil {
				addAPIError(diags, "set the organization logo", err)

				return
			}
		}
	}

	updated, err := r.api.GetCurrentUser(ctx)
	if err != nil {
		addAPIError(diags, "read the organization profile", err)

		return
	}

	plan.apply(r.api.Org(), updated.Organization)
}

// apply fills the model from the server, keeping what the server cannot echo
// back: the uploaded bytes stay whatever the configuration carries, and a
// logo_url of "" (remove the logo) survives the server answering null.
func (m *orgProfileModel) apply(org string, profile *client.OrgProfile) {
	m.ID = types.StringValue(org)
	m.Slug = types.StringValue(profile.Slug)
	m.Name = types.StringValue(profile.Name)

	logo := deref(profile.LogoURL)

	switch {
	case !m.LogoFileBase64.IsNull():
		// Upload-managed: the server always holds a /pub/assets path (or
		// nothing, after an out-of-band clear).
		m.LogoURL = types.StringValue(logo)
		m.LogoFileBase64 = types.StringValue(m.LogoFileBase64.ValueString())
		m.LogoFileContentType = types.StringValue(m.LogoFileContentType.ValueString())

	case !m.LogoURL.IsNull() && !m.LogoURL.IsUnknown():
		// logo_url manages the logo: keep "" when the server answered null.
		if logo != "" {
			m.LogoURL = types.StringValue(logo)
		}
		// else keep the configured value, "" included.

	default:
		m.LogoURL = optionalString(logo, m.LogoURL)
		m.LogoFileBase64 = types.StringNull()
		m.LogoFileContentType = types.StringNull()
	}
}

func (r *orgProfileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan orgProfileModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &plan, nil, "create the organization profile", &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *orgProfileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state orgProfileModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.api.GetCurrentUser(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the organization profile", err)

		return
	}

	state.apply(r.api.Org(), current.Organization)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *orgProfileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state orgProfileModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &plan, &state, "update the organization profile", &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the profile: an organization always has one.
func (r *orgProfileResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState accepts the organization slug, which must be the provider's.
func (r *orgProfileResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	if !checkImportOrg(r.api, req.ID, &resp.Diagnostics) {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
