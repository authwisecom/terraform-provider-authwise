package acctest_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"git.authwise.com/authwise/api-client-support/credentials/bearer"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Terraform with a person's awctl login (tf#96), renewed on the way: it
// works, and no token is in the state or in Terraform's most detailed log.
func TestAccAwctlLogin(t *testing.T) {

	h := newHarness(t)
	home := t.TempDir()
	log := filepath.Join(t.TempDir(), "terraform.log")
	t.Setenv("HOME", home)
	t.Setenv("TF_ACC_LOG", "TRACE")
	t.Setenv("TF_ACC_LOG_PATH", log)

	const refresh, rotated, access = "person-refresh-token", "person-rotated-token", "person-old-token"
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("refresh_token") != refresh {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q,"expires_in":900}`, strings.TrimPrefix(accTestBearer, "Bearer "), rotated)
	}))
	t.Cleanup(tokens.Close)

	config := fmt.Sprintf(`
provider "authwise" {
  endpoint       = %q
  guard_endpoint = %q
  insecure       = true
  auth_issuer    = "https://auth.example.com"
}
%s
resource "authwise_guard_network" "office" {
  tenant_id = local.guard_tenant_id
}
`, h.grpcAddr, h.guardAddr, guardTenantHCL)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)not\s+signed\s+in\s+to\s+https://auth\.example\.com.*awctl\s+auth\s+login`),
			},
			{
				PreConfig: func() {
					// printf %s https://auth.example.com | shasum -a 256 | cut -c1-16
					err := bearer.WriteData(filepath.Join(home, ".awctl.d", "credentials", "1ce18487e0b9bfef.json"), &bearer.Data{
						Issuer: "https://auth.example.com", AccessToken: access, ExpiresAt: 1,
						RefreshToken: refresh, TokenEndpoint: tokens.URL, ClientID: "c-cli",
					})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				Check: func(s *terraform.State) error {
					b, err := json.Marshal(s)
					if err != nil {
						return err
					}
					return noTokens("the state", string(b), refresh, rotated, access)
				},
			},
		},
	})

	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "authwise_guard_network") {
		t.Fatal("the log does not cover the apply")
	}
	if err := noTokens("the log", string(b), refresh, rotated, access); err != nil {
		t.Error(err)
	}
}

func noTokens(where, text string, tokens ...string) error {
	for _, token := range append(tokens, strings.TrimPrefix(accTestBearer, "Bearer ")) {
		if strings.Contains(text, token) {
			return fmt.Errorf("%s holds the token %s", where, token)
		}
	}
	return nil
}
