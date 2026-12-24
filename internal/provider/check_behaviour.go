package provider

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// The incident behaviour of a check: inverted result, degraded detection, multi-region quorum, flapping
// protection, placement pool and spread, reminders and traceroute.

var failQuorumRegexp = regexp.MustCompile(`^(default|all|majority|[1-9][0-9]?|100)$`)

type checkBehaviourModel struct {
	Inverted                types.Bool   `tfsdk:"inverted"`
	DegradedEnabled         types.Bool   `tfsdk:"degraded_enabled"`
	DegradedFailures        types.Int64  `tfsdk:"degraded_failures"`
	DegradedFailuresWindow  types.Int64  `tfsdk:"degraded_failures_window"`
	DegradedSlow            types.Int64  `tfsdk:"degraded_slow"`
	DegradedSlowWindow      types.Int64  `tfsdk:"degraded_slow_window"`
	SlowThresholdMs         types.Int64  `tfsdk:"slow_threshold_ms"`
	FailQuorum              types.String `tfsdk:"fail_quorum"`
	FlapBackoffFactor       types.Int64  `tfsdk:"flap_backoff_factor"`
	FlappingWindowSeconds   types.Int64  `tfsdk:"flapping_window_seconds"`
	MaxRecoveryMultiplier   types.Int64  `tfsdk:"max_recovery_multiplier"`
	RegionPool              types.List   `tfsdk:"region_pool"`
	RegionSpread            types.String `tfsdk:"region_spread"`
	ReminderIntervalSeconds types.Int64  `tfsdk:"reminder_interval_seconds"`
	TracerouteOnFailure     types.String `tfsdk:"traceroute_on_failure"`
}

// serverDefaultedInt is an integer the server defaults and always returns.
func serverDefaultedInt(description string, minimum int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		Optional:            true,
		Computed:            true,
		MarkdownDescription: description + " Defaults to the server default.",
		PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		Validators:          []validator.Int64{int64validator.AtLeast(minimum)},
	}
}

func checkBehaviourAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"inverted": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "Whether the result of the check is inverted, for something that must stay closed, " +
				"unreachable or off: up reports as down, down and timeout report as up, a warning reports as down, an " +
				"error stays an error. A change applies from the next result. Defaults to `false`. Requires SolidPing " +
				"0.76 or later.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"degraded_enabled": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "Whether degraded detection runs on this check (on by default for new checks). " +
				"Turning it off resolves the open degraded incident.",
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"degraded_failures": serverDefaultedInt("Degraded detection, failure rule: fires when this many of the "+
			"last `degraded_failures_window` probes failed. `0` turns the rule off. At most `degraded_failures_window`.", 0),
		"degraded_failures_window": serverDefaultedInt("Window of the failure rule, in probes.", 0),
		"degraded_slow": serverDefaultedInt("Degraded detection, slow rule: fires when this many of the last "+
			"`degraded_slow_window` successful probes took longer than `slow_threshold_ms`. `0` turns the rule off.", 0),
		"degraded_slow_window": serverDefaultedInt("Window of the slow rule, in probes.", 0),
		"slow_threshold_ms": serverDefaultedInt("Response time above which a successful probe counts as slow, in "+
			"milliseconds. `0` turns the slow rule off.", 0),
		"fail_quorum": schema.StringAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "How many regions must be failing before the check is down and an incident opens: " +
				"`default` (all regions for one or two, a majority for three or more), `all`, `majority`, or a " +
				"number of regions from `1` to `100` written as a string (`\"2\"`). Fewer failing regions make a " +
				"regional issue, with no incident.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			Validators: []validator.String{stringvalidator.RegexMatches(failQuorumRegexp,
				"must be default, all, majority or a number from 1 to 100")},
		},
		"flap_backoff_factor": serverDefaultedInt("Flapping protection: each flap multiplies the recovery time "+
			"needed before an incident resolves by this factor. `1` turns it off.", 1),
		"flapping_window_seconds": serverDefaultedInt("Flapping protection: rolling window, in seconds, over "+
			"which flaps are counted. `0` turns adaptive recovery off.", 0),
		"max_recovery_multiplier": serverDefaultedInt("Flapping protection: cap of the recovery time, as a "+
			"multiple of the base recovery period.", 1),
		"region_pool": schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true,
			MarkdownDescription: "Automatic placement only: the cloud regions the scheduler may choose from. " +
				"Setting it implies `placement = \"auto\"`. Omitted: any cloud region.",
			Validators: []validator.List{listvalidator.SizeAtLeast(1)},
		},
		"region_spread": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Offset between the runs of the regions, as `HH:MM:SS`, lower than `period`. " +
				"Omitted: the period divided by the number of regions.",
			Validators: []validator.String{
				stringvalidator.RegexMatches(periodRegexp, "must be a duration written as HH:MM:SS, e.g. 00:00:20"),
			},
		},
		"reminder_interval_seconds": schema.Int64Attribute{
			Optional: true,
			MarkdownDescription: "Notify the channels again every this many seconds while an incident stays open " +
				"and unacknowledged: `0` turns reminders off, otherwise 900 to 86400. Omitted: the organization default.",
			Validators: []validator.Int64{int64validator.Any(
				int64validator.OneOf(0), int64validator.Between(900, 86400))},
		},
		"traceroute_on_failure": schema.StringAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "Capture a traceroute when a network failure opens an incident: `inherit` (the " +
				"organization default), `on` or `off`. Defaults to `inherit`.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			Validators:    []validator.String{stringvalidator.OneOf("inherit", "on", "off")},
		},
	}
}

// putBehaviour adds the behaviour fields to a create (state == nil) or update payload. The
// server-defaulted ones are sent when the configuration sets them; the optional ones are cleared
// on update when the configuration drops them.
func putBehaviour(ctx context.Context, body client.Payload, config, state *checkBehaviourModel, diags *diag.Diagnostics) {
	putBool(body, "inverted", config.Inverted)
	putBool(body, "degradedEnabled", config.DegradedEnabled)
	putInt(body, "degradedFailures", config.DegradedFailures)
	putInt(body, "degradedFailuresWindow", config.DegradedFailuresWindow)
	putInt(body, "degradedSlow", config.DegradedSlow)
	putInt(body, "degradedSlowWindow", config.DegradedSlowWindow)
	putInt(body, "slowThresholdMs", config.SlowThresholdMs)
	putInt(body, "flapBackoffFactor", config.FlapBackoffFactor)
	putInt(body, "flappingWindowSeconds", config.FlappingWindowSeconds)
	putInt(body, "maxRecoveryMultiplier", config.MaxRecoveryMultiplier)
	putString(body, "tracerouteOnFailure", config.TracerouteOnFailure)
	putString(body, "regionSpread", config.RegionSpread)
	putInt(body, "reminderIntervalSeconds", config.ReminderIntervalSeconds)

	if !config.FailQuorum.IsNull() && !config.FailQuorum.IsUnknown() {
		q := config.FailQuorum.ValueString()
		if n, err := strconv.Atoi(q); err == nil {
			body["failQuorum"] = n
		} else {
			body["failQuorum"] = q
		}
	}

	if !config.RegionPool.IsNull() && !config.RegionPool.IsUnknown() {
		var pool []string

		diags.Append(config.RegionPool.ElementsAs(ctx, &pool, false)...)
		body["regionPool"] = pool
	}

	if state == nil {
		return
	}

	// Update: an optional field the configuration no longer sets goes back to its default. An empty
	// region pool would switch the check to automatic placement, so it is only sent to clear one.
	if config.RegionSpread.IsNull() && !state.RegionSpread.IsNull() {
		body["regionSpread"] = ""
	}

	if config.ReminderIntervalSeconds.IsNull() && !state.ReminderIntervalSeconds.IsNull() {
		body["reminderIntervalSeconds"] = nil
	}

	if config.RegionPool.IsNull() && !state.RegionPool.IsNull() && len(state.RegionPool.Elements()) > 0 {
		body["regionPool"] = []string{}
	}
}

// applyBehaviour copies the server answer into the model.
func (m *checkBehaviourModel) applyBehaviour(ctx context.Context, check *client.Check, diags *diag.Diagnostics) {
	m.Inverted = types.BoolValue(check.Inverted)
	m.DegradedEnabled = types.BoolValue(check.DegradedEnabled)
	m.DegradedFailures = types.Int64Value(check.DegradedFailures)
	m.DegradedFailuresWindow = types.Int64Value(check.DegradedFailuresWindow)
	m.DegradedSlow = types.Int64Value(check.DegradedSlow)
	m.DegradedSlowWindow = types.Int64Value(check.DegradedSlowWindow)
	m.SlowThresholdMs = types.Int64Value(check.SlowThresholdMs)
	m.FlapBackoffFactor = types.Int64Value(check.FlapBackoffFactor)
	m.FlappingWindowSeconds = types.Int64Value(check.FlappingWindowSeconds)
	m.MaxRecoveryMultiplier = types.Int64Value(check.MaxRecoveryMultiplier)
	m.FailQuorum = types.StringValue(failQuorumString(check.FailQuorum))
	m.TracerouteOnFailure = types.StringValue(check.TracerouteOnFailure)
	m.RegionSpread = optionalString(deref(check.RegionSpread), m.RegionSpread)

	if check.ReminderIntervalSeconds != nil {
		m.ReminderIntervalSeconds = types.Int64Value(*check.ReminderIntervalSeconds)
	} else {
		m.ReminderIntervalSeconds = types.Int64Null()
	}

	if len(check.RegionPool) == 0 {
		m.RegionPool = types.ListNull(types.StringType)
	} else {
		pool, d := types.ListValueFrom(ctx, types.StringType, check.RegionPool)
		diags.Append(d...)

		m.RegionPool = pool
	}
}

// failQuorumString reads the quorum, which the API answers as a keyword or as a number.
func failQuorumString(raw json.RawMessage) string {
	var keyword string
	if json.Unmarshal(raw, &keyword) == nil && keyword != "" {
		return keyword
	}

	var count int64
	if json.Unmarshal(raw, &count) == nil && count > 0 {
		return strconv.FormatInt(count, 10)
	}

	return "default"
}
