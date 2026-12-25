package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// reshape changes the read-only attributes a generated data source gives of
// an entity: schema and value change its attributes in place. list is the
// attribute that holds the entities of a data source that lists them, empty
// for one that reads one.
type reshape struct {
	list   string
	schema func(map[string]dsschema.Attribute)
	value  func(map[string]tftypes.Value) error
}

// in is the same change to each element of list.
func (s reshape) in(list string) reshape {
	s.list = list
	return s
}

// reshapeDataSources wraps the factories whose type has an entry in shapes.
func reshapeDataSources(ctx context.Context, factories []func() datasource.DataSource, shapes ...map[string]reshape) []func() datasource.DataSource {

	out := make([]func() datasource.DataSource, 0, len(factories))
	for _, factory := range factories {
		resp := &datasource.MetadataResponse{}
		factory().Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		for _, byType := range shapes {
			if shape, ok := byType[resp.TypeName]; ok {
				inner := factory
				factory = func() datasource.DataSource { return &reshapedDataSource{inner: inner(), shape: shape} }
			}
		}
		out = append(out, factory)
	}
	return out
}

type reshapedDataSource struct {
	inner datasource.DataSource
	shape reshape
}

func (d *reshapedDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	d.inner.Metadata(ctx, req, resp)
}

func (d *reshapedDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	d.inner.Schema(ctx, req, resp)
	attrs := resp.Schema.Attributes
	if d.shape.list != "" {
		list, ok := attrs[d.shape.list].(dsschema.ListNestedAttribute)
		if !ok {
			resp.Diagnostics.AddError("schema", "the generated data source has no list "+d.shape.list)
			return
		}
		attrs = list.NestedObject.Attributes
	}
	d.shape.schema(attrs)
}

func (d *reshapedDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if inner, ok := d.inner.(datasource.DataSourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (d *reshapedDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {

	inner := &datasource.SchemaResponse{}
	d.inner.Schema(ctx, datasource.SchemaRequest{}, inner)
	innerType, innerOK := inner.Schema.Type().TerraformType(ctx).(tftypes.Object)
	outerType, outerOK := resp.State.Schema.Type().TerraformType(ctx).(tftypes.Object)
	if !innerOK || !outerOK {
		resp.Diagnostics.AddError("schema", "the data source's schema is not an object")
		return
	}

	// What differs is read only, and so null in a configuration.
	given := objectAttributes(req.Config.Raw)
	config := make(map[string]tftypes.Value, len(innerType.AttributeTypes))
	for name, typ := range innerType.AttributeTypes {
		config[name] = tftypes.NewValue(typ, nil)
		if v, ok := given[name]; ok && v.Type().Equal(typ) {
			config[name] = v
		}
	}

	out := &datasource.ReadResponse{State: tfsdk.State{Schema: inner.Schema, Raw: tftypes.NewValue(innerType, nil)}}
	d.inner.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: inner.Schema, Raw: tftypes.NewValue(innerType, config)}}, out)
	resp.Diagnostics.Append(out.Diagnostics...)
	attrs := objectAttributes(out.State.Raw)
	if resp.Diagnostics.HasError() || attrs == nil {
		return
	}
	if err := d.reshapeState(attrs, outerType); err != nil {
		resp.Diagnostics.AddError("cannot convert what was read", err.Error())
		return
	}
	resp.State.Raw = tftypes.NewValue(outerType, attrs)
}

// reshapeState applies the change to the entity, or to each one listed.
func (d *reshapedDataSource) reshapeState(attrs map[string]tftypes.Value, outer tftypes.Object) error {

	if d.shape.list == "" {
		return d.shape.value(attrs)
	}
	var elems []tftypes.Value
	if err := attrs[d.shape.list].As(&elems); err != nil {
		return err
	}
	listType := outer.AttributeTypes[d.shape.list].(tftypes.List) //nolint:forcetypeassert // Schema checked it is a list
	for i, e := range elems {
		entity := objectAttributes(e)
		if err := d.shape.value(entity); err != nil {
			return err
		}
		elems[i] = tftypes.NewValue(listType.ElementType, entity)
	}
	attrs[d.shape.list] = tftypes.NewValue(listType, elems)
	return nil
}
