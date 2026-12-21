package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

func TestTargetPctValidator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value  float64
		wantOK bool
	}{
		{99.9, true},
		{100, true},
		{0.001, true},
		{0, false},
		{-1, false},
		{100.1, false},
		{101, false},
	}

	for _, tt := range tests {
		v := types.Float64Value(tt.value)

		req := validator.Float64Request{ConfigValue: v, Path: path.Root("target_pct")}
		resp := &validator.Float64Response{}

		targetPctValidator{}.ValidateFloat64(context.Background(), req, resp)

		gotOK := !resp.Diagnostics.HasError()
		if gotOK != tt.wantOK {
			t.Errorf("targetPctValidator(%v) error = %v, wantOK %v", tt.value, resp.Diagnostics, tt.wantOK)
		}
	}

	// Null and unknown are not validated.
	for _, v := range []types.Float64{types.Float64Null(), types.Float64Unknown()} {
		req := validator.Float64Request{ConfigValue: v, Path: path.Root("target_pct")}
		resp := &validator.Float64Response{}

		targetPctValidator{}.ValidateFloat64(context.Background(), req, resp)

		if resp.Diagnostics.HasError() {
			t.Errorf("targetPctValidator(%v) unexpectedly failed: %v", v, resp.Diagnostics)
		}
	}
}

func TestAlertPolicyKindDuplicateValidator(t *testing.T) {
	t.Parallel()

	elems := func(kinds ...types.String) types.Set {
		values := make([]attr.Value, 0, len(kinds))

		for _, k := range kinds {
			obj, d := types.ObjectValue(alertPolicyAttrTypes, map[string]attr.Value{
				"kind":                 k,
				"enabled":              types.BoolNull(),
				"long_window_seconds":  types.Int64Null(),
				"short_window_seconds": types.Int64Null(),
				"threshold":            types.Float64Null(),
				"severity":             types.StringNull(),
				"min_samples":          types.Int64Null(),
			})
			if d.HasError() {
				t.Fatal(d)
			}

			values = append(values, obj)
		}

		set, d := types.SetValue(types.ObjectType{AttrTypes: alertPolicyAttrTypes}, values)
		if d.HasError() {
			t.Fatal(d)
		}

		return set
	}

	tests := []struct {
		name   string
		set    types.Set
		wantOK bool
	}{
		{"null set", types.SetNull(types.ObjectType{AttrTypes: alertPolicyAttrTypes}), true},
		{"one of each", elems(types.StringValue("fast"), types.StringValue("slow")), true},
		{"duplicate fast", elems(types.StringValue("fast"), types.StringValue("fast")), false},
		{"duplicate slow", elems(types.StringValue("slow"), types.StringValue("slow")), false},
		{"unknown kind is skipped", elems(types.StringUnknown(), types.StringUnknown()), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validator.SetRequest{ConfigValue: tt.set, Path: path.Root("alert_policy")}
			resp := &validator.SetResponse{}

			alertPolicyKindDuplicateValidator{}.ValidateSet(context.Background(), req, resp)

			if gotOK := !resp.Diagnostics.HasError(); gotOK != tt.wantOK {
				t.Errorf("duplicate check error = %v, wantOK %v", resp.Diagnostics, tt.wantOK)
			}
		})
	}
}

func TestApplyAlertPolicies(t *testing.T) {
	t.Parallel()

	server := []client.SLOAlertPolicy{
		{Kind: "fast", Enabled: true, LongWindowSeconds: 3600, ShortWindowSeconds: 300,
			Threshold: 14.4, Severity: "critical", MinSamples: 3},
		{Kind: "slow", Enabled: false, LongWindowSeconds: 21600, ShortWindowSeconds: 1800,
			Threshold: 6, Severity: "warning", MinSamples: 3},
	}

	objType := types.ObjectType{AttrTypes: alertPolicyAttrTypes}

	// Unmanaged: the server policies are never read back.
	unmanaged := types.SetNull(objType)
	var diags diag.Diagnostics

	if got := applyAlertPolicies(unmanaged, server, &diags); !got.IsNull() {
		t.Errorf("unmanaged prior should stay null, got %v", got)
	}

	// Managed: the two kinds are refreshed from the server.
	managed, d := types.SetValue(objType, []attr.Value{mustAlertPolicyObject(t, "fast"), mustAlertPolicyObject(t, "slow")})
	if d.HasError() {
		t.Fatal(d)
	}

	var diags2 diag.Diagnostics

	got := applyAlertPolicies(managed, server, &diags2)
	if diags2.HasError() {
		t.Fatal(diags2)
	}

	var elements []alertPolicyElement

	if err := got.ElementsAs(context.Background(), &elements, false); err != nil {
		t.Fatal(err)
	}

	if len(elements) != 2 {
		t.Fatalf("got %d elements, want 2", len(elements))
	}

	if !elements[0].Enabled.ValueBool() || elements[0].Threshold.ValueFloat64() != 14.4 {
		t.Errorf("fast policy not refreshed: %+v", elements[0])
	}

	if elements[1].Enabled.ValueBool() || elements[1].Severity.ValueString() != "warning" {
		t.Errorf("slow policy not refreshed: %+v", elements[1])
	}

	// A kind the server does not return is an error.
	var diags3 diag.Diagnostics

	bogus, d := types.SetValue(objType, []attr.Value{mustAlertPolicyObject(t, "bogus")})
	if d.HasError() {
		t.Fatal(d)
	}

	if got := applyAlertPolicies(bogus, server, &diags3); !diags3.HasError() {
		t.Errorf("missing server policy should be an error, got %v", got)
	}
}

// mustAlertPolicyObject builds a minimal managed `alert_policy` element.
func mustAlertPolicyObject(t *testing.T, kind string) attr.Value {
	t.Helper()

	obj, d := types.ObjectValue(alertPolicyAttrTypes, map[string]attr.Value{
		"kind":                 types.StringValue(kind),
		"enabled":              types.BoolNull(),
		"long_window_seconds":  types.Int64Null(),
		"short_window_seconds": types.Int64Null(),
		"threshold":            types.Float64Null(),
		"severity":             types.StringNull(),
		"min_samples":          types.Int64Null(),
	})
	if d.HasError() {
		t.Fatal(d)
	}

	return obj
}

func TestPutFloat64(t *testing.T) {
	t.Parallel()

	body := client.Payload{}

	putFloat64(body, "threshold", types.Float64Null())
	putFloat64(body, "threshold", types.Float64Unknown())

	if _, ok := body["threshold"]; ok {
		t.Errorf("null/unknown float64 must be omitted, got %v", body)
	}

	putFloat64(body, "threshold", types.Float64Value(14.4))

	if body["threshold"] != 14.4 {
		t.Errorf("got %v, want 14.4", body["threshold"])
	}
}

func TestPutStringSet(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	setOf := func(values ...string) types.Set {
		elems := make([]attr.Value, 0, len(values))
		for _, v := range values {
			elems = append(elems, types.StringValue(v))
		}

		set, d := types.SetValue(types.StringType, elems)
		if d.HasError() {
			t.Fatal(d)
		}

		return set
	}

	tests := []struct {
		name     string
		set      types.Set
		wantKey  bool
		wantBody []string
	}{
		{"null is omitted", types.SetNull(types.StringType), false, nil},
		{"unknown is omitted", types.SetUnknown(types.StringType), false, nil},
		{"value is sent", setOf("a", "b"), true, []string{"a", "b"}},
		{"empty set clears", setOf(), true, []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := client.Payload{}
			var diags diag.Diagnostics

			putStringSet(ctx, body, "recipients", tt.set, &diags)

			if diags.HasError() {
				t.Fatal(diags)
			}

			got, ok := body["recipients"]
			if ok != tt.wantKey {
				t.Fatalf("key present = %v, want %v", ok, tt.wantKey)
			}

			if ok {
				if !equalStringSlice(got.([]string), tt.wantBody) {
					t.Errorf("got %v, want %v", got, tt.wantBody)
				}
			}
		})
	}
}

func equalStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}
