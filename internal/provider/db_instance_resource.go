package provider

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &DBInstanceResource{}
	_ resource.ResourceWithConfigure      = &DBInstanceResource{}
	_ resource.ResourceWithImportState    = &DBInstanceResource{}
	_ resource.ResourceWithValidateConfig = &DBInstanceResource{}
)

func init() { registerResource(NewDBInstanceResource) }

// dbInstanceDefaultCreateTimeout bounds the wait for provisioning. The backend
// itself caps its AWX poll at ~30 minutes, so 45 covers queueing slack.
const dbInstanceDefaultCreateTimeout = 45 * time.Minute

// NewDBInstanceResource registers cloudops_db_instance.
func NewDBInstanceResource() resource.Resource {
	return &DBInstanceResource{}
}

// DBInstanceResource manages a managed database instance (RDS-style).
type DBInstanceResource struct {
	client *client.Client
}

type dbInstanceStorageModel struct {
	Preset        types.String `tfsdk:"preset"`
	Backend       types.String `tfsdk:"backend"`
	SizeGB        types.Int64  `tfsdk:"size_gb"`
	StorageType   types.String `tfsdk:"storage_type"`
	PoolID        types.String `tfsdk:"pool_id"`
	StorageHostID types.String `tfsdk:"storage_host_id"`
	DataDir       types.String `tfsdk:"data_dir"`
}

type dbInstanceBackupTargetModel struct {
	Kind          types.String `tfsdk:"kind"`
	ObjectStoreID types.String `tfsdk:"object_store_id"`
	EndpointURL   types.String `tfsdk:"endpoint_url"`
	Bucket        types.String `tfsdk:"bucket"`
	LocalPath     types.String `tfsdk:"local_path"`
	RetentionDays types.Int64  `tfsdk:"retention_days"`
	Region        types.String `tfsdk:"region"`
	PathStyle     types.Bool   `tfsdk:"path_style"`
}

var dbBackupTargetAttrTypes = map[string]attr.Type{
	"kind":            types.StringType,
	"object_store_id": types.StringType,
	"endpoint_url":    types.StringType,
	"bucket":          types.StringType,
	"local_path":      types.StringType,
	"retention_days":  types.Int64Type,
	"region":          types.StringType,
	"path_style":      types.BoolType,
}

type dbInstanceResourceModel struct {
	ID                         types.String                 `tfsdk:"id"`
	Name                       types.String                 `tfsdk:"name"`
	Engine                     types.String                 `tfsdk:"engine"`
	EngineVersion              types.String                 `tfsdk:"engine_version"`
	InstanceClass              types.String                 `tfsdk:"instance_class"`
	Storage                    *dbInstanceStorageModel      `tfsdk:"storage"`
	BackupTarget               *dbInstanceBackupTargetModel `tfsdk:"backup_target"`
	HostServerID               types.String                 `tfsdk:"host_server_id"`
	StandbyHostServerID        types.String                 `tfsdk:"standby_host_server_id"`
	NetworkID                  types.String                 `tfsdk:"network_id"`
	SecurityGroupIDs           types.List                   `tfsdk:"security_group_ids"`
	PubliclyAccessible         types.Bool                   `tfsdk:"publicly_accessible"`
	MultiAZ                    types.Bool                   `tfsdk:"multi_az"`
	MasterUsername             types.String                 `tfsdk:"master_username"`
	MasterPassword             types.String                 `tfsdk:"master_password"`
	InitialDatabase            types.String                 `tfsdk:"initial_database"`
	PreferredMaintenanceWindow types.String                 `tfsdk:"preferred_maintenance_window"`
	PreferredBackupWindow      types.String                 `tfsdk:"preferred_backup_window"`
	AutoMinorVersionUpgrade    types.Bool                   `tfsdk:"auto_minor_version_upgrade"`
	ParameterGroup             types.String                 `tfsdk:"parameter_group"`
	CreateTimeoutMinutes       types.Int64                  `tfsdk:"create_timeout_minutes"`

	// The key to an outside S3 bucket: write-only, never in plan or state.
	BackupAccessKeyIDWO        types.String `tfsdk:"backup_access_key_id_wo"`
	BackupSecretAccessKeyWO    types.String `tfsdk:"backup_secret_access_key_wo"`
	BackupSessionTokenWO       types.String `tfsdk:"backup_session_token_wo"`
	BackupCredentialsWOVersion types.Int64  `tfsdk:"backup_credentials_wo_version"`
	BackupCredentialsSet       types.Bool   `tfsdk:"backup_credentials_set"`

	TenantID              types.String `tfsdk:"tenant_id"`
	Category              types.String `tfsdk:"category"`
	Status                types.String `tfsdk:"status"`
	StatusMessage         types.String `tfsdk:"status_message"`
	VCPUs                 types.Int64  `tfsdk:"vcpus"`
	RAMMB                 types.Int64  `tfsdk:"ram_mb"`
	AllocatedStorageGB    types.Int64  `tfsdk:"allocated_storage_gb"`
	StorageType           types.String `tfsdk:"storage_type"`
	HostServerName        types.String `tfsdk:"host_server_name"`
	StandbyHostServerName types.String `tfsdk:"standby_host_server_name"`
	EndpointHost          types.String `tfsdk:"endpoint_host"`
	Port                  types.Int64  `tfsdk:"port"`
	ReplicaCount          types.Int64  `tfsdk:"replica_count"`
	SourceInstanceID      types.String `tfsdk:"source_instance_id"`
	BackupRetentionDays   types.Int64  `tfsdk:"backup_retention_days"`
	DatabasesCount        types.Int64  `tfsdk:"databases_count"`
	CreatedAt             types.String `tfsdk:"created_at"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
}

func (r *DBInstanceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_db_instance"
}

func (r *DBInstanceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "**Beta** — A managed database instance (PostgreSQL, MySQL, MariaDB, or " +
			"Redis-compatible Valkey) provisioned on a tenant server. Creation is asynchronous: the " +
			"provider polls until the instance reaches `available` (or `failed`). Most attributes are " +
			"immutable and force replacement; only `instance_class`, `storage.size_gb` (grow-only), " +
			"`backup_target.retention_days`, the maintenance/backup windows, `auto_minor_version_upgrade`, " +
			"and `parameter_group` update in place — and updates are metadata-only today (no live engine " +
			"resize). Destroying the instance destroys its data (final snapshots are not supported yet).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Instance identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Instance name — 1-63 chars, `^[a-zA-Z][a-zA-Z0-9_-]*$`, unique per " +
					"tenant. Changing it forces replacement (no rename path).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"engine": schema.StringAttribute{
				MarkdownDescription: "Database engine: `postgresql`, `mysql`, `mariadb`, or `redis` " +
					"(`redis` actually runs Valkey, a license-safe drop-in). Forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"engine_version": schema.StringAttribute{
				MarkdownDescription: "Engine version (postgresql: 16/15/14/13, mysql: 8.0/5.7, " +
					"mariadb: 11.4/11.2/10.11, redis: 7.2/7.0). Defaults to the newest. Forces " +
					"replacement when changed.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"instance_class": schema.StringAttribute{
				MarkdownDescription: "Named size: `db.small` (2/4GB), `db.medium` (4/8GB), `db.large` " +
					"(8/16GB), `db.xlarge` (16/32GB). Updatable in place, but the change is metadata-only " +
					"today — no live resize happens on the host.",
				Required: true,
			},
			"storage": schema.SingleNestedAttribute{
				MarkdownDescription: "Data volume spec. Everything except `size_gb` forces replacement.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"size_gb": schema.Int64Attribute{
						MarkdownDescription: "Volume size in GB (1-65536). Grow-only: shrinking is " +
							"rejected by the API. Growing updates in place (metadata-only, no live " +
							"volume resize yet).",
						Required: true,
					},
					"preset": schema.StringAttribute{
						MarkdownDescription: "Storage preset: `standard`, `reliable`, `portable`, or " +
							"`advanced`. Defaults to `standard`. Forces replacement.",
						Optional:      true,
						Computed:      true,
						Default:       stringdefault.StaticString("standard"),
						PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"backend": schema.StringAttribute{
						MarkdownDescription: "Storage backend: `local`, `zfs`, or `iscsi`. Defaults to " +
							"`local`. `zfs`/`iscsi` require `pool_id` (unless preset is `advanced`); " +
							"`iscsi` also requires `storage_host_id`. Forces replacement.",
						Optional:      true,
						Computed:      true,
						Default:       stringdefault.StaticString("local"),
						PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"storage_type": schema.StringAttribute{
						MarkdownDescription: "Media type: `ssd`, `nvme`, or `hdd`. Defaults to `ssd`. " +
							"Forces replacement.",
						Optional:      true,
						Computed:      true,
						Default:       stringdefault.StaticString("ssd"),
						PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"pool_id": schema.StringAttribute{
						MarkdownDescription: "Storage pool for `zfs`/`iscsi` backends. Forces replacement.",
						Optional:            true,
						PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"storage_host_id": schema.StringAttribute{
						MarkdownDescription: "Storage host for the `iscsi` backend. Forces replacement.",
						Optional:            true,
						PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
					"data_dir": schema.StringAttribute{
						MarkdownDescription: "Engine data directory on the host. Server default is " +
							"`/var/lib/cloudops/db/{name}` (applied at provision time, not reflected " +
							"here). Only honoured by PostgreSQL and Valkey. Forces replacement.",
						Optional:      true,
						PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
					},
				},
			},
			"backup_target": schema.SingleNestedAttribute{
				MarkdownDescription: "Backup destination: one of your object stores (`kind = \"s3\"` + `object_store_id`), " +
					"your own S3 bucket outside CloudOps (`kind = \"s3\"` + `endpoint_url` + `bucket`, with its key in " +
					"`backup_access_key_id_wo` / `backup_secret_access_key_wo`), " +
					"or a folder on the database server (`kind = \"local\"`). Defaults to `{kind = \"none\"}`. " +
					"Updatable in place: existing backups stay where they were written; only new backups go to " +
					"the new destination.",
				Optional: true,
				Computed: true,
				Default: objectdefault.StaticValue(types.ObjectValueMust(dbBackupTargetAttrTypes, map[string]attr.Value{
					"kind":            types.StringValue("none"),
					"object_store_id": types.StringNull(),
					"endpoint_url":    types.StringNull(),
					"bucket":          types.StringNull(),
					"local_path":      types.StringNull(),
					"retention_days":  types.Int64Value(7),
					"region":          types.StringNull(),
					"path_style":      types.BoolValue(false),
				})),
				Attributes: map[string]schema.Attribute{
					"kind": schema.StringAttribute{
						MarkdownDescription: "Backup kind: `none`, `local`, or `s3`. Defaults to `none`. " +
							"`s3` needs `object_store_id` (one of your object stores) or `endpoint_url` + `bucket` " +
							"(your own bucket outside CloudOps). Updatable in place.",
						Optional: true,
						Computed: true,
						Default:  stringdefault.StaticString("none"),
					},
					"object_store_id": schema.StringAttribute{
						MarkdownDescription: "Platform object store to back up into (for `kind = \"s3\"`). CloudOps creates a " +
							"bucket and a key scoped to it. Updatable in place.",
						Optional: true,
					},
					"endpoint_url": schema.StringAttribute{
						MarkdownDescription: "Your own S3 bucket's endpoint, outside CloudOps (for `kind = \"s3\"` without " +
							"`object_store_id`): `https://host`, port 443 only — e.g. `https://s3.eu-west-1.amazonaws.com`. " +
							"The key goes in `backup_access_key_id_wo` / `backup_secret_access_key_wo`; CloudOps checks it " +
							"(writes, reads and deletes one test object) before saving. Updatable in place.",
						Optional: true,
					},
					"region": schema.StringAttribute{
						MarkdownDescription: "Outside bucket only: its region. Default: taken from AWS, Wasabi and Backblaze " +
							"endpoint names, otherwise `us-east-1`.",
						Optional: true,
					},
					"path_style": schema.BoolAttribute{
						MarkdownDescription: "Outside bucket only: path-style addressing (`endpoint/bucket/key`), which " +
							"MinIO, Ceph and most self-hosted stores need. Defaults to `false`.",
						Optional: true,
						Computed: true,
						Default:  booldefault.StaticBool(false),
					},
					"bucket": schema.StringAttribute{
						MarkdownDescription: "S3 bucket name (for `kind = \"s3\"`). Optional: by default CloudOps creates one for " +
							"the database.",
						Optional: true,
					},
					"local_path": schema.StringAttribute{
						MarkdownDescription: "Folder on the database server for `kind = \"local\"` backups (default " +
							"`/var/backups/cloudops-db`). Updatable in place.",
						Optional: true,
					},
					"retention_days": schema.Int64Attribute{
						MarkdownDescription: "Backup retention in days (0-3650). Defaults to `7`. " +
							"Updatable in place.",
						Optional: true,
						Computed: true,
						Default:  int64default.StaticInt64(7),
					},
				},
			},
			"host_server_id": schema.StringAttribute{
				MarkdownDescription: "Server (bare metal or VM) to place the engine on. Omit for " +
					"auto-placement — the chosen server id is persisted back into this attribute. " +
					"Must be a fully `managed` server. Forces replacement when changed.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"standby_host_server_id": schema.StringAttribute{
				MarkdownDescription: "Placement for the HA standby. Only meaningful with `multi_az = true` " +
					"(required by this provider; the API would silently drop it otherwise). Must differ " +
					"from `host_server_id`. Forces replacement.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"network_id": schema.StringAttribute{
				MarkdownDescription: "Network pointer. Currently decorative server-side (not validated " +
					"or enforced). Forces replacement.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"security_group_ids": schema.ListAttribute{
				MarkdownDescription: "Security groups for the instance. Validated to exist, but **not yet " +
					"enforced** on the placement host's firewall (documented server-side follow-up). " +
					"Forces replacement.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				Default:       listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})),
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"publicly_accessible": schema.BoolAttribute{
				MarkdownDescription: "Bind the engine to `0.0.0.0` instead of localhost at provision " +
					"time. Defaults to `false`. Forces replacement.",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"multi_az": schema.BoolAttribute{
				MarkdownDescription: "Provision a streaming hot standby (async replica, no auto-failover). " +
					"PostgreSQL only. Defaults to `false`. Forces replacement.",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"master_username": schema.StringAttribute{
				MarkdownDescription: "Master user name — 1-63 chars, `^[a-zA-Z_][a-zA-Z0-9_]*$`. " +
					"Forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"master_password": schema.StringAttribute{
				MarkdownDescription: "Master password — 8-256 chars; quotes, backticks, backslashes, and " +
					"control characters are rejected. **Create-only**: the API has no rotation endpoint, " +
					"so changing it forces replacement. Never returned by the API — after `terraform " +
					"import` the next plan will want to replace the instance unless you add " +
					"`lifecycle { ignore_changes = [master_password] }`.",
				Required:  true,
				Sensitive: true,
				// Enforce the API's rules at plan time: a 422 from the server
				// would echo the submitted password back in the error detail.
				Validators: []validator.String{
					stringvalidator.LengthBetween(8, 256),
					stringvalidator.RegexMatches(
						regexp.MustCompile("^[^\"'`\\\\[:cntrl:]]+$"),
						"must not contain quotes, backticks, backslashes, or control characters",
					),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"initial_database": schema.StringAttribute{
				MarkdownDescription: "Logical database created at provision time (SQL engines only; " +
					"silently skipped for `redis`). Not returned by the API, so it is empty after " +
					"import. Forces replacement.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"preferred_maintenance_window": schema.StringAttribute{
				MarkdownDescription: "Maintenance window (free text, e.g. `sun:05:00-sun:06:00` — the " +
					"default). Updatable in place; not acted on by anything server-side yet.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("sun:05:00-sun:06:00"),
			},
			"preferred_backup_window": schema.StringAttribute{
				MarkdownDescription: "Backup window (free text). Server default `03:00-04:00`. The API " +
					"only accepts this on modify, so a non-default value set at create is applied by a " +
					"follow-up PATCH after provisioning completes.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("03:00-04:00"),
			},
			"auto_minor_version_upgrade": schema.BoolAttribute{
				MarkdownDescription: "Defaults to `true`. Updatable in place; not acted on by anything " +
					"server-side yet.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"parameter_group": schema.StringAttribute{
				MarkdownDescription: "Parameter group label. Server-set to `default.{engine}{version}` on " +
					"create; free text (no parameter-group entity exists yet). A custom value set at " +
					"create is applied by a follow-up PATCH after provisioning. Updatable in place.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "Minutes to wait for the instance to become `available` after " +
					"create. Defaults to `45` (the backend caps its own provisioning poll at ~30).",
				Optional: true,
			},
			// Write-only (Terraform >= 1.11): never stored in the plan or the state.
			// Top-level because a Computed nested attribute (backup_target) may not
			// contain write-only attributes.
			"backup_access_key_id_wo": schema.StringAttribute{
				MarkdownDescription: "**Write-only.** Access key ID of your own S3 bucket (`backup_target.endpoint_url`). " +
					"Never stored in state and never returned by the API (it is sealed server-side). Sent on create, " +
					"when the bucket or endpoint changes, and when `backup_credentials_wo_version` changes.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
			},
			"backup_secret_access_key_wo": schema.StringAttribute{
				MarkdownDescription: "**Write-only.** Secret access key for `backup_access_key_id_wo`.",
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
			},
			"backup_session_token_wo": schema.StringAttribute{
				MarkdownDescription: "**Write-only.** Session token, for temporary credentials only — backups fail " +
					"once it expires.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
			},
			"backup_credentials_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Change this (e.g. increment it) to send the write-only key again — to rotate " +
					"it. Terraform cannot see a write-only value change by itself.",
				Optional: true,
			},
			"backup_credentials_set": schema.BoolAttribute{
				MarkdownDescription: "Whether the API holds a key for the outside S3 bucket. Backups to it are refused " +
					"until it does.",
				Computed: true,
			},

			// Computed / read-only.
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"category": schema.StringAttribute{
				MarkdownDescription: "Engine category derived from `engine`: `relational`, `nosql`, or `warehouse`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `creating`, `available`, `failed`, `stopping`, `stopped`, `starting`, `rebooting`, or `error` (a stop/start/reboot that failed; `status_message` says why).",
				Computed:            true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable status detail (e.g. the provisioning error on `failed`).",
				Computed:            true,
			},
			"vcpus": schema.Int64Attribute{
				MarkdownDescription: "vCPUs derived from `instance_class`.",
				Computed:            true,
			},
			"ram_mb": schema.Int64Attribute{
				MarkdownDescription: "RAM in MB derived from `instance_class`.",
				Computed:            true,
			},
			"allocated_storage_gb": schema.Int64Attribute{
				MarkdownDescription: "Allocated storage in GB (mirrors `storage.size_gb`).",
				Computed:            true,
			},
			"storage_type": schema.StringAttribute{
				MarkdownDescription: "Media type (mirrors `storage.storage_type`).",
				Computed:            true,
			},
			"host_server_name": schema.StringAttribute{
				MarkdownDescription: "Name of the placement server.",
				Computed:            true,
			},
			"standby_host_server_name": schema.StringAttribute{
				MarkdownDescription: "Name of the standby server (multi-AZ only).",
				Computed:            true,
			},
			"endpoint_host": schema.StringAttribute{
				MarkdownDescription: "Endpoint host once provisioned (null while creating). Not a " +
					"routable DNS name yet — see the platform networking docs.",
				Computed: true,
			},
			"port": schema.Int64Attribute{
				MarkdownDescription: "Engine port (postgresql 5432, mysql/mariadb 3306, redis 6379). Not user-settable.",
				Computed:            true,
			},
			"replica_count": schema.Int64Attribute{
				MarkdownDescription: "Number of replicas (1 once the PostgreSQL HA standby is up, else 0).",
				Computed:            true,
			},
			"source_instance_id": schema.StringAttribute{
				MarkdownDescription: "Read-replica source pointer (reserved; never set today).",
				Computed:            true,
			},
			"backup_retention_days": schema.Int64Attribute{
				MarkdownDescription: "Backup retention in days (mirrors `backup_target.retention_days`).",
				Computed:            true,
			},
			"databases_count": schema.Int64Attribute{
				MarkdownDescription: "Number of logical databases on the instance.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp.",
				Computed:            true,
			},
		},
	}
}

func (r *DBInstanceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", req.ProviderData))
		return
	}
	r.client = c
}

// ValidateConfig catches config the API would accept but silently mangle:
// a standby host without multi_az is dropped server-side.
func (r *DBInstanceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var standby types.String
	var multiAZ types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("standby_host_server_id"), &standby)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("multi_az"), &multiAZ)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.validateBackupKey(ctx, req, resp)
	if !standby.IsNull() && !standby.IsUnknown() {
		if multiAZ.IsNull() || (!multiAZ.IsUnknown() && !multiAZ.ValueBool()) {
			resp.Diagnostics.AddAttributeError(path.Root("standby_host_server_id"),
				"standby_host_server_id requires multi_az",
				"The API silently ignores standby_host_server_id unless multi_az = true. "+
					"Set multi_az = true (PostgreSQL only) or remove the standby host.")
		}
	}
	// The inverse silently mangles too: the backend never auto-picks a standby,
	// so multi_az without a standby applies cleanly as a single-node instance
	// while the user believes they have HA.
	if !multiAZ.IsNull() && !multiAZ.IsUnknown() && multiAZ.ValueBool() {
		if standby.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("multi_az"),
				"multi_az requires standby_host_server_id",
				"The API does not choose a standby host automatically — without "+
					"standby_host_server_id the instance is provisioned single-node with "+
					"multi_az merely recorded. Set standby_host_server_id to a distinct "+
					"managed server, or drop multi_az.")
		}
	}
}

func (r *DBInstanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dbInstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// dbInstanceSetState overwrites the plan model with API values below, so
	// capture the modify-only planned values before that happens.
	wantBackupWindow := plan.PreferredBackupWindow
	wantParameterGroup := plan.ParameterGroup

	create := client.DBInstanceCreate{
		Name:                       plan.Name.ValueString(),
		Engine:                     plan.Engine.ValueString(),
		EngineVersion:              dbStringPtr(plan.EngineVersion),
		InstanceClass:              plan.InstanceClass.ValueString(),
		HostServerID:               dbStringPtr(plan.HostServerID),
		StandbyHostServerID:        dbStringPtr(plan.StandbyHostServerID),
		NetworkID:                  dbStringPtr(plan.NetworkID),
		PubliclyAccessible:         plan.PubliclyAccessible.ValueBool(),
		MultiAZ:                    plan.MultiAZ.ValueBool(),
		MasterUsername:             plan.MasterUsername.ValueString(),
		MasterPassword:             plan.MasterPassword.ValueString(),
		InitialDatabase:            dbStringPtr(plan.InitialDatabase),
		PreferredMaintenanceWindow: dbStringPtr(plan.PreferredMaintenanceWindow),
		AutoMinorVersionUpgrade:    ptr(plan.AutoMinorVersionUpgrade.ValueBool()),
	}
	if plan.Storage != nil {
		create.Storage = client.DBDataVolumeSpec{
			Preset:        plan.Storage.Preset.ValueString(),
			Backend:       plan.Storage.Backend.ValueString(),
			SizeGB:        int(plan.Storage.SizeGB.ValueInt64()),
			StorageType:   plan.Storage.StorageType.ValueString(),
			PoolID:        dbStringPtr(plan.Storage.PoolID),
			StorageHostID: dbStringPtr(plan.Storage.StorageHostID),
			DataDir:       dbStringPtr(plan.Storage.DataDir),
		}
	}
	if plan.BackupTarget != nil {
		create.BackupTarget = *dbBackupTargetSpec(plan.BackupTarget)
		key, d := dbBackupKeyFromConfig(ctx, req.Config)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		create.BackupTarget.Credentials = key
	}
	if !plan.SecurityGroupIDs.IsNull() && !plan.SecurityGroupIDs.IsUnknown() {
		resp.Diagnostics.Append(plan.SecurityGroupIDs.ElementsAs(ctx, &create.SecurityGroupIDs, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	created, err := r.client.CreateDBInstance(ctx, create)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create database instance", err.Error())
		return
	}

	// Persist state immediately so a failed/timed-out wait doesn't orphan the
	// instance — Terraform can then refresh, taint, or destroy it.
	resp.Diagnostics.Append(dbInstanceSetState(ctx, &plan, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	timeout := dbInstanceDefaultCreateTimeout
	if !plan.CreateTimeoutMinutes.IsNull() && !plan.CreateTimeoutMinutes.IsUnknown() {
		timeout = time.Duration(plan.CreateTimeoutMinutes.ValueInt64()) * time.Minute
	}
	final, err := r.client.WaitForDBInstanceAvailable(ctx, created.ID, timeout)
	if err != nil {
		resp.Diagnostics.AddError("Database instance did not become available",
			err.Error()+" — the instance is kept in state; inspect it, then taint or destroy it and re-apply.")
		return
	}

	// preferred_backup_window and parameter_group are modify-only server-side:
	// apply configured non-default values with a follow-up PATCH now that the
	// instance is stable.
	var mod client.DBInstanceModify
	if !wantBackupWindow.IsUnknown() && !wantBackupWindow.IsNull() &&
		wantBackupWindow.ValueString() != final.PreferredBackupWindow {
		mod.PreferredBackupWindow = ptr(wantBackupWindow.ValueString())
	}
	if !wantParameterGroup.IsUnknown() && !wantParameterGroup.IsNull() &&
		wantParameterGroup.ValueString() != final.ParameterGroup {
		mod.ParameterGroup = ptr(wantParameterGroup.ValueString())
	}
	if !mod.IsEmpty() {
		final, err = r.client.ModifyDBInstance(ctx, created.ID, mod)
		if err != nil {
			resp.Diagnostics.AddError("Failed to apply post-create settings",
				"The instance was provisioned but setting preferred_backup_window/parameter_group failed: "+err.Error())
			return
		}
	}

	resp.Diagnostics.Append(dbInstanceSetState(ctx, &plan, final)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DBInstanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dbInstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	inst, err := r.client.GetDBInstance(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read database instance", err.Error())
		return
	}
	resp.Diagnostics.Append(dbInstanceSetState(ctx, &state, inst)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *DBInstanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dbInstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var mod client.DBInstanceModify
	if !plan.InstanceClass.Equal(state.InstanceClass) {
		mod.InstanceClass = ptr(plan.InstanceClass.ValueString())
	}
	if plan.Storage != nil && (state.Storage == nil || !plan.Storage.SizeGB.Equal(state.Storage.SizeGB)) {
		mod.AllocatedStorageGB = ptr(int(plan.Storage.SizeGB.ValueInt64()))
	}
	keyResent := !plan.BackupCredentialsWOVersion.Equal(state.BackupCredentialsWOVersion)
	if plan.BackupTarget != nil && (keyResent || dbBackupTargetMoved(plan.BackupTarget, state.BackupTarget)) {
		// The destination itself changed, or the outside bucket's key is being
		// sent again: send the whole target (retention included). Existing
		// backups keep where they were written. The retention also rides its own
		// field so the two can never disagree.
		mod.BackupTarget = dbBackupTargetSpec(plan.BackupTarget)
		mod.BackupRetentionDays = mod.BackupTarget.RetentionDays
		key, d := dbBackupKeyFromConfig(ctx, req.Config)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		mod.BackupTarget.Credentials = key
	} else if plan.BackupTarget != nil && !plan.BackupTarget.RetentionDays.IsUnknown() &&
		(state.BackupTarget == nil || !plan.BackupTarget.RetentionDays.Equal(state.BackupTarget.RetentionDays)) {
		mod.BackupRetentionDays = ptr(int(plan.BackupTarget.RetentionDays.ValueInt64()))
	}
	if !plan.PreferredBackupWindow.IsUnknown() && !plan.PreferredBackupWindow.Equal(state.PreferredBackupWindow) {
		mod.PreferredBackupWindow = ptr(plan.PreferredBackupWindow.ValueString())
	}
	if !plan.PreferredMaintenanceWindow.IsUnknown() && !plan.PreferredMaintenanceWindow.Equal(state.PreferredMaintenanceWindow) {
		mod.PreferredMaintenanceWindow = ptr(plan.PreferredMaintenanceWindow.ValueString())
	}
	if !plan.AutoMinorVersionUpgrade.IsUnknown() && !plan.AutoMinorVersionUpgrade.Equal(state.AutoMinorVersionUpgrade) {
		mod.AutoMinorVersionUpgrade = ptr(plan.AutoMinorVersionUpgrade.ValueBool())
	}
	if !plan.ParameterGroup.IsUnknown() && !plan.ParameterGroup.IsNull() &&
		!plan.ParameterGroup.Equal(state.ParameterGroup) {
		mod.ParameterGroup = ptr(plan.ParameterGroup.ValueString())
	}

	id := state.ID.ValueString()
	var inst *client.DBInstance
	var err error
	if mod.IsEmpty() {
		// Only provider-local attributes (e.g. create_timeout_minutes) changed.
		inst, err = r.client.GetDBInstance(ctx, id)
	} else {
		inst, err = r.client.ModifyDBInstance(ctx, id, mod)
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update database instance", err.Error())
		return
	}
	resp.Diagnostics.Append(dbInstanceSetState(ctx, &plan, inst)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// dbBackupTargetSpec is the API shape of a planned backup_target.
func dbBackupTargetSpec(m *dbInstanceBackupTargetModel) *client.DBBackupTargetSpec {
	spec := &client.DBBackupTargetSpec{
		Kind:          m.Kind.ValueString(),
		ObjectStoreID: dbStringPtr(m.ObjectStoreID),
		EndpointURL:   dbStringPtr(m.EndpointURL),
		Bucket:        dbStringPtr(m.Bucket),
		LocalPath:     dbStringPtr(m.LocalPath),
		Region:        dbStringPtr(m.Region),
	}
	if !m.RetentionDays.IsNull() && !m.RetentionDays.IsUnknown() {
		spec.RetentionDays = ptr(int(m.RetentionDays.ValueInt64()))
	}
	if !m.PathStyle.IsNull() && !m.PathStyle.IsUnknown() && m.PathStyle.ValueBool() {
		spec.PathStyle = ptr(true)
	}
	return spec
}

// dbBackupKeyFromConfig reads the outside bucket's write-only key from the
// CONFIG (write-only values are null in the plan and the state). nil = none set.
func dbBackupKeyFromConfig(ctx context.Context, cfg tfsdk.Config) (*client.DBBackupS3Credentials, diag.Diagnostics) {
	var diags diag.Diagnostics
	var id, secret, token types.String
	diags.Append(cfg.GetAttribute(ctx, path.Root("backup_access_key_id_wo"), &id)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("backup_secret_access_key_wo"), &secret)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("backup_session_token_wo"), &token)...)
	if diags.HasError() || id.IsNull() || id.IsUnknown() || secret.IsNull() || secret.IsUnknown() {
		return nil, diags
	}
	key := &client.DBBackupS3Credentials{AccessKeyID: id.ValueString(), SecretAccessKey: secret.ValueString()}
	if !token.IsNull() && !token.IsUnknown() && token.ValueString() != "" {
		key.SessionToken = ptr(token.ValueString())
	}
	return key, diags
}

// validateBackupKey: a write-only key goes with an outside bucket, and comes
// as a pair — half a key would be dropped without a word.
func (r *DBInstanceResource) validateBackupKey(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var id, secret types.String
	var bt *dbInstanceBackupTargetModel
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("backup_access_key_id_wo"), &id)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("backup_secret_access_key_wo"), &secret)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("backup_target"), &bt)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if id.IsUnknown() || secret.IsUnknown() || (id.IsNull() && secret.IsNull()) {
		return
	}
	if id.IsNull() != secret.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("backup_secret_access_key_wo"),
			"incomplete S3 key",
			"Set both backup_access_key_id_wo and backup_secret_access_key_wo, or neither.")
		return
	}
	if bt == nil || bt.Kind.ValueString() != "s3" || !bt.ObjectStoreID.IsNull() || bt.EndpointURL.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("backup_access_key_id_wo"),
			"S3 key without an outside bucket",
			"backup_access_key_id_wo is the key to your own S3 bucket: set backup_target.kind = \"s3\" with "+
				"endpoint_url and bucket (and no object_store_id — CloudOps makes the key for its own object stores).")
	}
}

// dbBackupTargetMoved reports a change of WHERE backups go (anything but
// retention_days, which has its own lighter PATCH).
func dbBackupTargetMoved(plan, state *dbInstanceBackupTargetModel) bool {
	if state == nil {
		return true
	}
	return !plan.Kind.Equal(state.Kind) || !plan.ObjectStoreID.Equal(state.ObjectStoreID) ||
		!plan.EndpointURL.Equal(state.EndpointURL) || !plan.Bucket.Equal(state.Bucket) ||
		!plan.LocalPath.Equal(state.LocalPath) || !plan.Region.Equal(state.Region) ||
		!plan.PathStyle.Equal(state.PathStyle)
}

func (r *DBInstanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dbInstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Synchronous 204; engine teardown continues asynchronously server-side.
	// Deliberately works on stuck creating/failed rows too.
	if err := r.client.DeleteDBInstance(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete database instance", err.Error())
	}
}

func (r *DBInstanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// dbInstanceSetState maps an API instance onto the model. Write-only fields
// (master_password, initial_database) and provider-local settings
// (create_timeout_minutes) are deliberately left untouched.
func dbInstanceSetState(ctx context.Context, m *dbInstanceResourceModel, inst *client.DBInstance) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(inst.ID)
	m.Name = types.StringValue(inst.Name)
	m.Engine = types.StringValue(inst.Engine)
	m.EngineVersion = types.StringValue(inst.EngineVersion)
	m.InstanceClass = types.StringValue(inst.InstanceClass)
	m.Storage = &dbInstanceStorageModel{
		Preset:        types.StringValue(inst.Storage.Preset),
		Backend:       types.StringValue(inst.Storage.Backend),
		SizeGB:        types.Int64Value(int64(inst.Storage.SizeGB)),
		StorageType:   types.StringValue(inst.Storage.StorageType),
		PoolID:        dbStringOrNull(inst.Storage.PoolID),
		StorageHostID: dbStringOrNull(inst.Storage.StorageHostID),
		DataDir:       dbStringOrNull(inst.Storage.DataDir),
	}
	m.BackupTarget = &dbInstanceBackupTargetModel{
		Kind:          types.StringValue(inst.BackupTarget.Kind),
		ObjectStoreID: dbStringOrNull(inst.BackupTarget.ObjectStoreID),
		EndpointURL:   dbStringOrNull(inst.BackupTarget.EndpointURL),
		Bucket:        dbStringOrNull(inst.BackupTarget.Bucket),
		LocalPath:     dbStringOrNull(inst.BackupTarget.LocalPath),
		RetentionDays: int64OrNull(inst.BackupTarget.RetentionDays),
		Region:        dbStringOrNull(inst.BackupTarget.Region),
		PathStyle:     types.BoolValue(inst.BackupTarget.PathStyle != nil && *inst.BackupTarget.PathStyle),
	}
	// Write-only: always null in state. The version is provider-local (kept).
	m.BackupAccessKeyIDWO = types.StringNull()
	m.BackupSecretAccessKeyWO = types.StringNull()
	m.BackupSessionTokenWO = types.StringNull()
	m.BackupCredentialsSet = types.BoolValue(inst.BackupCredentialsSet)
	m.HostServerID = dbStringOrNull(inst.HostServerID)
	m.StandbyHostServerID = dbStringOrNull(inst.StandbyHostServerID)
	m.NetworkID = dbStringOrNull(inst.NetworkID)
	sgs := inst.SecurityGroupIDs
	if sgs == nil {
		sgs = []string{}
	}
	sgList, d := types.ListValueFrom(ctx, types.StringType, sgs)
	diags.Append(d...)
	m.SecurityGroupIDs = sgList
	m.PubliclyAccessible = types.BoolValue(inst.PubliclyAccessible)
	m.MultiAZ = types.BoolValue(inst.MultiAZ)
	m.MasterUsername = types.StringValue(inst.MasterUsername)
	m.PreferredMaintenanceWindow = types.StringValue(inst.PreferredMaintenanceWindow)
	m.PreferredBackupWindow = types.StringValue(inst.PreferredBackupWindow)
	m.AutoMinorVersionUpgrade = types.BoolValue(inst.AutoMinorVersionUpgrade)
	m.ParameterGroup = types.StringValue(inst.ParameterGroup)

	m.TenantID = types.StringValue(inst.TenantID)
	m.Category = types.StringValue(inst.Category)
	m.Status = types.StringValue(inst.Status)
	m.StatusMessage = dbStringOrNull(inst.StatusMessage)
	m.VCPUs = types.Int64Value(int64(inst.VCPUs))
	m.RAMMB = types.Int64Value(int64(inst.RAMMB))
	m.AllocatedStorageGB = types.Int64Value(int64(inst.AllocatedStorageGB))
	m.StorageType = types.StringValue(inst.StorageType)
	m.HostServerName = dbStringOrNull(inst.HostServerName)
	m.StandbyHostServerName = dbStringOrNull(inst.StandbyHostServerName)
	m.EndpointHost = dbStringOrNull(inst.EndpointHost)
	m.Port = types.Int64Value(int64(inst.Port))
	m.ReplicaCount = types.Int64Value(int64(inst.ReplicaCount))
	m.SourceInstanceID = dbStringOrNull(inst.SourceInstanceID)
	m.BackupRetentionDays = types.Int64Value(int64(inst.BackupRetentionDays))
	m.DatabasesCount = types.Int64Value(int64(inst.DatabasesCount))
	m.CreatedAt = types.StringValue(inst.CreatedAt)
	m.UpdatedAt = types.StringValue(inst.UpdatedAt)
	return diags
}

// dbStringOrNull maps an API *string to types.String (nil => null).
func dbStringOrNull(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// dbStringPtr maps a config types.String to an optional API field
// (null/unknown => nil, i.e. omitted).
func dbStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return ptr(v.ValueString())
}
