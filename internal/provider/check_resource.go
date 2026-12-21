package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*checkResource)(nil)
	_ resource.ResourceWithConfigure   = (*checkResource)(nil)
	_ resource.ResourceWithImportState = (*checkResource)(nil)
)

var periodRegexp = regexp.MustCompile(`^\d{2,}:[0-5]\d:[0-5]\d$`)

type checkResource struct {
	api *client.Client
}

type checkModel struct {
	ID                  types.String         `tfsdk:"id"`
	Name                types.String         `tfsdk:"name"`
	Slug                types.String         `tfsdk:"slug"`
	Description         types.String         `tfsdk:"description"`
	Type                types.String         `tfsdk:"type"`
	Config              jsontypes.Normalized `tfsdk:"config"`
	ConfigSensitive     jsontypes.Normalized `tfsdk:"config_sensitive"`
	Enabled             types.Bool           `tfsdk:"enabled"`
	Period              types.String         `tfsdk:"period"`
	Regions             types.List           `tfsdk:"regions"`
	Placement           types.String         `tfsdk:"placement"`
	RegionCount         types.Int64          `tfsdk:"region_count"`
	Labels              types.Map            `tfsdk:"labels"`
	CheckGroupUID       types.String         `tfsdk:"check_group_uid"`
	EscalationPolicyUID types.String         `tfsdk:"escalation_policy_uid"`
	Dependencies        types.Set            `tfsdk:"dependencies"`
	Channels            types.Set            `tfsdk:"channels"`

	Template         types.String         `tfsdk:"template"`
	TemplateLinked   types.Bool           `tfsdk:"template_linked"`
	TemplateDocument jsontypes.Normalized `tfsdk:"template_document"`
	TemplateHash     types.String         `tfsdk:"template_hash"`
	TemplateSource   types.Object         `tfsdk:"template_source"`

	checkBehaviourModel
}

// templateSourceModel is one `template_source` value: the template the check
// was made from, as the server wrote it.
type templateSourceModel struct {
	Kind  types.String `tfsdk:"kind"`
	Ref   types.String `tfsdk:"ref"`
	Hash  types.String `tfsdk:"hash"`
	State types.String `tfsdk:"state"`
}

var templateSourceObjectType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"kind":  types.StringType,
		"ref":   types.StringType,
		"hash":  types.StringType,
		"state": types.StringType,
	},
}

// dependencyElement is the shape of one `dependencies` entry as written in the
// configuration (parent_slug is the key into the reconcile map).
type dependencyElement struct {
	ParentSlug  types.String `tfsdk:"parent_slug"`
	Kind        types.String `tfsdk:"kind"`
	Description types.String `tfsdk:"description"`
}

// dependencyModel is one edge as tracked by the provider (keyed by parent slug).
type dependencyModel struct {
	Kind        types.String `tfsdk:"kind"`
	Description types.String `tfsdk:"description"`
}

var dependenciesElementType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"parent_slug": types.StringType,
		"kind":        types.StringType,
		"description": types.StringType,
	},
}

func newCheckResource() resource.Resource { return &checkResource{} }

func (r *checkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_check"
}

func (r *checkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A monitoring check (HTTP, TCP, DNS, heartbeat, ...).\n\n" +
			"The type-specific settings go in `config`, as a JSON object. Secrets (passwords, tokens, " +
			"basic-auth credentials) go in `config_sensitive`: the API stores them encrypted and never " +
			"returns them, so the provider keeps them in the state as written and never reports drift on them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the check.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name. Derived from the target by the server when omitted.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "URL-friendly identifier, unique in the organization. Derived by the server when omitted.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "What this check monitors.",
			},
			"type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Check type: `http`, `tcp`, `icmp`, `dns`, `ssl`, `heartbeat`, `domain`, ... " +
					"(the full list is in the SolidPing documentation). Required unless the check is created from " +
					"a template (with `template` or `template_document`): the type then comes from the template. " +
					"Changing it replaces the check.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{checkTypeRequiredValidator{}},
			},
			"config": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				MarkdownDescription: "Type-specific configuration, as a JSON object: `jsonencode({ url = \"https://acme.com\" })`. " +
					"Required unless the check is created from a template: the config is then merged over the " +
					"template's (objects key by key, scalars and arrays replaced), so only what differs goes here. " +
					"Only the keys written here are compared with the server, so defaults the server adds never show as drift.",
				Validators: []validator.String{checkConfigRequiredValidator{}},
			},
			"config_sensitive": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				Sensitive:  true,
				MarkdownDescription: "Secret configuration keys, as a JSON object merged over `config` when the check is " +
					"written. Never read back from the server. Removing a key clears the stored secret.",
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the check runs. Defaults to `true`.",
			},
			"period": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Interval between two runs, as `HH:MM:SS` (e.g. `00:01:00`). Defaults to the server default (one minute).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(periodRegexp, "must be a duration written as HH:MM:SS, e.g. 00:01:00"),
				},
			},
			"regions": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Region slugs the check runs from. Setting it pins the check to these regions. " +
					"When omitted, the server places the check and this attribute reports the current placement.",
			},
			"placement": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "`pinned` (the `regions` list never moves) or `auto` (the scheduler picks " +
					"`region_count` healthy regions). Derived from `regions` when omitted.",
				Validators: []validator.String{stringvalidator.OneOf("pinned", "auto")},
			},
			"region_count": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Automatic placement only: how many regions run the check.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"labels": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Key-value labels, used to filter checks and to feed status-page section selectors.",
			},
			"check_group_uid": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UID of the check group this check belongs to.",
			},
			"escalation_policy_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of the escalation policy assigned to this check. " +
					"When omitted, the check inherits its group's policy, then the organization default.",
			},
			"channels": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				MarkdownDescription: "UIDs of the channels (`solidping_channel.<name>.id`) this check notifies when " +
					"it has an incident. Only notify-capable channels are allowed (webhook, email, chat " +
					"integrations — not event sources like `kubernetes`).\n\n" +
					"**Managed vs unmanaged:** omit the attribute entirely to leave existing notification " +
					"routing untouched (it is not managed and never shows as drift) — omitting `channels` " +
					"never detaches channels. Set it — even to `[]` — to reconcile the routing exactly: " +
					"the set replaces whatever channels the check currently notifies, so `[]` detaches all " +
					"of them.\n\n" +
					"**Import:** `terraform import` leaves `channels` unmanaged until you write the " +
					"attribute; the first apply then replaces the channel set with the ones you listed.",
			},
			"dependencies": schema.SetNestedAttribute{
				Optional: true,
				Validators: []validator.Set{
					dependencyDuplicateValidator{},
				},
				MarkdownDescription: "Outgoing dependencies: the checks this check depends on. Only OUTGOING edges " +
					"can be declared here; a check that depends on this one declares the edge in its own `dependencies`. " +
					"Each element needs `parent_slug` (the parent check's `slug`) and `kind`.\n\n" +
					"**Managed vs unmanaged:** omit the attribute entirely to leave existing dependencies untouched " +
					"(they are not managed and never show as drift) — unlike `labels`, omitting `dependencies` never " +
					"removes edges. Set it — even to `[]` — to reconcile the dependencies exactly: missing edges are " +
					"created, changed `kind` or `description` are updated, and removed edges are deleted.\n\n" +
					"**`kind`:** `hard` means that while the parent has an open incident, this check's incident " +
					"is paging-suppressed and rolls up into the parent (cascade rollup, depth 10 over hard " +
					"edges); `soft` is informational correlation only and this check still pages.\n\n" +
					"**`description`:** note attached to the edge. Omitting it (or setting it to `\"\"`) clears it on the server.\n\n" +
					"**Ordering:** the parent must already exist in the same organization. Reference it by " +
					"`solidping_check.<name>.slug` so Terraform orders the creation.\n\n" +
					"**Import:** `terraform import` leaves `dependencies` unmanaged until you write the block; " +
					"the first apply then adopts matching edges and DELETES the rest — review your edges before " +
					"the first apply.\n\n" +
					"**Re-adding an edge:** deleting then re-adding the same parent/child pair fails on current " +
					"SolidPing servers (known issue); when you plan to re-add an edge, omit the attribute " +
					"(unmanage) instead of setting `[]` (delete).\n\n" +
					"**Partial failures:** if adding dependencies fails partway, the check itself may already " +
					"have been created; the next apply retries the whole create and may fail on the " +
					"existing slug until the leftover check is removed. The API may attach advisory warnings " +
					"to hard dependencies (e.g. confirmation margin too short); the provider logs them at WARN level.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"parent_slug": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Slug of the check this check depends on (the parent).",
						},
						"kind": schema.StringAttribute{
							Required: true,
							MarkdownDescription: "Whether the parent's failure suppresses this check's paging: `hard` rolls this " +
								"check's incident up into the parent's and silences its notifications while the parent incident " +
								"is open; `soft` is informational only and this check still pages.",
							Validators: []validator.String{stringvalidator.OneOf("hard", "soft")},
						},
						"description": schema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Note attached to the dependency. Omitting it (or setting it to `\"\"`) clears it.",
						},
					},
				},
			},
			"template": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Create the check from a check template: `<org>/<slug>` of a `solidping_check_template` " +
					"of this instance (the type, the period and the config of the template are the base of the check; " +
					"`config` merges over the template's), or an https URL of a template document served by another " +
					"instance — a URL needs `template_document` and `template_hash` (the answers of the " +
					"`solidping_shared_check_template` data source of that instance). Changing it replaces the check.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{checkTemplateRefValidator{}},
			},
			"template_linked": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether the check stays linked to its template: the server then updates it when " +
					"the template propagates (out of band; the provider never propagates). Defaults to `true` for a " +
					"template of the organization (the server default when the attribute is omitted), `false` otherwise. " +
					"Setting it to `false` detaches the check from the template in place: the check keeps a frozen copy " +
					"of the template (see `template_source`) and the template no longer reaches it. Setting it back to " +
					"`true` after a detach is refused: there is no attach API, create the check again.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"template_document": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				MarkdownDescription: "The template document to create the check from, as a JSON object: the `document` " +
					"of the `solidping_shared_check_template` data source (a template of another instance), or a pasted " +
					"one. Needs `template_hash`, which the server verifies against the document it receives. Conflicts " +
					"with a `template` reference written as `<org>/<slug>`. Changing it replaces the check.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{checkTemplateDocumentValidator{}},
			},
			"template_hash": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The hash returned with the template document (the `hash` of the " +
					"`solidping_shared_check_template` data source). Required with `template_document`. " +
					"Changing it replaces the check.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{checkTemplateHashValidator{}},
			},
			"template_source": schema.SingleNestedAttribute{
				Computed: true,
				MarkdownDescription: "The template the check was made from, as the server wrote it: `kind` (`linked` " +
					"while the template still reaches the check, `source` once detached or created unlinked), `ref` " +
					"(`<org>/<slug>` or the URL), `hash` (the template hash at creation) and `state` (`upToDate`, " +
					"`behind` the template, or `orphan` when the template no longer exists). A snapshot: the provider " +
					"does not refresh `state`, which the server recomputes on its own — propagation is out of band, " +
					"and an apply re-asserts nothing about it. Null on an ordinary check.",
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "`linked` while the template still reaches the check, `source` once detached or created unlinked.",
					},
					"ref": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "The template, as `<org>/<slug>` or an https URL.",
					},
					"hash": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "The template hash at creation (64 hex characters).",
					},
					"state": schema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "`upToDate` when the check's hash equals the template's current one, `behind` otherwise, `orphan` when the template no longer exists.",
					},
				},
			},
		},
	}

	for name, attribute := range checkBehaviourAttributes() {
		resp.Schema.Attributes[name] = attribute
	}
}

func (r *checkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the create/update body. config is the raw configuration: the
// placement attributes are only sent when the user wrote them, because their
// planned values are otherwise just what the scheduler chose last.
func (r *checkResource) payload(
	ctx context.Context, plan, config, state *checkModel, diags *diag.Diagnostics,
) client.Payload {
	body := client.Payload{}

	putString(body, "name", plan.Name)
	putString(body, "slug", plan.Slug)
	putBool(body, "enabled", plan.Enabled)
	putString(body, "period", plan.Period)
	putString(body, "placement", config.Placement)
	putInt(body, "regionCount", config.RegionCount)

	if !config.Regions.IsNull() && !config.Regions.IsUnknown() {
		var regions []string

		diags.Append(plan.Regions.ElementsAs(ctx, &regions, false)...)

		body["regions"] = regions
	}

	labels := map[string]string{}

	if !plan.Labels.IsNull() && !plan.Labels.IsUnknown() {
		diags.Append(plan.Labels.ElementsAs(ctx, &labels, false)...)
	}

	var priorSensitive map[string]any

	if state != nil {
		priorSensitive = decodeJSONObject(state.ConfigSensitive, "config_sensitive", diags)
	}

	body["config"] = mergeSecrets(
		decodeJSONObject(plan.Config, "config", diags),
		decodeJSONObject(plan.ConfigSensitive, "config_sensitive", diags),
		priorSensitive,
	)

	var stateBehaviour *checkBehaviourModel
	if state != nil {
		stateBehaviour = &state.checkBehaviourModel
	}

	putBehaviour(ctx, body, &config.checkBehaviourModel, stateBehaviour, diags)

	if state == nil {
		// Create: optional fields are simply left out.
		putString(body, "type", plan.Type)

		putString(body, "description", plan.Description)
		putString(body, "checkGroupUid", plan.CheckGroupUID)
		putString(body, "escalationPolicyUid", plan.EscalationPolicyUID)

		if len(labels) > 0 {
			body["labels"] = labels
		}

		return body
	}

	// Update: an empty value clears the field.
	body["description"] = stringOrEmpty(plan.Description)
	body["checkGroupUid"] = stringOrEmpty(plan.CheckGroupUID)
	body["escalationPolicyUid"] = stringOrEmpty(plan.EscalationPolicyUID)

	// The reserved template labels of a check made from a template are the
	// server's bookkeeping: never replace them with the (possibly empty)
	// managed labels.
	if len(labels) > 0 || state.TemplateSource.IsNull() {
		body["labels"] = labels
	}

	return body
}

// apply copies the server answer into the model. The JSON attributes are left
// to the caller: they are kept as planned after a write, refreshed on read.
func (m *checkModel) apply(ctx context.Context, check *client.Check, diags *diag.Diagnostics) {
	m.ID = types.StringValue(check.UID)
	m.Name = types.StringValue(check.Name)
	m.Slug = types.StringValue(check.Slug)
	m.Description = optionalString(deref(check.Description), m.Description)
	m.Type = types.StringValue(check.Type)
	m.Enabled = types.BoolValue(check.Enabled)
	m.Period = types.StringValue(check.Period)
	m.Placement = types.StringValue(check.Placement)
	m.CheckGroupUID = optionalString(deref(check.CheckGroupUID), m.CheckGroupUID)
	m.EscalationPolicyUID = optionalString(deref(check.EscalationPolicyUID), m.EscalationPolicyUID)
	m.applyBehaviour(ctx, check, diags)

	if check.RegionCount != nil {
		m.RegionCount = types.Int64Value(*check.RegionCount)
	} else {
		m.RegionCount = types.Int64Null()
	}

	regions := check.Regions
	if regions == nil {
		regions = []string{}
	}

	list, d := types.ListValueFrom(ctx, types.StringType, regions)
	diags.Append(d...)

	m.Regions = list

	labels := check.Labels
	if labels == nil {
		labels = map[string]string{}
	}

	// The reserved template labels are the server's bookkeeping, not the
	// user's: they never enter the managed `labels` attribute.
	for k := range labels {
		if strings.HasPrefix(k, "solidping-template") {
			delete(labels, k)
		}
	}

	if len(labels) == 0 && (m.Labels.IsNull() || m.Labels.IsUnknown()) {
		m.Labels = types.MapNull(types.StringType)
	} else {
		mapValue, d := types.MapValueFrom(ctx, types.StringType, labels)
		diags.Append(d...)

		m.Labels = mapValue
	}
}

// dependencyDuplicateValidator rejects a `dependencies` set containing the same parent_slug twice.
type dependencyDuplicateValidator struct{}

func (v dependencyDuplicateValidator) Description(_ context.Context) string {
	return "each parent_slug must appear at most once in dependencies"
}

func (v dependencyDuplicateValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v dependencyDuplicateValidator) ValidateSet(
	ctx context.Context, req validator.SetRequest, resp *validator.SetResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var elems []dependencyElement

	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &elems, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	seen := map[string]bool{}
	duplicated := []string{}
	for _, e := range elems {
		// Unknown parent slugs (references to computed attributes during
		// validate) cannot be compared yet; uniqueness is checked once known.
		if e.ParentSlug.IsNull() || e.ParentSlug.IsUnknown() {
			continue
		}

		slug := e.ParentSlug.ValueString()
		if seen[slug] {
			duplicated = append(duplicated, slug)
		}

		seen[slug] = true
	}

	if len(duplicated) > 0 {
		resp.Diagnostics.AddError("Duplicate dependencies",
			fmt.Sprintf("`dependencies` contains the same parent check more than once: %s. "+
				"Each parent_slug may appear at most once.",
				strings.Join(duplicated, ", ")))
	}
}

// desiredDependencies decodes the planned set into slug -> value. A null/unknown
// set means the dependencies are unmanaged (nil).
func desiredDependencies(ctx context.Context, plan types.Set, diags *diag.Diagnostics) map[string]dependencyModel {
	if plan.IsNull() || plan.IsUnknown() {
		return nil
	}

	var elems []dependencyElement

	diags.Append(plan.ElementsAs(ctx, &elems, false)...)
	if diags.HasError() {
		return nil
	}

	out := map[string]dependencyModel{}
	for _, e := range elems {
		// Defensive last-wins on duplicates; the validator already blocks them.
		out[e.ParentSlug.ValueString()] = dependencyModel{
			Kind:        e.Kind,
			Description: e.Description,
		}
	}

	return out
}

// dependencyNeedsUpdate reports whether the server edge must be PATCHed to match want.
// kind is always planned (required attribute) and description is always sent, so an
// omitted description clears the server-side note.
func dependencyNeedsUpdate(cur *client.Dependency, want dependencyModel) bool {
	return cur.Kind != want.Kind.ValueString() ||
		cur.Description != stringOrEmpty(want.Description)
}

// syncDependencies reconciles the child's dependsOn set to the plan. A null/unknown plan is a
// no-op (the caller decides what to store). Every error is reported into diags.
func (r *checkResource) syncDependencies(
	ctx context.Context, childUID string, plan types.Set, diags *diag.Diagnostics,
) {
	desired := desiredDependencies(ctx, plan, diags)
	if diags.HasError() || desired == nil {
		return
	}

	current, warnings, err := r.api.ListCheckDependencies(ctx, childUID)
	logDependencyWarnings(ctx, warnings)
	if err != nil {
		addAPIError(diags, "read the dependencies of the check", err)

		return
	}

	bySlug := map[string]*client.Dependency{}
	for i := range current {
		bySlug[current[i].ParentCheck.Slug] = &current[i]
	}

	for slug, want := range desired {
		cur, exists := bySlug[slug]
		if !exists {
			body := client.Payload{
				"parentCheckUid": slug,
				"kind":           want.Kind.ValueString(),
				"description":    stringOrEmpty(want.Description),
			}

			if _, err := r.api.CreateCheckDependency(ctx, childUID, body); err != nil {
				// 409 = the edge appeared out-of-band or concurrently: adopt it instead.
				if client.IsConflict(err) {
					if again, _, err2 := r.api.ListCheckDependencies(ctx, childUID); err2 == nil {
						for i := range again {
							if again[i].ParentCheck.Slug == slug {
								cur = &again[i]
								exists = true
							}
						}
					}
				}

				if !exists {
					addDependencyError(diags, "add", slug, err)

					return
				}
				// fall through to patch/adopt
			}
		}

		if exists {
			if dependencyNeedsUpdate(cur, want) {
				body := client.Payload{
					"kind":        want.Kind.ValueString(),
					"description": stringOrEmpty(want.Description),
				}

				if _, err := r.api.UpdateCheckDependency(ctx, childUID, cur.UID, body); err != nil {
					addDependencyError(diags, "update", slug, err)

					return
				}
			}

			delete(bySlug, slug)
		}
	}

	for slug, stale := range bySlug {
		if err := r.api.DeleteCheckDependency(ctx, childUID, stale.UID); err != nil && !client.IsNotFound(err) {
			addDependencyError(diags, "remove", slug, err)

			return
		}
	}
}

// applyDependencies builds the state set from a server read, preserving the null-vs-empty
// spelling of description from the prior (plan/state) value. After the sync the server
// value always equals the planned value, so this converges.
func applyDependencies(ctx context.Context, prior types.Set, server []client.Dependency, diags *diag.Diagnostics) types.Set {
	priorBySlug := map[string]dependencyModel{}
	if !prior.IsNull() && !prior.IsUnknown() {
		var priorElems []dependencyElement

		diags.Append(prior.ElementsAs(ctx, &priorElems, false)...)
		if diags.HasError() {
			return prior
		}

		for _, e := range priorElems {
			priorBySlug[e.ParentSlug.ValueString()] = dependencyModel{
				Kind:        e.Kind,
				Description: e.Description,
			}
		}
	}

	out := []dependencyElement{}
	for _, d := range server {
		prior := types.StringNull()
		if before, ok := priorBySlug[d.ParentCheck.Slug]; ok {
			prior = before.Description
		}

		out = append(out, dependencyElement{
			ParentSlug:  types.StringValue(d.ParentCheck.Slug),
			Kind:        types.StringValue(d.Kind),
			Description: optionalString(d.Description, prior),
		})
	}

	if len(out) == 0 && prior.IsNull() {
		return types.SetNull(dependenciesElementType)
	}

	value, d := types.SetValueFrom(ctx, dependenciesElementType, out)
	diags.Append(d...)

	return value
}

// logDependencyWarnings surfaces the API's advisory dependency warnings as WARN logs.
func logDependencyWarnings(ctx context.Context, warnings []client.DependencyWarning) {
	for _, w := range warnings {
		tflog.Warn(ctx, "SolidPing dependency warning",
			map[string]any{"code": w.Code, "message": w.Message})
	}
}

// addDependencyError reports an edge mutation error, translating misleading server codes
// into actionable hints.
func addDependencyError(diags *diag.Diagnostics, action, parentSlug string, err error) {
	var apiErr *client.APIError

	if errors.As(err, &apiErr) && apiErr.Code == "DEPENDENCY_CROSS_ORG" {
		diags.AddError("SolidPing API error",
			fmt.Sprintf("Could not %s the dependency on `%s`: %s. "+
				"The parent check `%s` was not found or belongs to a different organization; "+
				"make sure the parent exists and reference it by `solidping_check.<name>.slug`.",
				action, parentSlug, err.Error(), parentSlug))

		return
	}

	if errors.As(err, &apiErr) && apiErr.Status == 500 && apiErr.Code == "INTERNAL_ERROR" && action == "add" {
		diags.AddError("SolidPing API error",
			fmt.Sprintf("Could not %s the dependency on `%s`: %s. "+
				"SolidPing currently cannot re-create a dependency pair that was previously deleted "+
				"(known server issue); omit the dependency to unmanage instead of deleting it.",
				action, parentSlug, err.Error()))

		return
	}

	addAPIError(diags, action+" the dependency on `"+parentSlug+"`", err)
}

// finalizeDependencies runs the shared dependency tail of Create/Update: error on unknown
// parents, no-op on an unmanaged set, otherwise sync to the plan and read the edges back.
func (r *checkResource) finalizeDependencies(
	ctx context.Context, uid string, plan types.Set, diags *diag.Diagnostics,
) types.Set {
	switch {
	case plan.IsUnknown():
		// Defensive: parents apply before children, so referenced slugs are
		// resolved by now; this should not be reachable.
		diags.AddError("Dependencies unknown",
			"`dependencies` still contains unknown values at apply time. "+
				"This should not happen — please report it with your configuration.")

		return plan
	case plan.IsNull():
		return types.SetNull(dependenciesElementType) // unmanaged; leave server edges
	default:
		r.syncDependencies(ctx, uid, plan, diags)
		if diags.HasError() {
			return plan
		}

		deps, _, err := r.api.ListCheckDependencies(ctx, uid)
		// Warnings were already logged by syncDependencies; do not repeat them.
		if err != nil {
			addAPIError(diags, "read the dependencies of the check", err)

			return plan
		}

		return applyDependencies(ctx, plan, deps, diags)
	}
}

// applyChannels builds the `channels` state value from a server read. The attribute is
// managed (prior non-null) whenever this is called, so an empty server set is stored as an
// empty set, never as null.
func applyChannels(ctx context.Context, server []client.CheckChannel, diags *diag.Diagnostics) types.Set {
	uids := make([]string, 0, len(server))
	for _, cc := range server {
		uids = append(uids, cc.UID)
	}

	value, d := types.SetValueFrom(ctx, types.StringType, uids)
	diags.Append(d...)

	return value
}

// finalizeChannels runs the shared channel-routing tail of Create/Update: error on unknown
// values, no-op on an unmanaged set, otherwise replace the whole routing with the plan and
// read it back.
func (r *checkResource) finalizeChannels(
	ctx context.Context, uid string, plan types.Set, diags *diag.Diagnostics,
) types.Set {
	switch {
	case plan.IsUnknown():
		// Defensive: referenced channel ids are resolved by the plan, so this
		// should not be reachable.
		diags.AddError("Channels unknown",
			"`channels` still contains unknown values at apply time. "+
				"This should not happen — please report it with your configuration.")

		return plan
	case plan.IsNull():
		return types.SetNull(types.StringType) // unmanaged; leave server routing
	default:
		var uids []string

		diags.Append(plan.ElementsAs(ctx, &uids, false)...)
		if diags.HasError() {
			return plan
		}

		if err := r.api.SetCheckChannels(ctx, uid, uids); err != nil {
			addChannelError(diags, err)

			return plan
		}

		channels, err := r.api.ListCheckChannels(ctx, uid)
		if err != nil {
			addAPIError(diags, "read the notification channels of the check", err)

			return plan
		}

		return applyChannels(ctx, channels, diags)
	}
}

// addChannelError reports a channel-routing error, translating the server's 404 on an
// unknown channel uid into an actionable hint.
func addChannelError(diags *diag.Diagnostics, err error) {
	if client.IsNotFound(err) {
		diags.AddError("SolidPing API error",
			"Could not set the notification channels of the check: "+err.Error()+". "+
				"One of the `channels` UIDs was not found in this organization; reference "+
				"channels as `solidping_channel.<name>.id`. Only notify-capable channels "+
				"(webhook, email, chat integrations) can be attached.")

		return
	}

	addAPIError(diags, "set the notification channels of the check", err)
}

func (r *checkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config checkModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &config, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	addTemplateCreateFields(body, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	var check *client.Check
	var err error

	if _, ok := body["template"]; ok {
		check, err = r.api.CreateCheckFromTemplate(ctx, body)
	} else {
		check, err = r.api.CreateCheck(ctx, body)
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "create the check", err)

		return
	}

	// The write answers carry no template state (`upToDate`/`behind`): read
	// the check back once, so the snapshot is complete.
	if check.TemplateSource != nil {
		if fresh, getErr := r.api.GetCheck(ctx, check.UID); getErr == nil {
			check = fresh
		}
	}

	plan.apply(ctx, check, &resp.Diagnostics)
	applyTemplateAttrs(ctx, &plan, check.TemplateSource, plan.TemplateSource, &resp.Diagnostics)
	plan.Template = config.Template
	plan.TemplateDocument = config.TemplateDocument
	plan.TemplateHash = config.TemplateHash

	plan.Dependencies = r.finalizeDependencies(ctx, check.UID, plan.Dependencies, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.Channels = r.finalizeChannels(ctx, check.UID, plan.Channels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state checkModel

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
		addAPIError(&resp.Diagnostics, "read the check", err)

		return
	}

	state.apply(ctx, check, &resp.Diagnostics)
	state.Config = refreshJSONAttr(state.Config, "config", check.Config, check.ConfigPrivateKeys, &resp.Diagnostics)
	applyTemplateAttrs(ctx, &state, check.TemplateSource, state.TemplateSource, &resp.Diagnostics)

	if !state.Dependencies.IsNull() && !state.Dependencies.IsUnknown() {
		deps, warnings, err := r.api.ListCheckDependencies(ctx, state.ID.ValueString())
		logDependencyWarnings(ctx, warnings)
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx) // check deleted mid-read

			return
		}

		if err != nil {
			addAPIError(&resp.Diagnostics, "read the dependencies of the check", err)

			return
		}

		state.Dependencies = applyDependencies(ctx, state.Dependencies, deps, &resp.Diagnostics)
	}

	if !state.Channels.IsNull() && !state.Channels.IsUnknown() {
		channels, err := r.api.ListCheckChannels(ctx, state.ID.ValueString())
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx) // check deleted mid-read

			return
		}

		if err != nil {
			addAPIError(&resp.Diagnostics, "read the notification channels of the check", err)

			return
		}

		state.Channels = applyChannels(ctx, channels, &resp.Diagnostics)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *checkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config, state checkModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &config, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// A check made from a template carries the template's own config keys: a
	// PATCH replaces the whole config, so send the server's keys merged with
	// the planned ones (the plan wins).
	if !state.TemplateSource.IsNull() {
		if current, getErr := r.api.GetCheck(ctx, state.ID.ValueString()); getErr == nil && current.Config != nil {
			merged := make(map[string]any, len(current.Config)+len(body))

			for k, v := range current.Config {
				merged[k] = v
			}

			for k, v := range body["config"].(map[string]any) {
				merged[k] = v
			}

			body["config"] = merged
		}
	}

	// Setting `template_linked` back to `true` is refused: there is no attach
	// API. Detaching is done in place, after the update.
	if !plan.TemplateLinked.IsNull() && plan.TemplateLinked.ValueBool() && !state.TemplateLinked.IsNull() && !state.TemplateLinked.ValueBool() {
		resp.Diagnostics.AddError("The check cannot be linked to a template again",
			"`template_linked` was set to `false` and the check was detached from its template: there is "+
				"no API to attach it again. Create a new check from the template instead.")

		return
	}

	check, err := r.api.UpdateCheck(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the check", err)

		return
	}

	if !plan.TemplateLinked.IsNull() && !plan.TemplateLinked.ValueBool() &&
		!state.TemplateSource.IsNull() {
		var before templateSourceModel

		resp.Diagnostics.Append(state.TemplateSource.As(ctx, &before, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}

		if before.Kind.ValueString() == "linked" {
			check, err = r.api.DetachTemplateLink(ctx, state.ID.ValueString())
			if err != nil {
				if client.IsConflict(err) {
					// Already detached out of band: read the check as it is now.
					check, err = r.api.GetCheck(ctx, state.ID.ValueString())
				}

				if err != nil {
					addAPIError(&resp.Diagnostics, "detach the check from its template", err)

					return
				}
			}
		}
	}

	plan.apply(ctx, check, &resp.Diagnostics)
	applyTemplateAttrs(ctx, &plan, check.TemplateSource, state.TemplateSource, &resp.Diagnostics)

	plan.Dependencies = r.finalizeDependencies(ctx, state.ID.ValueString(), plan.Dependencies, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.Channels = r.finalizeChannels(ctx, state.ID.ValueString(), plan.Channels, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state checkModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteCheck(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the check", err)
	}
}

func (r *checkResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
