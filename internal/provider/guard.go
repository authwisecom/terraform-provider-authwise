package provider

import (
	"context"
	"strings"

	"git.authwise.com/authwise/terraform-provider-authwise/internal/generated"
	tfruntime "github.com/activatedio/tfinfra/pkg/tf"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Guard (guard-control, #32) is a second service behind the
// same provider: its own endpoint, the same bearer. Its resources are
// authwise_guard_*. Without guard_endpoint they fail at plan, and its data
// sources at read, with errGuardNotConfigured.

const (
	// guardClientKey is the ProviderData.Clients key of the guard-control
	// client.
	guardClientKey = "guard"
	// guardConfiguredKey holds whether guard_endpoint was set, so a Guard
	// resource can refuse at plan rather than at apply.
	guardConfiguredKey = "guard_configured"

	guardTypePrefix = providerTypeName + "_guard_"

	networkIDAttribute       = "network_id"
	trustedIssuerIDAttribute = "trusted_issuer_id"

	guardTenantIDDescription = "The kit tenant's id (`t-…`) the Guard row belongs to. Guard has no tenant of its own since the tenant collapse (tf#65). The provider's `tenant_id` is not used."
)

// guardTenantReference validates the kit tenant a Guard row is keyed by
// (apis v0.57.0, tf#65), and refuses a Guard tenant's id (`gt-…`) with the
// upgrade note.
var guardTenantReference validator.String = guardTenantIDValidator{kit: tfruntime.ReferenceID("t", "tenant", "")}

type guardTenantIDValidator struct {
	kit validator.String
}

func (v guardTenantIDValidator) Description(ctx context.Context) string {
	return v.kit.Description(ctx)
}

func (v guardTenantIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.kit.MarkdownDescription(ctx)
}

func (v guardTenantIDValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if id := req.ConfigValue.ValueString(); strings.HasPrefix(id, guardTenantIDPrefix) {
		resp.Diagnostics.AddAttributeError(req.Path, "a Guard tenant id is no longer accepted", "tenant_id is "+id+"."+guardTenantUpgradeHint(id))
		return
	}
	v.kit.ValidateString(ctx, req, resp)
}

// guardTenantIDPrefix starts a Guard tenant's id, which the tenant collapse
// retired.
const guardTenantIDPrefix = "gt-"

// guardTenantUpgradeHint is the upgrade note for a Guard tenant's id, or
// nothing for any other id.
func guardTenantUpgradeHint(id string) string {
	if !strings.HasPrefix(id, guardTenantIDPrefix) {
		return ""
	}
	return " Guard tenants (`gt-…`) are gone since guard-control's tenant collapse (apis v0.57.0, tf#65): " +
		"Guard's networks, and everything in them, belong to the kit tenant (`t-…`). " +
		"The provider does not rewrite state. Set tenant_id to the kit tenant's id, then move each resource across: " +
		"`terraform state rm <address>`, then `terraform import <address>` with the name guard-control now reports (`tenants/t-…/networks/n-…`), or `removed` and `import` blocks. " +
		"For authwise_guard_tenant settings, use authwise_guard_tenant_settings; for authwise_guard_deprovisioning, its `config.deprovisioning.enabled`."
}

// refuseGuardTenantState fails a read or plan of a resource whose state
// still holds a Guard tenant's id: guard-control would answer NotFound, and
// a refresh would drop the resource, so that the plan recreates it.
func refuseGuardTenantState(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) bool {
	if state.Raw.IsNull() {
		return false
	}
	var id types.String
	if state.GetAttribute(ctx, path.Root(tenantIDAttribute), &id).HasError() {
		return false
	}
	if !strings.HasPrefix(id.ValueString(), guardTenantIDPrefix) {
		return false
	}
	diags.AddAttributeError(path.Root(tenantIDAttribute), "this state holds a Guard tenant id",
		"The resource's state has tenant_id "+id.ValueString()+"."+guardTenantUpgradeHint(id.ValueString()))
	return true
}

const errGuardNotConfigured = "guard_endpoint is not configured: set the provider's guard_endpoint attribute or the AUTHWISE_GUARD_ENDPOINT environment variable to guard-control's gRPC host:port"

// unconfiguredGuardConn is the guard-control connection when guard_endpoint
// is unset: every call fails with errGuardNotConfigured.
type unconfiguredGuardConn struct{}

func (unconfiguredGuardConn) Invoke(context.Context, string, any, any, ...grpc.CallOption) error {
	return status.Error(codes.FailedPrecondition, errGuardNotConfigured)
}

func (unconfiguredGuardConn) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, status.Error(codes.FailedPrecondition, errGuardNotConfigured)
}

// guardConnFor is Guard's connection: the same bearer, sent to
// guard-control. Without guard_endpoint it is unconfiguredGuardConn, and
// configured is false.
func guardConnFor(config authwiseProviderModel, dial func(string, ...grpc.DialOption) (*grpc.ClientConn, error)) (conn grpc.ClientConnInterface, configured bool, err error) {
	endpoint := stringOr(config.GuardEndpoint, "AUTHWISE_GUARD_ENDPOINT")
	if endpoint == "" {
		return unconfiguredGuardConn{}, false, nil
	}
	c, err := dial(endpoint)
	if err != nil {
		return nil, false, err
	}
	return c, true, nil
}

// guardConfigAttribute is the generated Guard resources' config: a JSON
// object guard-control drops.
const (
	guardConfigAttribute   = "config"
	guardConfigDeprecation = "Has no effect: guard-control never stores or returns `config`, so a value written here is dropped. It will be removed in a future release; remove it from the configuration."
)

// guardWrap wraps every authwise_guard_* resource, generated or wrapped
// already, in guardResource.
func guardWrap(ctx context.Context, factories []func() resource.Resource) []func() resource.Resource {

	out := make([]func() resource.Resource, 0, len(factories))

	for _, factory := range factories {
		resp := &resource.MetadataResponse{}
		factory().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		if strings.HasPrefix(resp.TypeName, guardTypePrefix) {
			inner := factory
			factory = func() resource.Resource { return &guardResource{inner: inner()} }
		}
		out = append(out, factory)
	}

	return out
}

// guardResource refuses to plan a Guard resource when guard_endpoint is
// unset. Destroying one is still planned, and fails at apply with the same
// message.
type guardResource struct {
	inner      resource.Resource
	configured bool
}

func (r *guardResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

// Schema makes tenant_id and network_id required where a resource has
// them. tenant_id is the kit tenant a Guard row is keyed by, given
// explicitly rather than inherited from the provider's tenant_id; and the
// provider has no network default. A required attribute cannot also be computed, which a generated
// parent identifier is so that it can inherit the provider default.
func (r *guardResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
	// guard-control's proto carries a config Struct on a network, node,
	// relay, relay pool, pool relay and resource that it never stores or
	// returns: the attribute has no effect (audit T1, plan's ruling).
	if a, ok := resp.Schema.Attributes[guardConfigAttribute].(schema.StringAttribute); ok {
		a.DeprecationMessage = guardConfigDeprecation
		a.MarkdownDescription = guardConfigDeprecation
		resp.Schema.Attributes[guardConfigAttribute] = a
	}
	if a, ok := resp.Schema.Attributes[tenantIDAttribute].(schema.StringAttribute); ok {
		a.Required, a.Optional, a.Computed = true, false, false
		a.MarkdownDescription = guardTenantIDDescription + " Changing it replaces the resource."
		a.Validators = []validator.String{guardTenantReference}
		resp.Schema.Attributes[tenantIDAttribute] = a
	}
	// A trusted issuer rule's issuer has no provider default either.
	if a, ok := resp.Schema.Attributes[trustedIssuerIDAttribute].(schema.StringAttribute); ok {
		a.Required, a.Optional, a.Computed = true, false, false
		a.MarkdownDescription = "The trusted issuer's id, `authwise_guard_trusted_issuer.<name>.guard_trusted_issuer_id`. Changing it replaces the resource."
		resp.Schema.Attributes[trustedIssuerIDAttribute] = a
	}
	if _, optional := r.inner.(optionalNetworkResource); optional {
		return
	}
	if a, ok := resp.Schema.Attributes[networkIDAttribute].(schema.StringAttribute); ok {
		a.Required, a.Optional, a.Computed = true, false, false
		a.MarkdownDescription = "The network's id, `authwise_guard_network.<name>.guard_network_id`. Changing it replaces the resource."
		resp.Schema.Attributes[networkIDAttribute] = a
	}
}

// optionalNetworkResource is a Guard resource whose network_id is its own
// optional argument, not a parent that the provider has no default for:
// guardResource leaves it as the resource declares it.
type optionalNetworkResource interface {
	networkIDIsOptional()
}

func (r *guardResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if pd, ok := req.ProviderData.(*tfruntime.ProviderData); ok {
		r.configured, _ = pd.Clients[guardConfiguredKey].(bool)
	} else {
		// Before the provider is configured (validation), nothing is known.
		r.configured = true
	}
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (r *guardResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if inner, ok := r.inner.(resource.ResourceWithValidateConfig); ok {
		inner.ValidateConfig(ctx, req, resp)
	}
}

func (r *guardResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !r.configured && !req.Plan.Raw.IsNull() {
		resp.Diagnostics.AddError("Guard is not configured", errGuardNotConfigured)
		return
	}
	if refuseGuardTenantState(ctx, req.State, &resp.Diagnostics) {
		return
	}
	if inner, ok := r.inner.(resource.ResourceWithModifyPlan); ok {
		inner.ModifyPlan(ctx, req, resp)
	}
}

func (r *guardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.inner.Create(ctx, req, resp)
}

func (r *guardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if refuseGuardTenantState(ctx, req.State, &resp.Diagnostics) {
		return
	}
	r.inner.Read(ctx, req, resp)
}

func (r *guardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.inner.Update(ctx, req, resp)
}

func (r *guardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.inner.Delete(ctx, req, resp)
}

// estateCollections are the top-level Guard resources' collections, by
// type: their import takes the bare id (rp-…, rl-…) as well as the name.
var estateCollections = map[string]string{
	"authwise_guard_relay_pool": relayPoolsCollection,
	"authwise_guard_pool_relay": poolRelaysCollection,
}

func (r *guardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		md := &resource.MetadataResponse{}
		r.inner.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: providerTypeName}, md)
		if collection, ok := estateCollections[md.TypeName]; ok && !strings.Contains(req.ID, "/") {
			req.ID = collection + "/" + req.ID
		}
		inner.ImportState(ctx, req, resp)
		return
	}
	resp.Diagnostics.AddError("import not supported", "this resource cannot be imported")
}

// guardDataSourceWrap wraps every authwise_guard_* data source in
// guardDataSource.
func guardDataSourceWrap(ctx context.Context, factories []func() datasource.DataSource) []func() datasource.DataSource {

	out := make([]func() datasource.DataSource, 0, len(factories))

	for _, factory := range factories {
		resp := &datasource.MetadataResponse{}
		factory().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		if strings.HasPrefix(resp.TypeName, guardTypePrefix) {
			inner := factory
			factory = func() datasource.DataSource { return &guardDataSource{inner: inner()} }
		}
		out = append(out, factory)
	}

	return out
}

// guardDataSource makes a list's tenant_id required and a Guard tenant's
// id, as guardResource does a resource's.
type guardDataSource struct {
	inner datasource.DataSource
}

func (d *guardDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	d.inner.Metadata(ctx, req, resp)
}

func (d *guardDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	d.inner.Schema(ctx, req, resp)
	if a, ok := resp.Schema.Attributes[tenantIDAttribute].(dsschema.StringAttribute); ok && !a.Computed {
		a.Required, a.Optional = true, false
		a.MarkdownDescription = guardTenantIDDescription
		a.Validators = []validator.String{guardTenantReference}
		resp.Schema.Attributes[tenantIDAttribute] = a
	}
}

func (d *guardDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if inner, ok := d.inner.(datasource.DataSourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (d *guardDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	d.inner.Read(ctx, req, resp)
}

// The Guard type whose create response alone carries a value: a node's
// auth code. (An invite's code was the other, until Guard's Invite entity
// was retired, tf#67.)
const guardNodeTypeName = "authwise_guard_node"

func newGuardNodeResource() resource.Resource {
	return &keepOnceResource{inner: &placelessNodeResource{inner: generated.NewNodeResource()}, attrs: []string{"auth_code"}}
}

// keepOnceResource carries attrs across reads: guard-control returns them
// in the create response and never again, so a refresh would otherwise
// null them. An imported resource has none of them.
type keepOnceResource struct {
	inner resource.Resource
	attrs []string
}

func (r *keepOnceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

func (r *keepOnceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
}

func (r *keepOnceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (r *keepOnceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.inner.Create(ctx, req, resp)
}

func (r *keepOnceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {

	prior := r.kept(ctx, req.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	r.inner.Read(ctx, req, resp)
	if resp.Diagnostics.HasError() || resp.State.Raw.IsNull() {
		return
	}

	r.restore(ctx, prior, &resp.State, &resp.Diagnostics)
}

// Update keeps them too: the update response does not carry them either.
func (r *keepOnceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {

	prior := r.kept(ctx, req.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	r.inner.Update(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	r.restore(ctx, prior, &resp.State, &resp.Diagnostics)
}

func (r *keepOnceResource) kept(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) map[string]types.String {
	prior := map[string]types.String{}
	for _, attr := range r.attrs {
		var v types.String
		diags.Append(state.GetAttribute(ctx, path.Root(attr), &v)...)
		prior[attr] = v
	}
	return prior
}

func (r *keepOnceResource) restore(ctx context.Context, prior map[string]types.String, state *tfsdk.State, diags *diag.Diagnostics) {
	for attr, v := range prior {
		diags.Append(state.SetAttribute(ctx, path.Root(attr), v)...)
	}
}

func (r *keepOnceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.inner.Delete(ctx, req, resp)
}

func (r *keepOnceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		inner.ImportState(ctx, req, resp)
	}
}
