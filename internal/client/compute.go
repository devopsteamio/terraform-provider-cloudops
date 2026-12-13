package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// --- Servers (/api/servers) -------------------------------------------------

// ServerGroupRef is the lightweight group reference embedded in server
// responses (ServerResponse.groups).
type ServerGroupRef struct {
	GroupID    string `json:"group_id"`
	GroupName  string `json:"group_name"`
	GroupType  string `json:"group_type"`
	AwxGroupID *int64 `json:"awx_group_id"`
}

// Server is the tenant API's ServerResponse. Nullable strings decode to ""
// (JSON null leaves the zero value); nullable numerics/bools use pointers.
type Server struct {
	ID                string           `json:"id"`
	TenantID          string           `json:"tenant_id"`
	Name              string           `json:"name"`
	Fqdn              string           `json:"fqdn"`
	Ipv4              string           `json:"ipv4"`
	Ipv6              string           `json:"ipv6"`
	User              string           `json:"user"`
	Status            string           `json:"status"`
	Notes             string           `json:"notes"`
	ServerType        string           `json:"server_type"`
	SSHKeyID          string           `json:"ssh_key_id"`
	HostServerID      string           `json:"host_server_id"`
	NetworkID         string           `json:"network_id"`
	Vcpus             *int64           `json:"vcpus"`
	RamMB             *int64           `json:"ram_mb"`
	DiskGB            *int64           `json:"disk_gb"`
	OsImage           string           `json:"os_image"`
	NetworkBridge     string           `json:"network_bridge"`
	VncPort           *int64           `json:"vnc_port"`
	BootOrder         string           `json:"boot_order"`
	MacAddress        string           `json:"mac_address"`
	ProvisionedViaPxe bool             `json:"provisioned_via_pxe"`
	TotalCPUCores     *int64           `json:"total_cpu_cores"`
	TotalRamMB        *int64           `json:"total_ram_mb"`
	TotalDiskGB       *int64           `json:"total_disk_gb"`
	StorageEncrypted  *bool            `json:"storage_encrypted"`
	ValidationStatus  string           `json:"validation_status"`
	ValidationMessage string           `json:"validation_message"`
	NebulaIP          string           `json:"nebula_ip"`
	NebulaEnrolled    bool             `json:"nebula_enrolled"`
	FirewallBackend   string           `json:"firewall_backend"`
	MonitoringEnabled bool             `json:"monitoring_enabled"`
	NodeExporterPort  *int64           `json:"node_exporter_port"`
	ManagementLevel   string           `json:"management_level"`
	ImportSource      string           `json:"import_source"`
	ProbeEnabled      bool             `json:"probe_enabled"`
	Groups            []ServerGroupRef `json:"groups"`
	CreatedAt         string           `json:"created_at"`
	UpdatedAt         string           `json:"updated_at"`
}

// ServerCreate is the POST /api/servers/ body. server_type "virtual" turns
// this into a VM create (host_server_id + os_image + ssh_key_id required).
type ServerCreate struct {
	Name               string   `json:"name"`
	User               string   `json:"user"`
	Fqdn               *string  `json:"fqdn,omitempty"`
	Ipv4               *string  `json:"ipv4,omitempty"`
	Ipv6               *string  `json:"ipv6,omitempty"`
	Notes              *string  `json:"notes,omitempty"`
	GroupIDs           []string `json:"group_ids,omitempty"`
	SecurityGroupIDs   []string `json:"security_group_ids,omitempty"`
	SSHKeyID           *string  `json:"ssh_key_id,omitempty"`
	ServerType         string   `json:"server_type,omitempty"`
	HostServerID       *string  `json:"host_server_id,omitempty"`
	Vcpus              *int64   `json:"vcpus,omitempty"`
	RamMB              *int64   `json:"ram_mb,omitempty"`
	DiskGB             *int64   `json:"disk_gb,omitempty"`
	OsImage            *string  `json:"os_image,omitempty"`
	NetworkBridge      *string  `json:"network_bridge,omitempty"`
	VncPort            *int64   `json:"vnc_port,omitempty"`
	BootOrder          *string  `json:"boot_order,omitempty"`
	NetworkID          *string  `json:"network_id,omitempty"`
	CleanupAfterCreate bool     `json:"cleanup_after_create,omitempty"`
}

func (c *Client) CreateServer(ctx context.Context, in ServerCreate) (*Server, error) {
	var out Server
	if err := c.Do(ctx, http.MethodPost, "/api/servers/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetServer(ctx context.Context, id string) (*Server, error) {
	var out Server
	if err := c.Do(ctx, http.MethodGet, "/api/servers/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateServer PUTs a partial update. The backend uses Pydantic exclude_unset
// semantics: omitted keys stay untouched, explicit JSON null clears a field.
// Callers pass only the keys they mean to change (API field names exactly),
// with nil to clear — a typed struct with omitempty could never send a null.
func (c *Client) UpdateServer(ctx context.Context, id string, fields map[string]any) (*Server, error) {
	var out Server
	if err := c.Do(ctx, http.MethodPut, "/api/servers/"+id, nil, fields, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteServer removes a server. wipe=false on bare metal is synchronous;
// wipe=true (bare metal) and any VM delete are asynchronous — the row lingers
// in status "destroying" until the decommission task finishes, so callers
// should poll GetServer until 404 (see WaitFor).
func (c *Client) DeleteServer(ctx context.Context, id string, wipe bool) error {
	q := url.Values{"wipe": []string{strconv.FormatBool(wipe)}}
	return c.Do(ctx, http.MethodDelete, "/api/servers/"+id, q, nil, nil)
}

// ProvisionServer (re-)triggers VM provisioning. 409 = already provisioning,
// 503 = provision template not yet synced in AWX.
func (c *Client) ProvisionServer(ctx context.Context, id string) (*Server, error) {
	var out Server
	if err := c.Do(ctx, http.MethodPost, "/api/servers/"+id+"/provision", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListServers returns all servers, transparently paging /api/servers/
// (limit/offset, no total in the envelope — page until a short page).
// serverType optionally filters "baremetal" | "virtual".
func (c *Client) ListServers(ctx context.Context, serverType string) ([]Server, error) {
	const pageSize = 1000
	var all []Server
	for offset := 0; ; offset += pageSize {
		q := url.Values{
			"limit":  []string{strconv.Itoa(pageSize)},
			"offset": []string{strconv.Itoa(offset)},
		}
		if serverType != "" {
			q.Set("type", serverType)
		}
		var out struct {
			Servers []Server `json:"servers"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/servers/", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Servers...)
		if len(out.Servers) < pageSize {
			return all, nil
		}
	}
}

// --- BMC power credentials (/api/pxe/bmc) -----------------------------------

// BMCStatus is the redacted BMC config for a server — never carries the
// password (it is sealed at rest and write-only through the API).
type BMCStatus struct {
	ServerID    string `json:"server_id"`
	Configured  bool   `json:"configured"`
	BmcAddress  string `json:"bmc_address"`
	BmcUsername string `json:"bmc_username"`
	BmcProtocol string `json:"bmc_protocol"`
}

// BMCCredentialsSet is the PUT /api/pxe/bmc/{server_id} body. BmcPassword is
// optional on re-set (keeps the stored secret) but required on first set.
type BMCCredentialsSet struct {
	BmcAddress  string  `json:"bmc_address"`
	BmcUsername *string `json:"bmc_username,omitempty"`
	BmcPassword *string `json:"bmc_password,omitempty"`
	BmcProtocol string  `json:"bmc_protocol"`
}

func (c *Client) GetServerBMC(ctx context.Context, serverID string) (*BMCStatus, error) {
	var out BMCStatus
	if err := c.Do(ctx, http.MethodGet, "/api/pxe/bmc/"+serverID, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SetServerBMC(ctx context.Context, serverID string, in BMCCredentialsSet) (*BMCStatus, error) {
	var out BMCStatus
	if err := c.Do(ctx, http.MethodPut, "/api/pxe/bmc/"+serverID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ClearServerBMC(ctx context.Context, serverID string) (*BMCStatus, error) {
	var out BMCStatus
	if err := c.Do(ctx, http.MethodDelete, "/api/pxe/bmc/"+serverID, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// --- Server groups (/api/groups) --------------------------------------------

// ServerInGroup is the lightweight server reference in group detail responses.
type ServerInGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Ipv4      string `json:"ipv4"`
	Fqdn      string `json:"fqdn"`
	AwxHostID *int64 `json:"awx_host_id"`
}

// ServerGroup is the API's GroupResponse / GroupDetailResponse. NOTE the
// request/response asymmetry: the create/update field is "group_name" but
// responses carry "name". Servers is only populated by the detail endpoint.
type ServerGroup struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	GroupType      string          `json:"group_type"`
	Description    string          `json:"description"`
	AwxGroupID     *int64          `json:"awx_group_id"`
	AwxInventoryID *int64          `json:"awx_inventory_id"`
	Configuration  map[string]any  `json:"configuration"`
	TenantID       string          `json:"tenant_id"`
	ServerCount    int64           `json:"server_count"`
	Servers        []ServerInGroup `json:"servers"`
	CreatedAt      string          `json:"created_at"`
	UpdatedAt      string          `json:"updated_at"`
}

// ServerGroupCreate is the POST /api/groups/ body.
type ServerGroupCreate struct {
	GroupName     string         `json:"group_name"`
	GroupType     string         `json:"group_type"`
	Description   string         `json:"description"`
	Configuration map[string]any `json:"configuration"`
}

// ServerGroupUpdate is the PUT /api/groups/{id} body; nil fields are omitted
// (kept). Configuration is a pointer so an explicit empty map can be sent.
type ServerGroupUpdate struct {
	GroupName     *string         `json:"group_name,omitempty"`
	Description   *string         `json:"description,omitempty"`
	Configuration *map[string]any `json:"configuration,omitempty"`
}

func (c *Client) CreateServerGroup(ctx context.Context, in ServerGroupCreate) (*ServerGroup, error) {
	var out ServerGroup
	if err := c.Do(ctx, http.MethodPost, "/api/groups/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetServerGroup returns the group detail, including the member servers list.
func (c *Client) GetServerGroup(ctx context.Context, id string) (*ServerGroup, error) {
	var out ServerGroup
	if err := c.Do(ctx, http.MethodGet, "/api/groups/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateServerGroup PUTs a partial group update. Backend quirk: every service
// ValueError on this route surfaces as 404, even pure validation failures.
func (c *Client) UpdateServerGroup(ctx context.Context, id string, in ServerGroupUpdate) (*ServerGroup, error) {
	var out ServerGroup
	if err := c.Do(ctx, http.MethodPut, "/api/groups/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteServerGroup(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/groups/"+id, nil, nil, nil)
}

func (c *Client) ListServerGroups(ctx context.Context) ([]ServerGroup, error) {
	var out struct {
		Groups []ServerGroup `json:"groups"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/groups/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Groups, nil
}

// --- Group membership (/api/groups/{gid}/servers) ---------------------------

// AddServerToGroup attaches a server to a group. The backend maps both
// not-found and already-a-member to 400 on this route.
func (c *Client) AddServerToGroup(ctx context.Context, groupID, serverID string) error {
	in := map[string]string{"server_id": serverID}
	return c.Do(ctx, http.MethodPost, fmt.Sprintf("/api/groups/%s/servers", groupID), nil, in, nil)
}

// RemoveServerFromGroup detaches a server from a group. Not-in-group is a 400
// with detail "Server not in this group".
func (c *Client) RemoveServerFromGroup(ctx context.Context, groupID, serverID string) error {
	return c.Do(ctx, http.MethodDelete, fmt.Sprintf("/api/groups/%s/servers/%s", groupID, serverID), nil, nil, nil)
}
