package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*checkGroupResource)(nil)
	_ resource.ResourceWithConfigure   = (*checkGroupResource)(nil)
	_ resource.ResourceWithImportState = (*checkGroupResource)(nil)
)

type checkGroupResource struct {
	api *client.Client
}

type checkGroupModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Slug                types.String `tfsdk:"slug"`
	Description         types.String `tfsdk:"description"`
	SortOrder           types.Int64  `tfsdk:"sort_order"`
	EscalationPolicyUID types.String `tfsdk:"escalation_policy_uid"`
	ParentUID           types.String `tfsdk:"parent_uid"`
}

func newCheckGroupResource() resource.Resource { return &checkGroupResource{} }

func (r *checkGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_check_group"
}

func (r *checkGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A check group, to organize checks and assign them a shared escalation policy.\n\n" +
			"The group's derived status (`up`, `down`, ...) is computed by the server from its member checks " +
			"and is available via the `solidping_check_group` data source.\n\n" +
			"~> **Deleting a group does not detach its members.** The API keeps the group UID in the\n" +
			"member checks' `check_group_uid`, and in status-page sections and maintenance windows that\n" +
			"reference the group, leaving dangling references. Remove the references before deleting.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the check group.",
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
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Text describing the group's purpose.",
			},
			"sort_order": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Position of the group in the UI. Defaults to 0. The SolidPing API cannot update a group's sort\n" +
					"order (server bug in <=0.61.0), so changing it replaces the group: the old group is deleted and\n" +
					"a new one created with a new UID. Checks, status-page sections and maintenance windows that\n" +
					"reference the group via this resource's `id` are updated by Terraform; references written as\n" +
					"literal UID strings are not — they will dangle until updated by hand. Member checks briefly\n" +
					"point at the deleted UID during the replacement.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
					int64planmodifier.RequiresReplace(),
				},
			},
			"escalation_policy_uid": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UID of the escalation policy member checks inherit when they have no policy of their own.",
			},
			"parent_uid": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "UID of the parent group, for a nested group (up to 3 levels). Anything that targets " +
					"a group (filters, maintenance windows, status page sections, escalation policy inheritance) " +
					"covers its sub-groups too. Omitted: a top-level group. Changing it moves the group with its " +
					"sub-groups.",
			},
		},
	}
}

func (r *checkGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// payload builds the create/update body. slug is only sent when the user
// wrote it, because its planned value is otherwise just what the server
// derived last. sortOrder is create-only: PATCHing it is broken server-side.
func (r *checkGroupResource) payload(plan, state *checkGroupModel) client.Payload {
	body := client.Payload{}

	putString(body, "name", plan.Name)

	if state == nil {
		// Create: optional fields are simply left out.
		putString(body, "slug", plan.Slug)
		putString(body, "description", plan.Description)
		putInt(body, "sortOrder", plan.SortOrder)
		putString(body, "escalationPolicyUid", plan.EscalationPolicyUID)
		putString(body, "parentUid", plan.ParentUID)

		return body
	}

	// Update: an empty value clears the field.
	body["description"] = stringOrEmpty(plan.Description)
	body["escalationPolicyUid"] = stringOrEmpty(plan.EscalationPolicyUID)
	body["parentUid"] = stringOrEmpty(plan.ParentUID)

	putString(body, "slug", plan.Slug)

	return body
}

// apply copies the server answer into the model.
func (m *checkGroupModel) apply(group *client.CheckGroup) {
	m.ID = types.StringValue(group.UID)
	m.Name = types.StringValue(group.Name)
	m.Slug = types.StringValue(group.Slug)
	m.Description = optionalString(deref(group.Description), m.Description)
	m.EscalationPolicyUID = optionalString(deref(group.EscalationPolicyUID), m.EscalationPolicyUID)
	m.SortOrder = types.Int64Value(group.SortOrder)
	m.ParentUID = optionalString(deref(group.ParentUID), m.ParentUID)
}

func (r *checkGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan checkGroupModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(&plan, nil)

	group, err := r.api.CreateCheckGroup(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the check group", err)

		return
	}

	plan.apply(group)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state checkGroupModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.api.GetCheckGroup(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the check group", err)

		return
	}

	state.apply(group)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *checkGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state checkGroupModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(&plan, &state)

	group, err := r.api.UpdateCheckGroup(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the check group", err)

		return
	}

	plan.apply(group)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *checkGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state checkGroupModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteCheckGroup(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the check group", err)
	}
}

func (r *checkGroupResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
