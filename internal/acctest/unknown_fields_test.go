package acctest_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"testing"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// newerField is a setting as a server newer than the provider sends it: a
// field number the provider's apis do not have.
var newerField = protowire.AppendString(protowire.AppendTag(nil, 9000, protowire.BytesType), "set in the console")

// editRealm changes the harness's one realm on the server, as the console
// would.
func (h *harness) editRealm(t *testing.T, edit func(*corepb.RealmConfig)) func() {
	return func() {
		t.Helper()
		h.fake.mu.Lock()
		defer h.fake.mu.Unlock()
		if len(h.fake.realms) != 1 {
			t.Fatalf("%d realms on the server, want 1", len(h.fake.realms))
		}
		for _, r := range h.fake.realms {
			if r.GetConfig() == nil {
				r.Config = &corepb.RealmConfig{}
			}
			edit(r.GetConfig())
		}
	}
}

// holdsNewer checks whether the message pick returns still has newerField.
func (h *harness) holdsNewer(want bool, pick func(*corepb.RealmConfig) proto.Message) resource.TestCheckFunc {
	return checkServer(func() error {
		h.fake.mu.Lock()
		defer h.fake.mu.Unlock()
		for _, r := range h.fake.realms {
			if got := string(pick(r.GetConfig()).ProtoReflect().GetUnknown()) == string(newerField); got != want {
				return fmt.Errorf("the newer setting is on the server: %v, want %v", got, want)
			}
		}
		return nil
	})
}

// warningRecorder is a provider server that keeps the warnings its reads and
// applies answer with, which the test framework does not show.
type warningRecorder struct {
	tfprotov6.ProviderServer
	log *warningLog
}

type warningLog struct {
	mu       sync.Mutex
	warnings []string
}

func (l *warningLog) add(diags []*tfprotov6.Diagnostic) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning {
			l.warnings = append(l.warnings, d.Summary+"\n"+d.Detail)
		}
	}
}

// expect checks that a warning matching pattern came since the last expect.
func (l *warningLog) expect(pattern string) resource.TestCheckFunc {
	return checkServer(func() error {
		l.mu.Lock()
		defer l.mu.Unlock()
		got := l.warnings
		l.warnings = nil
		for _, w := range got {
			if regexp.MustCompile(pattern).MatchString(w) {
				return nil
			}
		}
		return fmt.Errorf("no warning matches %q in %q", pattern, got)
	})
}

func (s warningRecorder) ReadResource(ctx context.Context, req *tfprotov6.ReadResourceRequest) (*tfprotov6.ReadResourceResponse, error) {
	resp, err := s.ProviderServer.ReadResource(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func (s warningRecorder) ApplyResourceChange(ctx context.Context, req *tfprotov6.ApplyResourceChangeRequest) (*tfprotov6.ApplyResourceChangeResponse, error) {
	resp, err := s.ProviderServer.ApplyResourceChange(ctx, req)
	if resp != nil {
		s.log.add(resp.Diagnostics)
	}
	return resp, err
}

func recordingFactories(log *warningLog) map[string]func() (tfprotov6.ProviderServer, error) {
	inner := protoFactories()["authwise"]
	return map[string]func() (tfprotov6.ProviderServer, error){
		"authwise": func() (tfprotov6.ProviderServer, error) {
			s, err := inner()
			return warningRecorder{ProviderServer: s, log: log}, err
		},
	}
}

func policyOf(c *corepb.RealmConfig) proto.Message { return c.GetAuthentication() }

func (h *harness) realmConfig(displayName, config string) string {
	return h.providerConfig() + fmt.Sprintf(`
resource "authwise_realm" "r" {
  display_name = %q
  config       = %s
}
`, displayName, config)
}

const (
	configBefore = `jsonencode({ signup = { welcomeMessage = true } })`
	configAfter  = `jsonencode({ signup = { welcomeMessage = true }, defaultLocale = "fr" })`
)

func policyConfig(minFactors int) string {
	return fmt.Sprintf(`
resource "authwise_realm_authentication_policy" "p" {
  realm = authwise_realm.r.name
  floor = {
    mode        = "NONE"
    min_factors = %d
  }
}
`, minFactors)
}

// authwise_realm does not own the policy: a change to the rest of the config
// keeps the policy's newer settings, at any depth.
func TestAccUnknownFields_RealmKeepsThePolicys(t *testing.T) {

	h := newHarness(t)
	log := &warningLog{}
	floorOf := func(c *corepb.RealmConfig) proto.Message { return c.GetAuthentication().GetFloor() }

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: recordingFactories(log),
		Steps: []resource.TestStep{
			{Config: h.realmConfig("R", configBefore)},
			{
				PreConfig: h.editRealm(t, func(c *corepb.RealmConfig) {
					c.Authentication = &corepb.AuthenticationPolicy{Floor: &corepb.Requirement{}}
					c.GetAuthentication().ProtoReflect().SetUnknown(newerField)
					c.GetAuthentication().GetFloor().ProtoReflect().SetUnknown(newerField)
				}),
				Config:   h.realmConfig("R", configBefore),
				PlanOnly: true,
			},
			{
				Config: h.realmConfig("R", configAfter),
				Check: resource.ComposeAggregateTestCheckFunc(
					log.expect(`were kept[\s\S]*config\.authentication`),
					h.holdsNewer(true, policyOf), h.holdsNewer(true, floorOf),
					checkServer(func() error {
						h.fake.mu.Lock()
						defer h.fake.mu.Unlock()
						for _, r := range h.fake.realms {
							if l := r.GetConfig().GetDefaultLocale(); l != "fr" {
								return fmt.Errorf("default locale = %q: the change itself was not written", l)
							}
						}
						return nil
					})),
			},
			// Removing config clears it, and still not the policy.
			{Config: h.realmConfig("R", "null"), Check: resource.ComposeAggregateTestCheckFunc(
				log.expect(`were kept`), h.holdsNewer(true, policyOf))},
		},
	})
}

// authwise_realm owns the rest of the config: it refuses to write over newer
// settings there, and still changes what is outside config.
func TestAccUnknownFields_RealmRefusesItsOwn(t *testing.T) {

	h := newHarness(t)
	signupOf := func(c *corepb.RealmConfig) proto.Message { return c.GetSignup() }

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.realmConfig("R", configBefore)},
			{
				PreConfig:   h.editRealm(t, func(c *corepb.RealmConfig) { c.GetSignup().ProtoReflect().SetUnknown(newerField) }),
				Config:      h.realmConfig("R", configAfter),
				ExpectError: regexp.MustCompile(`nothing was written[\s\S]*config\.signup[\s\S]*Upgrade\s+the\s+provider`),
			},
			{
				Config: h.realmConfig("Renamed", configBefore),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("authwise_realm.r", "display_name", "Renamed"),
					h.holdsNewer(true, signupOf)),
			},
		},
	})
}

// A realm without config stays without a diff when all its config is newer
// settings.
func TestAccUnknownFields_RealmWithoutConfig(t *testing.T) {

	h := newHarness(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: h.realmConfig("R", "null")},
			{
				PreConfig: h.editRealm(t, func(c *corepb.RealmConfig) { c.ProtoReflect().SetUnknown(newerField) }),
				Config:    h.realmConfig("R", "null"),
				PlanOnly:  true,
			},
		},
	})
}

// The policy resource owns the policy: an unchanged one stays clean, zero
// values included, a change is refused, and it goes through once the setting
// is cleared.
func TestAccUnknownFields_PolicyRefuses(t *testing.T) {

	h := newHarness(t)
	log := &warningLog{}
	realm := h.realmConfig("R", configBefore)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: recordingFactories(log),
		Steps: []resource.TestStep{
			{Config: realm + policyConfig(0)},
			{
				PreConfig: h.editRealm(t, func(c *corepb.RealmConfig) { c.GetAuthentication().ProtoReflect().SetUnknown(newerField) }),
				Config:    realm + policyConfig(0),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					log.expect(`does not know[\s\S]*config\.authentication[\s\S]*Upgrade the provider`),
					h.holdsNewer(true, policyOf)),
			},
			{
				Config:      realm + policyConfig(1),
				ExpectError: regexp.MustCompile(`policy was not written[\s\S]*config\.authentication[\s\S]*Upgrade\s+the\s+provider`),
			},
			{
				PreConfig: func() {
					h.editRealm(t, func(c *corepb.RealmConfig) {
						if string(c.GetAuthentication().ProtoReflect().GetUnknown()) != string(newerField) {
							t.Error("the refused write removed the newer setting")
						}
						c.GetAuthentication().ProtoReflect().SetUnknown(nil)
					})()
				},
				Config: realm + policyConfig(1),
				Check:  resource.TestCheckResourceAttr("authwise_realm_authentication_policy.p", "floor.min_factors", "1"),
			},
			// Destroying the policy clears it, newer settings included.
			{
				PreConfig: h.editRealm(t, func(c *corepb.RealmConfig) { c.GetAuthentication().ProtoReflect().SetUnknown(newerField) }),
				Config:    realm,
				Check: resource.ComposeAggregateTestCheckFunc(log.expect(`cleared with the policy`), checkServer(func() error {
					h.fake.mu.Lock()
					defer h.fake.mu.Unlock()
					for _, r := range h.fake.realms {
						if r.GetConfig().GetAuthentication() != nil {
							return errors.New("the policy is still there")
						}
					}
					return nil
				})),
			},
		},
	})
}

// Taking over a realm's policy replaces it: refused as an update is.
func TestAccUnknownFields_PolicyCreateRefuses(t *testing.T) {

	h := newHarness(t)
	realm := h.realmConfig("R", configBefore)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoFactories(),
		Steps: []resource.TestStep{
			{Config: realm},
			{
				PreConfig: h.editRealm(t, func(c *corepb.RealmConfig) {
					c.Authentication = &corepb.AuthenticationPolicy{}
					c.GetAuthentication().ProtoReflect().SetUnknown(newerField)
				}),
				Config:      realm + policyConfig(1),
				ExpectError: regexp.MustCompile(`policy was not written`),
			},
		},
	})
}

// Other kinds of object only warn, a packed config included.
func TestAccUnknownFields_FactorWarns(t *testing.T) {

	h := newHarness(t)
	log := &warningLog{}
	config := h.realmConfig("R", configBefore) + `
data "authwise_factor_totp" "totp" {
  digits    = 8
  algorithm = "SHA256"
}
resource "authwise_factor" "f" {
  realm_id     = authwise_realm.r.realm_id
  display_name = "Authenticator app"
  factor_type  = "totp"
  config       = data.authwise_factor_totp.totp.any
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: recordingFactories(log),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					h.fake.mu.Lock()
					defer h.fake.mu.Unlock()
					for _, f := range h.fake.factors {
						inner, err := f.GetConfig().UnmarshalNew()
						if err != nil {
							t.Fatal(err)
						}
						inner.ProtoReflect().SetUnknown(newerField)
						if f.Config, err = anypb.New(inner); err != nil {
							t.Fatal(err)
						}
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: log.expect("factors have settings[\\s\\S]*in `config`[\\s\\S]*can remove them"),
			},
		},
	})
}
