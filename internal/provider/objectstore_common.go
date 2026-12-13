package provider

// Shared helpers for the objectstore resource family
// (cloudops_object_store, cloudops_object_bucket, cloudops_object_store_credential,
// cloudops_bucket_replication, cloudops_snapshot_policy).
// All symbols are prefixed "objectstore" to avoid collisions with other families.

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// objectstoreStrPtrOrNull maps an API *string to types.String ("" and nil
// both become null, matching the clear-with-empty-string update convention).
func objectstoreStrPtrOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return stringOrNull(*v)
}

// objectstoreInt64PtrOrNull maps an API *int64 to types.Int64.
func objectstoreInt64PtrOrNull(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}

// objectstoreSameInstant reports whether two RFC3339 timestamps denote the
// same instant (the API may echo a different UTC offset spelling than the
// one configured).
func objectstoreSameInstant(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339, a)
	tb, errB := time.Parse(time.RFC3339, b)
	if errA != nil || errB != nil {
		return a == b
	}
	return ta.Equal(tb)
}

// objectstoreJSONArrayEqual reports whether two JSON documents are
// semantically equal (ignoring key order and whitespace).
func objectstoreJSONArrayEqual(a string, b any) bool {
	var av any
	if err := json.Unmarshal([]byte(a), &av); err != nil {
		return false
	}
	// Round-trip b through JSON so numbers compare as float64 on both sides.
	bb, err := json.Marshal(b)
	if err != nil {
		return false
	}
	var bv any
	if err := json.Unmarshal(bb, &bv); err != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}

// objectstoreImportSplit parses a composite "parent:child" import id.
func objectstoreImportSplit(importID, spec string, resp *resource.ImportStateResponse, parentAttr string) (parent, child string, ok bool) {
	parts := strings.SplitN(importID, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Invalid import id",
			fmt.Sprintf("expected %q, got %q", spec, importID))
		return "", "", false
	}
	return parts[0], parts[1], true
}

// objectstoreSetImportIDs stores a composite import id's two halves.
func objectstoreSetImportIDs(ctx context.Context, resp *resource.ImportStateResponse, parentAttr, parent, child string) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(parentAttr), parent)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), child)...)
}

// objectstoreJSONArrayValidator validates that a string attribute holds a
// JSON array of objects (used for free-form bucket lifecycle rules).
type objectstoreJSONArrayValidator struct{}

func (objectstoreJSONArrayValidator) Description(context.Context) string {
	return "must be a JSON array of objects"
}

func (v objectstoreJSONArrayValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (objectstoreJSONArrayValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var rules []map[string]any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &rules); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON array",
			fmt.Sprintf("value must be a JSON array of objects (e.g. produced with jsonencode([...])): %s", err))
	}
}
