package provider

import "github.com/hashicorp/terraform-plugin-framework/types"

// ptr returns a pointer to v — for optional API request fields.
func ptr[T any](v T) *T { return &v }

// stringOrNull maps an API string to types.String, treating "" as null.
// Use for optional computed fields the API omits or blanks.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// int64OrNull maps an API *int to types.Int64.
func int64OrNull(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
