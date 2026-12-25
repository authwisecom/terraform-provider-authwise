package provider

import (
	"context"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// A node's last_seen_place (guard-control#154) is the approximate location
// of somebody's device. The provider leaves it out (plan's ruling,
// 2026-12-24): it would be copied into state files and CI logs, and it
// changes by itself. tfinfra cannot omit a field, so the generated code has
// it, and it is taken out here, on the resource and both data sources.
const lastSeenPlaceAttribute = "last_seen_place"

var placelessDataSources = map[string]reshape{
	guardNodeTypeName:      placeless,
	"authwise_guard_nodes": placeless.in("guard_nodes"),
}

var placeless = reshape{
	schema: func(attrs map[string]dsschema.Attribute) { delete(attrs, lastSeenPlaceAttribute) },
	value: func(attrs map[string]tftypes.Value) error {
		delete(attrs, lastSeenPlaceAttribute)
		return nil
	},
}

// placelessNodeResource is the generated node resource without
// last_seen_place.
type placelessNodeResource struct {
	inner resource.Resource
}

func (r *placelessNodeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

func (r *placelessNodeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
	delete(resp.Schema.Attributes, lastSeenPlaceAttribute)
}

func (r *placelessNodeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (r *placelessNodeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	inner := r.schema(ctx)
	out := &resource.CreateResponse{State: tfsdk.State{Schema: inner, Raw: withPlace(ctx, inner, resp.State.Raw)}}
	r.inner.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: inner, Raw: withPlace(ctx, inner, req.Plan.Raw)}}, out)
	withoutPlace(ctx, out.State, out.Diagnostics, &resp.State, &resp.Diagnostics)
}

func (r *placelessNodeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	inner := r.schema(ctx)
	state := tfsdk.State{Schema: inner, Raw: withPlace(ctx, inner, req.State.Raw)}
	out := &resource.ReadResponse{State: state}
	r.inner.Read(ctx, resource.ReadRequest{State: state}, out)
	withoutPlace(ctx, out.State, out.Diagnostics, &resp.State, &resp.Diagnostics)
}

func (r *placelessNodeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	inner := r.schema(ctx)
	state := tfsdk.State{Schema: inner, Raw: withPlace(ctx, inner, req.State.Raw)}
	out := &resource.UpdateResponse{State: state}
	r.inner.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: inner, Raw: withPlace(ctx, inner, req.Plan.Raw)}, State: state}, out)
	withoutPlace(ctx, out.State, out.Diagnostics, &resp.State, &resp.Diagnostics)
}

func (r *placelessNodeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	inner := r.schema(ctx)
	state := tfsdk.State{Schema: inner, Raw: withPlace(ctx, inner, req.State.Raw)}
	out := &resource.DeleteResponse{State: state}
	r.inner.Delete(ctx, resource.DeleteRequest{State: state}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
}

func (r *placelessNodeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		inner.ImportState(ctx, req, resp)
	}
}

// schema is the generated resource's own.
func (r *placelessNodeResource) schema(ctx context.Context) schema.Schema {
	resp := &resource.SchemaResponse{}
	r.inner.Schema(ctx, resource.SchemaRequest{}, resp)
	return resp.Schema
}

// withPlace is a plan or state as the generated resource takes it.
func withPlace(ctx context.Context, inner schema.Schema, raw tftypes.Value) tftypes.Value {
	typ := inner.Type().TerraformType(ctx)
	attrs := objectAttributes(raw)
	if attrs == nil {
		return tftypes.NewValue(typ, nil)
	}
	attrs[lastSeenPlaceAttribute] = tftypes.NewValue(tftypes.String, nil)
	return tftypes.NewValue(typ, attrs)
}

// withoutPlace stores the generated resource's state, less the place.
func withoutPlace(ctx context.Context, from tfsdk.State, diags diag.Diagnostics, to *tfsdk.State, toDiags *diag.Diagnostics) {
	toDiags.Append(diags...)
	typ := to.Schema.Type().TerraformType(ctx)
	attrs := objectAttributes(from.Raw)
	if attrs == nil {
		to.Raw = tftypes.NewValue(typ, nil)
		return
	}
	delete(attrs, lastSeenPlaceAttribute)
	to.Raw = tftypes.NewValue(typ, attrs)
}
