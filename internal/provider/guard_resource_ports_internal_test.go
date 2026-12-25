package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resourceRaw is a Guard resource's value with every attribute null but set.
func resourceRaw(ctx context.Context, t *testing.T, schema resource.SchemaResponse, set map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	typ, ok := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	attrs := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		attrs[name] = tftypes.NewValue(at, nil)
	}
	for name, v := range set {
		attrs[name] = v
	}
	return tftypes.NewValue(typ, attrs)
}

// The plan says that ports it does not manage stay, and how to open the
// resource. The acceptance tests cannot see a warning.
func TestGuardResourcePorts_UnmanagedWarning(t *testing.T) {

	ctx := context.Background()
	r := newGuardResourceResource()
	var schema resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schema)

	ports, err := portsFromJSON(tftypes.NewValue(tftypes.String,
		`{"only":[{"protocol":"udp","from":5000,"to":5010},{"protocol":"tcp","from":5432,"to":5432}]}`))
	require.NoError(t, err)
	limited := map[string]tftypes.Value{portsAttribute: ports}
	open := map[string]tftypes.Value{everyPortAttribute: tftypes.NewValue(tftypes.Bool, true)}

	for name, tc := range map[string]struct {
		config, state map[string]tftypes.Value
		warns         bool
	}{
		"limited, not configured": {config: nil, state: limited, warns: true},
		"limited, configured":     {config: limited, state: limited},
		"limited, opened":         {config: open, state: limited},
		"every port":              {config: nil, state: nil},
	} {
		t.Run(name, func(t *testing.T) {
			state := resourceRaw(ctx, t, schema, tc.state)
			plan := tfsdk.Plan{Schema: schema.Schema, Raw: state}
			resp := &resource.ModifyPlanResponse{Plan: plan}
			modifier, ok := r.(resource.ResourceWithModifyPlan)
			require.True(t, ok)
			modifier.ModifyPlan(ctx, resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: schema.Schema, Raw: resourceRaw(ctx, t, schema, tc.config)},
				State:  tfsdk.State{Schema: schema.Schema, Raw: state},
				Plan:   plan,
			}, resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			if !tc.warns {
				assert.Empty(t, resp.Diagnostics)
				return
			}
			require.Len(t, resp.Diagnostics, 1)
			assert.Contains(t, resp.Diagnostics[0].Detail(), "stays limited to tcp 5432, udp 5000-5010")
			assert.Contains(t, resp.Diagnostics[0].Detail(), "set every_port = true")
		})
	}
}
