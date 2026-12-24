package client

import (
	"context"
	"net/http"
	"net/url"
)

// ClusterAddons mirrors the backend's ClusterAddons schema (all fields have
// server-side defaults; send the full object when reconfiguring).
type ClusterAddons struct {
	Dashboard            bool   `json:"dashboard"`
	HelmEnabled          bool   `json:"helm_enabled"`
	IngressNginxEnabled  bool   `json:"ingress_nginx_enabled"`
	MetallbEnabled       bool   `json:"metallb_enabled"`
	MetallbIPRange       string `json:"metallb_ip_range"`
	MetricsServerEnabled bool   `json:"metrics_server_enabled"`
}

// ClusterNodeCreate is one node assignment in a create request.
type ClusterNodeCreate struct {
	ServerID string `json:"server_id"`
	Role     string `json:"role"` // control_plane | worker
}

// ClusterNode is the node representation returned inside cluster responses.
type ClusterNode struct {
	ID         string  `json:"id"`
	ServerID   string  `json:"server_id"`
	ServerName *string `json:"server_name"`
	ServerIPv4 *string `json:"server_ipv4"`
	ServerType *string `json:"server_type"`
	Role       string  `json:"role"`
	Status     string  `json:"status"`
	CreatedAt  string  `json:"created_at"`
}

// KubernetesCluster is the full cluster representation
// (KubernetesClusterResponse in the backend).
type KubernetesCluster struct {
	ID            string  `json:"id"`
	TenantID      string  `json:"tenant_id"`
	Name          string  `json:"name"`
	Description   *string `json:"description"`
	Status        string  `json:"status"`
	StatusMessage *string `json:"status_message"`

	KubernetesVersion     string         `json:"kubernetes_version"`
	CniPlugin             string         `json:"cni_plugin"`
	ContainerRuntime      string         `json:"container_runtime"`
	KubeProxyMode         string         `json:"kube_proxy_mode"`
	PodCidr               string         `json:"pod_cidr"`
	ServiceCidr           string         `json:"service_cidr"`
	DnsDomain             string         `json:"dns_domain"`
	Addons                *ClusterAddons `json:"addons"`
	AutoRenewCertificates bool           `json:"auto_renew_certificates"`

	AwxInventoryID   *int    `json:"awx_inventory_id"`
	RunnerManaged    bool    `json:"runner_managed"`
	DeployAwxJobID   *int    `json:"deploy_awx_job_id"`
	DeployStartedAt  *string `json:"deploy_started_at"`
	DeployFinishedAt *string `json:"deploy_finished_at"`

	IsImported              bool    `json:"is_imported"`
	KubesprayManagementMode *string `json:"kubespray_management_mode"`

	// Kubeconfig-observe (M3) clusters only.
	APIServerURL *string `json:"api_server_url"`
	LastSyncAt   *string `json:"last_sync_at"`

	Nodes []ClusterNode `json:"nodes"`

	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// KubernetesClusterCreate is the POST /api/kubernetes/ body. Creating only
// writes the DB record (status "pending") — deployment is a separate call.
type KubernetesClusterCreate struct {
	Name              string              `json:"name"`
	Description       *string             `json:"description,omitempty"`
	KubernetesVersion string              `json:"kubernetes_version,omitempty"`
	CniPlugin         string              `json:"cni_plugin,omitempty"`
	ContainerRuntime  string              `json:"container_runtime,omitempty"`
	KubeProxyMode     string              `json:"kube_proxy_mode,omitempty"`
	PodCidr           string              `json:"pod_cidr,omitempty"`
	ServiceCidr       string              `json:"service_cidr,omitempty"`
	DnsDomain         string              `json:"dns_domain,omitempty"`
	Addons            *ClusterAddons      `json:"addons,omitempty"`
	EnableMonitoring  bool                `json:"enable_monitoring"`
	Nodes             []ClusterNodeCreate `json:"nodes"`
}

// KubernetesClusterUpdate is the PUT body — metadata only.
type KubernetesClusterUpdate struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// KubernetesClusterReconfigure is the PATCH /config body. kube_proxy_mode,
// auto_renew_certificates and addons queue an async cluster.yml re-run.
type KubernetesClusterReconfigure struct {
	Name                  *string        `json:"name,omitempty"`
	Description           *string        `json:"description,omitempty"`
	KubeProxyMode         *string        `json:"kube_proxy_mode,omitempty"`
	AutoRenewCertificates *bool          `json:"auto_renew_certificates,omitempty"`
	Addons                *ClusterAddons `json:"addons,omitempty"`
}

// ClusterRegisterRequest registers an existing cluster read-only (observe mode).
type ClusterRegisterRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	Kubeconfig  string  `json:"kubeconfig"`
}

// KubeconfigResponse is GET /api/kubernetes/{id}/kubeconfig.
type KubeconfigResponse struct {
	ClusterID   string `json:"cluster_id"`
	ClusterName string `json:"cluster_name"`
	Kubeconfig  string `json:"kubeconfig"`
}

// RbacManifestResponse is GET /api/kubernetes/rbac-manifest.
type RbacManifestResponse struct {
	Manifest     string `json:"manifest"`
	Instructions string `json:"instructions"`
	SaName       string `json:"sa_name"`
	Namespace    string `json:"namespace"`
}

// ListKubernetesClusters lists all clusters ({"clusters": [...]} envelope).
func (c *Client) ListKubernetesClusters(ctx context.Context) ([]KubernetesCluster, error) {
	var out struct {
		Clusters []KubernetesCluster `json:"clusters"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/kubernetes/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Clusters, nil
}

// CreateKubernetesCluster creates the cluster record (status "pending").
// It does NOT deploy — call DeployKubernetesCluster afterwards.
func (c *Client) CreateKubernetesCluster(ctx context.Context, in KubernetesClusterCreate) (*KubernetesCluster, error) {
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodPost, "/api/kubernetes/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetKubernetesCluster(ctx context.Context, id string) (*KubernetesCluster, error) {
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodGet, "/api/kubernetes/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateKubernetesCluster updates metadata (name/description) via PUT.
func (c *Client) UpdateKubernetesCluster(ctx context.Context, id string, in KubernetesClusterUpdate) (*KubernetesCluster, error) {
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodPut, "/api/kubernetes/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReconfigureKubernetesCluster PATCHes mutable cluster settings. Changes to
// kube_proxy_mode / auto_renew_certificates / addons flip the cluster to
// "reconfiguring" (async cluster.yml re-run) — poll until "running".
func (c *Client) ReconfigureKubernetesCluster(ctx context.Context, id string, in KubernetesClusterReconfigure) (*KubernetesCluster, error) {
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodPatch, "/api/kubernetes/"+id+"/config", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpgradeKubernetesCluster starts a rolling upgrade (one minor version jump
// per call, cluster must be "running"). Async — poll until "running".
func (c *Client) UpgradeKubernetesCluster(ctx context.Context, id, version string) (*KubernetesCluster, error) {
	var out KubernetesCluster
	in := map[string]string{"kubernetes_version": version}
	if err := c.Do(ctx, http.MethodPost, "/api/kubernetes/"+id+"/upgrade", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeployKubernetesCluster starts an async kubespray deploy (only from status
// "pending" or "failed"). force bypasses preflight warnings (409 without it).
// Returns immediately with the cluster in "provisioning" — poll until
// "running" or "failed".
func (c *Client) DeployKubernetesCluster(ctx context.Context, id string, force bool) (*KubernetesCluster, error) {
	var q url.Values
	if force {
		q = url.Values{"force": []string{"true"}}
	}
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodPost, "/api/kubernetes/"+id+"/deploy", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DestroyKubernetesCluster starts an async teardown (kubespray reset.yml).
// Allowed from running|failed|destroying|scaling; the backend deletes the
// cluster record when the reset SUCCEEDS, so poll GET until it 404s. A reset
// that does not finish keeps the record as "failed" with the reason.
// For imported clusters without an AWX inventory the record is deleted
// synchronously ({"status": "deregistered"} — response deliberately not
// decoded, its shape differs from the cluster schema).
func (c *Client) DestroyKubernetesCluster(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodPost, "/api/kubernetes/"+id+"/destroy", nil, nil, nil)
}

// DeleteKubernetesCluster deletes the cluster RECORD only. It does not reset
// the nodes, so the backend refuses it (409) for a cluster kubespray ran on:
// Destroy removes those. It serves a never-deployed or imported
// (observe) cluster, and is a no-op 404 after a successful Destroy.
func (c *Client) DeleteKubernetesCluster(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/kubernetes/"+id, nil, nil, nil)
}

// RegisterKubernetesCluster registers an existing cluster read-only from a
// kubeconfig (observe mode). Synchronous — the backend validates the
// credential live (reachability + read-only check) before storing it sealed.
func (c *Client) RegisterKubernetesCluster(ctx context.Context, in ClusterRegisterRequest) (*KubernetesCluster, error) {
	var out KubernetesCluster
	if err := c.Do(ctx, http.MethodPost, "/api/kubernetes/register", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetKubernetesKubeconfig downloads the cluster-admin kubeconfig captured
// after a successful deploy. 404 both when the cluster doesn't exist AND when
// the kubeconfig isn't available yet (deploy unfinished / observe cluster).
func (c *Client) GetKubernetesKubeconfig(ctx context.Context, clusterID string) (*KubeconfigResponse, error) {
	var out KubeconfigResponse
	if err := c.Do(ctx, http.MethodGet, "/api/kubernetes/"+clusterID+"/kubeconfig", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetKubernetesRbacManifest renders the read-only observer RBAC manifest.
// Empty saName/namespace fall back to the server defaults
// ("cloudops-observer" / "kube-system").
func (c *Client) GetKubernetesRbacManifest(ctx context.Context, saName, namespace string) (*RbacManifestResponse, error) {
	q := url.Values{}
	if saName != "" {
		q.Set("sa_name", saName)
	}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	if len(q) == 0 {
		q = nil
	}
	var out RbacManifestResponse
	if err := c.Do(ctx, http.MethodGet, "/api/kubernetes/rbac-manifest", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
