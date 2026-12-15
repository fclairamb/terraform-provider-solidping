package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*teamResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamResource)(nil)
	_ resource.ResourceWithImportState = (*teamResource)(nil)
)

type teamResource struct {
	api *client.Client
}

type teamLinkModel struct {
	EntityType types.String `tfsdk:"entity_type"`
	EntityUID  types.String `tfsdk:"entity_uid"`
	Access     types.String `tfsdk:"access"`
}

// key identifies the target of a team link.
func (m *teamLinkModel) key() string {
	return m.EntityType.ValueString() + ":" + m.EntityUID.ValueString()
}

type teamModel struct {
	ID          types.String    `tfsdk:"id"`
	Name        types.String    `tfsdk:"name"`
	Slug        types.String    `tfsdk:"slug"`
	Description types.String    `tfsdk:"description"`
	Members     types.Set       `tfsdk:"members"`
	Links       []teamLinkModel `tfsdk:"links"`
}

func newTeamResource() resource.Resource { return &teamResource{} }

func (r *teamResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (r *teamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A team: a set of organization members, granted `view` or `edit` access to entities " +
			"(check groups today). Membership is managed by inviting users to the organization; a team references " +
			"them by user UID.\n\n" +
			"`members` and `links` are reconciled per item: omission keeps the server value, an empty set clears it. " +
			"(An out-of-band edit is repaired on the next apply.)",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the team.",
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
				MarkdownDescription: "Text describing the team's purpose. Removed from the configuration clears it.",
			},
			"members": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "User UIDs of the organization members in the team. Omitted keeps the server " +
					"membership; an empty set removes every member.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"links": schema.SetNestedAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Entities the team has access to. Omitted keeps the server links; an empty set " +
					"removes every link.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"entity_type": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Kind of entity (`check_group` today).",
							Validators:          []validator.String{stringvalidator.OneOf("check_group")},
						},
						"entity_uid": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "UID of the entity.",
						},
						"access": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "`view` or `edit`.",
							Validators:          []validator.String{stringvalidator.OneOf("view", "edit")},
						},
					},
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators: []validator.Set{
					setvalidator.SizeAtMost(100),
				},
			},
		},
	}
}

func (r *teamResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func linkPayload(link *teamLinkModel) client.Payload {
	return client.Payload{
		"entityType": link.EntityType.ValueString(),
		"entityUid":  link.EntityUID.ValueString(),
		"access":     link.Access.ValueString(),
	}
}

// apply copies the server team into the model. The members and links are
// refreshed from the server: an import adopts them, and the empty-set spelling
// of the configuration is preserved by the plan modifiers.
func (m *teamModel) apply(
	ctx context.Context, team *client.Team, priorDescription types.String, diags *diag.Diagnostics,
) {
	m.ID = types.StringValue(team.UID)
	m.Name = types.StringValue(team.Name)
	m.Slug = types.StringValue(team.Slug)

	// The API omits the field for both unset and cleared.
	m.Description = optionalString(deref(team.Description), priorDescription)

	uids := make([]string, 0, len(team.Members))
	for i := range team.Members {
		uids = append(uids, team.Members[i].UserUID)
	}

	members, d := types.SetValueFrom(ctx, types.StringType, uids)
	diags.Append(d...)

	m.Members = members

	links := make([]teamLinkModel, 0, len(team.Links))
	for i := range team.Links {
		links = append(links, teamLinkModel{
			EntityType: types.StringValue(team.Links[i].EntityType),
			EntityUID:  types.StringValue(team.Links[i].EntityUID),
			Access:     types.StringValue(team.Links[i].Access),
		})
	}

	m.Links = links
}

// syncMembers makes the team's membership match the desired user UIDs.
func (r *teamResource) syncMembers(ctx context.Context, teamUID string, desired types.Set) error {
	if desired.IsNull() || desired.IsUnknown() {
		return nil
	}

	var want []string

	d := desired.ElementsAs(ctx, &want, false)
	if d.HasError() {
		return fmt.Errorf("reading the desired members: %s", d)
	}

	team, err := r.api.GetTeam(ctx, teamUID)
	if err != nil {
		return err
	}

	current := make([]string, 0, len(team.Members))
	for i := range team.Members {
		current = append(current, team.Members[i].UserUID)
	}

	for _, uid := range want {
		if !slices.Contains(current, uid) {
			if err := r.api.AddTeamMember(ctx, teamUID, uid); err != nil {
				return err
			}
		}
	}

	for _, uid := range current {
		if !slices.Contains(want, uid) {
			if err := r.api.RemoveTeamMember(ctx, teamUID, uid); err != nil && !client.IsNotFound(err) {
				return err
			}
		}
	}

	return nil
}

// syncLinks makes the team's links match the desired set.
func (r *teamResource) syncLinks(ctx context.Context, teamUID string, desired []teamLinkModel) error {
	if desired == nil {
		return nil
	}

	team, err := r.api.GetTeam(ctx, teamUID)
	if err != nil {
		return err
	}

	current := make(map[string]string, len(team.Links)) // "type:uid" -> access
	for i := range team.Links {
		current[team.Links[i].EntityType+":"+team.Links[i].EntityUID] = team.Links[i].Access
	}

	for i := range desired {
		link := &desired[i]

		access, present := current[link.key()]
		delete(current, link.key())

		if present && access == link.Access.ValueString() {
			continue
		}

		// PUT is an upsert: it adds the missing links and rewrites the ones
		// whose access changed.
		if err := r.api.PutTeamLink(ctx, teamUID, linkPayload(link)); err != nil {
			return err
		}
	}

	for key := range current {
		parts := strings.SplitN(key, ":", 2)

		if err := r.api.DeleteTeamLink(ctx, teamUID, parts[0], parts[1]); err != nil && !client.IsNotFound(err) {
			return err
		}
	}

	return nil
}

func (r *teamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"name": plan.Name.ValueString()}

	putString(body, "slug", plan.Slug)
	putString(body, "description", plan.Description)

	team, err := r.api.CreateTeam(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the team", err)

		return
	}

	if err := r.syncMembers(ctx, team.UID, plan.Members); err != nil {
		addAPIError(&resp.Diagnostics, "set the team members", err)
	}

	if err := r.syncLinks(ctx, team.UID, plan.Links); err != nil {
		addAPIError(&resp.Diagnostics, "set the team links", err)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Re-read the team so the state carries the reconciled members and links.
	if team, err = r.api.GetTeam(ctx, team.UID); err != nil {
		addAPIError(&resp.Diagnostics, "read the team", err)

		return
	}

	plan.apply(ctx, team, plan.Description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	team, err := r.api.GetTeam(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the team", err)

		return
	}

	state.apply(ctx, team, state.Description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state teamModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := client.Payload{"name": plan.Name.ValueString()}
	body["description"] = stringOrEmpty(plan.Description)

	putString(body, "slug", plan.Slug)

	team, err := r.api.UpdateTeam(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the team", err)

		return
	}

	if err := r.syncMembers(ctx, team.UID, plan.Members); err != nil {
		addAPIError(&resp.Diagnostics, "set the team members", err)
	}

	if err := r.syncLinks(ctx, team.UID, plan.Links); err != nil {
		addAPIError(&resp.Diagnostics, "set the team links", err)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	if team, err = r.api.GetTeam(ctx, team.UID); err != nil {
		addAPIError(&resp.Diagnostics, "read the team", err)

		return
	}

	plan.apply(ctx, team, plan.Description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteTeam(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the team", err)
	}
}

func (r *teamResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
