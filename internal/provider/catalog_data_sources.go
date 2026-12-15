package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure = (*severityDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*teamDataSource)(nil)
)

// lookupKey returns the uid-or-slug query key of a lookup-attribute pair.
func lookupKey(uid, other types.String) string {
	if uid.ValueString() != "" {
		return uid.ValueString()
	}

	return other.ValueString()
}

// --- solidping_severity ---

type severityDataSource struct {
	api *client.Client
}

type severityDataModel struct {
	ID          types.String `tfsdk:"id"`
	UID         types.String `tfsdk:"uid"`
	Slug        types.String `tfsdk:"slug"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Channels    types.Set    `tfsdk:"channels"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
}

func newSeverityDataSource() datasource.DataSource { return &severityDataSource{} }

func (d *severityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_severity"
}

func (d *severityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing severity by `uid` or by `slug`.",
		Attributes: map[string]schema.Attribute{
			"id":          computedString("UID of the severity."),
			"uid":         lookupAttribute("UID of the severity. Exactly one of `uid` and `slug` must be set.", "slug"),
			"slug":        lookupAttribute("Slug of the severity. Exactly one of `uid` and `slug` must be set.", "uid"),
			"name":        computedString("Display name."),
			"description": computedString("Text describing when to use this severity."),
			"channels": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Channel types notified for this severity.",
			},
			"is_default": computedBool("Whether incidents default to this severity."),
		},
	}
}

func (d *severityDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *severityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data severityDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	sev, err := d.api.GetSeverity(ctx, lookupKey(data.UID, data.Slug))
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the severity", err)

		return
	}

	channels, diags := types.SetValueFrom(ctx, types.StringType, sev.Channels)
	resp.Diagnostics.Append(diags...)

	data = severityDataModel{
		ID:          types.StringValue(sev.UID),
		UID:         types.StringValue(sev.UID),
		Slug:        types.StringValue(sev.Slug),
		Name:        types.StringValue(sev.Name),
		Description: types.StringValue(deref(sev.Description)),
		Channels:    channels,
		IsDefault:   types.BoolValue(sev.IsDefault),
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// --- solidping_team ---

type teamDataSource struct {
	api *client.Client
}

type teamLinkDataModel struct {
	EntityType types.String `tfsdk:"entity_type"`
	EntityUID  types.String `tfsdk:"entity_uid"`
	EntityName types.String `tfsdk:"entity_name"`
	EntitySlug types.String `tfsdk:"entity_slug"`
	Access     types.String `tfsdk:"access"`
}

type teamDataModel struct {
	ID          types.String        `tfsdk:"id"`
	UID         types.String        `tfsdk:"uid"`
	Slug        types.String        `tfsdk:"slug"`
	Name        types.String        `tfsdk:"name"`
	Description types.String        `tfsdk:"description"`
	Members     types.Set           `tfsdk:"members"`
	Links       []teamLinkDataModel `tfsdk:"links"`
}

func newTeamDataSource() datasource.DataSource { return &teamDataSource{} }

func (d *teamDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (d *teamDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing team by `uid` or by `slug`, with its members and its links.",
		Attributes: map[string]schema.Attribute{
			"id":          computedString("UID of the team."),
			"uid":         lookupAttribute("UID of the team. Exactly one of `uid` and `slug` must be set.", "slug"),
			"slug":        lookupAttribute("Slug of the team. Exactly one of `uid` and `slug` must be set.", "uid"),
			"name":        computedString("Display name."),
			"description": computedString("Text describing the team's purpose."),
			"members": schema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "User UIDs of the organization members in the team.",
			},
			"links": schema.SetNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Entities the team has access to.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"entity_type": computedString("Kind of entity (`check_group` today)."),
						"entity_uid":  computedString("UID of the entity."),
						"entity_name": computedString("Name of the entity."),
						"entity_slug": computedString("Slug of the entity."),
						"access":      computedString("`view` or `edit`."),
					},
				},
			},
		},
	}
}

func (d *teamDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (d *teamDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data teamDataModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	team, err := d.api.GetTeam(ctx, lookupKey(data.UID, data.Slug))
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the team", err)

		return
	}

	memberUIDs := make([]string, 0, len(team.Members))
	for i := range team.Members {
		memberUIDs = append(memberUIDs, team.Members[i].UserUID)
	}

	members, diags := types.SetValueFrom(ctx, types.StringType, memberUIDs)
	resp.Diagnostics.Append(diags...)

	links := make([]teamLinkDataModel, 0, len(team.Links))
	for i := range team.Links {
		links = append(links, teamLinkDataModel{
			EntityType: types.StringValue(team.Links[i].EntityType),
			EntityUID:  types.StringValue(team.Links[i].EntityUID),
			EntityName: types.StringValue(team.Links[i].EntityName),
			EntitySlug: types.StringValue(team.Links[i].EntitySlug),
			Access:     types.StringValue(team.Links[i].Access),
		})
	}

	data = teamDataModel{
		ID:          types.StringValue(team.UID),
		UID:         types.StringValue(team.UID),
		Slug:        types.StringValue(team.Slug),
		Name:        types.StringValue(team.Name),
		Description: types.StringValue(deref(team.Description)),
		Members:     members,
		Links:       links,
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
