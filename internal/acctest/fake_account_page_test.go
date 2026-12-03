package acctest_test

import (
	"context"
	"slices"
	"strings"

	identitypb "git.authwise.com/authwise/apis/authwise/identity/v1alpha1"
	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// The account page's own audience (kit#1069, ACCOUNT_PAGE_AUDIENCE.md), in
// kit's words: kit creates it and the account client with the issuer,
// deletes them with it, and owns both.
const (
	accountAudienceName   = "urn:authwise:account"
	accountAudiencePrefix = "urn:authwise:"
)

// accountAudiencePaths are what a caller may write on the account audience
// (AC-D6): its theme variant and token lifetimes, named in the mask.
var accountAudiencePaths = []string{
	"theme_variant_id",
	"config.access_token_expire_seconds",
	"config.refresh_token_expire_seconds",
	"config.refresh_token_absolute_expire_seconds",
}

// createAccountPageLocked gives a new issuer its account audience and the
// account client in it, as CreateIssuer does in kit.
func (f *fakeIdentityServer) createAccountPageLocked(i *corepb.Issuer) {
	a := &corepb.Audience{
		Name:        i.GetName() + "/audiences/" + f.nextID("a"),
		DisplayName: accountAudienceName,
		Labels:      map[string]string{"authwise.io/built-in": "account"},
		Status:      "active",
	}
	f.audiences[a.GetName()] = a
	c := &corepb.Application{
		Name:                    i.GetName() + "/applications/" + f.nextID("c"),
		DisplayName:             "Account Security",
		AudienceId:              lastSegment(a.GetName()),
		GrantTypes:              []string{"authorization_code", "refresh_token"},
		TokenEndpointAuthMethod: "none",
	}
	f.clients[c.GetName()] = c
	i.AccountAudienceId, i.AccountClientId = lastSegment(a.GetName()), lastSegment(c.GetName())
}

// isAccountAudienceLocked reports whether an audience is its issuer's
// account audience. The issuer's field decides, never the label.
func (f *fakeIdentityServer) isAccountAudienceLocked(name string) bool {
	k := strings.LastIndex(name, "/audiences/")
	if k < 0 {
		return false
	}
	i, ok := f.issuers[name[:k]]
	return ok && i.GetAccountAudienceId() == lastSegment(name)
}

// patchAccountAudienceLocked applies an update of the account audience,
// refused unless every mask path is one a caller may write.
func (f *fakeIdentityServer) patchAccountAudienceLocked(existing *corepb.Audience, in *identitypb.PatchAudienceRequest) (*corepb.Audience, error) {
	paths := in.GetUpdateMask().GetPaths()
	if len(paths) == 0 || slices.ContainsFunc(paths, func(p string) bool { return !slices.Contains(accountAudiencePaths, p) }) {
		return nil, status.Errorf(codes.InvalidArgument,
			"audience %s is the issuer's account audience: name only %s in update_mask; the rest is kit's",
			lastSegment(existing.GetName()), strings.Join(accountAudiencePaths, ", "))
	}
	for _, p := range paths {
		if p == "theme_variant_id" {
			existing.ThemeVariantId = in.GetAudience().GetThemeVariantId()
			continue
		}
		merged := &corepb.AudienceConfig{}
		proto.Merge(merged, existing.GetConfig())
		proto.Merge(merged, in.GetAudience().GetConfig())
		existing.Config = merged
	}
	return proto.Clone(existing).(*corepb.Audience), nil
}

// admitAccountFieldsOnCreate refuses a create that names the issuer's
// account client or audience, or the deprecated override (kit#1059,
// kit#1069).
func admitAccountFieldsOnCreate(i *corepb.Issuer) error {
	switch {
	case i.GetAccountClientId() != "":
		return status.Error(codes.InvalidArgument, "account_client_id: output only; kit creates the issuer's account page client")
	case i.GetAccountAudienceId() != "":
		return status.Error(codes.InvalidArgument, "account_audience_id: output only; kit creates the issuer's account audience")
	}
	return admitAccountClientOverride(i.GetConfig(), nil)
}

// admitAccountClientOverride is AC-D7: IssuerConfig.account_client_id may
// be cleared or echoed, never set or changed.
func admitAccountClientOverride(in, stored *corepb.IssuerConfig) error {
	given := in.GetAccountClientId()                         //nolint:staticcheck // SA1019: the deprecated override is read on purpose (kit#1069)
	if given == "" || given == stored.GetAccountClientId() { //nolint:staticcheck // SA1019: as above
		return nil
	}
	return status.Error(codes.InvalidArgument,
		"config.account_client_id: deprecated and no longer written; kit gives every issuer its account page client in the issuer's account audience")
}

// ListAudiences lists an issuer's audiences, the account audience among
// them, as kit does.
func (f *fakeIdentityServer) ListAudiences(ctx context.Context, in *identitypb.ListAudiencesRequest) (*identitypb.ListAudiencesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recordAuth(ctx)
	page, next := pageUnder(f.audiences, in.GetParent()+"/audiences/", in.GetPageToken())
	return &identitypb.ListAudiencesResponse{Audiences: page, NextPageToken: next}, nil
}
