package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// computeValidGroupTypes mirrors the backend's VALID_GROUP_TYPES list.
var computeValidGroupTypes = []string{
	"firewall", "k8s", "database", "monitoring", "loadbalancer", "web", "app", "custom",
}

var (
	_ resource.Resource                   = &ServerGroupResource{}
	_ resource.ResourceWithConfigure      = &ServerGroupResource{}
	_ resource.ResourceWithImportState    = &ServerGroupResource{}
	_ resource.ResourceWithValidateConfig = &ServerGroupResource{}
)

func init() { registerResource(NewServerGroupResource) }

// NewServerGroupResource registers cloudops_server_group.
func NewServerGroupResource() resource.Resource {
	return &ServerGroupResource{}
}

// ServerGroupResource manages a server group (inventory group + config JSON).
type ServerGroupResource struct {
	client *client.Client
}

type ServerGroupResourceModel struct {
	ID            types.String `tfsdk:"id"`
	GroupName     types.String `tfsdk:"group_name"`
	GroupType     types.String `tfsdk:"group_type"`
	Description   types.String `tfsdk:"description"`
	Configuration types.String `tfsdk:"configuration"`
	TenantID      types.String `tfsdk:"tenant_id"`
	ServerCount   types.Int64  `tfsdk:"server_count"`
	CreatedAt     types.String `tfsdk:"created_at"`
	UpdatedAt     types.String `tfsdk:"updated_at"`
}

func (r *ServerGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_group"
}

func (r *ServerGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A server group — a typed collection of servers used for automation " +
			"inventory grouping and group-wide job runs, with an attached JSON configuration blob. " +
			"Manage membership with `cloudops_server_group_membership`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Group identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"group_name": schema.StringAttribute{
				MarkdownDescription: "Group name. (API asymmetry: sent as `group_name`, returned as `name` " +
					"— the provider maps this transparently.)",
				Required: true,
			},
			"group_type": schema.StringAttribute{
				MarkdownDescription: "Group type — one of `" + strings.Join(computeValidGroupTypes, "`, `") +
					"`. Cannot be changed after creation (forces replacement).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Defaults to an empty string.",
				Optional:            true,
				Computed:            true,
			},
			"configuration": schema.StringAttribute{
				MarkdownDescription: "Arbitrary JSON object with group configuration (stored as JSONB). " +
					"Use `jsonencode(...)`. Defaults to `{}`.",
				Optional: true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"server_count": schema.Int64Attribute{
				MarkdownDescription: "Number of member servers.",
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

func (r *ServerGroupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg ServerGroupResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfg.GroupType.IsNull() && !cfg.GroupType.IsUnknown() {
		valid := false
		for _, t := range computeValidGroupTypes {
			if cfg.GroupType.ValueString() == t {
				valid = true
				break
			}
		}
		if !valid {
			resp.Diagnostics.AddAttributeError(path.Root("group_type"), "Invalid group type",
				fmt.Sprintf("%q is not a valid group type. Valid: %s.",
					cfg.GroupType.ValueString(), strings.Join(computeValidGroupTypes, ", ")))
		}
	}
	if !cfg.Configuration.IsNull() && !cfg.Configuration.IsUnknown() {
		var m map[string]any
		if err := json.Unmarshal([]byte(cfg.Configuration.ValueString()), &m); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("configuration"), "Invalid configuration JSON",
				fmt.Sprintf("`configuration` must be a JSON object (use jsonencode): %s", err))
		}
	}
}

func (r *ServerGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// computeGroupConfigMap parses the configuration attribute into the API map.
func computeGroupConfigMap(v types.String) (map[string]any, error) {
	m := map[string]any{}
	if v.IsNull() || v.IsUnknown() {
		return m, nil
	}
	if err := json.Unmarshal([]byte(v.ValueString()), &m); err != nil {
		return nil, fmt.Errorf("configuration is not a JSON object: %w", err)
	}
	return m, nil
}

func (r *ServerGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ServerGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cfgMap, err := computeGroupConfigMap(plan.Configuration)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("configuration"), "Invalid configuration JSON", err.Error())
		return
	}
	created, err := r.client.CreateServerGroup(ctx, client.ServerGroupCreate{
		GroupName:     plan.GroupName.ValueString(),
		GroupType:     plan.GroupType.ValueString(),
		Description:   plan.Description.ValueString(),
		Configuration: cfgMap,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create server group", err.Error())
		return
	}
	computeApplyGroupToModel(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ServerGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetServerGroup(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read server group", err.Error())
		return
	}
	computeApplyGroupToModel(&state, group)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ServerGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ServerGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ServerGroupUpdate{}
	if !plan.GroupName.Equal(state.GroupName) {
		in.GroupName = ptr(plan.GroupName.ValueString())
	}
	if !plan.Description.IsUnknown() && !plan.Description.Equal(state.Description) {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.Configuration.Equal(state.Configuration) {
		cfgMap, err := computeGroupConfigMap(plan.Configuration)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("configuration"), "Invalid configuration JSON", err.Error())
			return
		}
		in.Configuration = &cfgMap
	}

	updated, err := r.client.UpdateServerGroup(ctx, state.ID.ValueString(), in)
	if err != nil {
		// Backend quirk: this route surfaces validation failures as 404 too.
		resp.Diagnostics.AddError("Failed to update server group", err.Error())
		return
	}
	computeApplyGroupToModel(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ServerGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteServerGroup(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete server group", err.Error())
	}
}

func (r *ServerGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// computeApplyGroupToModel maps a GroupResponse onto the model. The
// configuration string keeps its state formatting when semantically equal to
// the API value (JSONB round-trips lose key order and whitespace).
func computeApplyGroupToModel(m *ServerGroupResourceModel, g *client.ServerGroup) {
	m.ID = types.StringValue(g.ID)
	m.GroupName = types.StringValue(g.Name)
	m.GroupType = types.StringValue(g.GroupType)
	m.Description = types.StringValue(g.Description)
	m.TenantID = types.StringValue(g.TenantID)
	m.ServerCount = types.Int64Value(g.ServerCount)
	m.CreatedAt = types.StringValue(g.CreatedAt)
	m.UpdatedAt = types.StringValue(g.UpdatedAt)

	apiJSON, err := json.Marshal(g.Configuration)
	switch {
	case err != nil:
		// Can't happen for a decoded map; keep whatever the state has.
	case (m.Configuration.IsNull() || m.Configuration.IsUnknown()) && len(g.Configuration) == 0:
		m.Configuration = types.StringNull()
	case !m.Configuration.IsNull() && !m.Configuration.IsUnknown() &&
		computeJSONEqual(m.Configuration.ValueString(), string(apiJSON)):
		// Keep the user's formatting.
	default:
		m.Configuration = types.StringValue(string(apiJSON))
	}
}
