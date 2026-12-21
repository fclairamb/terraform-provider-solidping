package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*apiTokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*apiTokenResource)(nil)
	_ resource.ResourceWithImportState = (*apiTokenResource)(nil)
)

// apiTokenScopes are the scopes a personal access token may be created with.
// An empty (or omitted) list is a full-access token.
var apiTokenScopes = []string{"mcp", "mcp:read", "evidence:read", "knowledge:write"}

// keptUnlessReplacing is the plan modifier of the token value: it is shown
// once, at creation, and never read back — the state value is kept — unless a
// replacement is planned (the id becomes unknown), in which case it stays
// unknown so the provider can write the new token.
type keptUnlessReplacing struct{}

func (keptUnlessReplacing) Description(_ context.Context) string {
	return "value is kept from the state, unless the token is replaced"
}

func (m keptUnlessReplacing) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessReplacing) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.State.Raw.IsNull() {
		return
	}

	// A replacement wipes the state of the old token: the plan of the new one
	// carries an unknown id, hence an unknown token value.
	var plannedID types.String

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("id"), &plannedID)...)

	if plannedID.IsNull() || plannedID.IsUnknown() {
		return
	}

	resp.PlanValue = req.StateValue
}

type apiTokenResource struct {
	api *client.Client
}

type apiTokenModel struct {
	ID         types.String      `tfsdk:"id"`
	Name       types.String      `tfsdk:"name"`
	ExpiresAt  timetypes.RFC3339 `tfsdk:"expires_at"`
	Scopes     types.Set         `tfsdk:"scopes"`
	Token      types.String      `tfsdk:"token"`
	CreatedAt  timetypes.RFC3339 `tfsdk:"created_at"`
	LastUsedAt timetypes.RFC3339 `tfsdk:"last_used_at"`
	OrgSlug    types.String      `tfsdk:"org_slug"`
}

func newAPITokenResource() resource.Resource { return &apiTokenResource{} }

func (r *apiTokenResource) Metadata(
	_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_api_token"
}

func (r *apiTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A personal access token (PAT) of the **token owner's** account, for the provider's " +
			"organization. The API lists the caller's own tokens only: each resource manages one token of the " +
			"identity the provider authenticates with.\n\n" +
			"The token value is shown **once**, at creation: it lives in the state, and is never read back from " +
			"the server. It authenticates the SolidPing REST API (and the MCP endpoint, when scoped) like the " +
			"password of its owner, minus the role: a scoped token can reach only its scopes.\n\n" +
			"The API has no update endpoint: changing `name`, `expires_at` or `scopes` replaces the token (the " +
			"old one is revoked and a new value is minted). Importing a token loses the value — the API cannot " +
			"return it — and `token` stays null until a replacement.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the token.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Display name. Names need not be unique; tokens are identified by their uid. " +
					"Changing it replaces the token (the API has no update endpoint).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"expires_at": schema.StringAttribute{
				CustomType: timetypes.RFC3339Type{},
				Optional:   true,
				MarkdownDescription: "Expiry of the token, as an RFC 3339 timestamp. The server accepts any date, " +
					"in the past included — an expired token stops authenticating. When the provider itself " +
					"authenticates with a PAT that expires, a new token may not outlive it. Changing it replaces " +
					"the token.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"scopes": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Scopes the token is restricted to: `mcp`, `mcp:read`, `evidence:read` or " +
					"`knowledge:write`. Omitting the attribute (or setting an empty set) keeps the token " +
					"full-access, i.e. it inherits the owner's role. `evidence:read` stands alone, and " +
					"`knowledge:write` goes with `mcp:read` only. Changing it replaces the token.",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
					setplanmodifier.RequiresReplace(),
				},
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(apiTokenScopes...)),
				},
			},
			"token": schema.StringAttribute{
				Computed:  true,
				Sensitive: true,
				MarkdownDescription: "Value of the token (`pat_…`), shown once at creation. It authenticates " +
					"requests as `Authorization: Bearer <token>`. Never returned again: `terraform import` and " +
					"`terraform refresh` leave it as recorded in the state (null after an import).",
				PlanModifiers: []planmodifier.String{keptUnlessReplacing{}},
			},
			"created_at": schema.StringAttribute{
				CustomType:          timetypes.RFC3339Type{},
				Computed:            true,
				MarkdownDescription: "Creation timestamp of the token.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_used_at": schema.StringAttribute{
				CustomType: timetypes.RFC3339Type{},
				Computed:   true,
				MarkdownDescription: "Last time the token authenticated a request, as the server records it. " +
					"Server-set: it moves on its own and shows no diff.",
			},
			"org_slug": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Slug of the organization the token belongs to (server-set).",
			},
		},
	}
}

func (r *apiTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *apiTokenResource) payload(ctx context.Context, plan *apiTokenModel) client.Payload {
	body := client.Payload{"name": plan.Name.ValueString()}

	putRFC3339(body, "expiresAt", plan.ExpiresAt)
	putStringSet(ctx, body, "scopes", plan.Scopes, nil)

	return body
}

// apply maps a creation answer onto the plan. An empty scopes answer keeps the
// planned value: the API cannot tell a full-access token (no scopes) from an
// empty list, and both mean full access.
func (m *apiTokenModel) apply(created *client.APITokenCreated) {
	m.ID = types.StringValue(created.UID)
	m.Name = types.StringValue(created.Name)
	m.Token = types.StringValue(created.Token)
	m.ExpiresAt = rfc3339OrNull(created.ExpiresAt, m.ExpiresAt)
	m.CreatedAt = timetypes.NewRFC3339ValueMust(created.CreatedAt)
	// Known only through the list: null until the first Read.
	m.LastUsedAt = timetypes.NewRFC3339Null()
}

// readFrom maps a list entry onto the state. The list answers `created_at`
// with a truncated timestamp; the timestamp is the same to the second.
func (m *apiTokenModel) readFrom(ctx context.Context, token *client.APIToken, diags *diag.Diagnostics) {
	m.Name = types.StringValue(token.Name)
	m.ExpiresAt = rfc3339OrNull(token.ExpiresAt, m.ExpiresAt)
	m.OrgSlug = optionalString(token.OrgSlug, m.OrgSlug)

	if token.CreatedAt != "" {
		m.CreatedAt = timetypes.NewRFC3339ValueMust(token.CreatedAt)
	}

	if token.LastUsedAt != "" {
		m.LastUsedAt = timetypes.NewRFC3339ValueMust(token.LastUsedAt)
	} else {
		m.LastUsedAt = timetypes.NewRFC3339Null()
	}

	if len(token.Scopes) > 0 {
		value, d := types.SetValueFrom(ctx, types.StringType, token.Scopes)
		diags.Append(d...)

		m.Scopes = value
	}
}

// findToken reads the caller's token list and locates the token by uid. The
// list also carries the caller's sessions, which a uid never matches.
func (r *apiTokenResource) findToken(ctx context.Context, uid string, diags *diag.Diagnostics) *client.APIToken {
	tokens, err := r.api.ListAPITokens(ctx)
	if err != nil {
		addAPIError(diags, "list the API tokens", err)

		return nil
	}

	if i := slices.IndexFunc(tokens, func(t client.APIToken) bool {
		return t.UID == uid
	}); i >= 0 {
		return &tokens[i]
	}

	return nil
}

func (r *apiTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiTokenModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.api.CreateAPIToken(ctx, r.payload(ctx, &plan))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the API token", err)

		return
	}

	plan.apply(created)
	plan.OrgSlug = types.StringValue(r.api.Org())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	token := r.findToken(ctx, state.ID.ValueString(), &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	if token == nil {
		// Revoked out of band.
		resp.State.RemoveResource(ctx)

		return
	}

	state.readFrom(ctx, token, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *apiTokenResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Every writable attribute forces replacement: the framework never calls
	// Update. This is a safety net that should never run.
	resp.Diagnostics.AddError("Unexpected update",
		"An API token cannot be updated in place; every attribute change replaces it. This is a bug.")
}

func (r *apiTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiTokenModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.RevokeAPIToken(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "revoke the API token", err)
	}
}

// ImportState accepts `org/uid` (a bare `uid` is accepted too). The token
// value cannot be recovered: `token` stays null until the token is replaced.
func (r *apiTokenResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
