package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

var (
	_ resource.Resource                   = (*channelResource)(nil)
	_ resource.ResourceWithConfigure      = (*channelResource)(nil)
	_ resource.ResourceWithImportState    = (*channelResource)(nil)
	_ resource.ResourceWithValidateConfig = (*channelResource)(nil)
)

// auditStreamCategories are the event families a stream can carry (SolidPing
// 0.73). The server rejects anything else; newer servers may know more.
var auditStreamCategories = []string{
	"auth", "member", "integration", "escalation_policy", "oncall_schedule", "status_page",
	"maintenance_window", "team", "knowledge", "config", "org", "agent", "private_region",
	"check", "incident", "statuspage", "status_update", "region", "discovery",
}

// auditStreamChannelTypes are the channel types able to stream audit events;
// the server refuses the block on any other type.
var auditStreamChannelTypes = []string{"webhook", "otlp-logs", "syslog"}

type channelResource struct {
	api *client.Client
}

type channelModel struct {
	ID                types.String         `tfsdk:"id"`
	Type              types.String         `tfsdk:"type"`
	Name              types.String         `tfsdk:"name"`
	Enabled           types.Bool           `tfsdk:"enabled"`
	IsDefault         types.Bool           `tfsdk:"is_default"`
	Settings          jsontypes.Normalized `tfsdk:"settings"`
	SettingsSensitive jsontypes.Normalized `tfsdk:"settings_sensitive"`
	AuditStream       types.Object         `tfsdk:"audit_stream"`
}

// auditStreamAttrTypes is the object type of the audit_stream attribute.
var auditStreamAttrTypes = map[string]attr.Type{
	"enabled":    types.BoolType,
	"categories": types.SetType{ElemType: types.StringType},
}

// channelAuditStream mirrors the API auditStream block. A nil pointer means
// the configuration (or the server) has no stream.
type channelAuditStream struct {
	Enabled    types.Bool `tfsdk:"enabled"`
	Categories types.Set  `tfsdk:"categories"`
}

func newChannelResource() resource.Resource { return &channelResource{} }

func (r *channelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_channel"
}

func (r *channelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A notification channel: webhook, email, Discord, Google Chat, Mattermost, ntfy, " +
			"PagerDuty, Pushover, ...\n\n" +
			"~> **Slack channels cannot be managed with Terraform.** They are created by installing the " +
			"SolidPing Slack app (an OAuth flow), and the API refuses to create one directly. " +
			"Reference an existing one with the `solidping_channel` data source.\n\n" +
			"The type-specific settings go in `settings`, as a JSON object. Secrets go in " +
			"`settings_sensitive`: the API stores them encrypted and never returns them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UID of the channel.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Channel type: `webhook`, `email`, `discord`, `telegram-bot`, `googlechat`, `mattermost`, " +
					"`ntfy`, `pagerduty`, `pushover`, ... Changing it replaces the channel. " +
					"`telegram-bot` is a chat driven by your own BotFather bot (`settings`: `chat_id`, optional " +
					"`thread_id`/`format`/`silent`; `settings_sensitive`: `bot_token`) and requires SolidPing " +
					"≥ 0.66.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.NoneOf("slack"),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Display name.",
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether notifications are sent to this channel. Defaults to `true`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"is_default": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether new checks notify this channel by default.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"settings": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				MarkdownDescription: "Type-specific settings, as a JSON object: `jsonencode({ url = \"https://acme.com/hook\" })`. " +
					"Only the keys written here are compared with the server.",
			},
			"settings_sensitive": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				Sensitive:  true,
				MarkdownDescription: "Secret settings, as a JSON object merged over `settings` when the channel is " +
					"written. Never read back from the server. Removing a key clears the stored secret.",
			},
			"audit_stream": schema.SingleNestedAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Audit stream of the channel: the organization's audit events, delivered to the " +
					"channel like notifications. Only `webhook`, `otlp-logs` and `syslog` channels can stream audit " +
					"events.\n\n" +
					"Omitting the block leaves the server value alone: the provider only writes what is here. " +
					"Note that SolidPing gives an `otlp-logs` or `syslog` channel a default stream (enabled, all " +
					"security and configuration families) even when the block is omitted — set " +
					"`enabled = false` to turn it off. Disabling drains asynchronously: the server keeps delivering " +
					"the events already queued and reports the stream as stopping until then; the provider reads it " +
					"as disabled right away. Removing the block disables nothing.",
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "Whether audit events are streamed to the channel.",
						PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
					},
					"categories": schema.SetAttribute{
						ElementType: types.StringType,
						Optional:    true,
						Computed:    true,
						MarkdownDescription: "Event families to stream. SolidPing 0.73 knows: `auth`, `member`, `integration`, " +
							"`escalation_policy`, `oncall_schedule`, `status_page`, `maintenance_window`, `team`, " +
							"`knowledge`, `config`, `org`, `agent`, `private_region` (the default selection), plus the " +
							"operational `check`, `incident`, `statuspage`, `status_update`, `region` and `discovery`. " +
							"Omitted on enable: the server applies its default selection, and a stream already configured " +
							"keeps its own. The server sorts and de-duplicates the list.",
						PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
						Validators: []validator.Set{
							setvalidator.ValueStringsAre(stringvalidator.OneOf(auditStreamCategories...)),
						},
					},
				},
			},
		},
	}
}

func (r *channelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = configureClient(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig refuses an enabled audit_stream on a channel type the server
// would reject (webhook, otlp-logs and syslog are the only streamers).
func (r *channelResource) ValidateConfig(
	ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse,
) {
	var config channelModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if config.Type.IsNull() || config.Type.IsUnknown() ||
		config.AuditStream.IsNull() || config.AuditStream.IsUnknown() {
		return
	}

	var auditStream channelAuditStream

	resp.Diagnostics.Append(config.AuditStream.As(ctx, &auditStream, basetypes.ObjectAsOptions{})...)

	if resp.Diagnostics.HasError() ||
		auditStream.Enabled.IsNull() || auditStream.Enabled.IsUnknown() ||
		!auditStream.Enabled.ValueBool() {
		return
	}

	channelType := config.Type.ValueString()

	if !slices.Contains(auditStreamChannelTypes, channelType) {
		resp.Diagnostics.AddAttributeError(
			path.Root("audit_stream"), "Channel type cannot stream audit events",
			fmt.Sprintf("A %q channel cannot carry an audit stream: only webhook, otlp-logs and syslog "+
				"channels can. Remove the audit_stream block or set enabled = false.", channelType))
	}
}

func (r *channelResource) payload(
	ctx context.Context, plan, state *channelModel, diags *diag.Diagnostics,
) client.Payload {
	body := client.Payload{"name": plan.Name.ValueString()}

	putBool(body, "enabled", plan.Enabled)
	putBool(body, "isDefault", plan.IsDefault)

	var priorSensitive map[string]any

	if state == nil {
		body["type"] = plan.Type.ValueString()
	} else {
		priorSensitive = decodeJSONObject(state.SettingsSensitive, "settings_sensitive", diags)
	}

	// The settings object is replaced as a whole on update; secret keys left
	// out of it are preserved by the server.
	body["settings"] = mergeSecrets(
		decodeJSONObject(plan.Settings, "settings", diags),
		decodeJSONObject(plan.SettingsSensitive, "settings_sensitive", diags),
		priorSensitive,
	)

	putAuditStream(ctx, body, plan, diags)

	return body
}

// putAuditStream adds the auditStream block to the payload when the plan
// carries one. The API leaves the stream untouched when the block is omitted
// (or still unknown), which is how "not written here" is expressed; an enable
// without categories lets the server apply its default selection.
func putAuditStream(ctx context.Context, body client.Payload, plan *channelModel, diags *diag.Diagnostics) {
	if plan.AuditStream.IsNull() || plan.AuditStream.IsUnknown() {
		return
	}

	var auditStream channelAuditStream

	diags.Append(plan.AuditStream.As(ctx, &auditStream, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return
	}

	stream := client.Payload{}
	putBool(stream, "enabled", auditStream.Enabled)
	putStringSet(ctx, stream, "categories", auditStream.Categories, diags)

	if len(stream) > 0 {
		body["auditStream"] = stream
	}
}

func (m *channelModel) apply(ctx context.Context, channel *client.Channel, diags *diag.Diagnostics) {
	m.ID = types.StringValue(channel.UID)
	m.Type = types.StringValue(channel.Type)
	m.Name = types.StringValue(channel.Name)
	m.Enabled = types.BoolValue(channel.Enabled)
	m.IsDefault = types.BoolValue(channel.IsDefault)
	m.applyAuditStream(ctx, channel.AuditStream, diags)
}

// applyAuditStream writes the audit stream read from the API into the model.
// The read-only delivery `status` is not configuration; it is only looked at
// to notice a disable the server is still draining (it reports the stream as
// enabled until the queued events are delivered).
func (m *channelModel) applyAuditStream(ctx context.Context, stream *client.AuditStream, diags *diag.Diagnostics) {
	if stream == nil {
		m.AuditStream = types.ObjectNull(auditStreamAttrTypes)

		return
	}

	enabled := stream.Enabled
	if status := stream.Status; enabled && status != nil && status.State == "stopping" && status.StopReason == "disabled" {
		enabled = false
	}

	value, d := types.ObjectValueFrom(ctx, auditStreamAttrTypes, channelAuditStream{
		Enabled:    types.BoolValue(enabled),
		Categories: setFromStrings(ctx, stream.Categories, diags),
	})
	diags.Append(d...)

	m.AuditStream = value
}

func (r *channelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan channelModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	channel, err := r.api.CreateChannel(ctx, body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the channel", err)

		return
	}

	plan.apply(ctx, channel, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *channelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state channelModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	channel, err := r.api.GetChannel(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)

		return
	}

	if err != nil {
		addAPIError(&resp.Diagnostics, "read the channel", err)

		return
	}

	// A read by UID returns the generated webhook signing secret in clear,
	// among the public settings: it is not configuration, keep it out of an
	// imported state.
	privateKeys := append([]string{"signingSecret"}, channel.SettingsPrivateKeys...)

	state.apply(ctx, channel, &resp.Diagnostics)
	state.Settings = refreshJSONAttr(state.Settings, "settings", channel.Settings, privateKeys, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *channelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state channelModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	body := r.payload(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	channel, err := r.api.UpdateChannel(ctx, state.ID.ValueString(), body)
	if err != nil {
		addAPIError(&resp.Diagnostics, "update the channel", err)

		return
	}

	plan.apply(ctx, channel, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *channelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state channelModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.api.DeleteChannel(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the channel", err)
	}
}

func (r *channelResource) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	importByOrgUID(ctx, r.api, req, resp)
}
