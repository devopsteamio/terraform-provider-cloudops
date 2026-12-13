package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources and data sources self-register from init() in their own files
// (registerResource/registerDataSource), so resource families can be added
// without touching a shared list. Registration order doesn't matter —
// Terraform addresses types by name.
var (
	resourceConstructors   []func() resource.Resource
	dataSourceConstructors []func() datasource.DataSource
)

func registerResource(f func() resource.Resource) {
	resourceConstructors = append(resourceConstructors, f)
}

func registerDataSource(f func() datasource.DataSource) {
	dataSourceConstructors = append(dataSourceConstructors, f)
}
