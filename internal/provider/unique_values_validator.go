package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// uniqueValuesValidator is a replacement for listvalidator.UniqueValues() that
// only compares fully-known elements. Upstream UniqueValues() cannot be used on
// lists of nested objects whose attributes may be unknown at plan time: the
// framework's basetypes values consider any two non-known values Equal (e.g.
// StringValue.Equal returns true when both sides are not attr.ValueStateKnown),
// so two elements that differ only by a not-yet-known uid (such as
// `check_group_uid = solidping_check_group.network.id` on a first apply) are
// reported as false-positive duplicates, blocking validate, plan and apply.
//
// A genuine duplicate that is only detectable once the values become known is
// still caught, because resource validation runs again with known values
// during apply.
type uniqueValuesValidator struct{}

var _ validator.List = uniqueValuesValidator{}

func uniqueKnownValues() uniqueValuesValidator {
	return uniqueValuesValidator{}
}

func (v uniqueValuesValidator) Description(_ context.Context) string {
	return "all values must be unique"
}

func (v uniqueValuesValidator) MarkdownDescription(_ context.Context) string {
	return "all values must be unique"
}

func (v uniqueValuesValidator) ValidateList(
	_ context.Context, req validator.ListRequest, resp *validator.ListResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	elements := req.ConfigValue.Elements()

	for i := 0; i < len(elements); i++ {
		if hasUnknownValue(elements[i]) {
			continue
		}
		for j := i + 1; j < len(elements); j++ {
			if hasUnknownValue(elements[j]) || !elements[j].Equal(elements[i]) {
				continue
			}
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Duplicate List Value",
				fmt.Sprintf("This attribute contains duplicate values of: %s", elements[j]),
			)
		}
	}
}

// hasUnknownValue recursively reports whether v contains an unknown value
// anywhere: in object attributes, in list/set/tuple/map elements, or in v
// itself. Unexpected types are treated as known (no panic).
func hasUnknownValue(v attr.Value) bool {
	if v == nil || v.IsUnknown() {
		return v != nil
	}

	switch typed := v.(type) {
	case basetypes.ObjectValue:
		for _, a := range typed.Attributes() {
			if hasUnknownValue(a) {
				return true
			}
		}
	case basetypes.ListValue:
		for _, e := range typed.Elements() {
			if hasUnknownValue(e) {
				return true
			}
		}
	case basetypes.SetValue:
		for _, e := range typed.Elements() {
			if hasUnknownValue(e) {
				return true
			}
		}
	case basetypes.TupleValue:
		for _, e := range typed.Elements() {
			if hasUnknownValue(e) {
				return true
			}
		}
	case basetypes.MapValue:
		for _, e := range typed.Elements() {
			if hasUnknownValue(e) {
				return true
			}
		}
	}

	return false
}
