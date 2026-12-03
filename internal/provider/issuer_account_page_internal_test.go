package provider

import (
	"context"
	"testing"

	"git.authwise.com/authwise/terraform-provider-authwise/internal/generated"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIssuerWarnsOnAccountClientOverride checks the plan-time warning for
// the deprecated config.account_client_id (kit#1069, tf#90): only a value,
// in either spelling, warns, and never as an error.
func TestIssuerWarnsOnAccountClientOverride(t *testing.T) {
	ctx := context.Background()
	r := newIssuerResource()
	v, ok := r.(resource.ResourceWithValidateConfig)
	require.True(t, ok)

	cases := map[string]struct {
		config string
		warns  bool
	}{
		"no config field":   {config: `{"accessTokenExpireSeconds":600}`},
		"empty override":    {config: `{"accountClientId":""}`},
		"null override":     {config: `{"account_client_id":null}`},
		"camelCase value":   {config: `{"accountClientId":"c-1"}`, warns: true},
		"snake_case value":  {config: `{"account_client_id":"c-1"}`, warns: true},
		"not an object yet": {config: `[]`},
	}
	for name, c := range cases {
		m := generated.NewIssuerModel()
		m.Config = jsontypes.NewNormalizedValue(c.config)
		resp := &resource.ValidateConfigResponse{}
		v.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config(stateOf(ctx, t, r, m))}, resp)
		assert.False(t, resp.Diagnostics.HasError(), name)
		assert.Equal(t, c.warns, resp.Diagnostics.WarningsCount() == 1, name)
	}

	// The domain binding embeds issuerResource and has no config.
	b := newIssuerDomainBindingResource().(resource.ResourceWithValidateConfig)
	resp := &resource.ValidateConfigResponse{}
	b.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config(emptyState(ctx, t, b))}, resp)
	assert.Empty(t, resp.Diagnostics)
}
