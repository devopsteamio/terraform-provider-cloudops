package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ---------------------------------------------------------------------------
// Object stores (SeaweedFS clusters) — /api/object-stores
// ---------------------------------------------------------------------------

// ObjectStoreNodeConfig is one node's storage layout in a create request.
type ObjectStoreNodeConfig struct {
	ServerID    string   `json:"server_id"`
	StorageMode string   `json:"storage_mode,omitempty"` // filesystem | zfs | existing_pool
	DataDir     string   `json:"data_dir,omitempty"`
	ZFSDisks    []string `json:"zfs_disks,omitempty"`
	Rack        *string  `json:"rack,omitempty"`
}

// ObjectStoreCreate is the POST /api/object-stores/ body. quota_bytes and
// capacity_alert_pct are not accepted on create — set them via a follow-up
// PATCH (ObjectStoreUpdate).
type ObjectStoreCreate struct {
	Name        string                  `json:"name"`
	Description *string                 `json:"description,omitempty"`
	Tier        string                  `json:"tier,omitempty"`
	Region      string                  `json:"region,omitempty"`
	DataCenter  *string                 `json:"data_center,omitempty"`
	NodeConfigs []ObjectStoreNodeConfig `json:"node_configs,omitempty"`
}

// ObjectStoreUpdate is the PATCH body; nil fields are left unchanged
// (the API cannot clear nullable fields back to null).
type ObjectStoreUpdate struct {
	Name             *string `json:"name,omitempty"`
	Description      *string `json:"description,omitempty"`
	QuotaBytes       *int64  `json:"quota_bytes,omitempty"`
	CapacityAlertPct *int64  `json:"capacity_alert_pct,omitempty"`
}

// ObjectStore is the API representation of a SeaweedFS cluster.
// AdminAccessKey/AdminSecretKey are only present in the 201 create response.
type ObjectStore struct {
	ID                 string  `json:"id"`
	TenantID           string  `json:"tenant_id"`
	Name               string  `json:"name"`
	Description        *string `json:"description"`
	Tier               string  `json:"tier"`
	Status             string  `json:"status"`
	StatusMessage      *string `json:"status_message"`
	EndpointURL        *string `json:"endpoint_url"`
	Region             string  `json:"region"`
	Replication        string  `json:"replication"`
	FilerBackend       string  `json:"filer_backend"`
	TotalCapacityBytes *int64  `json:"total_capacity_bytes"`
	UsedBytes          *int64  `json:"used_bytes"`
	QuotaBytes         *int64  `json:"quota_bytes"`
	CapacityAlertPct   int64   `json:"capacity_alert_pct"`
	CapacityAlertFired bool    `json:"capacity_alert_fired"`
	BucketCount        int64   `json:"bucket_count"`
	ObjectCount        int64   `json:"object_count"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
	AdminAccessKey     *string `json:"admin_access_key,omitempty"`
	AdminSecretKey     *string `json:"admin_secret_key,omitempty"`
}

func (c *Client) CreateObjectStore(ctx context.Context, in ObjectStoreCreate) (*ObjectStore, error) {
	var out ObjectStore
	if err := c.Do(ctx, http.MethodPost, "/api/object-stores/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetObjectStore(ctx context.Context, id string) (*ObjectStore, error) {
	var out ObjectStore
	if err := c.Do(ctx, http.MethodGet, "/api/object-stores/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListObjectStores(ctx context.Context) ([]ObjectStore, error) {
	var out struct {
		ObjectStores []ObjectStore `json:"object_stores"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/object-stores/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.ObjectStores, nil
}

func (c *Client) UpdateObjectStore(ctx context.Context, id string, in ObjectStoreUpdate) (*ObjectStore, error) {
	var out ObjectStore
	if err := c.Do(ctx, http.MethodPatch, "/api/object-stores/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteObjectStore decommissions a cluster. wipeData=true (the API default)
// destroys the on-disk data on every managed node.
func (c *Client) DeleteObjectStore(ctx context.Context, id string, wipeData bool) error {
	q := url.Values{"wipe_data": []string{strconv.FormatBool(wipeData)}}
	return c.Do(ctx, http.MethodDelete, "/api/object-stores/"+id, q, nil, nil)
}

// ---------------------------------------------------------------------------
// Buckets — /api/object-stores/{store_id}/buckets
// ---------------------------------------------------------------------------

// BucketCreate is the POST body. lifecycle_rules are not accepted on create —
// apply them via a follow-up PATCH (BucketUpdate).
type BucketCreate struct {
	Name              string            `json:"name"`
	VersioningEnabled bool              `json:"versioning_enabled"`
	EncryptionEnabled bool              `json:"encryption_enabled"`
	PublicRead        bool              `json:"public_read"`
	StorageClass      string            `json:"storage_class"`
	QuotaBytes        *int64            `json:"quota_bytes,omitempty"`
	Tags              map[string]string `json:"tags,omitempty"`
}

// BucketUpdate is the PATCH body; nil fields are left unchanged. Tags is a
// full-map replace (send a pointer to an empty map to clear); LifecycleRules
// is a full-list replace (send a pointer to an empty slice to clear).
type BucketUpdate struct {
	VersioningEnabled *bool              `json:"versioning_enabled,omitempty"`
	PublicRead        *bool              `json:"public_read,omitempty"`
	StorageClass      *string            `json:"storage_class,omitempty"`
	QuotaBytes        *int64             `json:"quota_bytes,omitempty"`
	Tags              *map[string]string `json:"tags,omitempty"`
	LifecycleRules    *[]map[string]any  `json:"lifecycle_rules,omitempty"`
}

// Bucket is the API bucket representation.
type Bucket struct {
	ID                string            `json:"id"`
	ObjectStoreID     string            `json:"object_store_id"`
	Name              string            `json:"name"`
	Owner             *string           `json:"owner"`
	VersioningEnabled bool              `json:"versioning_enabled"`
	EncryptionEnabled bool              `json:"encryption_enabled"`
	PublicRead        bool              `json:"public_read"`
	StorageClass      string            `json:"storage_class"`
	QuotaBytes        *int64            `json:"quota_bytes"`
	SizeBytes         int64             `json:"size_bytes"`
	ObjectCount       int64             `json:"object_count"`
	LifecycleRules    []map[string]any  `json:"lifecycle_rules"`
	Tags              map[string]string `json:"tags"`
	CreatedAt         string            `json:"created_at"`
	UpdatedAt         string            `json:"updated_at"`
}

func (c *Client) CreateBucket(ctx context.Context, storeID string, in BucketCreate) (*Bucket, error) {
	var out Bucket
	if err := c.Do(ctx, http.MethodPost, "/api/object-stores/"+storeID+"/buckets", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBuckets lists a store's buckets. There is no single-bucket GET endpoint;
// readers must list and filter by id.
func (c *Client) ListBuckets(ctx context.Context, storeID string) ([]Bucket, error) {
	var out struct {
		Buckets []Bucket `json:"buckets"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/object-stores/"+storeID+"/buckets", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Buckets, nil
}

func (c *Client) UpdateBucket(ctx context.Context, storeID, bucketID string, in BucketUpdate) (*Bucket, error) {
	var out Bucket
	if err := c.Do(ctx, http.MethodPatch, "/api/object-stores/"+storeID+"/buckets/"+bucketID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteBucket(ctx context.Context, storeID, bucketID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/object-stores/"+storeID+"/buckets/"+bucketID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Access credentials — /api/object-stores/{store_id}/credentials
// ---------------------------------------------------------------------------

// ObjectStoreCredentialScope limits a credential to a bucket + permissions.
type ObjectStoreCredentialScope struct {
	Bucket      string   `json:"bucket"`
	Permissions []string `json:"permissions"`
}

// ObjectStoreCredentialCreate is the POST body.
type ObjectStoreCredentialCreate struct {
	Name           string                       `json:"name"`
	ServiceAccount bool                         `json:"service_account"`
	Scope          []ObjectStoreCredentialScope `json:"scope,omitempty"`
	ExpiresAt      *string                      `json:"expires_at,omitempty"`
}

// ObjectStoreCredential is the API credential representation. SecretKey is
// only present in create and rotate responses.
type ObjectStoreCredential struct {
	ID             string                       `json:"id"`
	ObjectStoreID  string                       `json:"object_store_id"`
	Name           string                       `json:"name"`
	AccessKey      string                       `json:"access_key"`
	Owner          *string                      `json:"owner"`
	ServiceAccount bool                         `json:"service_account"`
	Scope          []ObjectStoreCredentialScope `json:"scope"`
	Status         string                       `json:"status"`
	ExpiresAt      *string                      `json:"expires_at"`
	LastUsedAt     *string                      `json:"last_used_at"`
	CreatedAt      string                       `json:"created_at"`
	UpdatedAt      string                       `json:"updated_at"`
	SecretKey      *string                      `json:"secret_key,omitempty"`
}

func (c *Client) CreateObjectStoreCredential(ctx context.Context, storeID string, in ObjectStoreCredentialCreate) (*ObjectStoreCredential, error) {
	var out ObjectStoreCredential
	if err := c.Do(ctx, http.MethodPost, "/api/object-stores/"+storeID+"/credentials", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListObjectStoreCredentials lists credentials (secret keys are never
// included). There is no single-credential GET endpoint.
func (c *Client) ListObjectStoreCredentials(ctx context.Context, storeID string) ([]ObjectStoreCredential, error) {
	var out struct {
		Credentials []ObjectStoreCredential `json:"credentials"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/object-stores/"+storeID+"/credentials", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Credentials, nil
}

func (c *Client) DeleteObjectStoreCredential(ctx context.Context, storeID, credentialID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/object-stores/"+storeID+"/credentials/"+credentialID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Bucket replication targets — /api/object-stores/buckets/{bucket_id}/replication
// ---------------------------------------------------------------------------

// BucketReplicationCreate is the POST body. RemoteSecretKey is write-only:
// the API never returns it.
type BucketReplicationCreate struct {
	Name            string `json:"name"`
	RemoteEndpoint  string `json:"remote_endpoint"`
	RemoteBucket    string `json:"remote_bucket"`
	RemoteRegion    string `json:"remote_region,omitempty"`
	RemoteAccessKey string `json:"remote_access_key"`
	RemoteSecretKey string `json:"remote_secret_key"`
	Schedule        string `json:"schedule,omitempty"`
	Enabled         bool   `json:"enabled"`
}

// BucketReplicationUpdate is the PATCH body; nil fields are left unchanged.
type BucketReplicationUpdate struct {
	Schedule        *string `json:"schedule,omitempty"`
	Enabled         *bool   `json:"enabled,omitempty"`
	RemoteSecretKey *string `json:"remote_secret_key,omitempty"`
}

// BucketReplication is the API replication-target representation
// (remote_secret_key is sealed at rest and never echoed).
type BucketReplication struct {
	ID              string  `json:"id"`
	TenantID        string  `json:"tenant_id"`
	BucketID        string  `json:"bucket_id"`
	Name            string  `json:"name"`
	RemoteEndpoint  string  `json:"remote_endpoint"`
	RemoteBucket    string  `json:"remote_bucket"`
	RemoteRegion    string  `json:"remote_region"`
	RemoteAccessKey string  `json:"remote_access_key"`
	Schedule        string  `json:"schedule"`
	Enabled         bool    `json:"enabled"`
	LastRunAt       *string `json:"last_run_at"`
	LastRunStatus   *string `json:"last_run_status"`
	LastRunMessage  *string `json:"last_run_message"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

func (c *Client) CreateBucketReplication(ctx context.Context, bucketID string, in BucketReplicationCreate) (*BucketReplication, error) {
	var out BucketReplication
	if err := c.Do(ctx, http.MethodPost, "/api/object-stores/buckets/"+bucketID+"/replication", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListBucketReplications lists a bucket's replication targets. There is no
// single-target GET endpoint.
func (c *Client) ListBucketReplications(ctx context.Context, bucketID string) ([]BucketReplication, error) {
	var out struct {
		Targets []BucketReplication `json:"targets"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/object-stores/buckets/"+bucketID+"/replication", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Targets, nil
}

func (c *Client) UpdateBucketReplication(ctx context.Context, targetID string, in BucketReplicationUpdate) (*BucketReplication, error) {
	var out BucketReplication
	if err := c.Do(ctx, http.MethodPatch, "/api/object-stores/replication/"+targetID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteBucketReplication(ctx context.Context, targetID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/object-stores/replication/"+targetID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Snapshot policies — /api/storage/policies
// ---------------------------------------------------------------------------

// SnapshotPolicyVolume is the {id, name} volume ref embedded in responses.
type SnapshotPolicyVolume struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SnapshotPolicyCreate is the POST body.
type SnapshotPolicyCreate struct {
	Name                string   `json:"name"`
	Description         *string  `json:"description,omitempty"`
	Schedule            string   `json:"schedule,omitempty"`
	RetentionLocal      int64    `json:"retention_local"`
	RetentionRemote     int64    `json:"retention_remote"`
	RemoteObjectStoreID *string  `json:"remote_object_store_id,omitempty"`
	Enabled             bool     `json:"enabled"`
	VolumeIDs           []string `json:"volume_ids,omitempty"`
}

// SnapshotPolicyUpdate is the PATCH body; nil fields are left unchanged.
// VolumeIDs is a full-list replace (pointer-to-empty-slice clears it).
type SnapshotPolicyUpdate struct {
	Name                *string   `json:"name,omitempty"`
	Description         *string   `json:"description,omitempty"`
	Schedule            *string   `json:"schedule,omitempty"`
	RetentionLocal      *int64    `json:"retention_local,omitempty"`
	RetentionRemote     *int64    `json:"retention_remote,omitempty"`
	RemoteObjectStoreID *string   `json:"remote_object_store_id,omitempty"`
	Enabled             *bool     `json:"enabled,omitempty"`
	VolumeIDs           *[]string `json:"volume_ids,omitempty"`
}

// SnapshotPolicy is the API policy representation. Responses expose the
// matched volumes as {id, name} refs, not raw volume_ids.
type SnapshotPolicy struct {
	ID                  string                 `json:"id"`
	TenantID            string                 `json:"tenant_id"`
	Name                string                 `json:"name"`
	Description         *string                `json:"description"`
	Schedule            string                 `json:"schedule"`
	RetentionLocal      int64                  `json:"retention_local"`
	RetentionRemote     int64                  `json:"retention_remote"`
	RemoteObjectStoreID *string                `json:"remote_object_store_id"`
	Enabled             bool                   `json:"enabled"`
	LastRunAt           *string                `json:"last_run_at"`
	LastRunStatus       *string                `json:"last_run_status"`
	LastRunMessage      *string                `json:"last_run_message"`
	CreatedAt           string                 `json:"created_at"`
	UpdatedAt           string                 `json:"updated_at"`
	Volumes             []SnapshotPolicyVolume `json:"volumes"`
}

func (c *Client) CreateSnapshotPolicy(ctx context.Context, in SnapshotPolicyCreate) (*SnapshotPolicy, error) {
	var out SnapshotPolicy
	if err := c.Do(ctx, http.MethodPost, "/api/storage/policies", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetSnapshotPolicy(ctx context.Context, id string) (*SnapshotPolicy, error) {
	var out SnapshotPolicy
	if err := c.Do(ctx, http.MethodGet, "/api/storage/policies/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListSnapshotPolicies(ctx context.Context) ([]SnapshotPolicy, error) {
	var out struct {
		Policies []SnapshotPolicy `json:"policies"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/storage/policies", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Policies, nil
}

func (c *Client) UpdateSnapshotPolicy(ctx context.Context, id string, in SnapshotPolicyUpdate) (*SnapshotPolicy, error) {
	var out SnapshotPolicy
	if err := c.Do(ctx, http.MethodPatch, "/api/storage/policies/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSnapshotPolicy(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/storage/policies/"+id, nil, nil, nil)
}
