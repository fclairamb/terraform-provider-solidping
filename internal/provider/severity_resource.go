package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                = (*severityResource)(nil)
	_ resource.ResourceWithConfigure   = (*severityResource)(nil)
	_ resource.ResourceWithImportState = (*severityResource)(nil)
)

type severityResource struct {
	api *client.Client
}

// slugRegexp is the slug rule of severities (the server does not derive the
// slug from the name, so it must be valid at plan time).
var slugRegexp = regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

type severityModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Slug        types.String `tfsdk:"slug"`
	Description types.String `tfsdk:"description"`
	Channels    types.Set    `tfsdk:"channels"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
}

func newSeverityResource() resource.Resource { return &severityResource{} }

func (r *severityResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_severity"
}

func (r *severityResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A severity of the incident lifecycle: `critical`, `major`, `minor`, ... " +
			"Incidents are filed with one of the severities of the organization, and the notification " +
			"channels listed on a severity receive its escalations.\n\n" +
			"Setting `is_default = true` on one severity demotes the previous default on the server. " +
			"A severity that is the default cannot be deleted: promote another one first.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the severity.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name.",
			},
			"slug": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "URL-friendly identifier, unique in the organization: 3-100 lowercase letters, " +
					"digits and hyphens, starting with a letter. Unlike most resources, the server does not derive " +
					"it from `name`. It can be changed in place.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(slugRegexp, "must be 3-100 lowercase letters, digits and hyphens, starting with a letter"),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Text describing when to use this severity. Removed from the configuration clears it.",
			},
			"channels": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Channel types (`email`, `webhook`, `slack`, ...) notified for this severity, " +
					"validated by the server against the existing org channels. Removed from the configuration keeps " +
					"the server value; an empty set clears it.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"is_default": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether incidents default to this severity. Setting it on one severity demotes " +
					"the previous default.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *severityResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

func (r *severityResource) payload(plan, state *severityModel) client.Payload {
	body := client.Payload{"name": plan.Name.ValueString(), "slug": plan.Slug.ValueString()}

	if state == nil {
		// On create, an unset description is simply omitted.
		putString(body, "description", plan.Description)
	} else {
		// An empty string clears the description on the server.
		body["description"] = stringOrEmpty(plan.Description)
	}

	putStringSet(context.Background(), body, "channels", plan.Channels, nil)
	putBool(body, "isDefault", plan.IsDefault)

	return body
}

func (m *severityModel) apply(ctx context.Context, sev *client.Severity, priorDescription types.String, diags *diag.Diagnostics) {
	m.ID = types.StringValue(sev.UID)
	m.Name = types.StringValue(sev.Name)
	m.Slug = types.StringValue(sev.Slug)
	m.Channels = types.SetNull(types.StringType)
	m.IsDefault = types.BoolValue(sev.IsDefault)

	// The API answers an empty string for both unset and cleared.
	m.Description = optionalString(deref(sev.Description), priorDescription)

	channels, d := types.SetValueFrom(ctx, types.StringType, sev.Channels)
	diags.Append(d...)

	m.Channels = channels
}

func (r *severityResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan severityModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	sev, err := r.api.CreateSeverity(ctx, r.payload(&plan, nil))
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the severity", err)

		return
	}

	description := plan.Description

	plan.apply(ctx, sev, description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *severityResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state severityModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	sev, err := r.api.GetSeverity(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the severity", err)

		return
	}

	state.apply(ctx, sev, state.Description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *severityResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state severityModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	sev, err := r.api.UpdateSeverity(ctx, state.ID.ValueString(), r.payload(&plan, &state))
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the severity", err)

		return
	}

	description := plan.Description

	plan.apply(ctx, sev, description, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *severityResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state severityModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.api.DeleteSeverity(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the severity", deleteDefaultHint(err))
	}
}

func (r *severityResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}

// deleteDefaultHint makes the 409 of a default severity actionable.
func deleteDefaultHint(err error) error {
	if client.IsConflict(err) {
		return fmt.Errorf("%w (promote another severity with `is_default = true` before deleting this one)", err)
	}

	return err
}
