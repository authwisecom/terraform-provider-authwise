// One sign-up realm per issuer (kit#1148, tf#94): kit refuses a realm or
// issuer save that leaves an issuer with more than one realm with self
// sign-up, or with a sign-up realm that is not its default target. The
// provider shows kit's message as kit sends it.
package acctest_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// kitWords matches kit's message in full, as Terraform prints it: words
// may wrap onto new lines, and each <realm> or <issuer> stands for a full
// resource name.
func kitWords(message string) *regexp.Regexp {
	words := strings.Fields(message)
	for i, w := range words {
		w = regexp.QuoteMeta(w)
		w = strings.ReplaceAll(w, "<realm>", `tenants/[^\s,;/]+/realms/[^\s,;/]+`)
		w = strings.ReplaceAll(w, "<issuer>", `tenants/[^\s,;/]+/issuers/[^\s,;/]+`)
		words[i] = w
	}
	return regexp.MustCompile(strings.Join(words, `\s+`))
}

// signupConfig renders realms a, b and c with self sign-up as given, and,
// when names is not empty, an issuer serving those realms with def as its
// default target.
func signupConfig(h *harness, signup map[string]bool, names []string, def string) string {
	var b strings.Builder
	b.WriteString(h.providerConfig())
	for _, r := range []string{"a", "b", "c"} {
		fmt.Fprintf(&b, `
resource "authwise_realm" %q {
  display_name = %q
  config       = provider::authwise::realm_config({ provisioning = { self_signup = %t } })
}
`, r, strings.ToUpper(r), signup[r])
	}
	if len(names) > 0 {
		refs := make([]string, len(names))
		for i, n := range names {
			refs[i] = "authwise_realm." + n + ".name"
		}
		fmt.Fprintf(&b, `
resource "authwise_issuer" "login" {
  config = provider::authwise::issuer_config({
    multi_realm_provider_selector = {
      realm_names    = [%s]
      default_target = { realm_name = authwise_realm.%s.name }
    }
  })
}
`, strings.Join(refs, ", "), def)
	}
	return b.String()
}

// signupOnServer checks which realms have self sign-up and which realm is
// the issuer's default target, on the server.
func signupOnServer(h *harness, wantSignup []string, wantDefault string) resource.TestCheckFunc {
	return checkServer(func() error {
		h.fake.mu.Lock()
		defer h.fake.mu.Unlock()
		var got []string
		byName := map[string]string{}
		for name, r := range h.fake.realms {
			byName[name] = strings.ToLower(r.GetDisplayName())
			if signupOn(r) {
				got = append(got, byName[name])
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, wantSignup) {
			return fmt.Errorf("sign-up realms %v, want %v", got, wantSignup)
		}
		for _, i := range h.fake.issuers {
			if d := byName[i.GetConfig().GetMultiRealmProviderSelector().GetDefaultTarget().GetRealmName()]; d != wantDefault {
				return fmt.Errorf("default target %q, want %q", d, wantDefault)
			}
		}
		return nil
	})
}

// TestAccSignupRealm_RealmSave: turning self sign-up on in a second realm
// of the issuer is refused, and so is turning it on in a realm that is not
// the default target. Moving sign-up from A to B takes two applies: A off
// and the default target moved to B, then B on.
func TestAccSignupRealm_RealmSave(t *testing.T) {

	h := newHarness(t)
	ab := []string{"a", "b"}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config: signupConfig(h, map[string]bool{"a": true}, ab, "a"),
				Check:  signupOnServer(h, []string{"a"}, "a"),
			},
			{
				// B is not the default target: that is kit's answer, though
				// A already has sign-up too.
				Config:      signupConfig(h, map[string]bool{"a": true, "b": true}, ab, "a"),
				ExpectError: kitWords(`config.provisioning.self_signup: <realm> is not the default target of issuer <issuer>; an issuer's sign-up realm is its default target. Make <realm> the issuer's default target first, or leave self sign-up off`),
			},
			{
				// One apply cannot move it: B on is saved before the issuer,
				// which still names A.
				Config:      signupConfig(h, map[string]bool{"b": true}, ab, "b"),
				ExpectError: kitWords(`config.provisioning.self_signup: <realm> is not the default target of issuer <issuer>`),
			},
			{
				Config: signupConfig(h, map[string]bool{}, ab, "b"),
				Check:  signupOnServer(h, nil, "b"),
			},
			{
				Config: signupConfig(h, map[string]bool{"b": true}, ab, "b"),
				Check:  signupOnServer(h, []string{"b"}, "b"),
			},
		},
		CheckDestroy: noneLeft(h),
	})
}

// TestAccSignupRealm_Taken: with B the default target, turning self
// sign-up on in B is refused while A, also served, still has it; kit names
// A. A is put there out of band, as a kit from before kit#1148 could have
// left it, since kit refuses the save that would make it.
func TestAccSignupRealm_Taken(t *testing.T) {

	h := newHarness(t)
	ab := []string{"a", "b"}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{
				Config: signupConfig(h, map[string]bool{}, ab, "b"),
			},
			{
				PreConfig: func() {
					h.fake.mu.Lock()
					defer h.fake.mu.Unlock()
					for _, r := range h.fake.realms {
						if r.GetDisplayName() == "A" {
							r.Config = &corepb.RealmConfig{Provisioning: &corepb.ProvisioningPolicy{SelfSignup: true}}
						}
					}
				},
				Config:      signupConfig(h, map[string]bool{"a": true, "b": true}, ab, "b"),
				ExpectError: kitWords(`config.provisioning.self_signup: issuer <issuer> already has a sign-up realm, <realm>; an issuer has one sign-up realm, its default target. Turn self sign-up off in <realm> first, or leave it off here`),
			},
		},
		CheckDestroy: noneLeft(h),
	})
}

// TestAccSignupRealm_IssuerSave: an issuer that would serve two or three
// sign-up realms is refused at realm_names, and one whose only sign-up
// realm is not its default target at default_target.
func TestAccSignupRealm_IssuerSave(t *testing.T) {

	cases := map[string]struct {
		signup map[string]bool
		names  []string
		def    string
		want   *regexp.Regexp
	}{
		"two": {
			signup: map[string]bool{"a": true, "b": true},
			names:  []string{"a", "b"}, def: "a",
			want: kitWords(`config.multi_realm_provider_selector.realm_names: <realm> and <realm> both have self sign-up on; an issuer has one sign-up realm, its default target. Turn self sign-up off in all but the default target`),
		},
		"three": {
			signup: map[string]bool{"a": true, "b": true, "c": true},
			names:  []string{"a", "b", "c"}, def: "a",
			want: kitWords(`config.multi_realm_provider_selector.realm_names: <realm>, <realm> and <realm> all have self sign-up on`),
		},
		"not the default": {
			signup: map[string]bool{"b": true},
			names:  []string{"a", "b"}, def: "a",
			want: kitWords(`config.multi_realm_provider_selector.default_target: <realm> has self sign-up on but is not the default target; an issuer's sign-up realm is its default target. Make <realm> the default target, or turn its self sign-up off`),
		},
	}

	for k, v := range cases {
		t.Run(k, func(t *testing.T) {

			h := newHarness(t)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoFactories(),
				Steps: []resource.TestStep{{
					Config:      signupConfig(h, v.signup, v.names, v.def),
					ExpectError: v.want,
				}},
				CheckDestroy: noneLeft(h),
			})
		})
	}
}
