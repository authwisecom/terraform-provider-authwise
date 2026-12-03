// The issuer's account page (kit#827, #34; kit#1069, tf#90): kit creates
// the account audience (`urn:authwise:account`) and the account client in
// it with the issuer, and reports them in the output-only
// account_audience_id and account_client_id, outside config.
package acctest_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// accountClientConfig renders an issuer that sets config, a caller's
// audience, and data source reads of the issuer and its audiences ordered
// after them.
func accountClientConfig(h *harness, ttl int) string {
	return h.providerConfig() + fmt.Sprintf(`
resource "authwise_domain" "login" {
  hostname = "login.example.com"
}

resource "authwise_issuer" "login" {
  domain_id = authwise_domain.login.domain_id
  config    = jsonencode({ accessTokenExpireSeconds = %d })
}

resource "authwise_audience" "api" {
  issuer_id    = authwise_issuer.login.issuer_id
  display_name = "https://api.example.com"
}

data "authwise_issuer" "login" {
  name       = authwise_issuer.login.name
  depends_on = [authwise_audience.api]
}

data "authwise_audiences" "login" {
  issuer_id  = authwise_issuer.login.issuer_id
  depends_on = [authwise_audience.api]
}
`, ttl)
}

// fakeAccountPage is the account audience and client kit made for the only
// issuer.
func fakeAccountPage(h *harness) (audience, client string, err error) {
	h.fake.mu.Lock()
	defer h.fake.mu.Unlock()
	if len(h.fake.issuers) != 1 {
		return "", "", fmt.Errorf("%d issuers, want 1", len(h.fake.issuers))
	}
	for _, i := range h.fake.issuers {
		if i.GetAccountClientId() == "" || i.GetAccountAudienceId() == "" {
			return "", "", fmt.Errorf("issuer %s has no account page: audience %q, client %q", i.GetName(), i.GetAccountAudienceId(), i.GetAccountClientId())
		}
		if o := i.GetConfig().GetAccountClientId(); o != "" { //nolint:staticcheck // SA1019: the deprecated override is checked on purpose
			return "", "", fmt.Errorf("config.account_client_id = %q, want it left out", o)
		}
		return i.GetAccountAudienceId(), i.GetAccountClientId(), nil
	}
	return "", "", nil
}

// TestAccIssuer_AccountClient checks the account page kit creates with the
// issuer: both ids read back on the apply that creates the issuer, never
// drift an issuer that sets config, and the account audience lists beside
// a caller's own.
func TestAccIssuer_AccountClient(t *testing.T) {
	h := newHarness(t)

	matchesFake := func(addr string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			audience, client, err := fakeAccountPage(h)
			if err != nil {
				return err
			}
			return resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "account_audience_id", audience),
				resource.TestCheckResourceAttr(addr, "account_client_id", client),
			)(s)
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config: accountClientConfig(h, 600),
				Check: resource.ComposeAggregateTestCheckFunc(
					matchesFake("authwise_issuer.login"),
					matchesFake("data.authwise_issuer.login"),
					resource.TestCheckResourceAttr("data.authwise_audiences.login", "audiences.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("data.authwise_audiences.login", "audiences.*",
						map[string]string{"display_name": "urn:authwise:account"}),
					resource.TestCheckTypeSetElemNestedAttrs("data.authwise_audiences.login", "audiences.*",
						map[string]string{"display_name": "https://api.example.com"}),
				),
			},
			{
				// The refresh finds nothing to change.
				Config: accountClientConfig(h, 600),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Rewriting config leaves the account page in place.
				Config: accountClientConfig(h, 900),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("authwise_issuer.login", plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue("authwise_issuer.login", tfjsonpath.New("account_client_id"), knownvalue.NotNull()),
						plancheck.ExpectKnownValue("authwise_issuer.login", tfjsonpath.New("account_audience_id"), knownvalue.NotNull()),
					},
				},
				Check: matchesFake("authwise_issuer.login"),
			},
		},
	})
}

// TestAccIssuer_AccountClientOverrideRefused checks the deprecated
// config.account_client_id (AC-D7): kit refuses a create that sets it, in
// its own words.
func TestAccIssuer_AccountClientOverrideRefused(t *testing.T) {
	h := newHarness(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{{
			Config: h.providerConfig() + `
resource "authwise_issuer" "login" {
  config = jsonencode({ accountClientId = "c-mine" })
}
`,
			ExpectError: regexp.MustCompile(`config\.account_client_id:\s+deprecated\s+and\s+no\s+longer\s+written`),
		}},
	})
}

// TestAccAudience_ReservedName checks that a caller's audience may not take
// a name under kit's prefix (AC-D3): the account audience's name is a
// token's aud.
func TestAccAudience_ReservedName(t *testing.T) {
	h := newHarness(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{{
			Config: h.providerConfig() + `
resource "authwise_issuer" "login" {}

resource "authwise_audience" "taken" {
  issuer_id    = authwise_issuer.login.issuer_id
  display_name = "urn:authwise:account"
}
`,
			ExpectError: regexp.MustCompile(`names\s+starting\s+"urn:authwise:"\s+are\s+reserved`),
		}},
	})
}

// TestAccIssuer_AccountAudienceGoesWithIssuer checks that destroying an
// issuer takes kit's account audience and client with it: nothing of the
// account page is left in the fake.
func TestAccIssuer_AccountAudienceGoesWithIssuer(t *testing.T) {
	h := newHarness(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{{
			Config: h.providerConfig() + `
resource "authwise_issuer" "login" {}
`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("authwise_issuer.login", tfjsonpath.New("account_audience_id"), knownvalue.NotNull()),
			},
		}},
		CheckDestroy: func(*terraform.State) error {
			h.fake.mu.Lock()
			defer h.fake.mu.Unlock()
			if n, m := len(h.fake.audiences), len(h.fake.clients); n != 0 || m != 0 {
				return fmt.Errorf("after destroy: %d audiences, %d clients, want none", n, m)
			}
			return nil
		},
	})
}
