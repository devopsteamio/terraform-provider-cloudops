package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &ServerResource{}
	_ resource.ResourceWithConfigure      = &ServerResource{}
	_ resource.ResourceWithImportState    = &ServerResource{}
	_ resource.ResourceWithValidateConfig = &ServerResource{}
)

func init() { registerResource(NewServerResource) }

// NewServerResource registers cloudops_server.
func NewServerResource() resource.Resource {
	return &ServerResource{}
}

// ServerResource manages a bare-metal server registration.
type ServerResource struct {
	client *client.Client
}

type ServerResourceModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	User     types.String `tfsdk:"user"`
	Ipv4     types.String `tfsdk:"ipv4"`
	Fqdn     types.String `tfsdk:"fqdn"`
	Ipv6     types.String `tfsdk:"ipv6"`
	Notes    types.String `tfsdk:"notes"`
	SSHKeyID types.String `tfsdk:"ssh_key_id"`

	GroupIDs           types.List `tfsdk:"group_ids"`
	SecurityGroupIDs   types.List `tfsdk:"security_group_ids"`
	CleanupAfterCreate types.Bool `tfsdk:"cleanup_after_create"`

	// Provider-local destroy behaviour.
	WipeOnDestroy        types.Bool  `tfsdk:"wipe_on_destroy"`
	DeleteTimeoutMinutes types.Int64 `tfsdk:"delete_timeout_minutes"`

	// BMC out-of-band power credentials (PXE module, /api/pxe/bmc).
	BmcAddress  types.String `tfsdk:"bmc_address"`
	BmcUsername types.String `tfsdk:"bmc_username"`
	BmcPassword types.String `tfsdk:"bmc_password"`
	BmcProtocol types.String `tfsdk:"bmc_protocol"`

	// Update-only API inputs (optional + computed).
	ProbeEnabled     types.Bool   `tfsdk:"probe_enabled"`
	FirewallBackend  types.String `tfsdk:"firewall_backend"`
	StorageEncrypted types.Bool   `tfsdk:"storage_encrypted"`

	// Computed.
	TenantID         types.String `tfsdk:"tenant_id"`
	Status           types.String `tfsdk:"status"`
	ManagementLevel  types.String `tfsdk:"management_level"`
	ValidationStatus types.String `tfsdk:"validation_status"`
	NebulaIP         types.String `tfsdk:"nebula_ip"`
	NebulaEnrolled   types.Bool   `tfsdk:"nebula_enrolled"`
	MacAddress       types.String `tfsdk:"mac_address"`
	TotalCPUCores    types.Int64  `tfsdk:"total_cpu_cores"`
	TotalRamMB       types.Int64  `tfsdk:"total_ram_mb"`
	TotalDiskGB      types.Int64  `tfsdk:"total_disk_gb"`
	CreatedAt        types.String `tfsdk:"created_at"`
	UpdatedAt        types.String `tfsdk:"updated_at"`
}

func (r *ServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (r *ServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A bare-metal server registered with the tenant. Creating one kicks off " +
			"background onboarding (validation, Nebula mesh enrollment, package scan) — the resource " +
			"is usable immediately; onboarding results surface in the computed `status`/`validation_status` " +
			"fields on later refreshes. For virtual machines use `cloudops_virtual_machine` instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Server identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Server name — a single-label RFC1123 hostname (1-63 chars, letters/" +
					"digits/hyphens, no dots). Unique per tenant. Renaming propagates to automation inventories.",
				Required: true,
			},
			"user": schema.StringAttribute{
				MarkdownDescription: "SSH login user the platform connects as (Linux username).",
				Required:            true,
			},
			"ipv4": schema.StringAttribute{
				MarkdownDescription: "IPv4 address. One of `ipv4` or `fqdn` is required.",
				Optional:            true,
			},
			"fqdn": schema.StringAttribute{
				MarkdownDescription: "Fully qualified domain name. One of `ipv4` or `fqdn` is required.",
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
			"ssh_key_id": schema.StringAttribute{
				MarkdownDescription: "ID of a `cloudops_ssh_key` used to access the server. Changing " +
					"it applies in place; **removing** it forces replacement — the API can only " +
					"swap the key, never detach it.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{secfwReplaceIfCleared()},
			},
			"group_ids": schema.ListAttribute{
				MarkdownDescription: "Server group IDs to join **at creation only** — the API does not " +
					"support changing them in place, so any change forces replacement. Prefer " +
					"`cloudops_server_group_membership` for group management; membership drift is NOT " +
					"tracked through this attribute.",
				Optional:      true,
				ElementType:   types.StringType,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"security_group_ids": schema.ListAttribute{
				MarkdownDescription: "Security group IDs assigned **at creation only** (changes force " +
					"replacement). Reassignment after creation lives in the firewall/security-groups API; " +
					"drift is NOT tracked through this attribute.",
				Optional:      true,
				ElementType:   types.StringType,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"cleanup_after_create": schema.BoolAttribute{
				MarkdownDescription: "Opt into the onboarding cleanup scan right after creation. " +
					"Creation-time flag only — changing it later has no effect on an existing server.",
				Optional: true,
			},
			"wipe_on_destroy": schema.BoolAttribute{
				MarkdownDescription: "When `true`, destroy runs the decommission-wipe playbook on the " +
					"machine (removes all CloudOps components) before deleting the record; the delete is " +
					"then asynchronous and Terraform waits for it. Default `false`: the record is deleted " +
					"synchronously and the machine is left untouched.",
				Optional: true,
			},
			"delete_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for an asynchronous (wipe) destroy, in minutes. " +
					"Defaults to `15`. Ignored when `wipe_on_destroy` is not set.",
				Optional: true,
			},
			"bmc_address": schema.StringAttribute{
				MarkdownDescription: "BMC (IPMI/Redfish) address for out-of-band power control. Requires " +
					"`bmc_protocol` (and `bmc_password` on first configuration).",
				Optional: true,
			},
			"bmc_username": schema.StringAttribute{
				MarkdownDescription: "BMC username.",
				Optional:            true,
			},
			"bmc_password": schema.StringAttribute{
				MarkdownDescription: "BMC password. **Write-only**: the API seals it at rest and never " +
					"returns it, so Terraform cannot detect out-of-band changes to it. Required the first " +
					"time BMC credentials are configured; omitting it on later updates keeps the stored secret.",
				Optional:  true,
				Sensitive: true,
			},
			"bmc_protocol": schema.StringAttribute{
				MarkdownDescription: "BMC protocol — `ipmi` or `redfish`.",
				Optional:            true,
			},
			"probe_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the platform's TCP-22 reachability probe is enabled. " +
					"Defaults to `true` for created servers.",
				Optional: true,
				Computed: true,
			},
			"firewall_backend": schema.StringAttribute{
				MarkdownDescription: "Firewall backend on the host: `ovs`, `nftables` or `iptables`. " +
					"Usually auto-detected; set to override.",
				Optional: true,
				Computed: true,
			},
			"storage_encrypted": schema.BoolAttribute{
				MarkdownDescription: "Whether host storage is encrypted. Auto-detected by validation; " +
					"set to override.",
				Optional: true,
				Computed: true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status (`provisioning`, `running`, `online`, `offline`, " +
					"`unknown`, `destroying`, `error`, `failed`). Server-driven; eventually consistent.",
				Computed: true,
			},
			"management_level": schema.StringAttribute{
				MarkdownDescription: "Management ladder rung: `discovered` < `monitored` < `inventoried` " +
					"< `managed`. Servers created through Terraform are `managed`.",
				Computed: true,
			},
			"validation_status": schema.StringAttribute{
				MarkdownDescription: "Onboarding validation: `pending`, `validating`, `passed`, `failed` " +
					"or `not_applicable`. Written by the background onboarding pipeline.",
				Computed: true,
			},
			"nebula_ip": schema.StringAttribute{
				MarkdownDescription: "Overlay (Nebula mesh) IP, once enrolled.",
				Computed:            true,
			},
			"nebula_enrolled": schema.BoolAttribute{
				MarkdownDescription: "Whether the server is enrolled in the Nebula mesh.",
				Computed:            true,
			},
			"mac_address": schema.StringAttribute{
				MarkdownDescription: "MAC address (set by PXE flows or import manifests — read-only here).",
				Computed:            true,
			},
			"total_cpu_cores": schema.Int64Attribute{
				MarkdownDescription: "CPU cores discovered by validation.",
				Computed:            true,
			},
			"total_ram_mb": schema.Int64Attribute{
				MarkdownDescription: "RAM (MB) discovered by validation.",
				Computed:            true,
			},
			"total_disk_gb": schema.Int64Attribute{
				MarkdownDescription: "Disk (GB) discovered by validation.",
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

func (r *ServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg ServerResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if cfg.Ipv4.IsNull() && !cfg.Ipv4.IsUnknown() && cfg.Fqdn.IsNull() && !cfg.Fqdn.IsUnknown() {
		resp.Diagnostics.AddError("Missing address",
			"One of `ipv4` or `fqdn` must be set.")
	}
	computeValidateBMCConfig(cfg.BmcAddress, cfg.BmcUsername, cfg.BmcPassword, cfg.BmcProtocol, resp)
}

// computeValidateBMCConfig enforces BMC attribute consistency for cloudops_server.
func computeValidateBMCConfig(addr, user, pass, proto types.String, resp *resource.ValidateConfigResponse) {
	hasAddr := !addr.IsNull() && !addr.IsUnknown()
	if !proto.IsNull() && !proto.IsUnknown() {
		if v := proto.ValueString(); v != "ipmi" && v != "redfish" {
			resp.Diagnostics.AddAttributeError(path.Root("bmc_protocol"), "Invalid BMC protocol",
				fmt.Sprintf("`bmc_protocol` must be \"ipmi\" or \"redfish\", got %q.", v))
		}
		if addr.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("bmc_protocol"), "Incomplete BMC configuration",
				"`bmc_protocol` requires `bmc_address`.")
		}
	} else if hasAddr && proto.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("bmc_address"), "Incomplete BMC configuration",
			"`bmc_address` requires `bmc_protocol` (\"ipmi\" or \"redfish\").")
	}
	for name, v := range map[string]types.String{"bmc_username": user, "bmc_password": pass} {
		if !v.IsNull() && !v.IsUnknown() && addr.IsNull() && !addr.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Incomplete BMC configuration",
				fmt.Sprintf("`%s` requires `bmc_address`.", name))
		}
	}
}

func (r *ServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ServerCreate{
		Name:               plan.Name.ValueString(),
		User:               plan.User.ValueString(),
		ServerType:         "baremetal",
		Ipv4:               computeStringPtr(plan.Ipv4),
		Fqdn:               computeStringPtr(plan.Fqdn),
		Ipv6:               computeStringPtr(plan.Ipv6),
		Notes:              computeStringPtr(plan.Notes),
		SSHKeyID:           computeStringPtr(plan.SSHKeyID),
		CleanupAfterCreate: plan.CleanupAfterCreate.ValueBool(),
	}
	resp.Diagnostics.Append(computeStringList(ctx, plan.GroupIDs, &in.GroupIDs)...)
	resp.Diagnostics.Append(computeStringList(ctx, plan.SecurityGroupIDs, &in.SecurityGroupIDs)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateServer(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create server", err.Error())
		return
	}

	// Persist state as soon as the object exists so a follow-up failure
	// leaves a tracked (tainted) resource instead of a leak. Work on a copy —
	// applying the response to `plan` itself would null the write-only BMC
	// fields before the SetServerBMC branch below reads them.
	early := plan
	computeApplyServerToModel(&early, created, nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &early)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// probe_enabled / firewall_backend / storage_encrypted are update-only API
	// inputs — apply them with a follow-up PUT when configured.
	post := map[string]any{}
	if !plan.ProbeEnabled.IsUnknown() && !plan.ProbeEnabled.IsNull() {
		post["probe_enabled"] = plan.ProbeEnabled.ValueBool()
	}
	if !plan.FirewallBackend.IsUnknown() && !plan.FirewallBackend.IsNull() {
		post["firewall_backend"] = plan.FirewallBackend.ValueString()
	}
	if !plan.StorageEncrypted.IsUnknown() && !plan.StorageEncrypted.IsNull() {
		post["storage_encrypted"] = plan.StorageEncrypted.ValueBool()
	}
	server := created
	if len(post) > 0 {
		server, err = r.client.UpdateServer(ctx, created.ID, post)
		if err != nil {
			resp.Diagnostics.AddError("Failed to apply server settings after create", err.Error())
			return
		}
	}

	var bmc *client.BMCStatus
	if !plan.BmcAddress.IsNull() && !plan.BmcAddress.IsUnknown() {
		bmc, err = r.client.SetServerBMC(ctx, created.ID, client.BMCCredentialsSet{
			BmcAddress:  plan.BmcAddress.ValueString(),
			BmcUsername: computeStringPtr(plan.BmcUsername),
			BmcPassword: computeStringPtr(plan.BmcPassword),
			BmcProtocol: plan.BmcProtocol.ValueString(),
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to set BMC credentials", err.Error())
			return
		}
	}

	computeApplyServerToModel(&plan, server, bmc)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ServerResourceModel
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
		resp.Diagnostics.AddError("Failed to read server", err.Error())
		return
	}
	if server.ServerType == "virtual" {
		resp.Diagnostics.AddError("Wrong resource type",
			fmt.Sprintf("Server %s is a virtual machine — manage it with cloudops_virtual_machine, not cloudops_server.", server.ID))
		return
	}

	bmc, err := r.client.GetServerBMC(ctx, server.ID)
	if err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to read BMC status", err.Error())
		return
	}

	computeApplyServerToModel(&state, server, bmc)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ServerResourceModel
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
	computeDiffString(fields, "firewall_backend", plan.FirewallBackend, state.FirewallBackend)
	computeDiffBool(fields, "probe_enabled", plan.ProbeEnabled, state.ProbeEnabled)
	computeDiffBool(fields, "storage_encrypted", plan.StorageEncrypted, state.StorageEncrypted)

	server := &client.Server{}
	var err error
	if len(fields) > 0 {
		server, err = r.client.UpdateServer(ctx, state.ID.ValueString(), fields)
		if err != nil {
			resp.Diagnostics.AddError("Failed to update server", err.Error())
			return
		}
	} else {
		server, err = r.client.GetServer(ctx, state.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read server during update", err.Error())
			return
		}
	}

	var bmc *client.BMCStatus
	bmcChanged := !plan.BmcAddress.Equal(state.BmcAddress) ||
		!plan.BmcUsername.Equal(state.BmcUsername) ||
		!plan.BmcPassword.Equal(state.BmcPassword) ||
		!plan.BmcProtocol.Equal(state.BmcProtocol)
	switch {
	case bmcChanged && plan.BmcAddress.IsNull():
		if _, err := r.client.ClearServerBMC(ctx, server.ID); err != nil && !client.IsGone(err) {
			resp.Diagnostics.AddError("Failed to clear BMC credentials", err.Error())
			return
		}
	case bmcChanged:
		bmc, err = r.client.SetServerBMC(ctx, server.ID, client.BMCCredentialsSet{
			BmcAddress:  plan.BmcAddress.ValueString(),
			BmcUsername: computeStringPtr(plan.BmcUsername),
			BmcPassword: computeStringPtr(plan.BmcPassword),
			BmcProtocol: plan.BmcProtocol.ValueString(),
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to update BMC credentials", err.Error())
			return
		}
	default:
		bmc, err = r.client.GetServerBMC(ctx, server.ID)
		if err != nil && !client.IsGone(err) {
			resp.Diagnostics.AddError("Failed to read BMC status", err.Error())
			return
		}
	}

	computeApplyServerToModel(&plan, server, bmc)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wipe := state.WipeOnDestroy.ValueBool()
	id := state.ID.ValueString()
	if err := r.client.DeleteServer(ctx, id, wipe); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to delete server", err.Error())
		return
	}
	if wipe {
		// Wipe deletes are async: the row lingers in status "destroying" until
		// the decommission task finishes, then 404s.
		timeout := computeMinutesOr(state.DeleteTimeoutMinutes, 15)
		if err := computeWaitServerGone(ctx, r.client, id, timeout); err != nil {
			resp.Diagnostics.AddError("Server wipe/decommission did not finish", err.Error())
		}
	}
}

func (r *ServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// computeApplyServerToModel maps a ServerResponse (+ optional BMC status) onto
// the resource model. Config-only fields (group_ids, security_group_ids,
// cleanup_after_create, wipe_on_destroy, delete_timeout_minutes, bmc_password)
// are left untouched — the API does not echo them.
func computeApplyServerToModel(m *ServerResourceModel, s *client.Server, bmc *client.BMCStatus) {
	m.ID = types.StringValue(s.ID)
	m.Name = types.StringValue(s.Name)
	m.User = types.StringValue(s.User)
	m.Ipv4 = stringOrNull(s.Ipv4)
	m.Fqdn = stringOrNull(s.Fqdn)
	m.Ipv6 = stringOrNull(s.Ipv6)
	m.Notes = stringOrNull(s.Notes)
	m.SSHKeyID = stringOrNull(s.SSHKeyID)
	m.ProbeEnabled = types.BoolValue(s.ProbeEnabled)
	m.FirewallBackend = stringOrNull(s.FirewallBackend)
	m.StorageEncrypted = computeBoolOrNull(s.StorageEncrypted)
	m.TenantID = types.StringValue(s.TenantID)
	m.Status = stringOrNull(s.Status)
	m.ManagementLevel = stringOrNull(s.ManagementLevel)
	m.ValidationStatus = stringOrNull(s.ValidationStatus)
	m.NebulaIP = stringOrNull(s.NebulaIP)
	m.NebulaEnrolled = types.BoolValue(s.NebulaEnrolled)
	m.MacAddress = stringOrNull(s.MacAddress)
	m.TotalCPUCores = computeInt64OrNull(s.TotalCPUCores)
	m.TotalRamMB = computeInt64OrNull(s.TotalRamMB)
	m.TotalDiskGB = computeInt64OrNull(s.TotalDiskGB)
	m.CreatedAt = types.StringValue(s.CreatedAt)
	m.UpdatedAt = types.StringValue(s.UpdatedAt)

	if bmc != nil && bmc.Configured {
		m.BmcAddress = stringOrNull(bmc.BmcAddress)
		m.BmcUsername = stringOrNull(bmc.BmcUsername)
		m.BmcProtocol = stringOrNull(bmc.BmcProtocol)
	} else {
		m.BmcAddress = types.StringNull()
		m.BmcUsername = types.StringNull()
		m.BmcProtocol = types.StringNull()
	}
	if m.BmcPassword.IsUnknown() {
		m.BmcPassword = types.StringNull()
	}
}

// --- compute family shared helpers ------------------------------------------

// computeStringPtr converts a types.String to *string (nil when null/unknown).
func computeStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return ptr(v.ValueString())
}

// computeInt64Ptr converts a types.Int64 to *int64 (nil when null/unknown).
func computeInt64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return ptr(v.ValueInt64())
}

// computeBoolOrNull maps an API *bool to types.Bool.
func computeBoolOrNull(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}

// computeInt64OrNull maps an API *int64 to types.Int64.
func computeInt64OrNull(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}

// computeStringList extracts a types.List of strings into out (no-op when null).
func computeStringList(ctx context.Context, l types.List, out *[]string) diag.Diagnostics {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	return l.ElementsAs(ctx, out, false)
}

// computeDiffString adds key to fields when plan differs from state — the
// value, or nil to clear (the API treats explicit null as "clear this field").
func computeDiffString(fields map[string]any, key string, plan, state types.String) {
	if plan.IsUnknown() || plan.Equal(state) {
		return
	}
	if plan.IsNull() {
		fields[key] = nil
		return
	}
	fields[key] = plan.ValueString()
}

// computeDiffInt64 is computeDiffString for Int64 attributes.
func computeDiffInt64(fields map[string]any, key string, plan, state types.Int64) {
	if plan.IsUnknown() || plan.Equal(state) {
		return
	}
	if plan.IsNull() {
		fields[key] = nil
		return
	}
	fields[key] = plan.ValueInt64()
}

// computeDiffBool is computeDiffString for Bool attributes.
func computeDiffBool(fields map[string]any, key string, plan, state types.Bool) {
	if plan.IsUnknown() || plan.Equal(state) {
		return
	}
	if plan.IsNull() {
		fields[key] = nil
		return
	}
	fields[key] = plan.ValueBool()
}

// computeMinutesOr returns v as a duration, or def minutes when v is null.
func computeMinutesOr(v types.Int64, def int64) time.Duration {
	m := def
	if !v.IsNull() && !v.IsUnknown() && v.ValueInt64() > 0 {
		m = v.ValueInt64()
	}
	return time.Duration(m) * time.Minute
}

// computeWaitServerGone polls until GET /api/servers/{id} 404s (async deletes:
// VM destroy, baremetal wipe). A terminal "error" status fails the wait.
func computeWaitServerGone(ctx context.Context, c *client.Client, id string, timeout time.Duration) error {
	return client.WaitFor(ctx, timeout, 5*time.Second, "server "+id+" deletion",
		func(ctx context.Context) (client.WaitState, error) {
			s, err := c.GetServer(ctx, id)
			if err != nil {
				if client.IsNotFound(err) {
					return client.WaitState{Done: true}, nil
				}
				return client.WaitState{}, err
			}
			if s.Status == "error" || s.Status == "failed" {
				return client.WaitState{}, fmt.Errorf("decommission of server %s failed (status %q) — inspect the server in the console", id, s.Status)
			}
			return client.WaitState{Status: s.Status}, nil
		})
}

// computeJSONEqual reports whether two JSON documents are semantically equal.
func computeJSONEqual(a, b string) bool {
	var av, bv any
	if err := json.Unmarshal([]byte(a), &av); err != nil {
		return false
	}
	if err := json.Unmarshal([]byte(b), &bv); err != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}
