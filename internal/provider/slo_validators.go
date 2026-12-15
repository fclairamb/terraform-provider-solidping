package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// targetPctValidator validates an availability target: 0 is excluded (an SLO
// that is always failing is meaningless) and 100 is allowed.
type targetPctValidator struct{}

var _ validator.Float64 = targetPctValidator{}

func (v targetPctValidator) Description(_ context.Context) string {
	return "must be greater than 0 and at most 100"
}

func (v targetPctValidator) MarkdownDescription(_ context.Context) string {
	return "must be greater than 0 and at most 100"
}

func (v targetPctValidator) ValidateFloat64(
	_ context.Context, req validator.Float64Request, resp *validator.Float64Response,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueFloat64()

	if value <= 0 || value > 100 {
		resp.Diagnostics.AddAttributeError(
			req.Path, "Invalid availability target",
			fmt.Sprintf("`%s` must be greater than 0 and at most 100, got %v.", req.Path, value))
	}
}

// alertPolicyKindDuplicateValidator rejects two `alert_policy` entries tuning
// the same built-in policy kind. Only fully-known entries are compared (see
// uniqueValuesValidator for why).
type alertPolicyKindDuplicateValidator struct{}

var _ validator.Set = alertPolicyKindDuplicateValidator{}

func (v alertPolicyKindDuplicateValidator) Description(_ context.Context) string {
	return "each alert policy kind (fast, slow) must appear at most once"
}

func (v alertPolicyKindDuplicateValidator) MarkdownDescription(_ context.Context) string {
	return "each alert policy kind (fast, slow) must appear at most once"
}

func (v alertPolicyKindDuplicateValidator) ValidateSet(
	_ context.Context, req validator.SetRequest, resp *validator.SetResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var elements []alertPolicyElement

	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(context.Background(), &elements, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	seen := map[string]types.String{}

	for _, e := range elements {
		if e.Kind.IsNull() || e.Kind.IsUnknown() {
			continue
		}

		kind := e.Kind.ValueString()

		if prior, dup := seen[kind]; dup {
			resp.Diagnostics.AddAttributeError(
				req.Path, "Duplicate alert policy",
				fmt.Sprintf("Two `alert_policy` entries tune the same `%s` policy (one with kind = %q, another "+
					"with kind = %q): each kind may appear at most once.", kind, prior.ValueString(), kind))

			continue
		}

		seen[kind] = e.Kind
	}
}
