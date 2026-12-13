package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Family-scoped helpers for the block-storage resources/data sources.
// Prefixed blockstore* to avoid symbol collisions with other resource
// families (per repo convention: generic helpers live in helpers.go only).

// blockstoreGiB is one binary gigabyte — the unit the volume API uses for
// size_gb inputs (size_bytes = size_gb * 2^30, always integral).
const blockstoreGiB int64 = 1024 * 1024 * 1024

// blockstoreOptString maps an API nullable string to types.String. nil and ""
// both map to null (the API never distinguishes them meaningfully).
func blockstoreOptString(p *string) types.String {
	if p == nil || *p == "" {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// blockstoreOptInt64 maps an API nullable int to types.Int64.
func blockstoreOptInt64(p *int64) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*p)
}

// blockstoreTagsToTF maps API tags to a types.Map of strings; empty/absent
// maps become null so an unset config stays clean.
func blockstoreTagsToTF(m map[string]string) types.Map {
	if len(m) == 0 {
		return types.MapNull(types.StringType)
	}
	vals := make(map[string]attr.Value, len(m))
	for k, v := range m {
		vals[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, vals)
}

// blockstoreTFToTags extracts a plain string map from a types.Map (nil when
// null/unknown).
func blockstoreTFToTags(ctx context.Context, m types.Map) (map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if m.IsNull() || m.IsUnknown() {
		return nil, diags
	}
	out := map[string]string{}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out, diags
}

// blockstoreTimeout resolves a "<operation>_timeout_minutes" attribute to a
// duration, falling back to def when unset.
func blockstoreTimeout(v types.Int64, def time.Duration) time.Duration {
	if !v.IsNull() && !v.IsUnknown() && v.ValueInt64() > 0 {
		return time.Duration(v.ValueInt64()) * time.Minute
	}
	return def
}

// blockstoreSplitImportID parses a composite "a:b" import id.
func blockstoreSplitImportID(id, wantShape string) (string, string, error) {
	parts := strings.SplitN(id, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("expected import id in the form %q, got %q", wantShape, id)
	}
	return parts[0], parts[1], nil
}
