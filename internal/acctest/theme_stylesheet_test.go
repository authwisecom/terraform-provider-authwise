package acctest_test

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// kit reads a stylesheet as base64 (kit#1249): plain CSS is refused at plan,
// and base64 reaches kit as written.
func TestAccTheme_StylesheetIsBase64(t *testing.T) {

	h := newHarness(t)
	const css = ":root { --primary-main: #{{ .primary_main }}; }"
	want := base64.StdEncoding.EncodeToString([]byte(css))
	config := func(value string) string {
		return h.providerConfig() + fmt.Sprintf(`
resource "authwise_theme" "t" {
  display_name = "Brand"
  stylesheet   = %s
}
`, value)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config:      config(fmt.Sprintf("%q", css)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`stylesheet\s+must\s+be\s+the\s+CSS\s+template\s+encoded\s+as\s+standard\s+base64[\s\S]*base64encode`),
			},
			{
				Config: config(fmt.Sprintf("base64encode(%q)", css)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("authwise_theme.t", "stylesheet", want),
					checkServer(func() error {
						h.fake.mu.Lock()
						defer h.fake.mu.Unlock()
						for _, th := range h.fake.themes {
							if th.GetStylesheet() != want {
								return fmt.Errorf("stylesheet on the server = %q", th.GetStylesheet())
							}
						}
						return nil
					}),
				),
			},
		},
	})
}
