package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// timestampPrecision is the precision the server stores timestamps at: the
// create answer carries nanoseconds, a later read microseconds. Truncating
// keeps the state stable across the two.
const timestampPrecision = time.Microsecond

var (
	_ resource.Resource                     = (*knowledgeResource)(nil)
	_ resource.ResourceWithConfigure        = (*knowledgeResource)(nil)
	_ resource.ResourceWithImportState      = (*knowledgeResource)(nil)
	_ resource.ResourceWithConfigValidators = (*knowledgeResource)(nil)
)

type knowledgeResource struct {
	api *client.Client
}

type knowledgeFieldsModel struct {
	Owner       types.String `tfsdk:"owner"`
	Access      types.String `tfsdk:"access"`
	Logs        types.String `tfsdk:"logs"`
	Criticality types.String `tfsdk:"criticality"`
}

type knowledgeTriggerModel struct {
	CheckTypes            types.Set    `tfsdk:"check_types"`
	FailureReasonContains types.Set    `tfsdk:"failure_reason_contains"`
	Labels                types.Set    `tfsdk:"labels"`
	On                    types.String `tfsdk:"on"`
}

type knowledgeModel struct {
	ID          types.String `tfsdk:"id"`
	ScopeType   types.String `tfsdk:"scope_type"`
	ScopeUID    types.String `tfsdk:"scope_uid"`
	Kind        types.String `tfsdk:"kind"`
	Title       types.String `tfsdk:"title"`
	Body        types.String `tfsdk:"body"`
	Fields      types.Object `tfsdk:"fields"`
	Trigger     types.Object `tfsdk:"trigger"`
	Status      types.String `tfsdk:"status"`
	AuthorType  types.String `tfsdk:"author_type"`
	AuthorUID   types.String `tfsdk:"author_uid"`
	AuthorName  types.String `tfsdk:"author_name"`
	ValidatedAt types.String `tfsdk:"validated_at"`
	ValidatedBy types.String `tfsdk:"validated_by"`
	Unverified  types.Bool   `tfsdk:"unverified"`
	Version     types.Int64  `tfsdk:"version"`
	CanEdit     types.Bool   `tfsdk:"can_edit"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

func newKnowledgeResource() resource.Resource { return &knowledgeResource{} }

func (r *knowledgeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_knowledge"
}

// knowledgeFieldAttrTypes and knowledgeTriggerAttrTypes are the object types
// of the nested attributes, shared by the schema, the payloads and apply.
func knowledgeFieldAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"owner":       types.StringType,
		"access":      types.StringType,
		"logs":        types.StringType,
		"criticality": types.StringType,
	}
}

func knowledgeTriggerAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"check_types":             types.SetType{ElemType: types.StringType},
		"failure_reason_contains": types.SetType{ElemType: types.StringType},
		"labels":                  types.SetType{ElemType: types.StringType},
		"on":                      types.StringType,
	}
}

func (r *knowledgeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A knowledge entry: the context of the organization, a check group or a check, " +
			"a short note, or a runbook that tells what to do when an incident fires. The effective context " +
			"is what the AI agents read; the runbooks are matched to incidents by their `trigger`.\n\n" +
			"A `context` has no `title` and is the only kind with `fields` (at most one per scope); " +
			"a `note` and a `runbook` need a `title`, and only a `runbook` carries a `trigger`. " +
			"Removing `fields` or `trigger` from the configuration clears them on the server on the " +
			"next apply.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the knowledge entry.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"scope_type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What the entry describes: `org`, `group` or `check`. Changing it replaces the entry.",
				Validators:          []validator.String{stringvalidator.OneOf("org", "group", "check")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"scope_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID or slug of the check group or check. Required when `scope_type` is " +
					"`group` or `check`, ignored for `org`. Changing it replaces the entry.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"kind": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "One of `context`, `note` or `runbook`. Changing it replaces the entry.",
				Validators:          []validator.String{stringvalidator.OneOf("context", "note", "runbook")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"title": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Title of a `note` or a `runbook` (required, up to 200 characters). " +
					"A `context` has none.",
			},
			"body": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Markdown text. Up to 16 KB for a `context`, 2 KB for a `note`, " +
					"32 KB for a `runbook`; the server refuses bodies that look like they hold a secret.",
			},
			"fields": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Typed fields of a `context` (refused for the other kinds). Written as a " +
					"whole: a sub-field removed from the configuration is cleared on the server, and removing " +
					"the attribute clears every field. Each sub-field is up to 500 characters.",
				Attributes: map[string]schema.Attribute{
					"owner": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Who owns the scope (an email address, a team name, ...).",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"access": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "How to reach the scope (SSH host, bastion, console).",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"logs": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Where the logs are.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"criticality": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "One of `low`, `medium`, `high` or `critical`.",
						Validators:          []validator.String{stringvalidator.OneOf("low", "medium", "high", "critical")},
					},
				},
			},
			"trigger": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "When a `runbook` applies (refused for the other kinds). Every filled key " +
					"must match and all keys must hold; an empty trigger always applies. Written as a whole: " +
					"removing the attribute, or every key inside, clears it. Each value is up to 200 characters, " +
					"20 values per key.",
				Attributes: map[string]schema.Attribute{
					"check_types": schema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Types of the checks the runbook applies to (`http`, `tcp`, ...).",
						PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
					},
					"failure_reason_contains": schema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Words matched in the failure reason, case-insensitively.",
						PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
					},
					"labels": schema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "`key:value` labels the check must all carry.",
						PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
					},
					"on": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "One of `incident`, `degraded` or `any`.",
						Validators:          []validator.String{stringvalidator.OneOf("incident", "degraded", "any")},
					},
				},
			},
			"status": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "One of `active` (default) or `archived`. An archived entry is kept but no " +
					"longer shown to agents. Changing it updates the entry in place.",
				Validators:    []validator.String{stringvalidator.OneOf("active", "archived")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"author_type": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Who wrote the current version: `user` or `agent` (an AI agent token).",
			},
			"author_uid": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the author.",
			},
			"author_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Display name (or email) of the author.",
			},
			"validated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When a person read an agent's note (RFC 3339 timestamp), when validated.",
			},
			"validated_by": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the member who validated an agent's note.",
			},
			"unverified": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "An agent's active note nobody validated yet.",
			},
			"version": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Version of the entry; a change of the title, body, fields or trigger bumps it.",
			},
			"can_edit": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the token's user may change the entry.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Creation time (RFC 3339 timestamp).",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Time of the last change (RFC 3339 timestamp).",
			},
		},
	}
}

// ConfigValidators refuses the kind-dependent combinations the server refuses:
// a context has no title and is the only kind with fields, and only a runbook
// carries a trigger. The required/forbidden scope_uid follows scope_type.
func (r *knowledgeResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{knowledgeConfigValidator{}}
}

type knowledgeConfigValidator struct{}

func (v knowledgeConfigValidator) Description(_ context.Context) string {
	return "Checks the kind-dependent attributes of a knowledge entry: a context has no title " +
		"and is the only kind with fields, only a runbook carries a trigger, and a group or check " +
		"scope needs a scope_uid."
}

func (v knowledgeConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v knowledgeConfigValidator) ValidateResource(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var config knowledgeModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	scopeType := config.ScopeType.ValueString()

	// The kind checks need a known kind: an expression (a variable, another
	// resource) is unknown at validation time and would read as an empty kind.
	if !config.Kind.IsUnknown() {
		kind := config.Kind.ValueString()

		switch {
		case kind == "context" && !config.Title.IsNull():
			resp.Diagnostics.AddAttributeError(
				path.Root("title"), "A context has no title",
				"A knowledge entry of kind `context` cannot carry a title; use `note` or `runbook` for a titled entry.")
		case kind != "context" && config.Title.IsNull():
			resp.Diagnostics.AddAttributeError(
				path.Root("title"), "Missing title",
				"A knowledge entry of kind `"+kind+"` needs a title.")
		}

		if kind != "context" && !config.Fields.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("fields"), "Only a context has fields",
				"`fields` is refused for a knowledge entry of kind `"+kind+"`; use `context` for typed fields.")
		}

		if kind != "runbook" && !config.Trigger.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("trigger"), "Only a runbook has a trigger",
				"`trigger` is refused for a knowledge entry of kind `"+kind+"`.")
		}
	}

	// The scope checks need both values known; references (another
	// resource's id) are unknown at validation time.
	if !config.ScopeType.IsUnknown() && !config.ScopeUID.IsUnknown() {
		switch scopeType {
		case "group", "check":
			if config.ScopeUID.IsNull() || config.ScopeUID.ValueString() == "" {
				resp.Diagnostics.AddAttributeError(
					path.Root("scope_uid"), "Missing scope_uid",
					"`scope_uid` is required when `scope_type` is `"+scopeType+"`.")
			}
		case "org":
			if !config.ScopeUID.IsNull() {
				resp.Diagnostics.AddAttributeError(
					path.Root("scope_uid"), "scope_uid is not used by org scopes",
					"Remove `scope_uid` when `scope_type` is `org`: the entry describes the organization itself.")
			}
		}
	}
}

func (r *knowledgeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// fieldsPayload reads the nested fields attribute and returns the map to send,
// or nil when the attribute is null or unknown.
func fieldsPayload(ctx context.Context, object types.Object, diags *diag.Diagnostics) map[string]any {
	if object.IsNull() || object.IsUnknown() {
		return nil
	}

	var fields knowledgeFieldsModel

	d := object.As(ctx, &fields, basetypes.ObjectAsOptions{})
	diags.Append(d...)

	if diags.HasError() {
		return nil
	}

	out := client.Payload{}
	putString(out, "owner", fields.Owner)
	putString(out, "access", fields.Access)
	putString(out, "logs", fields.Logs)
	putString(out, "criticality", fields.Criticality)

	return out
}

// triggerPayload reads the nested trigger attribute and returns the map to
// send, or nil when the attribute is null or unknown.
func triggerPayload(ctx context.Context, object types.Object, diags *diag.Diagnostics) client.Payload {
	if object.IsNull() || object.IsUnknown() {
		return nil
	}

	var trigger knowledgeTriggerModel

	d := object.As(ctx, &trigger, basetypes.ObjectAsOptions{})
	diags.Append(d...)

	if diags.HasError() {
		return nil
	}

	body := client.Payload{}
	putStringSet(ctx, body, "checkTypes", trigger.CheckTypes, diags)
	putStringSet(ctx, body, "failureReasonContains", trigger.FailureReasonContains, diags)
	putStringSet(ctx, body, "labels", trigger.Labels, diags)
	putString(body, "on", trigger.On)

	return body
}

// payload builds the request body. On create the optional parts are omitted
// when null; on update removing `fields` or `trigger` sends an empty object,
// which clears the whole set on the server.
func (r *knowledgeResource) payload(
	ctx context.Context, plan *knowledgeModel, state *knowledgeModel, diags *diag.Diagnostics,
) client.Payload {
	body := client.Payload{
		"scopeType": plan.ScopeType.ValueString(),
		"kind":      plan.Kind.ValueString(),
		"body":      plan.Body.ValueString(),
	}

	if plan.ScopeType.ValueString() != "org" {
		body["scopeUid"] = plan.ScopeUID.ValueString()
	}

	putString(body, "title", plan.Title)

	if fields := fieldsPayload(ctx, plan.Fields, diags); fields != nil {
		body["fields"] = fields
	} else if state != nil && !state.Fields.IsNull() {
		// An empty object clears the whole set on the server; `null` is ignored.
		body["fields"] = client.Payload{}
	}

	if trigger := triggerPayload(ctx, plan.Trigger, diags); trigger != nil {
		body["trigger"] = trigger
	} else if state != nil && !state.Trigger.IsNull() {
		body["trigger"] = client.Payload{}
	}

	putString(body, "status", plan.Status)

	return body
}

// apply maps the API answer to the model. prior carries the configuration's
// choice for the strings the API does not tell from empty.
func (m *knowledgeModel) apply(
	ctx context.Context, entry *client.Knowledge, prior *knowledgeModel, diags *diag.Diagnostics,
) {
	m.ID = types.StringValue(entry.UID)
	m.ScopeType = types.StringValue(entry.ScopeType)
	m.Kind = types.StringValue(entry.Kind)
	m.Body = types.StringValue(entry.Body)

	priorScopeUID := types.StringNull()
	priorTitle := types.StringNull()

	if prior != nil {
		priorScopeUID = prior.ScopeUID
		priorTitle = prior.Title
	}

	m.ScopeUID = optionalString(entry.ScopeUID, priorScopeUID)
	m.Title = optionalString(deref(entry.Title), priorTitle)

	m.Fields = fieldsFromServer(ctx, entry.Fields, prior, diags)
	m.Trigger = triggerFromServer(ctx, entry.Trigger, prior, diags)

	m.Status = types.StringValue(entry.Status)
	m.AuthorType = types.StringValue(entry.AuthorType)
	m.AuthorUID = optionalString(deref(entry.AuthorUID), types.StringNull())
	m.AuthorName = optionalString(entry.AuthorName, types.StringNull())
	m.ValidatedAt = optionalString(deref(entry.ValidatedAt), types.StringNull())
	m.ValidatedBy = optionalString(deref(entry.ValidatedBy), types.StringNull())
	m.Unverified = types.BoolValue(entry.Unverified)
	m.Version = types.Int64Value(int64(entry.Version))
	m.CanEdit = types.BoolValue(entry.CanEdit)
	m.CreatedAt = types.StringValue(trimTimestamp(entry.CreatedAt))
	m.UpdatedAt = types.StringValue(trimTimestamp(entry.UpdatedAt))
}

// fieldsFromServer builds the nested fields object from the API answer. The
// server drops empty values, so a field it does not answer keeps the prior
// empty-string choice when there was one.
func fieldsFromServer(ctx context.Context, fields map[string]any, prior *knowledgeModel, diags *diag.Diagnostics) types.Object {
	if len(fields) == 0 {
		return types.ObjectNull(knowledgeFieldAttrTypes())
	}

	model := knowledgeFieldsModel{}

	lookup := func(key string, prior types.String) types.String {
		value, _ := fields[key].(string)

		return optionalString(value, prior)
	}

	priorOwner, priorAccess, priorLogs, priorCriticality := types.StringNull(), types.StringNull(), types.StringNull(), types.StringNull()
	if prior != nil && !prior.Fields.IsNull() && !prior.Fields.IsUnknown() {
		var priorFields knowledgeFieldsModel

		d := prior.Fields.As(ctx, &priorFields, basetypes.ObjectAsOptions{})
		diags.Append(d...)

		if !diags.HasError() {
			priorOwner, priorAccess, priorLogs, priorCriticality =
				priorFields.Owner, priorFields.Access, priorFields.Logs, priorFields.Criticality
		}
	}

	model.Owner = lookup("owner", priorOwner)
	model.Access = lookup("access", priorAccess)
	model.Logs = lookup("logs", priorLogs)
	model.Criticality = lookup("criticality", priorCriticality)

	obj, d := types.ObjectValueFrom(ctx, knowledgeFieldAttrTypes(), &model)
	diags.Append(d...)

	return obj
}

// triggerFromServer builds the nested trigger object from the API answer.
func triggerFromServer(ctx context.Context, trigger *client.KnowledgeTrigger, prior *knowledgeModel, diags *diag.Diagnostics) types.Object {
	if trigger == nil {
		return types.ObjectNull(knowledgeTriggerAttrTypes())
	}

	model := knowledgeTriggerModel{}

	sets, d := setsFromServer(ctx, trigger, prior)
	diags.Append(d...)

	if diags.HasError() {
		return types.ObjectNull(knowledgeTriggerAttrTypes())
	}

	model.CheckTypes, model.FailureReasonContains, model.Labels = sets[0], sets[1], sets[2]
	model.On = optionalString(trigger.On, types.StringNull())

	obj, d := types.ObjectValueFrom(ctx, knowledgeTriggerAttrTypes(), &model)
	diags.Append(d...)

	return obj
}

// setsFromServer converts the trigger's three lists, keeping the prior state
// for the lists the server answers empty (an empty trigger is stored as none,
// so the server either answers the trimmed lists or no trigger at all).
func setsFromServer(
	ctx context.Context, trigger *client.KnowledgeTrigger, prior *knowledgeModel,
) ([3]types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics

	priorSets := [3]types.Set{
		types.SetNull(types.StringType), types.SetNull(types.StringType), types.SetNull(types.StringType),
	}

	if prior != nil && !prior.Trigger.IsNull() && !prior.Trigger.IsUnknown() {
		var priorTrigger knowledgeTriggerModel

		d := prior.Trigger.As(ctx, &priorTrigger, basetypes.ObjectAsOptions{})
		diags.Append(d...)

		if !diags.HasError() {
			priorSets = [3]types.Set{priorTrigger.CheckTypes, priorTrigger.FailureReasonContains, priorTrigger.Labels}
		}
	}

	values := [][]string{trigger.CheckTypes, trigger.FailureReasonContains, trigger.Labels}

	var out [3]types.Set

	for i, list := range values {
		if len(list) == 0 {
			out[i] = priorSets[i]

			continue
		}

		set, d := types.SetValueFrom(ctx, types.StringType, list)
		diags.Append(d...)
		out[i] = set
	}

	return out, diags
}

// trimTimestamp truncates an RFC 3339 timestamp to microseconds, the precision
// the server stores timestamps at. A value it cannot parse is kept as is.
func trimTimestamp(value string) string {
	ts, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}

	return ts.Truncate(timestampPrecision).Format(time.RFC3339Nano)
}

func (r *knowledgeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan knowledgeModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, nil, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	entry, err := r.api.CreateKnowledge(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the knowledge entry", err)

		return
	}

	// The create endpoint has no status field: an archived entry is archived
	// right after it is written.
	if plan.Status.ValueString() == "archived" {
		entry, err = r.api.UpdateKnowledge(ctx, entry.UID, client.Payload{"status": "archived"})
		if err != nil {
			addAPIError(&resp.Diagnostics, "archive the knowledge entry", err)

			return
		}
	}

	plan.apply(ctx, entry, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *knowledgeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state knowledgeModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	entry, err := r.api.GetKnowledge(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the knowledge entry", err)

		return
	}

	state.apply(ctx, entry, &state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *knowledgeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state knowledgeModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &state, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	entry, err := r.api.UpdateKnowledge(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the knowledge entry", err)

		return
	}

	plan.apply(ctx, entry, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *knowledgeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state knowledgeModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.DeleteKnowledge(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the knowledge entry", err)
	}
}

func (r *knowledgeResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
