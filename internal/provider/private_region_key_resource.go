package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*privateRegionKeyResource)(nil)
	_ resource.ResourceWithConfigure   = (*privateRegionKeyResource)(nil)
	_ resource.ResourceWithImportState = (*privateRegionKeyResource)(nil)
)

// keptUnlessRotatingKey keeps a server-derived value from the state unless a
// key rotation is planned (rotate_key false -> true), in which case the value
// stays unknown so the provider can replace it on apply.
type keptUnlessRotatingKey struct{}

func (keptUnlessRotatingKey) Description(_ context.Context) string {
	return "value is kept from the state, unless the region key is rotated"
}

func (m keptUnlessRotatingKey) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keptUnlessRotatingKey) PlanModifyString(
	ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse,
) {
	if req.State.Raw.IsNull() {
		return
	}

	var plannedRotate, stateRotate types.Bool

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotate_key"), &plannedRotate)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rotate_key"), &stateRotate)...)

	if !plannedRotate.IsNull() && plannedRotate.ValueBool() && (stateRotate.IsNull() || !stateRotate.ValueBool()) {
		return
	}

	resp.PlanValue = req.StateValue
}

type privateRegionKeyResource struct {
	api *client.Client
}

type privateRegionKeyModel struct {
	ID          types.String      `tfsdk:"id"`
	RegionSlug  types.String      `tfsdk:"region_slug"`
	Force       types.Bool        `tfsdk:"force"`
	RotateKey   types.Bool        `tfsdk:"rotate_key"`
	Identity    types.String      `tfsdk:"identity"`
	Recipient   types.String      `tfsdk:"recipient"`
	Fingerprint types.String      `tfsdk:"fingerprint"`
	CreatedAt   timetypes.RFC3339 `tfsdk:"created_at"`
}

func newPrivateRegionKeyResource() resource.Resource { return &privateRegionKeyResource{} }

func (r *privateRegionKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_private_region_key"
}

func (r *privateRegionKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The shared region key of a private region (key mode `shared`).\n\n" +
			"The provider generates a hybrid post-quantum age keypair (ML-KEM-768 + X25519), registers its " +
			"public recipient on the region, and exposes the secret identity for the region's agents. " +
			"Give `identity` to every agent of the location via `SP_AGENT_REGION_KEYS` (or " +
			"`SP_AGENT_REGION_KEYS_FILE`); the server only ever receives the public half.\n\n" +
			"The identity is sensitive and lives in the Terraform state (the server never returns it), " +
			"mirroring `solidping_event_feed`: after importing a region key, `identity` is empty until " +
			"`rotate_key = true` generates and registers a new key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Slug of the private region (one shared key per region).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region_slug": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Slug of the private region owning the key. Changing it replaces the resource; " +
					"reference the computed `id` of the region (`solidping_private_region.dc1.id`).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(privateRegionSlugRegexp,
						"must be 2-30 lowercase letters, digits and hyphens, starting with a letter"),
				},
			},
			"force": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Register the key even when active agents of the region do not advertise it yet " +
					"(server error `409 REGION_KEY_NOT_DISTRIBUTED`). Their checks fail until they receive the " +
					"identity via `SP_AGENT_REGION_KEYS` and restart. Defaults to `false`.",
			},
			"rotate_key": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Set to `true` to generate and register a new region key on the next apply " +
					"(rotates the server key and replaces `identity`, `recipient`, `fingerprint` and `created_at`). " +
					"The flag stays `true` after the rotation; set it back to `false` and to `true` again to rotate a " +
					"second time.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"identity": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret hybrid age identity (`AGE-SECRET-KEY-PQ-1…`) to give to the region's agents. Never returned by the server; stored in the state.",
				PlanModifiers:       []planmodifier.String{keptUnlessRotatingKey{}},
			},
			"recipient": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Public hybrid age recipient (`age1pq1…`) registered on the region.",
				PlanModifiers:       []planmodifier.String{keptUnlessRotatingKey{}},
			},
			"fingerprint": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Fingerprint of the shared region key as reported by the server.",
				PlanModifiers:       []planmodifier.String{keptUnlessRotatingKey{}},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				CustomType:          timetypes.RFC3339Type{},
				MarkdownDescription: "When the shared region key was set (RFC 3339).",
			},
		},
	}
}

func (r *privateRegionKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// recipientFingerprint matches the server's credentials.RecipientFingerprint:
// hex(sha256(recipient)[:8]).
func recipientFingerprint(recipient string) string {
	sum := sha256.Sum256([]byte(recipient))

	return hex.EncodeToString(sum[:8])
}

func generateRegionKey() (identity, recipient, fingerprint string, err error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", "", "", fmt.Errorf("generate hybrid age identity: %w", err)
	}

	identity = id.String()
	recipient = id.Recipient().String()

	return identity, recipient, recipientFingerprint(recipient), nil
}

func recipientOfIdentity(identity string) (string, error) {
	id, err := age.ParseHybridIdentity(identity)
	if err != nil {
		return "", err
	}

	return id.Recipient().String(), nil
}

func addRegionKeyAPIError(diags *diag.Diagnostics, action string, err error) {
	var apiErr *client.APIError

	if errors.As(err, &apiErr) && apiErr.Code == "REGION_KEY_NOT_DISTRIBUTED" {
		diags.AddError("SolidPing API error",
			fmt.Sprintf("Could not %s: %s\n\nActive agents of the region do not advertise the new key yet. "+
				"Set force = true to register it anyway; their checks fail until they receive the identity "+
				"via SP_AGENT_REGION_KEYS and restart.", action, err.Error()))

		return
	}

	addAPIError(diags, action, err)
}

func (m *privateRegionKeyModel) applyKey(regionSlug string, key *client.RegionKey, identity types.String) {
	m.ID = types.StringValue(regionSlug)
	m.RegionSlug = types.StringValue(regionSlug)
	m.Identity = identity
	m.Recipient = types.StringValue(key.Recipient)
	m.Fingerprint = types.StringValue(key.Fingerprint)
	m.CreatedAt = timetypes.NewRFC3339TimeValue(key.CreatedAt)
}

func (r *privateRegionKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan privateRegionKeyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	identity, recipient, _, err := generateRegionKey()
	if err != nil {
		resp.Diagnostics.AddError("Could not generate the shared region key", err.Error())

		return
	}

	key, err := r.api.SetRegionKey(ctx, plan.RegionSlug.ValueString(), recipient, plan.Force.ValueBool())
	if err != nil {
		addRegionKeyAPIError(&resp.Diagnostics, "set the shared region key", err)

		return
	}

	plan.applyKey(plan.RegionSlug.ValueString(), key, types.StringValue(identity))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *privateRegionKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state privateRegionKeyModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	regions, err := r.api.ListPrivateRegions(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the private regions", err)

		return
	}

	var region *client.PrivateRegion

	for i := range regions {
		if regions[i].Slug == state.RegionSlug.ValueString() {
			region = &regions[i]

			break
		}
	}

	if region == nil {
		resp.State.RemoveResource(ctx)

		return
	}

	if region.RegionKey == nil {
		resp.Diagnostics.AddWarning("Shared region key no longer exists",
			fmt.Sprintf("Private region %q has no shared region key on the server; removing it from the state. "+
				"A region key resource in the configuration recreates it on the next apply.", region.Slug))
		resp.State.RemoveResource(ctx)

		return
	}

	state.Recipient = types.StringValue(region.RegionKey.Recipient)
	state.Fingerprint = types.StringValue(region.RegionKey.Fingerprint)
	state.CreatedAt = timetypes.NewRFC3339TimeValue(region.RegionKey.CreatedAt)

	if !state.Identity.IsNull() && !state.Identity.IsUnknown() && state.Identity.ValueString() != "" {
		recipient, parseErr := recipientOfIdentity(state.Identity.ValueString())

		if parseErr == nil {
			derived := recipientFingerprint(recipient)
			if derived != region.RegionKey.Fingerprint {
				resp.Diagnostics.AddWarning("Shared region key rotated outside Terraform",
					fmt.Sprintf("Private region %q has shared key fingerprint %s on the server, but the identity "+
						"in the Terraform state has fingerprint %s. The stored identity can no longer open secrets "+
						"sealed to the current key. Set rotate_key = true to generate and register a new key under "+
						"Terraform control.", region.Slug, region.RegionKey.Fingerprint, derived))
			}
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *privateRegionKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state privateRegionKeyModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	regionSlug := state.RegionSlug.ValueString()

	if plan.RotateKey.ValueBool() && !state.RotateKey.ValueBool() {
		identity, recipient, _, err := generateRegionKey()
		if err != nil {
			resp.Diagnostics.AddError("Could not generate the shared region key", err.Error())

			return
		}

		key, err := r.api.SetRegionKey(ctx, regionSlug, recipient, plan.Force.ValueBool())
		if err != nil {
			addRegionKeyAPIError(&resp.Diagnostics, "rotate the shared region key", err)

			return
		}

		state.applyKey(regionSlug, key, types.StringValue(identity))
	}

	// rotate_key stays true after the rotation, so the false -> true cycle
	// rotates again. Changing force alone does not call the API.
	state.Force = plan.Force
	state.RotateKey = plan.RotateKey

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *privateRegionKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state privateRegionKeyModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteRegionKey(ctx, state.RegionSlug.ValueString()); err != nil && !client.IsNotFound(err) {
		addRegionKeyAPIError(&resp.Diagnostics, "delete the shared region key", err)
	}
}

func (r *privateRegionKeyResource) ImportState(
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
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("region_slug"), slug)...)
	resp.Diagnostics.AddWarning("Region key identity not recovered",
		"The server never returns the shared key's private identity. Set rotate_key = true and apply to generate "+
			"and register a new key under Terraform control.")
}
