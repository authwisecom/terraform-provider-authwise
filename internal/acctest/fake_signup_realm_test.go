package acctest_test

import (
	"slices"
	"strings"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"google.golang.org/grpc/codes"
)

// kit#1148: an issuer has at most one realm with self sign-up, and that
// realm is its default target. A save that touches config and would break
// the rule is refused, FailedPrecondition, with an ErrorInfo (reason
// SIGNUP_REALM_TAKEN or SIGNUP_REALM_NOT_DEFAULT) and kit's words. Delete
// never refuses. Only a multi_realm_provider_selector issuer can break it;
// the label-selected realms of an admin-tenant issuer
// (served_realm_selection) are not modelled.

func signupOn(r *corepb.Realm) bool {
	return r.GetConfig().GetProvisioning().GetSelfSignup()
}

// admitSignupRealmLocked judges a realm save: r is the realm as it would be
// stored, under its name. Each issuer that serves it is checked in
// issuer-name order and the first refusal is returned. The caller holds
// f.mu.
func (f *fakeIdentityServer) admitSignupRealmLocked(r *corepb.Realm) error {

	if !signupOn(r) {
		return nil
	}

	const field = "config.provisioning.self_signup"
	realm := r.GetName()

	issuers := make([]string, 0, len(f.issuers))
	for name := range f.issuers {
		issuers = append(issuers, name)
	}
	slices.Sort(issuers)

	for _, issuer := range issuers {
		s := f.issuers[issuer].GetConfig().GetMultiRealmProviderSelector()
		if !slices.Contains(s.GetRealmNames(), realm) {
			continue
		}
		target := s.GetDefaultTarget().GetRealmName()
		if target != realm {
			return refusal(codes.FailedPrecondition, "SIGNUP_REALM_NOT_DEFAULT",
				map[string]string{"issuer": issuer, "realm": realm, "default_target": target},
				"%s: %s is not the default target of issuer %s; an issuer's sign-up realm is its default target. Make %s the issuer's default target first, or leave self sign-up off",
				field, realm, issuer, realm)
		}
		for _, other := range s.GetRealmNames() {
			if o, ok := f.realms[other]; ok && other != realm && signupOn(o) {
				return refusal(codes.FailedPrecondition, "SIGNUP_REALM_TAKEN",
					map[string]string{"issuer": issuer, "realm": realm, "signup_realm": other},
					"%s: issuer %s already has a sign-up realm, %s; an issuer has one sign-up realm, its default target. Turn self sign-up off in %s first, or leave it off here",
					field, issuer, other, other)
			}
		}
	}

	return nil
}

// admitSignupIssuerLocked judges an issuer save: name is the issuer's, ""
// on create, where kit's ErrorInfo leaves `issuer` out, and c its config as
// it would be stored. The caller holds f.mu.
func (f *fakeIdentityServer) admitSignupIssuerLocked(name string, c *corepb.IssuerConfig) error {

	s := c.GetMultiRealmProviderSelector()
	if s == nil {
		return nil
	}

	const prefix = "config.multi_realm_provider_selector"

	var signup []string
	for _, r := range s.GetRealmNames() {
		if signupOn(f.realms[r]) && !slices.Contains(signup, r) {
			signup = append(signup, r)
		}
	}

	metadata := func(kv ...string) map[string]string {
		m := map[string]string{}
		if name != "" {
			m["issuer"] = name
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}

	switch {
	case len(signup) >= 2:
		list, verb := signup[0]+" and "+signup[1], "both have"
		if len(signup) > 2 {
			list, verb = strings.Join(signup[:len(signup)-1], ", ")+" and "+signup[len(signup)-1], "all have"
		}
		return refusal(codes.FailedPrecondition, "SIGNUP_REALM_TAKEN",
			metadata("realm", signup[0], "signup_realm", signup[1], "realms", strings.Join(signup, ",")),
			"%s.realm_names: %s %s self sign-up on; an issuer has one sign-up realm, its default target. Turn self sign-up off in all but the default target",
			prefix, list, verb)
	case len(signup) == 1 && signup[0] != s.GetDefaultTarget().GetRealmName():
		return refusal(codes.FailedPrecondition, "SIGNUP_REALM_NOT_DEFAULT",
			metadata("realm", signup[0], "default_target", s.GetDefaultTarget().GetRealmName()),
			"%s.default_target: %s has self sign-up on but is not the default target; an issuer's sign-up realm is its default target. Make %s the default target, or turn its self sign-up off",
			prefix, signup[0], signup[0])
	}

	return nil
}
