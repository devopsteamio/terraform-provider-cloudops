package provider

import (
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// lbBootstrapName names the throwaway listener+pool the provider creates
// inline with a new load balancer (the API mandates >=1 of each at create)
// and deletes again once provisioning settles. See load_balancer_resource.go.
const lbBootstrapName = "tf-bootstrap"

// lbClientFrom extracts the configured API client in Configure() hooks.
func lbClientFrom(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}
	c, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", providerData))
		return nil
	}
	return c
}

// lbSplitImportID parses composite import ids like "lb_id:listener_id".
// layout documents the expected form, e.g. "<lb_id>:<listener_id>".
func lbSplitImportID(id, layout string, parts int) ([]string, error) {
	got := strings.Split(id, ":")
	if len(got) != parts {
		return nil, fmt.Errorf("expected import id in the form %s, got %q", layout, id)
	}
	for _, p := range got {
		if p == "" {
			return nil, fmt.Errorf("expected import id in the form %s, got %q (empty segment)", layout, id)
		}
	}
	return got, nil
}

// lbIntPtr converts a Terraform Int64 to the API's optional *int
// (nil when null/unknown, i.e. omitted from the request).
func lbIntPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

// lbStrPtr converts a Terraform String to an optional *string.
func lbStrPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// lbStringPtrOrNull maps an API nullable string into state ("" and nil both
// become null).
func lbStringPtrOrNull(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return stringOrNull(*v)
}

// lbTimeout resolves a "<op>_timeout_minutes" attribute, falling back to def.
func lbTimeout(v types.Int64, def time.Duration) time.Duration {
	if v.IsNull() || v.IsUnknown() || v.ValueInt64() <= 0 {
		return def
	}
	return time.Duration(v.ValueInt64()) * time.Minute
}

// lbNullable is the subset of types.String/types.Int64 lbCheckUnset needs.
type lbNullable interface{ IsNull() bool }

// lbCheckUnset flags removal of an attribute the API cannot clear: partial
// updates skip null fields server-side, so "unset" would silently keep the
// old value and Terraform would report an inconsistent result.
func lbCheckUnset(diags *diag.Diagnostics, resourceType, attr string, state, plan lbNullable) {
	if plan.IsNull() && !state.IsNull() {
		diags.AddError(
			fmt.Sprintf("Cannot unset %s", attr),
			fmt.Sprintf("The Cloud-Ops API cannot clear %s.%s back to null — partial updates "+
				"skip null fields, so the previous value would silently persist. Set an explicit "+
				"value instead, or replace the resource (terraform apply -replace=...).",
				resourceType, attr),
		)
	}
}
