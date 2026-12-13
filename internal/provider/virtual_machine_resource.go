package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &VirtualMachineResource{}
	_ resource.ResourceWithConfigure      = &VirtualMachineResource{}
	_ resource.ResourceWithImportState    = &VirtualMachineResource{}
	_ resource.ResourceWithValidateConfig = &VirtualMachineResource{}
)

func init() { registerResource(NewVirtualMachineResource) }

// NewVirtualMachineResource registers cloudops_virtual_machine.
func NewVirtualMachineResource() resource.Resource {
	return &VirtualMachineResource{}
}

// VirtualMachineResource manages a libvirt VM on a tenant bare-metal host.
type VirtualMachineResource struct {
	client *client.Client
}

type VirtualMachineResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	User         types.String `tfsdk:"user"`
	HostServerID types.String `tfsdk:"host_server_id"`
	OsImage      types.String `tfsdk:"os_image"`
	SSHKeyID     types.String `tfsdk:"ssh_key_id"`

	Ipv4      types.String `tfsdk:"ipv4"`
	Fqdn      types.String `tfsdk:"fqdn"`
	Ipv6      types.String `tfsdk:"ipv6"`
	Notes     types.String `tfsdk:"notes"`
	NetworkID types.String `tfsdk:"network_id"`

	Vcpus         types.Int64  `tfsdk:"vcpus"`
	RamMB         types.Int64  `tfsdk:"ram_mb"`
	DiskGB        types.Int64  `tfsdk:"disk_gb"`
	NetworkBridge types.String `tfsdk:"network_bridge"`
	VncPort       types.Int64  `tfsdk:"vnc_port"`
	BootOrder     types.String `tfsdk:"boot_order"`

	CreateTimeoutMinutes types.Int64 `tfsdk:"create_timeout_minutes"`
	DeleteTimeoutMinutes types.Int64 `tfsdk:"delete_timeout_minutes"`

	// Computed.
	TenantID       types.String `tfsdk:"tenant_id"`
	Status         types.String `tfsdk:"status"`
	NebulaIP       types.String `tfsdk:"nebula_ip"`
	NebulaEnrolled types.Bool   `tfsdk:"nebula_enrolled"`
	CreatedAt      types.String `tfsdk:"created_at"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

func (r *VirtualMachineResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_machine"
}

func (r *VirtualMachineResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A virtual machine on one of the tenant's bare-metal hosts. Creation is " +
			"asynchronous: the platform launches a provisioning job (cloud-init + virt-install) and " +
			"Terraform waits until the VM reports `running` (see `create_timeout_minutes`). The injected " +
			"SSH key is the **sole** credential — password auth is disabled in cloud-init. " +
			"\n\n-> The platform currently has **no power on/off/reboot API** for VMs — power control " +
			"is done through automation job templates. There is also no live resize: changing " +
			"`vcpus`/`ram_mb`/`disk_gb`/`os_image` updates the stored spec only and does not touch the " +
			"running VM until it is re-provisioned outside Terraform.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "VM identifier (UUID) — VMs are servers with `server_type = virtual`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "VM name — single-label RFC1123 hostname, unique per tenant.",
				Required:            true,
			},
			"user": schema.StringAttribute{
				MarkdownDescription: "Login user created by cloud-init (SSH key injected for it).",
				Required:            true,
			},
			"host_server_id": schema.StringAttribute{
				MarkdownDescription: "ID of the bare-metal `cloudops_server` to run on. Must be a managed " +
					"bare metal in the tenant. Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"os_image": schema.StringAttribute{
				MarkdownDescription: "OS image name on the host (safe filename, no slashes). Changing it " +
					"after creation updates the record only — it does NOT reinstall the VM.",
				Required: true,
			},
			"ssh_key_id": schema.StringAttribute{
				MarkdownDescription: "ID of a `cloudops_ssh_key` injected via cloud-init. Required — a VM " +
					"without a key would be permanently unreachable. **Stored-spec-only after " +
					"creation**: the key is injected once at provision time, so changing this on a " +
					"live VM only swaps the platform's automation credential — the VM itself keeps " +
					"trusting the old key, and platform jobs will fail to authenticate until the " +
					"new public key is added to the VM out-of-band (or the VM is replaced).",
				Required: true,
			},
			"ipv4": schema.StringAttribute{
				MarkdownDescription: "IPv4 address. Optional when `network_id` is set (auto-allocated " +
					"from the network's range); otherwise one of `ipv4` or `fqdn` is required. When both " +
					"`network_id` and `ipv4` are set, `ipv4` is a requested address.",
				Optional: true,
				Computed: true,
			},
			"fqdn": schema.StringAttribute{
				MarkdownDescription: "Fully qualified domain name.",
				Optional:            true,
			},
			"ipv6": schema.StringAttribute{
				MarkdownDescription: "IPv6 address.",
				Optional:            true,
			},
			"notes": schema.StringAttribute{
				MarkdownDescription: "Free-form notes.",
				Optional:            true,
			},
			"network_id": schema.StringAttribute{
				MarkdownDescription: "Tenant network to attach to. Triggers IP auto-allocation at create " +
					"(bridge CIDR or Nebula overlay).",
				Optional: true,
			},
			"vcpus": schema.Int64Attribute{
				MarkdownDescription: "Virtual CPUs. Post-create changes update the stored spec only (no live resize).",
				Optional:            true,
			},
			"ram_mb": schema.Int64Attribute{
				MarkdownDescription: "RAM in MB. Post-create changes update the stored spec only (no live resize).",
				Optional:            true,
			},
			"disk_gb": schema.Int64Attribute{
				MarkdownDescription: "Disk in GB. Post-create changes update the stored spec only (no live resize).",
				Optional:            true,
			},
			"network_bridge": schema.StringAttribute{
				MarkdownDescription: "Host bridge interface name (max 15 chars). Overridden by " +
					"`network_id` allocation for bridge networks.",
				Optional: true,
				Computed: true,
			},
			"vnc_port": schema.Int64Attribute{
				MarkdownDescription: "VNC port (informational — no console endpoint exists yet).",
				Optional:            true,
				Computed:            true,
			},
			"boot_order": schema.StringAttribute{
				MarkdownDescription: "Comma-separated boot devices from `hd`, `network`, `cdrom`, `fd`. " +
					"Defaults to `hd,network`.",
				Optional: true,
				Computed: true,
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for provisioning to reach `running`, in minutes. " +
					"Defaults to `30`.",
				Optional: true,
			},
			"delete_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the asynchronous destroy (virsh undefine on " +
					"the host) to finish, in minutes. Defaults to `15`.",
				Optional: true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "VM status: `provisioning` → `running` | `failed`; `destroying` " +
					"during delete. Server-driven.",
				Computed: true,
			},
			"nebula_ip": schema.StringAttribute{
				MarkdownDescription: "Overlay (Nebula mesh) IP, once enrolled.",
				Computed:            true,
			},
			"nebula_enrolled": schema.BoolAttribute{
				MarkdownDescription: "Whether the VM is enrolled in the Nebula mesh.",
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

func (r *VirtualMachineResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg VirtualMachineResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	known := func(v types.String) bool { return !v.IsNull() || v.IsUnknown() }
	if !known(cfg.Ipv4) && !known(cfg.Fqdn) && !known(cfg.NetworkID) {
		resp.Diagnostics.AddError("Missing address",
			"Set `network_id` (auto-allocated IP) or one of `ipv4`/`fqdn`.")
	}
}

func (r *VirtualMachineResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VirtualMachineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan VirtualMachineResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ServerCreate{
		Name:          plan.Name.ValueString(),
		User:          plan.User.ValueString(),
		ServerType:    "virtual",
		HostServerID:  computeStringPtr(plan.HostServerID),
		OsImage:       computeStringPtr(plan.OsImage),
		SSHKeyID:      computeStringPtr(plan.SSHKeyID),
		Ipv4:          computeStringPtr(plan.Ipv4),
		Fqdn:          computeStringPtr(plan.Fqdn),
		Ipv6:          computeStringPtr(plan.Ipv6),
		Notes:         computeStringPtr(plan.Notes),
		NetworkID:     computeStringPtr(plan.NetworkID),
		Vcpus:         computeInt64Ptr(plan.Vcpus),
		RamMB:         computeInt64Ptr(plan.RamMB),
		DiskGB:        computeInt64Ptr(plan.DiskGB),
		NetworkBridge: computeStringPtr(plan.NetworkBridge),
		VncPort:       computeInt64Ptr(plan.VncPort),
		BootOrder:     computeStringPtr(plan.BootOrder),
	}

	created, err := r.client.CreateServer(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create virtual machine", err.Error())
		return
	}

	// Persist state immediately: from here on failures taint rather than leak.
	computeApplyVMToModel(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The backend silently skips provisioning when the provision job template
	// is not yet synced (the VM row just sits there without a status). Kick it
	// explicitly in that case; 409 means a provision is already in flight.
	if created.Status != "provisioning" && created.Status != "running" {
		if _, err := r.client.ProvisionServer(ctx, created.ID); err != nil {
			var apiErr *client.APIError
			if !(errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict) {
				resp.Diagnostics.AddError("Failed to start VM provisioning",
					fmt.Sprintf("The VM record %s exists but provisioning could not be started: %s", created.ID, err.Error()))
				return
			}
		}
	}

	timeout := computeMinutesOr(plan.CreateTimeoutMinutes, 30)
	err = client.WaitFor(ctx, timeout, 10*time.Second, "virtual machine "+created.ID+" provisioning",
		func(ctx context.Context) (client.WaitState, error) {
			s, gerr := r.client.GetServer(ctx, created.ID)
			if gerr != nil {
				return client.WaitState{}, gerr
			}
			switch s.Status {
			case "running", "online":
				return client.WaitState{Done: true}, nil
			case "failed", "error":
				return client.WaitState{}, fmt.Errorf("provisioning of VM %s finished in status %q — check the provisioning job logs on the host", created.ID, s.Status)
			}
			return client.WaitState{Status: s.Status}, nil
		})
	if err != nil {
		resp.Diagnostics.AddError("Virtual machine did not become running", err.Error())
		return
	}

	final, err := r.client.GetServer(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read virtual machine after provisioning", err.Error())
		return
	}
	computeApplyVMToModel(&plan, final)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VirtualMachineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state VirtualMachineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	server, err := r.client.GetServer(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read virtual machine", err.Error())
		return
	}
	if server.ServerType != "virtual" {
		resp.Diagnostics.AddError("Wrong resource type",
			fmt.Sprintf("Server %s is bare metal — manage it with cloudops_server, not cloudops_virtual_machine.", server.ID))
		return
	}

	computeApplyVMToModel(&state, server)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *VirtualMachineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state VirtualMachineResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fields := map[string]any{}
	computeDiffString(fields, "name", plan.Name, state.Name)
	computeDiffString(fields, "user", plan.User, state.User)
	computeDiffString(fields, "ipv4", plan.Ipv4, state.Ipv4)
	computeDiffString(fields, "fqdn", plan.Fqdn, state.Fqdn)
	computeDiffString(fields, "ipv6", plan.Ipv6, state.Ipv6)
	computeDiffString(fields, "notes", plan.Notes, state.Notes)
	computeDiffString(fields, "ssh_key_id", plan.SSHKeyID, state.SSHKeyID)
	computeDiffString(fields, "os_image", plan.OsImage, state.OsImage)
	computeDiffString(fields, "network_bridge", plan.NetworkBridge, state.NetworkBridge)
	computeDiffString(fields, "boot_order", plan.BootOrder, state.BootOrder)
	computeDiffString(fields, "network_id", plan.NetworkID, state.NetworkID)
	computeDiffInt64(fields, "vcpus", plan.Vcpus, state.Vcpus)
	computeDiffInt64(fields, "ram_mb", plan.RamMB, state.RamMB)
	computeDiffInt64(fields, "disk_gb", plan.DiskGB, state.DiskGB)
	computeDiffInt64(fields, "vnc_port", plan.VncPort, state.VncPort)

	var server *client.Server
	var err error
	if len(fields) > 0 {
		server, err = r.client.UpdateServer(ctx, state.ID.ValueString(), fields)
		if err != nil {
			resp.Diagnostics.AddError("Failed to update virtual machine", err.Error())
			return
		}
	} else {
		server, err = r.client.GetServer(ctx, state.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read virtual machine during update", err.Error())
			return
		}
	}

	computeApplyVMToModel(&plan, server)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VirtualMachineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state VirtualMachineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	if err := r.client.DeleteServer(ctx, id, false); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to delete virtual machine", err.Error())
		return
	}
	// VM deletes are always async: the durable decommission task destroys the
	// domain on the host, then removes the row.
	timeout := computeMinutesOr(state.DeleteTimeoutMinutes, 15)
	if err := computeWaitServerGone(ctx, r.client, id, timeout); err != nil {
		resp.Diagnostics.AddError("Virtual machine destroy did not finish", err.Error())
	}
}

func (r *VirtualMachineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// computeApplyVMToModel maps a ServerResponse onto the VM model. Config-only
// fields (create/delete timeouts) are left untouched.
func computeApplyVMToModel(m *VirtualMachineResourceModel, s *client.Server) {
	m.ID = types.StringValue(s.ID)
	m.Name = types.StringValue(s.Name)
	m.User = types.StringValue(s.User)
	m.HostServerID = stringOrNull(s.HostServerID)
	m.OsImage = stringOrNull(s.OsImage)
	m.SSHKeyID = stringOrNull(s.SSHKeyID)
	m.Ipv4 = stringOrNull(s.Ipv4)
	m.Fqdn = stringOrNull(s.Fqdn)
	m.Ipv6 = stringOrNull(s.Ipv6)
	m.Notes = stringOrNull(s.Notes)
	m.NetworkID = stringOrNull(s.NetworkID)
	m.Vcpus = computeInt64OrNull(s.Vcpus)
	m.RamMB = computeInt64OrNull(s.RamMB)
	m.DiskGB = computeInt64OrNull(s.DiskGB)
	m.NetworkBridge = stringOrNull(s.NetworkBridge)
	m.VncPort = computeInt64OrNull(s.VncPort)
	m.BootOrder = stringOrNull(s.BootOrder)
	m.TenantID = types.StringValue(s.TenantID)
	m.Status = stringOrNull(s.Status)
	m.NebulaIP = stringOrNull(s.NebulaIP)
	m.NebulaEnrolled = types.BoolValue(s.NebulaEnrolled)
	m.CreatedAt = types.StringValue(s.CreatedAt)
	m.UpdatedAt = types.StringValue(s.UpdatedAt)
}
