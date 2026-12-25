package acctest_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// A node's approximate location never reaches Terraform: not the resource's
// state, nor either data source's, through a create, a refresh and an update.
func TestAccGuardNode_NoPlaceInState(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	config := func(name string) string {
		return h.providerConfig() + guardTenantHCL + fmt.Sprintf(`
resource "authwise_guard_network" "office" {
  tenant_id = local.guard_tenant_id
}

resource "authwise_guard_node" "x" {
  tenant_id    = local.guard_tenant_id
  network_id   = authwise_guard_network.office.guard_network_id
  display_name = %q
}

data "authwise_guard_node" "x" {
  name = authwise_guard_node.x.name
}

data "authwise_guard_nodes" "all" {
  tenant_id  = local.guard_tenant_id
  network_id = authwise_guard_network.office.guard_network_id
  depends_on = [authwise_guard_node.x]
}
`, name)
	}
	placeless := func(s *terraform.State) error {
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		for _, word := range []string{"last_seen_place", "Lisbon"} {
			if strings.Contains(string(b), word) {
				return fmt.Errorf("the state holds %q", word)
			}
		}
		return nil
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config: config("db"),
				Check: resource.ComposeAggregateTestCheckFunc(placeless,
					resource.TestCheckResourceAttrSet("authwise_guard_node.x", "auth_code"),
					resource.TestCheckResourceAttr("data.authwise_guard_node.x", "display_name", "db"),
					resource.TestCheckResourceAttr("data.authwise_guard_nodes.all", "guard_nodes.0.display_name", "db")),
			},
			{
				PreConfig: func() {
					h.guard.mu.Lock()
					defer h.guard.mu.Unlock()
					for _, n := range h.guard.nodes {
						n.LastSeenPlace = &guardpb.Place{Country: "PT", City: "Lisbon"}
					}
				},
				Config: config("renamed"),
				Check: resource.ComposeAggregateTestCheckFunc(placeless,
					resource.TestCheckResourceAttrSet("authwise_guard_node.x", "auth_code"),
					resource.TestCheckResourceAttr("data.authwise_guard_node.x", "display_name", "renamed")),
			},
		},
	})
}
