package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Helpers shared by the security & firewall family (secfw prefix to avoid
// symbol clashes with other resource families).

// secfwStringPtrOrNull maps an optional API string to types.String. Both nil
// and "" become null — "" is what the API stores when a field is cleared
// (partial updates skip explicit nulls, so "" is the clear sentinel).
func secfwStringPtrOrNull(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// secfwOptionalString maps a possibly-null plan value to an optional (omitted
// when nil) request field.
func secfwOptionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// secfwClearableString renders a plan value for update bodies where the API
// skips nulls: null becomes "" (accepted as "clear"), else the value itself.
func secfwClearableString(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// secfwReplaceIfCleared forces replacement when a configured value is removed
// from config. The API skips nulls on partial updates (and rejects "" for
// these fields), so clearing in place is impossible.
func secfwReplaceIfCleared() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.PlanValue.IsNull() && !req.StateValue.IsNull() {
				resp.RequiresReplace = true
			}
		},
		"Removing this attribute forces a new resource (the API cannot unset it in place).",
		"Removing this attribute forces a new resource (the API cannot unset it in place).",
	)
}

// secfwSplitID parses a composite "a:b" id and validates its shape.
func secfwSplitID(id string, want int, format string) ([]string, error) {
	parts := strings.Split(id, ":")
	if len(parts) != want {
		return nil, fmt.Errorf("invalid id %q: expected %q", id, format)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("invalid id %q: expected %q", id, format)
		}
	}
	return parts, nil
}
