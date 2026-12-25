package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	"git.authwise.com/authwise/terraform-provider-authwise/internal/generated"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/encoding/protojson"
)

// A Guard resource's ports (tf#95, guard-control#156). Losing them opens
// every port, so the provider means what the API means (plan's ruling C,
// 2026-12-24):
//
//   - ports left out: Terraform does not manage them, and what the server
//     has stays. Deleting the line opens nothing; the plan says so.
//   - ports = [...]: Terraform holds them.
//   - every_port = true: Terraform holds the resource open on every port. It
//     is the only thing that sends `every: true`.
//
// tfinfra nests one level and ResourcePorts nests two, so the generated
// resource carries ports as a JSON string. The types here give it the shape
// people write, and hand the generated code the JSON.

const (
	guardResourceTypeName      = "authwise_guard_resource"
	guardResourcesTypeName     = "authwise_guard_resources"
	guardResourcesAttribute    = "guard_resources"
	portsAttribute             = "ports"
	everyPortAttribute         = "every_port"
	portProtocolAttribute      = "protocol"
	portFromAttribute          = "from"
	portToAttribute            = "to"
	maxPortRules               = 16
	maxPort                    = 65535
	everyPortJSON              = `{"every":true}`
	guardPortsMinimumVersion   = "v0.42.0"
	portsReadDescription       = "The ports a grant of the resource gives, each a protocol and an inclusive range. Not set, it is every protocol and port."
	portProtocolDescription    = "`tcp` or `udp`."
	portFromDescription        = "The first port, 1 to 65535."
	portToDescription          = "The last port, 1 to 65535. For a single port, the same as `from`."
	portsResourceDescription   = "The only ports a grant of the resource gives: 1 to 16 rules, each with `protocol` (`tcp` or `udp`), `from` and `to` (1 to 65535, both included; for a single port, the same). Ping still passes; every other protocol does not. Needs guard-control " + guardPortsMinimumVersion + " and, on every node that serves the resource, an agent that reports the capability `permit-ports`.\n\n  Left out, Terraform does not manage the ports: a new resource gives every port, and an existing one keeps the ports it has, whoever set them, with a warning in the plan. **Removing `ports` therefore opens nothing.** To open every port, set `every_port = true`. Conflicts with `every_port`."
	everyPortDescription       = "Set to `true` to hold the resource open on every protocol and port, removing any `ports` it has. It is the only way Terraform clears `ports`. Only `true`, or left out. Conflicts with `ports`."
	guardPortsConflictSummary  = "ports and every_port are both set"
	guardPortsConflictDetail   = "They say opposite things. Keep ports to limit the resource to them, or every_port = true to open every port."
	guardPortsUnmanagedSummary = "ports is not set in this configuration"
)

var (
	portRuleObject = types.ObjectType{AttrTypes: map[string]attr.Type{
		portProtocolAttribute: types.StringType,
		portFromAttribute:     types.Int64Type,
		portToAttribute:       types.Int64Type,
	}}
	// portRuleType and portsType are the same as wire types.
	portRuleType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		portProtocolAttribute: tftypes.String,
		portFromAttribute:     tftypes.Number,
		portToAttribute:       tftypes.Number,
	}}
	portsType = tftypes.Set{ElementType: portRuleType}
)

// guardResourceResource is the generated resource with ports typed and
// every_port added.
type guardResourceResource struct {
	inner resource.Resource
}

var (
	_ resource.ResourceWithConfigure      = &guardResourceResource{}
	_ resource.ResourceWithImportState    = &guardResourceResource{}
	_ resource.ResourceWithModifyPlan     = &guardResourceResource{}
	_ resource.ResourceWithValidateConfig = &guardResourceResource{}
)

func newGuardResourceResource() resource.Resource {
	return &guardResourceResource{inner: generated.NewResourceResource()}
}

func (r *guardResourceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

func (r *guardResourceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
	// A set of objects, not a nested attribute: Terraform plans a removed
	// line of an optional and computed nested attribute as a change, and
	// removing ports changes nothing.
	resp.Schema.Attributes[portsAttribute] = schema.SetAttribute{
		Optional:            true,
		Computed:            true,
		ElementType:         portRuleObject,
		MarkdownDescription: portsResourceDescription,
		PlanModifiers:       []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
		Validators:          []validator.Set{portRules{}},
	}
	resp.Schema.Attributes[everyPortAttribute] = schema.BoolAttribute{
		Optional:            true,
		MarkdownDescription: everyPortDescription,
		Validators:          []validator.Bool{everyPortOnlyTrue{}},
	}
}

func (r *guardResourceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

// ValidateConfig refuses both attributes together. Terraform validates again
// at apply, once values unknown at plan are known.
func (r *guardResourceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	ports, every := portsAndEvery(ctx, req.Config, &resp.Diagnostics)
	if !ports.IsNull() && !ports.IsUnknown() && every.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root(everyPortAttribute), guardPortsConflictSummary, guardPortsConflictDetail)
	}
}

// ModifyPlan plans no ports under every_port, and says what happens to
// ports the configuration does not mention.
func (r *guardResourceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {

	if req.Plan.Raw.IsNull() {
		return
	}
	ports, every := portsAndEvery(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if every.ValueBool() && ports.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(portsAttribute), types.SetNull(ports.ElementType(ctx)))...)
		return
	}
	if req.State.Raw.IsNull() || !ports.IsNull() || !every.IsNull() {
		return
	}

	limited := limitedTo(req.State.Raw)
	if limited == "" {
		return
	}
	if replaces(ctx, req.State, req.Plan, &resp.Diagnostics) {
		// The new resource would start with every port.
		resp.Diagnostics.AddAttributeError(path.Root(portsAttribute), "replacing this resource would open every port",
			"The resource is limited to "+limited+", and ports is not set in this configuration. This change replaces the resource, and the new one would give every port. "+
				"Set ports to keep the limit, or every_port = true to open every port.")
		return
	}
	resp.Diagnostics.AddAttributeWarning(path.Root(portsAttribute), guardPortsUnmanagedSummary,
		"The resource stays limited to "+limited+". To manage the ports here, set ports. To open every port, set every_port = true.")
}

func (r *guardResourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {

	inner := generated.ResourceResourceSchema()
	plan, err := portsToJSON(ctx, inner.Type(), req.Plan.Raw, nil)
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	out := &resource.CreateResponse{State: tfsdk.State{Schema: inner, Raw: tftypes.NewValue(inner.Type().TerraformType(ctx), nil)}}
	r.inner.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: inner, Raw: plan}}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
	storePorts(ctx, out.State.Raw, everyPortOf(req.Plan.Raw), &resp.State, &resp.Diagnostics)
}

func (r *guardResourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {

	inner := generated.ResourceResourceSchema()
	raw, err := portsToJSON(ctx, inner.Type(), req.State.Raw, nil)
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	state := tfsdk.State{Schema: inner, Raw: raw}
	out := &resource.ReadResponse{State: state}
	r.inner.Read(ctx, resource.ReadRequest{State: state}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}
	if out.State.Raw.IsNull() {
		resp.State.RemoveResource(ctx)
		return
	}
	storePorts(ctx, out.State.Raw, everyPortOf(req.State.Raw), &resp.State, &resp.Diagnostics)
}

func (r *guardResourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {

	inner := generated.ResourceResourceSchema()
	prior, err := portsToJSON(ctx, inner.Type(), req.State.Raw, nil)
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	plan, err := portsToJSON(ctx, inner.Type(), req.Plan.Raw, &prior)
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	state := tfsdk.State{Schema: inner, Raw: prior}
	out := &resource.UpdateResponse{State: state}
	r.inner.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: inner, Raw: plan}, State: state}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}
	every := everyPortOf(req.Plan.Raw)
	storePorts(ctx, out.State.Raw, every, &resp.State, &resp.Diagnostics)
	if limited := limitedTo(resp.State.Raw); every && limited != "" {
		// Set elsewhere between the plan and this apply.
		resp.Diagnostics.AddAttributeError(path.Root(everyPortAttribute), "the resource is limited to ports",
			"every_port is true, and the resource is now limited to "+limited+": they were set outside Terraform after this plan was made. Plan again.")
	}
}

func (r *guardResourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {

	inner := generated.ResourceResourceSchema()
	raw, err := portsToJSON(ctx, inner.Type(), req.State.Raw, nil)
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	state := tfsdk.State{Schema: inner, Raw: raw}
	out := &resource.DeleteResponse{State: state}
	r.inner.Delete(ctx, resource.DeleteRequest{State: state}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
}

func (r *guardResourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		inner.ImportState(ctx, req, resp)
	}
}

// portsAndEvery reads the two attributes from a configuration.
func portsAndEvery(ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics) (types.Set, types.Bool) {
	var (
		ports types.Set
		every types.Bool
	)
	diags.Append(config.GetAttribute(ctx, path.Root(portsAttribute), &ports)...)
	diags.Append(config.GetAttribute(ctx, path.Root(everyPortAttribute), &every)...)
	return ports, every
}

// replaces reports whether the plan changes an attribute that replaces the
// resource. A replacement asked for another way (-replace, a taint) reaches
// the provider as a plain create, and is not seen here.
func replaces(ctx context.Context, state tfsdk.State, plan tfsdk.Plan, diags *diag.Diagnostics) bool {
	for _, name := range []string{"kind", "translated", tenantIDAttribute, networkIDAttribute} {
		var was, will attr.Value
		diags.Append(state.GetAttribute(ctx, path.Root(name), &was)...)
		diags.Append(plan.GetAttribute(ctx, path.Root(name), &will)...)
		if diags.HasError() {
			return false
		}
		if !will.Equal(was) {
			return true
		}
	}
	return false
}

func portsShapeError(diags *diag.Diagnostics, err error) {
	diags.AddAttributeError(path.Root(portsAttribute), "cannot convert ports", err.Error())
}

// objectAttributes is a known, non-null object's attributes; nil otherwise.
// It is a copy: As hands out the value's own map, and writing to that would
// change the value.
func objectAttributes(raw tftypes.Value) map[string]tftypes.Value {
	attrs := map[string]tftypes.Value{}
	if raw.IsNull() || !raw.IsKnown() || raw.As(&attrs) != nil {
		return nil
	}
	return maps.Clone(attrs)
}

// everyPortOf is a plan's or state's every_port, false when it has none.
func everyPortOf(raw tftypes.Value) bool {
	v, ok := objectAttributes(raw)[everyPortAttribute]
	if !ok || v.IsNull() || !v.IsKnown() {
		return false
	}
	var every bool
	return v.As(&every) == nil && every
}

// limitedTo is a plan's or state's ports in words, "" when it has none.
func limitedTo(raw tftypes.Value) string {
	v, ok := objectAttributes(raw)[portsAttribute]
	if !ok || v.IsNull() || !v.IsKnown() {
		return ""
	}
	rules, err := portRulesFromSet(v)
	if err != nil {
		return ""
	}
	return portRulesText(rules)
}

// portsToJSON is a plan or state of this resource as the generated one
// takes it. ports is what every_port or ports says. A plan that says neither
// takes prior's, so that the update has no change of ports to send.
func portsToJSON(ctx context.Context, inner attr.Type, raw tftypes.Value, prior *tftypes.Value) (tftypes.Value, error) {

	typ := inner.TerraformType(ctx)
	attrs := objectAttributes(raw)
	if attrs == nil {
		return tftypes.NewValue(typ, nil), nil
	}

	ports := attrs[portsAttribute]
	value := tftypes.NewValue(tftypes.String, nil)
	switch {
	case everyPortOf(raw):
		value = tftypes.NewValue(tftypes.String, everyPortJSON)
	case !ports.IsNull() && ports.IsFullyKnown():
		rules, err := portRulesFromSet(ports)
		if err != nil {
			return tftypes.Value{}, err
		}
		b, err := json.Marshal(map[string]any{"only": rules})
		if err != nil {
			return tftypes.Value{}, err
		}
		value = tftypes.NewValue(tftypes.String, string(b))
	case prior != nil:
		value = objectAttributes(*prior)[portsAttribute]
	}

	delete(attrs, everyPortAttribute)
	attrs[portsAttribute] = value
	return tftypes.NewValue(typ, attrs), nil
}

// storePorts writes the generated resource's state as this one's. every_port
// is kept while the resource has no ports; once it has some, it is no longer
// true, and shows as drift.
func storePorts(ctx context.Context, raw tftypes.Value, every bool, state *tfsdk.State, diags *diag.Diagnostics) {

	attrs := objectAttributes(raw)
	if attrs == nil {
		return
	}
	ports, err := portsFromJSON(attrs[portsAttribute])
	if err != nil {
		portsShapeError(diags, err)
		return
	}
	attrs[portsAttribute] = ports
	attrs[everyPortAttribute] = tftypes.NewValue(tftypes.Bool, nil)
	if every && ports.IsNull() {
		attrs[everyPortAttribute] = tftypes.NewValue(tftypes.Bool, true)
	}
	state.Raw = tftypes.NewValue(state.Schema.Type().TerraformType(ctx), attrs)
}

// portRule is a PortRule's JSON.
type portRule struct {
	Protocol string `json:"protocol"`
	From     uint32 `json:"from"`
	To       uint32 `json:"to"`
}

// portRulesFromSet reads a known set of rules, in guard-control's order.
func portRulesFromSet(set tftypes.Value) ([]portRule, error) {

	var elems []tftypes.Value
	if err := set.As(&elems); err != nil {
		return nil, err
	}
	rules := make([]*guardpb.PortRule, 0, len(elems))
	for _, e := range elems {
		attrs := objectAttributes(e)
		var (
			protocol string
			from, to = new(big.Float), new(big.Float)
		)
		if err := attrs[portProtocolAttribute].As(&protocol); err != nil {
			return nil, err
		}
		if err := attrs[portFromAttribute].As(from); err != nil {
			return nil, err
		}
		if err := attrs[portToAttribute].As(to); err != nil {
			return nil, err
		}
		f, _ := from.Uint64()
		t, _ := to.Uint64()
		if f > maxPort || t > maxPort {
			return nil, fmt.Errorf("a port is above %d", maxPort)
		}
		rules = append(rules, &guardpb.PortRule{Protocol: protocol, From: uint32(f), To: uint32(t)})
	}

	out := make([]portRule, 0, len(rules))
	for _, r := range canonicalPortRules(rules) {
		out = append(out, portRule{Protocol: r.GetProtocol(), From: r.GetFrom(), To: r.GetTo()})
	}
	return out, nil
}

// portsFromJSON is the generated ports string as a set, null when the
// resource gives every port.
func portsFromJSON(v tftypes.Value) (tftypes.Value, error) {

	null := tftypes.NewValue(portsType, nil)
	if v.IsNull() || !v.IsKnown() {
		return null, nil
	}
	var s string
	if err := v.As(&s); err != nil {
		return null, err
	}
	ports := &guardpb.ResourcePorts{}
	if err := protojson.Unmarshal([]byte(s), ports); err != nil {
		return null, err
	}
	rules := canonicalPortRules(ports.GetOnly())
	if len(rules) == 0 {
		return null, nil
	}
	elems := make([]tftypes.Value, 0, len(rules))
	for _, r := range rules {
		elems = append(elems, tftypes.NewValue(portRuleType, map[string]tftypes.Value{
			portProtocolAttribute: tftypes.NewValue(tftypes.String, r.GetProtocol()),
			portFromAttribute:     tftypes.NewValue(tftypes.Number, int64(r.GetFrom())),
			portToAttribute:       tftypes.NewValue(tftypes.Number, int64(r.GetTo())),
		}))
	}
	return tftypes.NewValue(portsType, elems), nil
}

// portRules checks the set: 1 to 16 rules, each a protocol and a range.
type portRules struct{}

func (portRules) Description(context.Context) string {
	return fmt.Sprintf("1 to %d rules, each tcp or udp, with from no higher than to", maxPortRules)
}

func (v portRules) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (portRules) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {

	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	elems := req.ConfigValue.Elements()
	if len(elems) == 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "ports is empty",
			"An empty list does not say whether you mean no port or every port. To limit the resource, list 1 to 16 rules. "+
				"To open every port, remove ports and set every_port = true. To leave the ports as they are, remove ports.")
		return
	}
	if len(elems) > maxPortRules {
		resp.Diagnostics.AddAttributeError(req.Path, "too many ports", fmt.Sprintf("ports takes at most %d rules, and this has %d.", maxPortRules, len(elems)))
	}
	for _, e := range elems {
		if problem := portRuleProblem(e); problem != "" {
			resp.Diagnostics.AddAttributeError(req.Path.AtSetValue(e), "a port rule is not valid", problem)
		}
	}
}

// portRuleProblem is what is wrong with a rule, "" for nothing. What is
// unknown at plan is checked at apply.
func portRuleProblem(rule attr.Value) string {

	obj, ok := rule.(types.Object)
	if !ok || obj.IsUnknown() {
		return ""
	}
	if obj.IsNull() {
		return "A rule is null. Give protocol, from and to."
	}
	attrs := obj.Attributes()

	protocol, _ := attrs[portProtocolAttribute].(types.String)
	if p := protocol.ValueString(); !protocol.IsUnknown() && p != "tcp" && p != "udp" {
		return fmt.Sprintf("protocol is %q. It must be tcp or udp.", p)
	}
	from, _ := attrs[portFromAttribute].(types.Int64)
	to, _ := attrs[portToAttribute].(types.Int64)
	return portRangeProblem(from, to)
}

func portRangeProblem(from, to types.Int64) string {
	if badPort(from) || badPort(to) {
		return fmt.Sprintf("from and to must each be 1 to %d. For a single port, give it as both.", maxPort)
	}
	if !from.IsUnknown() && !to.IsUnknown() && from.ValueInt64() > to.ValueInt64() {
		return fmt.Sprintf("from is %d and to is %d. from must not be higher than to.", from.ValueInt64(), to.ValueInt64())
	}
	return ""
}

// badPort reports a known value that is no port; null is 0.
func badPort(v types.Int64) bool {
	return !v.IsUnknown() && (v.ValueInt64() < 1 || v.ValueInt64() > maxPort)
}

// everyPortOnlyTrue refuses every_port = false, which could be read as
// closing the resource.
type everyPortOnlyTrue struct{}

func (everyPortOnlyTrue) Description(context.Context) string { return "must be true when set" }

func (v everyPortOnlyTrue) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (everyPortOnlyTrue) ValidateBool(_ context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueBool() {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "every_port can only be true",
		"every_port = false does not say which ports to give. To limit the resource, remove every_port and list the ports in ports. "+
			"To leave the ports as they are, remove every_port.")
}

// guardResourceDataSource is a generated data source of Guard resources,
// one or a list, with ports typed.
type guardResourceDataSource struct {
	inner datasource.DataSource
}

// typeResourcePorts wraps the Guard resource data sources among factories.
func typeResourcePorts(ctx context.Context, factories []func() datasource.DataSource) []func() datasource.DataSource {

	out := make([]func() datasource.DataSource, 0, len(factories))
	for _, factory := range factories {
		resp := &datasource.MetadataResponse{}
		factory().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		if resp.TypeName == guardResourceTypeName || resp.TypeName == guardResourcesTypeName {
			inner := factory
			factory = func() datasource.DataSource { return &guardResourceDataSource{inner: inner()} }
		}
		out = append(out, factory)
	}
	return out
}

func (d *guardResourceDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	d.inner.Metadata(ctx, req, resp)
}

func (d *guardResourceDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	d.inner.Schema(ctx, req, resp)
	attrs := resp.Schema.Attributes
	if list, ok := attrs[guardResourcesAttribute].(dsschema.ListNestedAttribute); ok {
		attrs = list.NestedObject.Attributes
	}
	attrs[portsAttribute] = dsschema.SetNestedAttribute{
		Computed:            true,
		MarkdownDescription: portsReadDescription,
		NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
			portProtocolAttribute: dsschema.StringAttribute{Computed: true, MarkdownDescription: portProtocolDescription},
			portFromAttribute:     dsschema.Int64Attribute{Computed: true, MarkdownDescription: portFromDescription},
			portToAttribute:       dsschema.Int64Attribute{Computed: true, MarkdownDescription: portToDescription},
		}},
	}
}

func (d *guardResourceDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if inner, ok := d.inner.(datasource.DataSourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (d *guardResourceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {

	inner := &datasource.SchemaResponse{}
	d.inner.Schema(ctx, datasource.SchemaRequest{}, inner)
	innerType, ok := inner.Schema.Type().TerraformType(ctx).(tftypes.Object)
	config := objectAttributes(req.Config.Raw)
	if !ok || config == nil {
		resp.Diagnostics.AddError("cannot read the configuration", "the data source's configuration is not a known object")
		return
	}
	// The one attribute whose type differs is read only, so null here.
	changed := portsAttribute
	if _, list := innerType.AttributeTypes[guardResourcesAttribute]; list {
		changed = guardResourcesAttribute
	}
	config[changed] = tftypes.NewValue(innerType.AttributeTypes[changed], nil)

	raw := tftypes.NewValue(innerType, config)
	out := &datasource.ReadResponse{State: tfsdk.State{Schema: inner.Schema, Raw: tftypes.NewValue(innerType, nil)}}
	d.inner.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: inner.Schema, Raw: raw}}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
	attrs := objectAttributes(out.State.Raw)
	if resp.Diagnostics.HasError() || attrs == nil {
		return
	}

	outer := resp.State.Schema.Type().TerraformType(ctx).(tftypes.Object) //nolint:forcetypeassert // a schema's type is an object
	var err error
	if changed == portsAttribute {
		attrs[changed], err = portsFromJSON(attrs[changed])
	} else {
		attrs[changed], err = listedPortsFromJSON(attrs[changed], outer.AttributeTypes[changed])
	}
	if err != nil {
		portsShapeError(&resp.Diagnostics, err)
		return
	}
	resp.State.Raw = tftypes.NewValue(outer, attrs)
}

// listedPortsFromJSON is portsFromJSON in each element of a list.
func listedPortsFromJSON(list tftypes.Value, typ tftypes.Type) (tftypes.Value, error) {

	var elems []tftypes.Value
	if err := list.As(&elems); err != nil {
		return list, err
	}
	elem := typ.(tftypes.List).ElementType //nolint:forcetypeassert // guard_resources is a list
	out := make([]tftypes.Value, 0, len(elems))
	for _, e := range elems {
		attrs := objectAttributes(e)
		ports, err := portsFromJSON(attrs[portsAttribute])
		if err != nil {
			return list, err
		}
		attrs[portsAttribute] = ports
		out = append(out, tftypes.NewValue(elem, attrs))
	}
	return tftypes.NewValue(typ, out), nil
}
