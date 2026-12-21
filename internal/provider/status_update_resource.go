package provider

import (
	"context"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*statusUpdateResource)(nil)
	_ resource.ResourceWithConfigure   = (*statusUpdateResource)(nil)
	_ resource.ResourceWithImportState = (*statusUpdateResource)(nil)
)

type statusUpdateResource struct {
	api *client.Client
}

type statusUpdateModel struct {
	ID                     types.String         `tfsdk:"id"`
	StatusPageUID          types.String         `tfsdk:"status_page_uid"`
	SectionUID             types.String         `tfsdk:"section_uid"`
	CheckUID               types.String         `tfsdk:"check_uid"`
	IncidentUID            types.String         `tfsdk:"incident_uid"`
	Title                  types.String         `tfsdk:"title"`
	BodyMarkdown           types.String         `tfsdk:"body_markdown"`
	LinkURL                types.String         `tfsdk:"link_url"`
	Kind                   types.String         `tfsdk:"kind"`
	PublishedAt            timetypes.RFC3339    `tfsdk:"published_at"`
	Translations           jsontypes.Normalized `tfsdk:"translations"`
	AuthorUID              types.String         `tfsdk:"author_uid"`
	IncidentPublicationUID types.String         `tfsdk:"incident_publication_uid"`
}

func newStatusUpdateResource() resource.Resource { return &statusUpdateResource{} }

func (r *statusUpdateResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_status_update"
}

func (r *statusUpdateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A status update: a post published on a status page, optionally scoped to a " +
			"section, a check or an incident, with per-language translations.\n\n" +
			"~> The update PATCH is presence-aware: **removing `section_uid`, `check_uid`, `incident_uid`, " +
			"`link_url` or `translations` from the configuration clears them on the server** on the next " +
			"apply (a `null` is sent explicitly). Set them only when you mean to manage them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the status update.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status_page_uid": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "UID of the status page the update is posted on. Changing it replaces the update.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"section_uid": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UID of the section the update is scoped to. Removing it clears the link.",
				Validators:          []validator.String{nonEmptyUIDValidator{}},
			},
			"check_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of the check the update is scoped to: the check must be a resource of the " +
					"status page. Removing it clears the link. When an incident is linked and implies a check, " +
					"the server may overwrite this with the incident's check.",
				Validators: []validator.String{nonEmptyUIDValidator{}},
			},
			"incident_uid": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UID of the incident the update is threaded under. Removing it clears the link.",
				Validators:          []validator.String{nonEmptyUIDValidator{}},
			},
			"title": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Title of the update (1 to 200 characters).",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 200)},
			},
			"body_markdown": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Body of the update, in Markdown (1 to 16384 characters).",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 16384)},
			},
			"link_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "External link (an `http`/`https` URL with a host). Removing it, or setting it " +
					"to an empty string, clears it.",
				Validators: []validator.String{linkURLValidator{}},
			},
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "One of `investigating`, `identified`, `monitoring`, `resolved`, `maintenance`, `info`.",
				Validators: []validator.String{
					stringvalidator.OneOf("investigating", "identified", "monitoring", "resolved", "maintenance", "info"),
				},
			},
			"published_at": schema.StringAttribute{
				CustomType: timetypes.RFC3339Type{},
				Optional:   true,
				Computed:   true,
				MarkdownDescription: "Publication time, as an RFC 3339 timestamp. Defaults to the time of the " +
					"first apply (the server clock).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"translations": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				MarkdownDescription: "Per-language translations, as a JSON object keyed by language code " +
					"(`fr`, `de`, `es`, `zh`, `pt-BR`, `pt-PT`, ...): " +
					"`jsonencode({ fr = { title = \"Titre\", body = \"Corps\" } })`. Each entry needs a `title` " +
					"(and a `body` while `body_markdown` is non-empty); the page's own language is refused. " +
					"Written as a whole: a language absent from the map is removed on the server, and removing " +
					"the attribute clears every translation.",
			},
			"author_uid": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the user who wrote the update (the token's user).",
			},
			"incident_publication_uid": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "UID of the incident publication the update is threaded under, when it is " +
					"part of an incident's publication pipeline.",
			},
		},
	}
}

func (r *statusUpdateResource) Configure(
	_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse,
) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the request body. On create the optional UIDs are omitted
// when null; on update they are always sent, because the server reads an
// explicit null as "clear this link".
func (r *statusUpdateResource) payload(
	plan *statusUpdateModel, state *statusUpdateModel, diags *diag.Diagnostics,
) client.Payload {
	body := client.Payload{
		"title":        plan.Title.ValueString(),
		"bodyMarkdown": plan.BodyMarkdown.ValueString(),
		"kind":         plan.Kind.ValueString(),
	}

	if state == nil {
		putString(body, "statusPageUid", plan.StatusPageUID)
		putString(body, "sectionUid", plan.SectionUID)
		putString(body, "checkUid", plan.CheckUID)
		putString(body, "incidentUid", plan.IncidentUID)

		// The server defaults to "now" when publishedAt is omitted.
		putRFC3339(body, "publishedAt", plan.PublishedAt)

		if translations, send := translationsPayload(plan, nil, diags); send {
			body["translations"] = translations
		}

		putString(body, "linkUrl", plan.LinkURL)

		return body
	}

	if plan.Title != state.Title {
		body["title"] = plan.Title.ValueString()
	}

	if plan.BodyMarkdown != state.BodyMarkdown {
		body["bodyMarkdown"] = plan.BodyMarkdown.ValueString()
	}

	if plan.Kind != state.Kind {
		body["kind"] = plan.Kind.ValueString()
	}

	if !plan.PublishedAt.Equal(state.PublishedAt) && !plan.PublishedAt.IsNull() && !plan.PublishedAt.IsUnknown() {
		body["publishedAt"] = plan.PublishedAt.ValueString()
	}

	// Presence-aware fields: always sent, null clears.
	body["sectionUid"] = stringOrNull(plan.SectionUID)
	body["checkUid"] = stringOrNull(plan.CheckUID)
	body["incidentUid"] = stringOrNull(plan.IncidentUID)
	body["linkUrl"] = stringOrNull(plan.LinkURL)

	if translations, send := translationsPayload(plan, state, diags); send {
		body["translations"] = translations
	}

	return body
}

// stringOrNull maps a config string to the PATCH value: null is sent as an
// explicit JSON null (the clear signal), the value otherwise.
func stringOrNull(value types.String) any {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	return value.ValueString()
}

// translationsPayload decodes the planned translations.
//
// With state == nil (create) it returns the decoded map, or no-send when the
// attribute is null or an empty object (the server stores nothing).
//
// On update it returns:
//   - no-send when the plan matches the state;
//   - an explicit null (send) when the attribute was removed or emptied, which
//     clears every translation on the server;
//   - the decoded map (send) otherwise, as the PATCH replaces the whole map.
func translationsPayload(plan, state *statusUpdateModel, diags *diag.Diagnostics) (any, bool) {
	known := !plan.Translations.IsNull() && !plan.Translations.IsUnknown()

	if state != nil && plan.Translations.Equal(state.Translations) {
		return nil, false // unchanged
	}

	if !known {
		// Removed from the configuration (or not set yet): clear the whole map
		// when the server holds translations.
		if state == nil {
			return nil, false
		}

		return nil, !state.Translations.IsNull() && !state.Translations.IsUnknown()
	}

	decoded := decodeJSONObject(plan.Translations, "translations", diags)
	if diags.HasError() {
		return nil, false
	}

	if len(decoded) == 0 {
		// An empty object is a clear too (the API reads {} as "clear").
		return nil, true
	}

	return decoded, true
}

func (m *statusUpdateModel) apply(update *client.StatusUpdate) {
	m.ID = types.StringValue(update.UID)
	m.StatusPageUID = types.StringValue(update.StatusPageUID)
	m.SectionUID = optionalStringPtr(update.SectionUID)
	m.CheckUID = optionalStringPtr(update.CheckUID)
	m.IncidentUID = optionalStringPtr(update.IncidentUID)
	m.Title = types.StringValue(update.Title)
	m.BodyMarkdown = types.StringValue(update.BodyMarkdown)
	m.LinkURL = optionalString(deref(update.LinkURL), m.LinkURL)
	m.Kind = types.StringValue(update.Kind)
	m.PublishedAt = rfc3339OrNull(canonicalRFC3339(update.PublishedAt), m.PublishedAt)
	m.Translations = encodeTranslations(update.Translations, m.Translations)
	m.AuthorUID = optionalString(update.AuthorUID, m.AuthorUID)
	m.IncidentPublicationUID = optionalStringPtr(update.IncidentPublicationUID)
}

// canonicalRFC3339 renormalizes a server timestamp. The create response and
// the read do not spell the fractional seconds with the same precision (the
// database stores microseconds), which would make import and create disagree.
func canonicalRFC3339(value string) string {
	if value == "" {
		return ""
	}

	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}

	return parsed.Truncate(time.Microsecond).Format(time.RFC3339Nano)
}

func optionalStringPtr(value *string) types.String {
	if value == nil {
		return types.StringNull()
	}

	return types.StringValue(*value)
}

// encodeTranslations turns the server's translations into the JSON attribute.
// An absent map becomes a null attribute: the server stores nothing, so this
// is the faithful representation (an empty object would diff forever).
func encodeTranslations(server map[string]client.TranslationEntry, prior jsontypes.Normalized) jsontypes.Normalized {
	if len(server) == 0 {
		return jsontypes.NewNormalizedNull()
	}

	out := make(map[string]any, len(server))

	for lang, entry := range server {
		e := map[string]any{"title": entry.Title}

		if entry.Body != nil {
			e["body"] = *entry.Body
		}

		out[lang] = e
	}

	var diags diag.Diagnostics

	encoded := encodeJSONObject(out, &diags)
	if diags.HasError() {
		return prior
	}

	return encoded
}

// nonEmptyUIDValidator rejects an empty string: the API answers a validation
// error, while a null (an omitted attribute) is the documented clear signal.
type nonEmptyUIDValidator struct{}

var _ validator.String = nonEmptyUIDValidator{}

func (v nonEmptyUIDValidator) Description(_ context.Context) string {
	return "the UID must not be empty"
}

func (v nonEmptyUIDValidator) MarkdownDescription(_ context.Context) string {
	return "the UID must not be empty"
}

func (v nonEmptyUIDValidator) ValidateString(
	_ context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	if req.ConfigValue.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty UID",
			"An empty UID is refused by the API. Remove the attribute to clear the link instead.")
	}
}

// linkURLValidator checks that link_url is an http/https URL with a host. An
// empty string is allowed: the API treats it as "unset" (and clears the field
// on update).
type linkURLValidator struct{}

var _ validator.String = linkURLValidator{}

func (v linkURLValidator) Description(_ context.Context) string {
	return "the value must be an http or https URL with a host"
}

func (v linkURLValidator) MarkdownDescription(_ context.Context) string {
	return "the value must be an `http` or `https` URL with a host"
}

func (v linkURLValidator) ValidateString(
	_ context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	raw := req.ConfigValue.ValueString()
	if raw == "" {
		return
	}

	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid link URL",
			"`link_url` must be a valid http or https URL with a host, e.g. `https://status.example.com/blog`.")
	}
}

func (r *statusUpdateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan statusUpdateModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	update, err := r.api.CreateStatusUpdate(ctx, r.payload(&plan, nil, &resp.Diagnostics))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the status update", err)

		return
	}

	plan.apply(update)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusUpdateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state statusUpdateModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	update, err := r.api.GetStatusUpdate(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the status update", err)

		return
	}

	state.apply(update)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *statusUpdateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state statusUpdateModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	update, err := r.api.UpdateStatusUpdate(ctx, state.ID.ValueString(), r.payload(&plan, &state, &resp.Diagnostics))
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the status update", err)

		return
	}

	plan.apply(update)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *statusUpdateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state statusUpdateModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteStatusUpdate(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the status update", err)
	}
}

func (r *statusUpdateResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
