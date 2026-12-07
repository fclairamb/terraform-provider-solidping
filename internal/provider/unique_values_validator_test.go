package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func sectionResourcesListValue(t *testing.T, elements ...types.Object) types.List {
	t.Helper()

	attrType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"check_uid":       types.StringType,
			"check_group_uid": types.StringType,
			"public_name":     types.StringType,
			"explanation":     types.StringType,
		},
	}

	values := make([]attr.Value, len(elements))
	for i, e := range elements {
		values[i] = e
	}

	list, diags := types.ListValue(attrType, values)
	if diags.HasError() {
		t.Fatalf("unexpected error building list value: %v", diags)
	}
	return list
}

func sectionResourceElement(checkUID, checkGroupUID, publicName types.String) types.Object {
	return types.ObjectValueMust(
		map[string]attr.Type{
			"check_uid":       types.StringType,
			"check_group_uid": types.StringType,
			"public_name":     types.StringType,
			"explanation":     types.StringType,
		},
		map[string]attr.Value{
			"check_uid":       checkUID,
			"check_group_uid": checkGroupUID,
			"public_name":     publicName,
			"explanation":     types.StringNull(),
		},
	)
}

func runUniqueValuesValidator(t *testing.T, list types.List) *validator.ListResponse {
	t.Helper()

	resp := &validator.ListResponse{}
	uniqueKnownValues().ValidateList(t.Context(), validator.ListRequest{
		Path:        path.Root("resources"),
		ConfigValue: list,
	}, resp)
	return resp
}

// TestUniqueValuesValidatorUnknownUIDSkipped: regression test for the
// false-positive "Duplicate List Value" on a first apply, where the two
// elements differ only by a not-yet-known uid.
func TestUniqueValuesValidatorUnknownUIDSkipped(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringUnknown(), types.StringNull(), types.StringNull()),
		sectionResourceElement(types.StringNull(), types.StringUnknown(), types.StringNull()),
	)

	resp := runUniqueValuesValidator(t, list)
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no error for elements differing only by an unknown uid: %v", resp.Diagnostics)
	}
}

// TestUniqueValuesValidatorUnknownGroupUIDs mirrors the reported user config:
// two curated components pointing at check groups created in the same apply, so
// only `check_group_uid` is unknown.
func TestUniqueValuesValidatorUnknownGroupUIDs(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringNull(), types.StringUnknown(), types.StringNull()),
		sectionResourceElement(types.StringNull(), types.StringUnknown(), types.StringNull()),
	)

	resp := runUniqueValuesValidator(t, list)
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no error for two `check_group_uid = <resource>.id` entries: %v", resp.Diagnostics)
	}
}

func TestUniqueValuesValidatorFullyKnownDuplicate(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringNull()),
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringNull()),
	)

	resp := runUniqueValuesValidator(t, list)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error for two identical fully-known elements")
	}
}

func TestUniqueValuesValidatorFullyKnownDifferent(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringNull(), types.StringValue("cg1"), types.StringNull()),
		sectionResourceElement(types.StringNull(), types.StringValue("cg2"), types.StringNull()),
	)

	resp := runUniqueValuesValidator(t, list)
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no error for distinct fully-known elements: %v", resp.Diagnostics)
	}
}

func TestUniqueValuesValidatorKnownPlusUnknown(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringNull()),
		sectionResourceElement(types.StringValue("chk1"), types.StringUnknown(), types.StringNull()),
	)

	resp := runUniqueValuesValidator(t, list)
	if resp.Diagnostics.HasError() {
		t.Fatalf("expected no error when one element contains an unknown: %v", resp.Diagnostics)
	}
}

// TestUniqueValuesValidatorRealDuplicateCaught proves genuine duplicates are
// still detected once the values are known: two elements share the uid but
// differ in public_name (not duplicates), and a third matches the first fully
// (exactly one error expected).
func TestUniqueValuesValidatorRealDuplicateCaught(t *testing.T) {
	list := sectionResourcesListValue(t,
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringValue("db")),
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringValue("cache")),
		sectionResourceElement(types.StringValue("chk1"), types.StringNull(), types.StringValue("db")),
	)

	resp := runUniqueValuesValidator(t, list)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected exactly one error for the fully-identical duplicate pair")
	}
	if len(resp.Diagnostics.Errors()) != 1 {
		t.Fatalf("expected exactly 1 error, got %d: %v", len(resp.Diagnostics.Errors()), resp.Diagnostics)
	}
}

// TestHasUnknownValueNested covers the recursion into nested collections and
// objects (types.ObjectValue/types.MapValueMust containing unknowns).
func TestHasUnknownValueNested(t *testing.T) {
	mapWithUnknown := types.MapValueMust(types.StringType, map[string]attr.Value{"k": types.StringUnknown()})
	if !hasUnknownValue(mapWithUnknown) {
		t.Error("map containing an unknown should report hasUnknownValue")
	}

	knownMap := types.MapValueMust(types.StringType, map[string]attr.Value{"k": types.StringValue("a")})
	if hasUnknownValue(knownMap) {
		t.Error("fully known map should not report hasUnknownValue")
	}

	inner := types.ObjectValueMust(
		map[string]attr.Type{"uid": types.StringType},
		map[string]attr.Value{"uid": types.StringUnknown()},
	)
	outer := types.ObjectValueMust(
		map[string]attr.Type{"nested": types.ObjectType{
			AttrTypes: map[string]attr.Type{"uid": types.StringType},
		}},
		map[string]attr.Value{"nested": inner},
	)
	if !hasUnknownValue(outer) {
		t.Error("object containing an unknown in a nested object should report hasUnknownValue")
	}
}
