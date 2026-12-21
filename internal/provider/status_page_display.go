package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// The display settings of a status page: maintenance windows shown, availability thresholds and
// theme. The API keeps them in `settings`, section by section (availability, theme, subscriptions),
// each section replaced as a whole and reset by an explicit null.

type statusPageDisplayModel struct {
	MaintenancePastDays     types.Int64          `tfsdk:"maintenance_past_days"`
	MaintenanceUpcomingDays types.Int64          `tfsdk:"maintenance_upcoming_days"`
	Availability            types.Object         `tfsdk:"availability"`
	Theme                   jsontypes.Normalized `tfsdk:"theme"`
}

type availabilityModel struct {
	ThresholdUp        types.Float64 `tfsdk:"threshold_up"`
	ThresholdDegraded  types.Float64 `tfsdk:"threshold_degraded"`
	ExcludeMaintenance types.Bool    `tfsdk:"exclude_maintenance"`
}

var availabilityAttrTypes = map[string]attr.Type{
	"threshold_up":        types.Float64Type,
	"threshold_degraded":  types.Float64Type,
	"exclude_maintenance": types.BoolType,
}

func statusPageDisplayAttributes() map[string]schema.Attribute {
	days := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: description + " `0` to `90`; `0` hides the block. Defaults to `7`.",
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			Validators:          []validator.Int64{int64validator.Between(0, 90)},
		}
	}

	return map[string]schema.Attribute{
		"maintenance_past_days": days("How many days back the page lists a published maintenance window that ended."),
		"maintenance_upcoming_days": days("How many days ahead the page lists a published maintenance window that " +
			"has not started."),
		"availability": schema.SingleNestedAttribute{
			Optional: true,
			MarkdownDescription: "Thresholds of the availability bars. Each omitted value uses the platform default. " +
				"Omitted: all defaults.",
			Attributes: map[string]schema.Attribute{
				"threshold_up": schema.Float64Attribute{
					Optional:            true,
					MarkdownDescription: "A bucket at or above this percentage renders up (green). Default `99.9`.",
					Validators:          []validator.Float64{float64validator.Between(0, 100)},
				},
				"threshold_degraded": schema.Float64Attribute{
					Optional: true,
					MarkdownDescription: "A bucket at or above this percentage, below `threshold_up`, renders degraded " +
						"(amber); below it renders down. Default `99.0`.",
					Validators: []validator.Float64{float64validator.Between(0, 100)},
				},
				"exclude_maintenance": schema.BoolAttribute{
					Optional: true,
					MarkdownDescription: "Leave the probes recorded during a maintenance window out of the bars and " +
						"percentages. Default `true`.",
				},
			},
		},
		"theme": schema.StringAttribute{
			CustomType: jsontypes.NormalizedType{},
			Optional:   true,
			MarkdownDescription: "Theme of the public page, as a JSON object (`jsonencode({...})`): `radius` (corner " +
				"radius in px, 0 to 24) and the color tokens of the `light` and `dark` modes. See the `ThemeSettings` " +
				"schema of the API reference. Omitted: the default theme.",
		},
	}
}

// putDisplaySettings adds the display fields to a create (state == nil) or update payload,
// alongside the `subscriptions` section show_subscriptions may already have written.
func putDisplaySettings(
	ctx context.Context, body client.Payload, config, state *statusPageDisplayModel, diags *diag.Diagnostics,
) {
	putInt(body, "maintenancePastDays", config.MaintenancePastDays)
	putInt(body, "maintenanceUpcomingDays", config.MaintenanceUpcomingDays)

	settings, _ := body["settings"].(client.Payload)
	if settings == nil {
		settings = client.Payload{}
	}

	if !config.Availability.IsNull() && !config.Availability.IsUnknown() {
		var a availabilityModel

		diags.Append(config.Availability.As(ctx, &a, basetypes.ObjectAsOptions{})...)

		section := client.Payload{}
		putFloat64(section, "thresholdUp", a.ThresholdUp)
		putFloat64(section, "thresholdDegraded", a.ThresholdDegraded)
		putBool(section, "excludeMaintenance", a.ExcludeMaintenance)
		settings["availability"] = section
	} else if state != nil && !state.Availability.IsNull() {
		settings["availability"] = nil
	}

	if theme := decodeJSONObject(config.Theme, "theme", diags); theme != nil {
		settings["theme"] = theme
	} else if state != nil && !state.Theme.IsNull() {
		settings["theme"] = nil
	}

	if len(settings) > 0 {
		body["settings"] = settings
	}
}

func (m *statusPageDisplayModel) applyDisplay(ctx context.Context, page *client.StatusPage, diags *diag.Diagnostics) {
	m.MaintenancePastDays = types.Int64Value(page.MaintenancePastDays)
	m.MaintenanceUpcomingDays = types.Int64Value(page.MaintenanceUpcomingDays)

	if a := page.Settings.Availability; a != nil {
		value := availabilityModel{
			ThresholdUp:        types.Float64PointerValue(a.ThresholdUp),
			ThresholdDegraded:  types.Float64PointerValue(a.ThresholdDegraded),
			ExcludeMaintenance: types.BoolPointerValue(a.ExcludeMaintenance),
		}

		obj, d := types.ObjectValueFrom(ctx, availabilityAttrTypes, value)
		diags.Append(d...)

		m.Availability = obj
	} else {
		m.Availability = types.ObjectNull(availabilityAttrTypes)
	}

	if len(page.Settings.Theme) > 0 {
		m.Theme = encodeJSONObject(page.Settings.Theme, diags)
	} else {
		m.Theme = jsontypes.NewNormalizedNull()
	}
}
