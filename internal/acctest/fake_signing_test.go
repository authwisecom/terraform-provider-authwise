package acctest_test

import (
	"fmt"
	"slices"
	"strings"
	"time"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

// Signing algorithms' admission (PQ3, kit#129, apis v0.98.0), in kit's
// words: kit pkg/lib/signingalg and pkg/api/service/signing_admission.go
// (develop 1ae076d3e, which offers ES256). The rules:
//
//   - an issuer's list holds catalog names that are offered, each once;
//     empty means [RS256];
//   - an audience's or a client's choice is empty or one of its issuer's
//     effective list;
//   - a choice other than the issuer's default, and a new default, need the
//     algorithm's key published for the publication lead (five minutes in
//     kit; the fake's signingLead, zero unless a test sets it);
//   - an algorithm still named by an audience or client may not leave the
//     list.

const (
	issuerSigningPath   = "config.signing_algorithms"
	audienceSigningPath = "config.access_token_signing_alg"
	clientSigningPath   = "config.id_token_signed_response_alg"
)

var (
	signingCatalog = []string{"RS256", "ES256"}
	signingOffered = []string{"RS256", "ES256"}
)

// effectiveSigning is an issuer's list as kit signs with it.
func effectiveSigning(list []string) []string {
	if len(list) == 0 {
		return []string{"RS256"}
	}
	return list
}

func checkSigningName(name string) error {
	if !slices.Contains(signingCatalog, name) {
		return fmt.Errorf("%q: not a signing algorithm kit knows (one of %s)", name, strings.Join(signingCatalog, ", "))
	}
	if !slices.Contains(signingOffered, name) {
		return fmt.Errorf("%q: not offered yet (offered: %s)", name, strings.Join(signingOffered, ", "))
	}
	return nil
}

// admitSigningList is signingalg.ValidateList.
func admitSigningList(c *corepb.IssuerConfig) error {
	list := c.GetSigningAlgorithms()
	for i, name := range list {
		if err := checkSigningName(name); err != nil {
			return status.Errorf(codes.InvalidArgument, "config.signing_algorithms[%d]: %v", i, err)
		}
		if slices.Contains(list[:i], name) {
			return status.Errorf(codes.InvalidArgument, "config.signing_algorithms[%d]: %q is listed twice", i, name)
		}
	}
	return nil
}

// signingListLocked is the stored issuer's effective list; [RS256] for an
// issuer the fake does not hold (the provider block's default i-1).
func (f *fakeIdentityServer) signingListLocked(issuer string) []string {
	return effectiveSigning(f.issuers[issuer].GetConfig().GetSigningAlgorithms())
}

// recordSigningKeysLocked stands for kit creating an algorithm's keys in
// the write that adds it to the list.
func (f *fakeIdentityServer) recordSigningKeysLocked(issuer string, list []string) {
	if f.signingKeys == nil {
		f.signingKeys = map[string]map[string]time.Time{}
	}
	if f.signingKeys[issuer] == nil {
		f.signingKeys[issuer] = map[string]time.Time{}
	}
	for _, a := range effectiveSigning(list) {
		if _, ok := f.signingKeys[issuer][a]; !ok {
			f.signingKeys[issuer][a] = time.Now()
		}
	}
	for a := range f.signingKeys[issuer] {
		if !slices.Contains(effectiveSigning(list), a) {
			delete(f.signingKeys[issuer], a)
		}
	}
}

// refuseUnpublishedLocked is kit's refuseUnpublishedAlgorithm.
func (f *fakeIdentityServer) refuseUnpublishedLocked(issuer, field, alg string, list []string) error {
	if alg == "" || alg == effectiveSigning(list)[0] || f.signingLead == 0 {
		return nil
	}
	created, ok := f.signingKeys[issuer][alg]
	if !ok {
		return status.Errorf(codes.FailedPrecondition, "%s: the issuer has no %s key yet", field, alg)
	}
	if ready := created.Add(f.signingLead); time.Now().Before(ready) {
		return status.Errorf(codes.FailedPrecondition, "%s: %s keys are being published; %s can be chosen from %s",
			field, alg, alg, ready.UTC().Format(time.RFC3339))
	}
	return nil
}

// admitSigningChoiceLocked is signingalg.ValidateChoice plus the
// publication lead, for an audience's or a client's algorithm.
func (f *fakeIdentityServer) admitSigningChoiceLocked(issuer, field, alg string) error {
	if alg == "" {
		return nil
	}
	if err := checkSigningName(alg); err != nil {
		return status.Errorf(codes.InvalidArgument, "%s: %v", field, err)
	}
	list := f.signingListLocked(issuer)
	if !slices.Contains(list, alg) {
		return status.Errorf(codes.InvalidArgument, "%s: %q is not one of the issuer's signing_algorithms (%s)", field, alg, strings.Join(list, ", "))
	}
	return f.refuseUnpublishedLocked(issuer, field, alg, list)
}

// admitClientSigningLocked admits an interactive client's
// id_token_signed_response_alg.
func (f *fakeIdentityServer) admitClientSigningLocked(issuer string, config *anypb.Any) error {
	ic := &corepb.InteractiveClientConfig{}
	if config == nil || !config.MessageIs(ic) {
		return nil
	}
	if err := config.UnmarshalTo(ic); err != nil {
		return status.Errorf(codes.InvalidArgument, "config: %v", err)
	}
	return f.admitSigningChoiceLocked(issuer, clientSigningPath, ic.GetIdTokenSignedResponseAlg())
}

// admitSigningListChangeLocked is kit's refuseSigningListChange: a new
// default needs its keys published, and an algorithm an audience or client
// still names stays on the list.
func (f *fakeIdentityServer) admitSigningListChangeLocked(issuer string, stored, candidate *corepb.IssuerConfig) error {
	before := effectiveSigning(stored.GetSigningAlgorithms())
	after := effectiveSigning(candidate.GetSigningAlgorithms())
	if after[0] != before[0] {
		if err := f.refuseUnpublishedLocked(issuer, issuerSigningPath+"[0]", after[0], before); err != nil {
			return err
		}
	}
	var dropped []string
	for _, a := range before {
		if !slices.Contains(after, a) {
			dropped = append(dropped, a)
		}
	}
	if len(dropped) == 0 {
		return nil
	}
	var users []string
	for name, a := range f.audiences {
		if strings.HasPrefix(name, issuer+"/audiences/") && slices.Contains(dropped, a.GetConfig().GetAccessTokenSigningAlg()) {
			users = append(users, fmt.Sprintf("audience %s (%q) access_token_signing_alg %s", lastSegment(name), a.GetDisplayName(), a.GetConfig().GetAccessTokenSigningAlg()))
		}
	}
	for name, c := range f.clients {
		ic := &corepb.InteractiveClientConfig{}
		if !strings.HasPrefix(name, issuer+"/applications/") || !c.GetConfig().MessageIs(ic) || c.GetConfig().UnmarshalTo(ic) != nil {
			continue
		}
		if slices.Contains(dropped, ic.GetIdTokenSignedResponseAlg()) {
			users = append(users, fmt.Sprintf("client %s (%q) id_token_signed_response_alg %s", lastSegment(name), c.GetDisplayName(), ic.GetIdTokenSignedResponseAlg()))
		}
	}
	if len(users) == 0 {
		return nil
	}
	slices.Sort(users)
	return status.Errorf(codes.FailedPrecondition, "%s: removing %s, which %d still name: %s; change those first",
		issuerSigningPath, strings.Join(dropped, ", "), len(users), strings.Join(users, "; "))
}
