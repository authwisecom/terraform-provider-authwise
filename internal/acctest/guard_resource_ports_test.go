// A Guard resource's ports (tf#95). Losing them opens every port, so these
// tests look at what guard-control was sent and what it holds, not only at
// state.
package acctest_test

import (
	"fmt"
	"regexp"
	"testing"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"google.golang.org/protobuf/proto"
)

const (
	portsAddr = "authwise_guard_resource.db"

	portsPostgres = `ports = [{ protocol = "tcp", from = 5432, to = 5432 }]`
	portsTwo      = `ports = [
    { protocol = "udp", from = 5000, to = 5010 },
    { protocol = "tcp", from = 5432, to = 5432 },
  ]`
	everyPort = `every_port = true`
)

// portsConfig is a network and one resource, with lines in it.
func (h *harness) portsConfig(name, lines string) string {
	return h.portsConfigKind("host", "10.0.5.12", name, lines)
}

func (h *harness) portsConfigKind(kind, address, name, lines string) string {
	return h.providerConfig() + guardTenantHCL + fmt.Sprintf(`
resource "authwise_guard_network" "office" {
  tenant_id = local.guard_tenant_id
}

resource "authwise_guard_resource" "db" {
  tenant_id    = local.guard_tenant_id
  network_id   = authwise_guard_network.office.guard_network_id
  kind         = %q
  address      = %q
  display_name = %q
  %s
}
`, kind, address, name, lines)
}

func only(rules ...*guardpb.PortRule) *guardpb.ResourcePorts {
	return &guardpb.ResourcePorts{Only: rules}
}

func rule(protocol string, from, to uint32) *guardpb.PortRule {
	return &guardpb.PortRule{Protocol: protocol, From: from, To: to}
}

// consoleSetsPorts writes ports outside Terraform.
func (h *harness) consoleSetsPorts(p *guardpb.ResourcePorts) func() {
	return func() {
		h.guard.mu.Lock()
		defer h.guard.mu.Unlock()
		for _, r := range h.guard.resources {
			r.Ports = p
		}
	}
}

func (h *harness) guardPorts(set func(*fakeGuardPorts)) func() {
	return func() {
		h.guard.mu.Lock()
		defer h.guard.mu.Unlock()
		set(&h.guard.ports)
	}
}

// serverPorts checks the ports guard-control holds, nil for every port.
func (h *harness) serverPorts(want *guardpb.ResourcePorts) resource.TestCheckFunc {
	return func(*terraform.State) error {
		h.guard.mu.Lock()
		defer h.guard.mu.Unlock()
		if n := len(h.guard.resources); n != 1 {
			return fmt.Errorf("guard-control holds %d resources, want 1", n)
		}
		for _, r := range h.guard.resources {
			if !proto.Equal(r.GetPorts(), want) {
				return fmt.Errorf("guard-control holds ports %v, want %v", r.GetPorts(), want)
			}
		}
		return nil
	}
}

// lastWrite checks the ports the last write named, nil for none.
func (h *harness) lastWrite(want *guardpb.ResourcePorts) resource.TestCheckFunc {
	return func(*terraform.State) error {
		h.guard.mu.Lock()
		defer h.guard.mu.Unlock()
		w := h.guard.ports.writes
		if len(w) == 0 || !proto.Equal(w[len(w)-1], want) {
			return fmt.Errorf("the writes named ports %v, want the last to be %v", w, want)
		}
		return nil
	}
}

func inPlan(checks ...plancheck.PlanCheck) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: checks}
}

var (
	updates  = plancheck.ExpectResourceAction(portsAddr, plancheck.ResourceActionUpdate)
	noChange = plancheck.ExpectResourceAction(portsAddr, plancheck.ResourceActionNoop)
)

func TestAccGuardResourcePorts_Lifecycle(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	postgres := only(rule("tcp", 5432, 5432))
	two := only(rule("tcp", 5432, 5432), rule("udp", 5000, 5010))
	portsPath, everyPath := tfjsonpath.New("ports"), tfjsonpath.New("every_port")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				// Every step also checks that the next plan is empty; here,
				// that the order written is not a difference.
				Config: h.portsConfig("db", portsTwo),
				Check:  resource.ComposeAggregateTestCheckFunc(h.serverPorts(two), h.lastWrite(two)),
			},
			{
				Config:           h.portsConfig("db", portsPostgres),
				ConfigPlanChecks: inPlan(updates),
				Check:            h.serverPorts(postgres),
			},
			{
				// Another attribute's update does not name ports.
				Config:           h.portsConfig("renamed", portsPostgres),
				ConfigPlanChecks: inPlan(updates),
				Check:            resource.ComposeAggregateTestCheckFunc(h.serverPorts(postgres), h.lastWrite(nil)),
			},
			{
				// The line removed: nothing changes, nothing opens.
				Config:           h.portsConfig("renamed", ""),
				ConfigPlanChecks: inPlan(noChange),
				Check:            h.serverPorts(postgres),
			},
			{
				// Nor with another change in the same apply.
				Config:           h.portsConfig("again", ""),
				ConfigPlanChecks: inPlan(updates, plancheck.ExpectKnownValue(portsAddr, portsPath, knownvalue.SetSizeExact(1))),
				Check:            resource.ComposeAggregateTestCheckFunc(h.serverPorts(postgres), h.lastWrite(nil)),
			},
			{
				// every_port opens it, and the plan shows the ports going.
				Config: h.portsConfig("again", everyPort),
				ConfigPlanChecks: inPlan(updates,
					plancheck.ExpectKnownValue(portsAddr, portsPath, knownvalue.Null()),
					plancheck.ExpectKnownValue(portsAddr, everyPath, knownvalue.Bool(true))),
				Check: resource.ComposeAggregateTestCheckFunc(h.serverPorts(nil), h.lastWrite(&guardpb.ResourcePorts{Every: true})),
			},
			{
				// Limited in the console: drift, and put back.
				PreConfig:        h.consoleSetsPorts(postgres),
				Config:           h.portsConfig("again", everyPort),
				ConfigPlanChecks: inPlan(updates, plancheck.ExpectKnownValue(portsAddr, portsPath, knownvalue.Null())),
				Check:            h.serverPorts(nil),
			},
			{
				// every_port held through another attribute's update.
				Config: h.portsConfig("open", everyPort),
				Check:  resource.ComposeAggregateTestCheckFunc(h.serverPorts(nil), h.lastWrite(nil)),
			},
			{
				Config: h.portsConfig("open", ""),
				Check:  h.serverPorts(nil),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(portsAddr, portsPath, knownvalue.Null()),
					statecheck.ExpectKnownValue(portsAddr, everyPath, knownvalue.Null()),
				},
			},
			{
				Config: h.portsConfig("open", portsPostgres),
				Check:  h.serverPorts(postgres),
			},
			{
				// Changed in the console while Terraform holds them.
				PreConfig:        h.consoleSetsPorts(two),
				Config:           h.portsConfig("open", portsPostgres),
				ConfigPlanChecks: inPlan(updates),
				Check:            h.serverPorts(postgres),
			},
			{
				// Opened in the console while Terraform holds them.
				PreConfig:        h.consoleSetsPorts(nil),
				Config:           h.portsConfig("open", portsPostgres),
				ConfigPlanChecks: inPlan(updates),
				Check:            h.serverPorts(postgres),
			},
		},
	})
}

// Ports set in the console on a resource whose configuration never named
// them, as after an upgrade: kept, through an update too.
func TestAccGuardResourcePorts_SetElsewhere(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	postgres := only(rule("tcp", 5432, 5432))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.portsConfig("db", ""), Check: h.serverPorts(nil)},
			{
				PreConfig:        h.consoleSetsPorts(postgres),
				Config:           h.portsConfig("db", ""),
				ConfigPlanChecks: inPlan(noChange),
				Check:            h.serverPorts(postgres),
			},
			{
				Config: h.portsConfig("renamed", ""),
				Check:  resource.ComposeAggregateTestCheckFunc(h.serverPorts(postgres), h.lastWrite(nil)),
			},
			{
				// A replacement would start with every port.
				Config:      h.portsConfigKind("application", "db.corp.example", "renamed", ""),
				ExpectError: regexp.MustCompile(`(?s)replacing\s+this\s+resource\s+would\s+open\s+every\s+port.*tcp\s+5432`),
			},
			{
				Config: h.portsConfigKind("application", "db.corp.example", "renamed", portsPostgres),
				Check:  h.serverPorts(postgres),
			},
			{
				Config: h.portsConfigKind("host", "10.0.5.12", "renamed", everyPort),
				Check:  h.serverPorts(nil),
			},
		},
	})
}

func TestAccGuardResourcePorts_Import(t *testing.T) {

	t.Parallel()
	h := newHarness(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.portsConfig("db", portsTwo)},
			{
				ResourceName:      portsAddr,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[portsAddr].Primary.Attributes["name"], nil
				},
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				// And with the configuration beside it, no change.
				ResourceName:    portsAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[portsAddr].Primary.Attributes["name"], nil
				},
			},
		},
	})
}

// An import cannot see that the configuration claims every_port, so the first
// plan records it, and the server's ports stay as they are. A configuration
// that says nothing of ports plans no change.
func TestAccGuardResourcePorts_ImportOpen(t *testing.T) {

	t.Parallel()
	everyPath := tfjsonpath.New("every_port")
	for name, tc := range map[string]struct {
		lines string
		first plancheck.PlanCheck
		every knownvalue.Check
	}{
		"every_port": {everyPort, updates, knownvalue.Bool(true)},
		"neither":    {"", noChange, knownvalue.Null()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			network := h.providerConfig() + guardTenantHCL + `
resource "authwise_guard_network" "office" {
  tenant_id = local.guard_tenant_id
}
`
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{
					{Config: h.portsConfig("db", tc.lines)},
					{
						// Out of the state, and still on the server.
						Config: network + `
removed {
  from = authwise_guard_resource.db
  lifecycle { destroy = false }
}
`,
						Check: h.serverPorts(nil),
					},
					{
						Config: h.portsConfig("db", tc.lines) + `
data "authwise_guard_resources" "all" {
  tenant_id  = local.guard_tenant_id
  network_id = authwise_guard_network.office.guard_network_id
}

import {
  to = authwise_guard_resource.db
  id = data.authwise_guard_resources.all.guard_resources[0].name
}
`,
						ConfigPlanChecks: inPlan(tc.first, plancheck.ExpectKnownValue(portsAddr, everyPath, tc.every)),
						Check:            h.serverPorts(nil),
					},
					{
						Config:           h.portsConfig("db", tc.lines),
						ConfigPlanChecks: inPlan(plancheck.ExpectEmptyPlan()),
					},
				},
			})
		})
	}
}

func TestAccGuardResourcePorts_DataSources(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	config := h.portsConfig("db", portsPostgres) + `
resource "authwise_guard_resource" "open" {
  tenant_id  = local.guard_tenant_id
  network_id = authwise_guard_network.office.guard_network_id
  kind       = "host"
  address    = "10.0.5.13"
}

data "authwise_guard_resource" "db" {
  name = authwise_guard_resource.db.name
}

data "authwise_guard_resource" "open" {
  name = authwise_guard_resource.open.name
}

data "authwise_guard_resources" "all" {
  tenant_id  = local.guard_tenant_id
  network_id = authwise_guard_network.office.guard_network_id
  depends_on = [authwise_guard_resource.db, authwise_guard_resource.open]
}
`
	postgres := knownvalue.SetExact([]knownvalue.Check{knownvalue.ObjectExact(map[string]knownvalue.Check{
		"protocol": knownvalue.StringExact("tcp"), "from": knownvalue.Int64Exact(5432), "to": knownvalue.Int64Exact(5432),
	})})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{{
			Config: config,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("data.authwise_guard_resource.db", tfjsonpath.New("ports"), postgres),
				statecheck.ExpectKnownValue("data.authwise_guard_resource.open", tfjsonpath.New("ports"), knownvalue.Null()),
				statecheck.ExpectKnownValue("data.authwise_guard_resources.all", tfjsonpath.New("guard_resources"),
					knownvalue.SetPartial([]knownvalue.Check{
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"address": knownvalue.StringExact("10.0.5.12"), "ports": postgres}),
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"address": knownvalue.StringExact("10.0.5.13"), "ports": knownvalue.Null()}),
					})),
			},
		}},
	})
}

func TestAccGuardResourcePorts_RefusedAtPlan(t *testing.T) {

	t.Parallel()
	many := "ports = [for p in range(1, 18) : { protocol = \"tcp\", from = p, to = p }]"

	for name, tc := range map[string]struct{ lines, want string }{
		"empty":         {`ports = []`, `ports\s+is\s+empty.*every_port\s+=\s+true`},
		"both":          {portsPostgres + "\n  " + everyPort, `ports\s+and\s+every_port\s+are\s+both\s+set`},
		"false":         {`every_port = false`, `every_port\s+can\s+only\s+be\s+true.*list\s+the\s+ports`},
		"seventeen":     {many, `at\s+most\s+16\s+rules`},
		"protocol":      {`ports = [{ protocol = "icmp", from = 1, to = 1 }]`, `must\s+be\s+tcp\s+or\s+udp`},
		"port zero":     {`ports = [{ protocol = "tcp", from = 0, to = 1 }]`, `1\s+to\s+65535`},
		"backwards":     {`ports = [{ protocol = "tcp", from = 9, to = 1 }]`, `from\s+must\s+not\s+be\s+higher`},
		"one end alone": {`ports = [{ protocol = "tcp", from = 9 }]`, `"to"\s+is\s+required`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{{
					Config:      h.portsConfig("db", tc.lines),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(`(?s)` + tc.want),
				}},
			})
		})
	}
}

// Values known only at apply are refused there, before any write.
func TestAccGuardResourcePorts_RefusedAtApply(t *testing.T) {

	t.Parallel()
	for name, tc := range map[string]struct{ lines, want string }{
		"empty": {`ports = [for p in terraform_data.late.output : { protocol = "tcp", from = p, to = p }]`, `ports\s+is\s+empty`},
		"both": {`every_port = length(terraform_data.late.output) == 0
  ` + portsPostgres, `both\s+set`},
		"false": {`every_port = length(terraform_data.late.output) != 0`, `can\s+only\s+be\s+true`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{{
					Config: h.portsConfig("db", tc.lines) + `
resource "terraform_data" "late" {
  input = toset([])
}
`,
					ExpectError: regexp.MustCompile(`(?s)` + tc.want),
				}},
			})
			h.guard.mu.Lock()
			defer h.guard.mu.Unlock()
			if n := len(h.guard.ports.writes); n != 0 {
				t.Errorf("guard-control was sent %d resource writes, want none", n)
			}
		})
	}
}

// A guard-control before v0.42.0 drops ports. A create is undone and fails.
func TestAccGuardResourcePorts_OldServerCreate(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	h.guard.ports.old = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config:      h.portsConfig("db", portsPostgres),
				ExpectError: regexp.MustCompile(`(?s)gives\s+every\s+port.*v0\.42\.0.*The\s+new\s+resource\s+was\s+deleted`),
			},
			{
				// Nothing was left behind, and without ports it works.
				PreConfig: func() {
					h.guard.mu.Lock()
					defer h.guard.mu.Unlock()
					if n := len(h.guard.resources); n != 0 {
						t.Errorf("guard-control holds %d resources, want none", n)
					}
				},
				Config: h.portsConfig("db", ""),
				Check:  h.serverPorts(nil),
			},
		},
	})
}

func TestAccGuardResourcePorts_OldServerCreateNotDeleted(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	h.guard.ports.old, h.guard.ports.refuseDelete = true, true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config:      h.portsConfig("db", portsPostgres),
				ExpectError: regexp.MustCompile(`(?s)Deleting\s+the\s+new\s+resource\s+failed\s+too.*/resources/res-[0-9]+\s+still\s+exists`),
			},
			{
				// Deleted by hand, as the message asks.
				PreConfig: func() {
					h.guard.mu.Lock()
					defer h.guard.mu.Unlock()
					clear(h.guard.resources)
				},
				Config: h.providerConfig(),
			},
		},
	})
}

func TestAccGuardResourcePorts_OldServerUpdate(t *testing.T) {

	t.Parallel()
	h := newHarness(t)
	h.guard.ports.old = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.portsConfig("db", "")},
			{
				// Refused as v0.40.1 does, the rename with it.
				Config:      h.portsConfig("renamed", portsPostgres),
				ExpectError: regexp.MustCompile(`(?s)does\s+not\s+support\s+ports.*still\s+open\s+on\s+every\s+port.*nothing\s+in\s+this\s+update\s+was\s+saved.*v0\.42\.0`),
			},
			{
				Config:           h.portsConfig("db", ""),
				ConfigPlanChecks: inPlan(noChange),
				Check:            h.serverPorts(nil),
			},
			{
				PreConfig:   h.guardPorts(func(p *fakeGuardPorts) { p.oldMask = true }),
				Config:      h.portsConfig("db", portsPostgres),
				ExpectError: regexp.MustCompile(`(?s)gives\s+every\s+port,\s+not\s+only\s+tcp\s+5432`),
			},
			{
				// The failed apply did not record the ports as set.
				PreConfig:        h.guardPorts(func(p *fakeGuardPorts) { p.old = false }),
				Config:           h.portsConfig("db", portsPostgres),
				ConfigPlanChecks: inPlan(updates),
				Check:            h.serverPorts(only(rule("tcp", 5432, 5432))),
			},
		},
	})
}

func TestAccGuardResourcePorts_NodeLacksCapability(t *testing.T) {

	t.Parallel()
	h := newHarness(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.portsConfig("db", "")},
			{
				PreConfig:   h.guardPorts(func(p *fakeGuardPorts) { p.lacksCapability = "gateway-1 (nd-7)" }),
				Config:      h.portsConfig("db", portsPostgres),
				ExpectError: regexp.MustCompile(`(?s)gateway-1\s+\(nd-7\)\s+cannot\s+serve\s+a\s+resource\s+with\s+ports`),
			},
		},
	})
}

// The console changes the ports between the plan and an apply that changes
// only the name: the name is saved, and no one sees "provider produced
// inconsistent result".
func TestAccGuardResourcePorts_ChangedSincePlan(t *testing.T) {

	t.Parallel()
	postgres, https := only(rule("tcp", 5432, 5432)), only(rule("tcp", 443, 443))

	for name, tc := range map[string]struct {
		lines string
		// before is what the server has at plan, and raced at apply.
		before, raced *guardpb.ResourcePorts
		// want is the error; empty for an apply that succeeds.
		want string
		// after is what the next apply leaves.
		after *guardpb.ResourcePorts
	}{
		"not configured, changed": {before: postgres, raced: https, after: https},
		"not configured, opened":  {before: postgres, raced: nil, after: nil},
		"not configured, limited": {before: nil, raced: https, after: https},
		"configured, changed":     {lines: portsPostgres, before: postgres, raced: https, want: `now\s+limited\s+to\s+tcp\s+443.*Plan\s+again`, after: postgres},
		"configured, opened":      {lines: portsPostgres, before: postgres, raced: nil, want: `now\s+open\s+on\s+every\s+port.*Plan\s+again`, after: postgres},
		"every port, limited":     {lines: everyPort, before: nil, raced: https, want: `now\s+limited\s+to\s+tcp\s+443.*Plan\s+again`, after: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			race := func(set func(*guardpb.Resource)) func() {
				return h.guardPorts(func(p *fakeGuardPorts) { p.race = set })
			}
			raced := resource.TestStep{
				PreConfig: race(func(r *guardpb.Resource) { r.Ports = tc.raced }),
				Config:    h.portsConfig("renamed", tc.lines),
			}
			if tc.want != "" {
				raced.ExpectError = regexp.MustCompile(`(?s)` + tc.want)
			} else {
				raced.Check = resource.ComposeAggregateTestCheckFunc(h.serverPorts(tc.raced), h.lastWrite(nil))
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{
					{Config: h.portsConfig("db", tc.lines)},
					{PreConfig: h.consoleSetsPorts(tc.before), Config: h.portsConfig("db", tc.lines)},
					raced,
					{
						PreConfig: race(nil),
						Config:    h.portsConfig("renamed", tc.lines),
						Check: resource.ComposeAggregateTestCheckFunc(h.serverPorts(tc.after),
							resource.TestCheckResourceAttr(portsAddr, "display_name", "renamed")),
					},
				},
			})
		})
	}
}
