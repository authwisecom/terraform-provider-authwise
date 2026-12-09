// Signing algorithms (PQ3, kit#129, tf#91; apis v0.98.0): an issuer's
// ordered signing_algorithms, an audience's access_token_signing_alg and an
// application's id_token_signed_response_alg, each one of the issuer's list.
package acctest_test

import (
	"fmt"
	"regexp"
	"slices"
	"testing"
	"time"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// signingConfig renders an issuer with the given signing list, an audience
// and an interactive application on it with the given choices. Each value
// is HCL; "null" leaves the field out.
func signingConfig(h *harness, list, audienceAlg, clientAlg string) string {
	return h.providerConfig() + fmt.Sprintf(`
resource "authwise_issuer" "login" {
  config = provider::authwise::issuer_config({ signing_algorithms = %s })
}

resource "authwise_audience" "api" {
  issuer_id    = authwise_issuer.login.issuer_id
  display_name = "https://api.example.com"
  config       = provider::authwise::audience_config({ access_token_signing_alg = %s })
}

data "authwise_interactive_client_config" "web" {
  allowed_redirect_uris        = ["https://app.example.com/callback"]
  id_token_signed_response_alg = %s
}

resource "authwise_application" "web" {
  issuer_id    = authwise_issuer.login.issuer_id
  display_name = "Web"
  audience_id  = authwise_audience.api.audience_id
  grant_types  = ["authorization_code"]
  config       = data.authwise_interactive_client_config.web.any
}
`, list, audienceAlg, clientAlg)
}

// fakeSigning is what the server holds: the issuer's list as written, the
// audience's and the application's choices.
func fakeSigning(h *harness) (list []string, audience, client string, err error) {
	h.fake.mu.Lock()
	defer h.fake.mu.Unlock()
	if len(h.fake.issuers) != 1 {
		return nil, "", "", fmt.Errorf("%d issuers, want 1", len(h.fake.issuers))
	}
	for _, i := range h.fake.issuers {
		list = i.GetConfig().GetSigningAlgorithms()
	}
	for _, a := range h.fake.audiences {
		if a.GetDisplayName() == "https://api.example.com" {
			audience = a.GetConfig().GetAccessTokenSigningAlg()
		}
	}
	for _, c := range h.fake.clients {
		ic := &corepb.InteractiveClientConfig{}
		if c.GetDisplayName() == "Web" && c.GetConfig().MessageIs(ic) {
			if err := c.GetConfig().UnmarshalTo(ic); err != nil {
				return nil, "", "", err
			}
			client = ic.GetIdTokenSignedResponseAlg()
		}
	}
	return list, audience, client, nil
}

func signingOnServer(h *harness, wantList []string, wantAudience, wantClient string) resource.TestCheckFunc {
	return checkServer(func() error {
		list, audience, client, err := fakeSigning(h)
		switch {
		case err != nil:
			return err
		case !slices.Equal(list, wantList):
			return fmt.Errorf("signing_algorithms = %q, want %q", list, wantList)
		case audience != wantAudience:
			return fmt.Errorf("access_token_signing_alg = %q, want %q", audience, wantAudience)
		case client != wantClient:
			return fmt.Errorf("id_token_signed_response_alg = %q, want %q", client, wantClient)
		}
		return nil
	})
}

// TestAccSigningAlgorithms_MoveOneApplication walks the documented move:
// unset sends nothing and plans clean; ES256 joins the issuer's list
// behind RS256; the audience and the application move to it; then back,
// choices first, list last. Every apply is followed by an empty plan.
func TestAccSigningAlgorithms_MoveOneApplication(t *testing.T) {

	h := newHarness(t)

	empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
	step := func(list, audienceAlg, clientAlg string, wantList []string, wantAudience, wantClient string) []resource.TestStep {
		config := signingConfig(h, list, audienceAlg, clientAlg)
		return []resource.TestStep{
			{Config: config, Check: signingOnServer(h, wantList, wantAudience, wantClient)},
			{Config: config, ConfigPlanChecks: empty},
		}
	}

	steps := make([]resource.TestStep, 0, 10)
	steps = append(steps, step(`null`, `null`, `null`, nil, "", "")...)
	steps = append(steps, step(`["RS256", "ES256"]`, `null`, `null`, []string{"RS256", "ES256"}, "", "")...)
	steps = append(steps, step(`["RS256", "ES256"]`, `"ES256"`, `"ES256"`, []string{"RS256", "ES256"}, "ES256", "ES256")...)
	steps = append(steps, step(`["RS256", "ES256"]`, `null`, `null`, []string{"RS256", "ES256"}, "", "")...)
	steps = append(steps, step(`null`, `null`, `null`, nil, "", "")...)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps:                    steps,
		CheckDestroy:             noneLeft(h),
	})
}

// TestAccSigningAlgorithms_Refused: what kit refuses at apply, in its
// words, passed on by the provider.
func TestAccSigningAlgorithms_Refused(t *testing.T) {

	cases := map[string]struct {
		list, audienceAlg, clientAlg string
		want                         *regexp.Regexp
	}{
		"not in the catalog": {
			list: `["RS256", "PS256"]`, audienceAlg: `null`, clientAlg: `null`,
			want: regexp.MustCompile(`(?s)config\.signing_algorithms\[1\]:\s+"PS256":\s+not\s+a\s+signing\s+algorithm\s+kit\s+knows`),
		},
		"listed twice": {
			list: `["ES256", "ES256"]`, audienceAlg: `null`, clientAlg: `null`,
			want: regexp.MustCompile(`(?s)config\.signing_algorithms\[1\]:\s+"ES256"\s+is\s+listed\s+twice`),
		},
		"audience off the list": {
			list: `null`, audienceAlg: `"ES256"`, clientAlg: `null`,
			want: regexp.MustCompile(`(?s)config\.access_token_signing_alg:\s+"ES256"\s+is\s+not\s+one\s+of\s+the\s+issuer's\s+signing_algorithms\s+\(RS256\)`),
		},
		"client off the list": {
			list: `["RS256"]`, audienceAlg: `null`, clientAlg: `"ES256"`,
			want: regexp.MustCompile(`(?s)config\.id_token_signed_response_alg:\s+"ES256"\s+is\s+not\s+one\s+of\s+the\s+issuer's\s+signing_algorithms`),
		},
	}

	for k, v := range cases {
		t.Run(k, func(t *testing.T) {

			h := newHarness(t)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{{
					Config:      signingConfig(h, v.list, v.audienceAlg, v.clientAlg),
					ExpectError: v.want,
				}},
				CheckDestroy: noneLeft(h),
			})
		})
	}
}

// TestAccSigningAlgorithms_InOneApply: adding ES256 and choosing it in the
// same apply is refused while its keys are being published (kit's
// publication lead), and taking ES256 off the list while the audience and
// the application name it is refused and names them. Both mean the move
// takes more than one apply, as the docs say.
func TestAccSigningAlgorithms_InOneApply(t *testing.T) {

	h := newHarness(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					h.fake.mu.Lock()
					h.fake.signingLead = time.Hour
					h.fake.mu.Unlock()
				},
				Config:      signingConfig(h, `["RS256", "ES256"]`, `"ES256"`, `null`),
				ExpectError: regexp.MustCompile(`(?s)config\.access_token_signing_alg:\s+ES256\s+keys\s+are\s+being\s+published;\s+ES256\s+can\s+be\s+chosen\s+from`),
			},
			{
				PreConfig: func() {
					h.fake.mu.Lock()
					h.fake.signingLead = 0
					h.fake.mu.Unlock()
				},
				Config: signingConfig(h, `["RS256", "ES256"]`, `"ES256"`, `"ES256"`),
				Check:  signingOnServer(h, []string{"RS256", "ES256"}, "ES256", "ES256"),
			},
			{
				Config:      signingConfig(h, `["RS256"]`, `null`, `null`),
				ExpectError: regexp.MustCompile(`(?s)config\.signing_algorithms:\s+removing\s+ES256,\s+which\s+2\s+still\s+name:.*change\s+those\s+first`),
			},
			{
				// The way back: choices first, then the list.
				Config: signingConfig(h, `["RS256", "ES256"]`, `null`, `null`),
				Check:  signingOnServer(h, []string{"RS256", "ES256"}, "", ""),
			},
			{
				Config: signingConfig(h, `["RS256"]`, `null`, `null`),
				Check:  signingOnServer(h, []string{"RS256"}, "", ""),
			},
		},
		CheckDestroy: noneLeft(h),
	})
}
