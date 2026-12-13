package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &DBInstancesDataSource{}
	_ datasource.DataSourceWithConfigure = &DBInstancesDataSource{}
)

func init() { registerDataSource(NewDBInstancesDataSource) }

// NewDBInstancesDataSource registers data.cloudops_db_instances.
func NewDBInstancesDataSource() datasource.DataSource {
	return &DBInstancesDataSource{}
}

// DBInstancesDataSource lists managed database instances.
type DBInstancesDataSource struct {
	client *client.Client
}

// dbInstanceItemModel is the flat per-instance shape shared by
// data.cloudops_db_instances and data.cloudops_db_instance. The nested
// storage/backup_target specs are only exposed on the resource; their
// scalar mirrors (allocated_storage_gb, storage_type,
// backup_retention_days) are included here.
type dbInstanceItemModel struct {
	ID                         types.String `tfsdk:"id"`
	Name                       types.String `tfsdk:"name"`
	Engine                     types.String `tfsdk:"engine"`
	EngineVersion              types.String `tfsdk:"engine_version"`
	Category                   types.String `tfsdk:"category"`
	Status                     types.String `tfsdk:"status"`
	StatusMessage              types.String `tfsdk:"status_message"`
	InstanceClass              types.String `tfsdk:"instance_class"`
	VCPUs                      types.Int64  `tfsdk:"vcpus"`
	RAMMB                      types.Int64  `tfsdk:"ram_mb"`
	AllocatedStorageGB         types.Int64  `tfsdk:"allocated_storage_gb"`
	StorageType                types.String `tfsdk:"storage_type"`
	HostServerID               types.String `tfsdk:"host_server_id"`
	HostServerName             types.String `tfsdk:"host_server_name"`
	StandbyHostServerID        types.String `tfsdk:"standby_host_server_id"`
	StandbyHostServerName      types.String `tfsdk:"standby_host_server_name"`
	EndpointHost               types.String `tfsdk:"endpoint_host"`
	Port                       types.Int64  `tfsdk:"port"`
	PubliclyAccessible         types.Bool   `tfsdk:"publicly_accessible"`
	NetworkID                  types.String `tfsdk:"network_id"`
	SecurityGroupIDs           types.List   `tfsdk:"security_group_ids"`
	MultiAZ                    types.Bool   `tfsdk:"multi_az"`
	ReplicaCount               types.Int64  `tfsdk:"replica_count"`
	SourceInstanceID           types.String `tfsdk:"source_instance_id"`
	MasterUsername             types.String `tfsdk:"master_username"`
	BackupRetentionDays        types.Int64  `tfsdk:"backup_retention_days"`
	PreferredBackupWindow      types.String `tfsdk:"preferred_backup_window"`
	PreferredMaintenanceWindow types.String `tfsdk:"preferred_maintenance_window"`
	AutoMinorVersionUpgrade    types.Bool   `tfsdk:"auto_minor_version_upgrade"`
	ParameterGroup             types.String `tfsdk:"parameter_group"`
	DatabasesCount             types.Int64  `tfsdk:"databases_count"`
	CreatedAt                  types.String `tfsdk:"created_at"`
	UpdatedAt                  types.String `tfsdk:"updated_at"`
}

// dbInstanceItemFrom flattens an API instance for the data sources.
func dbInstanceItemFrom(ctx context.Context, inst *client.DBInstance) (dbInstanceItemModel, diag.Diagnostics) {
	sgs := inst.SecurityGroupIDs
	if sgs == nil {
		sgs = []string{}
	}
	sgList, diags := types.ListValueFrom(ctx, types.StringType, sgs)
	return dbInstanceItemModel{
		ID:                         types.StringValue(inst.ID),
		Name:                       types.StringValue(inst.Name),
		Engine:                     types.StringValue(inst.Engine),
		EngineVersion:              types.StringValue(inst.EngineVersion),
		Category:                   types.StringValue(inst.Category),
		Status:                     types.StringValue(inst.Status),
		StatusMessage:              dbStringOrNull(inst.StatusMessage),
		InstanceClass:              types.StringValue(inst.InstanceClass),
		VCPUs:                      types.Int64Value(int64(inst.VCPUs)),
		RAMMB:                      types.Int64Value(int64(inst.RAMMB)),
		AllocatedStorageGB:         types.Int64Value(int64(inst.AllocatedStorageGB)),
		StorageType:                types.StringValue(inst.StorageType),
		HostServerID:               dbStringOrNull(inst.HostServerID),
		HostServerName:             dbStringOrNull(inst.HostServerName),
		StandbyHostServerID:        dbStringOrNull(inst.StandbyHostServerID),
		StandbyHostServerName:      dbStringOrNull(inst.StandbyHostServerName),
		EndpointHost:               dbStringOrNull(inst.EndpointHost),
		Port:                       types.Int64Value(int64(inst.Port)),
		PubliclyAccessible:         types.BoolValue(inst.PubliclyAccessible),
		NetworkID:                  dbStringOrNull(inst.NetworkID),
		SecurityGroupIDs:           sgList,
		MultiAZ:                    types.BoolValue(inst.MultiAZ),
		ReplicaCount:               types.Int64Value(int64(inst.ReplicaCount)),
		SourceInstanceID:           dbStringOrNull(inst.SourceInstanceID),
		MasterUsername:             types.StringValue(inst.MasterUsername),
		BackupRetentionDays:        types.Int64Value(int64(inst.BackupRetentionDays)),
		PreferredBackupWindow:      types.StringValue(inst.PreferredBackupWindow),
		PreferredMaintenanceWindow: types.StringValue(inst.PreferredMaintenanceWindow),
		AutoMinorVersionUpgrade:    types.BoolValue(inst.AutoMinorVersionUpgrade),
		ParameterGroup:             types.StringValue(inst.ParameterGroup),
		DatabasesCount:             types.Int64Value(int64(inst.DatabasesCount)),
		CreatedAt:                  types.StringValue(inst.CreatedAt),
		UpdatedAt:                  types.StringValue(inst.UpdatedAt),
	}, diags
}

// dbInstanceItemAttributes is the computed attribute set for one instance,
// shared by both database data sources.
func dbInstanceItemAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                           schema.StringAttribute{Computed: true, MarkdownDescription: "Instance UUID."},
		"name":                         schema.StringAttribute{Computed: true, MarkdownDescription: "Instance name (unique per tenant)."},
		"engine":                       schema.StringAttribute{Computed: true, MarkdownDescription: "Engine (`postgresql`, `mysql`, `mariadb`, `redis`)."},
		"engine_version":               schema.StringAttribute{Computed: true, MarkdownDescription: "Engine version."},
		"category":                     schema.StringAttribute{Computed: true, MarkdownDescription: "Engine category (`relational`, `nosql`, `warehouse`)."},
		"status":                       schema.StringAttribute{Computed: true, MarkdownDescription: "Lifecycle status."},
		"status_message":               schema.StringAttribute{Computed: true, MarkdownDescription: "Status detail message."},
		"instance_class":               schema.StringAttribute{Computed: true, MarkdownDescription: "Named size (`db.small`...`db.xlarge`)."},
		"vcpus":                        schema.Int64Attribute{Computed: true, MarkdownDescription: "vCPUs derived from the class."},
		"ram_mb":                       schema.Int64Attribute{Computed: true, MarkdownDescription: "RAM in MB derived from the class."},
		"allocated_storage_gb":         schema.Int64Attribute{Computed: true, MarkdownDescription: "Allocated storage in GB."},
		"storage_type":                 schema.StringAttribute{Computed: true, MarkdownDescription: "Storage media type."},
		"host_server_id":               schema.StringAttribute{Computed: true, MarkdownDescription: "Placement server id."},
		"host_server_name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Placement server name."},
		"standby_host_server_id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Standby server id (multi-AZ only)."},
		"standby_host_server_name":     schema.StringAttribute{Computed: true, MarkdownDescription: "Standby server name."},
		"endpoint_host":                schema.StringAttribute{Computed: true, MarkdownDescription: "Endpoint host (null while creating)."},
		"port":                         schema.Int64Attribute{Computed: true, MarkdownDescription: "Engine port."},
		"publicly_accessible":          schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the engine binds publicly."},
		"network_id":                   schema.StringAttribute{Computed: true, MarkdownDescription: "Network pointer (decorative today)."},
		"security_group_ids":           schema.ListAttribute{Computed: true, ElementType: types.StringType, MarkdownDescription: "Attached security groups (not yet enforced)."},
		"multi_az":                     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether an HA standby was provisioned."},
		"replica_count":                schema.Int64Attribute{Computed: true, MarkdownDescription: "Replica count."},
		"source_instance_id":           schema.StringAttribute{Computed: true, MarkdownDescription: "Read-replica source (reserved)."},
		"master_username":              schema.StringAttribute{Computed: true, MarkdownDescription: "Master user name."},
		"backup_retention_days":        schema.Int64Attribute{Computed: true, MarkdownDescription: "Backup retention in days."},
		"preferred_backup_window":      schema.StringAttribute{Computed: true, MarkdownDescription: "Backup window."},
		"preferred_maintenance_window": schema.StringAttribute{Computed: true, MarkdownDescription: "Maintenance window."},
		"auto_minor_version_upgrade":   schema.BoolAttribute{Computed: true, MarkdownDescription: "Auto minor version upgrade flag."},
		"parameter_group":              schema.StringAttribute{Computed: true, MarkdownDescription: "Parameter group label."},
		"databases_count":              schema.Int64Attribute{Computed: true, MarkdownDescription: "Number of logical databases."},
		"created_at":                   schema.StringAttribute{Computed: true, MarkdownDescription: "Creation timestamp."},
		"updated_at":                   schema.StringAttribute{Computed: true, MarkdownDescription: "Last update timestamp."},
	}
}

type dbInstancesDataSourceModel struct {
	Category  types.String          `tfsdk:"category"`
	Instances []dbInstanceItemModel `tfsdk:"instances"`
}

func (d *DBInstancesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_db_instances"
}

func (d *DBInstancesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "**Beta** — List all managed database instances in the tenant, optionally " +
			"filtered by engine category. The API is unpaginated: the full set is returned.",
		Attributes: map[string]schema.Attribute{
			"category": schema.StringAttribute{
				MarkdownDescription: "Filter by engine category: `relational`, `nosql`, or `warehouse`. " +
					"The API rejects unknown values with a 400.",
				Optional: true,
			},
			"instances": schema.ListNestedAttribute{
				MarkdownDescription: "Matching database instances.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: dbInstanceItemAttributes(),
				},
			},
		},
	}
}

func (d *DBInstancesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", req.ProviderData))
		return
	}
	d.client = c
}

func (d *DBInstancesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data dbInstancesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	category := data.Category.ValueString()
	instances, err := d.client.ListDBInstances(ctx, category)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list database instances", err.Error())
		return
	}

	data.Instances = []dbInstanceItemModel{}
	for i := range instances {
		// The API already filters server-side; re-filtering here is a no-op
		// belt-and-braces that keeps behavior identical under test fakes.
		if category != "" && instances[i].Category != category {
			continue
		}
		item, diags := dbInstanceItemFrom(ctx, &instances[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Instances = append(data.Instances, item)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
