package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// DBDataVolumeSpec mirrors the backend DataVolumeSpec (storage of a managed
// database instance). Field names match the API exactly.
type DBDataVolumeSpec struct {
	Preset        string  `json:"preset,omitempty"`
	Backend       string  `json:"backend,omitempty"`
	SizeGB        int     `json:"size_gb"`
	StorageType   string  `json:"storage_type,omitempty"`
	PoolID        *string `json:"pool_id,omitempty"`
	StorageHostID *string `json:"storage_host_id,omitempty"`
	DataDir       *string `json:"data_dir,omitempty"`
}

// DBBackupTargetSpec mirrors the backend BackupTargetSpec (and, on requests,
// BackupTargetInput: Credentials is write-only and never in a response).
type DBBackupTargetSpec struct {
	Kind          string  `json:"kind,omitempty"`
	ObjectStoreID *string `json:"object_store_id,omitempty"`
	EndpointURL   *string `json:"endpoint_url,omitempty"`
	Bucket        *string `json:"bucket,omitempty"`
	LocalPath     *string `json:"local_path,omitempty"`
	RetentionDays *int    `json:"retention_days,omitempty"`
	// An S3 bucket outside CloudOps.
	Region      *string                `json:"region,omitempty"`
	PathStyle   *bool                  `json:"path_style,omitempty"`
	Credentials *DBBackupS3Credentials `json:"credentials,omitempty"`
}

// DBBackupS3Credentials is the key to an S3 bucket outside CloudOps. The API
// seals it, never returns it, and proves it against the bucket before saving.
type DBBackupS3Credentials struct {
	AccessKeyID     string  `json:"access_key_id"`
	SecretAccessKey string  `json:"secret_access_key"`
	SessionToken    *string `json:"session_token,omitempty"`
}

// DBInstance is the full DbInstanceResponse from GET/POST/PATCH
// /api/databases. master_password is write-only and never appears here.
type DBInstance struct {
	ID            string  `json:"id"`
	TenantID      string  `json:"tenant_id"`
	Name          string  `json:"name"`
	Engine        string  `json:"engine"`
	EngineVersion string  `json:"engine_version"`
	Category      string  `json:"category"`
	Status        string  `json:"status"`
	StatusMessage *string `json:"status_message"`

	InstanceClass      string `json:"instance_class"`
	VCPUs              int    `json:"vcpus"`
	RAMMB              int    `json:"ram_mb"`
	AllocatedStorageGB int    `json:"allocated_storage_gb"`
	StorageType        string `json:"storage_type"`

	Storage      DBDataVolumeSpec   `json:"storage"`
	BackupTarget DBBackupTargetSpec `json:"backup_target"`
	// Whether a key is stored for an outside S3 bucket (never the key itself).
	BackupCredentialsSet bool `json:"backup_credentials_set"`

	HostServerID          *string `json:"host_server_id"`
	HostServerName        *string `json:"host_server_name"`
	StandbyHostServerID   *string `json:"standby_host_server_id"`
	StandbyHostServerName *string `json:"standby_host_server_name"`

	EndpointHost       *string  `json:"endpoint_host"`
	Port               int      `json:"port"`
	PubliclyAccessible bool     `json:"publicly_accessible"`
	NetworkID          *string  `json:"network_id"`
	SecurityGroupIDs   []string `json:"security_group_ids"`

	MultiAZ          bool    `json:"multi_az"`
	ReplicaCount     int     `json:"replica_count"`
	SourceInstanceID *string `json:"source_instance_id"`

	MasterUsername             string `json:"master_username"`
	BackupRetentionDays        int    `json:"backup_retention_days"`
	PreferredBackupWindow      string `json:"preferred_backup_window"`
	PreferredMaintenanceWindow string `json:"preferred_maintenance_window"`
	AutoMinorVersionUpgrade    bool   `json:"auto_minor_version_upgrade"`
	ParameterGroup             string `json:"parameter_group"`

	DatabasesCount int    `json:"databases_count"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// DBInstanceCreate is the POST /api/databases/ body (DbInstanceCreate).
type DBInstanceCreate struct {
	Name                       string             `json:"name"`
	Engine                     string             `json:"engine"`
	EngineVersion              *string            `json:"engine_version,omitempty"`
	InstanceClass              string             `json:"instance_class"`
	Storage                    DBDataVolumeSpec   `json:"storage"`
	BackupTarget               DBBackupTargetSpec `json:"backup_target"`
	HostServerID               *string            `json:"host_server_id,omitempty"`
	StandbyHostServerID        *string            `json:"standby_host_server_id,omitempty"`
	NetworkID                  *string            `json:"network_id,omitempty"`
	SecurityGroupIDs           []string           `json:"security_group_ids,omitempty"`
	PubliclyAccessible         bool               `json:"publicly_accessible"`
	MultiAZ                    bool               `json:"multi_az"`
	MasterUsername             string             `json:"master_username"`
	MasterPassword             string             `json:"master_password"`
	InitialDatabase            *string            `json:"initial_database,omitempty"`
	PreferredMaintenanceWindow *string            `json:"preferred_maintenance_window,omitempty"`
	AutoMinorVersionUpgrade    *bool              `json:"auto_minor_version_upgrade,omitempty"`
}

// DBInstanceModify is the PATCH /api/databases/{id} body (DbInstanceModify).
// Nil fields are omitted (the API skips them). apply_immediately is accepted
// by the API but never read, so it is not modelled.
type DBInstanceModify struct {
	InstanceClass              *string `json:"instance_class,omitempty"`
	AllocatedStorageGB         *int    `json:"allocated_storage_gb,omitempty"`
	BackupRetentionDays        *int    `json:"backup_retention_days,omitempty"`
	PreferredBackupWindow      *string `json:"preferred_backup_window,omitempty"`
	PreferredMaintenanceWindow *string `json:"preferred_maintenance_window,omitempty"`
	AutoMinorVersionUpgrade    *bool   `json:"auto_minor_version_upgrade,omitempty"`
	ParameterGroup             *string `json:"parameter_group,omitempty"`
	// Where FUTURE backups go. Existing backups keep the target they were
	// written to (the server snapshots it onto each backup).
	BackupTarget *DBBackupTargetSpec `json:"backup_target,omitempty"`
}

// IsEmpty reports whether the modify payload carries no changes.
func (m DBInstanceModify) IsEmpty() bool {
	return m.InstanceClass == nil && m.AllocatedStorageGB == nil &&
		m.BackupRetentionDays == nil && m.PreferredBackupWindow == nil &&
		m.PreferredMaintenanceWindow == nil && m.AutoMinorVersionUpgrade == nil &&
		m.ParameterGroup == nil && m.BackupTarget == nil
}

// CreateDBInstance starts provisioning. The response comes back immediately
// with status "creating"; poll with WaitForDBInstanceAvailable.
func (c *Client) CreateDBInstance(ctx context.Context, in DBInstanceCreate) (*DBInstance, error) {
	var out DBInstance
	if err := c.Do(ctx, http.MethodPost, "/api/databases/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetDBInstance(ctx context.Context, id string) (*DBInstance, error) {
	var out DBInstance
	if err := c.Do(ctx, http.MethodGet, "/api/databases/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ModifyDBInstance PATCHes mutable metadata. The API refuses (400) while the
// instance status is transitional (creating/rebooting/...).
func (c *Client) ModifyDBInstance(ctx context.Context, id string, in DBInstanceModify) (*DBInstance, error) {
	var out DBInstance
	if err := c.Do(ctx, http.MethodPatch, "/api/databases/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteDBInstance deletes the row synchronously (204); engine teardown on the
// host continues asynchronously server-side. Works on stuck creating/failed rows.
func (c *Client) DeleteDBInstance(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/databases/"+id, nil, nil, nil)
}

// ListDBInstances returns every instance, optionally filtered by category
// (relational|nosql|warehouse). The API is unpaginated.
func (c *Client) ListDBInstances(ctx context.Context, category string) ([]DBInstance, error) {
	var q url.Values
	if category != "" {
		q = url.Values{"category": []string{category}}
	}
	var out struct {
		Instances []DBInstance `json:"instances"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/databases/", q, nil, &out); err != nil {
		return nil, err
	}
	return out.Instances, nil
}

// WaitForDBInstanceAvailable polls the instance until it leaves "creating".
// It returns the final instance on "available" and an error if provisioning
// failed (surfacing status_message) or the timeout elapsed.
func (c *Client) WaitForDBInstanceAvailable(ctx context.Context, id string, timeout time.Duration) (*DBInstance, error) {
	var last *DBInstance
	err := WaitFor(ctx, timeout, 10*time.Second, "database instance "+id,
		func(ctx context.Context) (WaitState, error) {
			inst, err := c.GetDBInstance(ctx, id)
			if err != nil {
				return WaitState{}, err
			}
			last = inst
			switch inst.Status {
			case "available":
				return WaitState{Done: true, Status: inst.Status}, nil
			case "failed":
				msg := "no status_message"
				if inst.StatusMessage != nil {
					msg = *inst.StatusMessage
				}
				return WaitState{}, fmt.Errorf("database instance %s provisioning failed: %s", id, msg)
			default:
				return WaitState{Status: inst.Status}, nil
			}
		})
	if err != nil {
		return nil, err
	}
	return last, nil
}
