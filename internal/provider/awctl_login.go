package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"git.authwise.com/authwise/api-client-support/credentials/bearer"
)

// A person's sign-in (tf#96). awctl keeps each login in a file named for its
// issuer (awctl v0.12.0), and auth_issuer names the one to use. Only that
// file is read: never another issuer's, and never the single
// credentials.json that awctl wrote before. Reading, renewing and locking
// are api-client-support's, as in awctl, so the two can renew one login
// without using up each other's refresh token.

const (
	authIssuerAttr = "auth_issuer"
	authIssuerEnv  = "AUTHWISE_AUTH_ISSUER"
)

// awctlLogin is awctl's login for one issuer.
type awctlLogin struct {
	issuer string
	path   string
	store  bearer.Service
}

var _ bearer.Service = awctlLogin{}

func newAwctlLogin(issuer string) (bearer.Service, error) {
	path, err := awctlLoginPath(issuer)
	if err != nil {
		return nil, err
	}
	return awctlLogin{issuer: trimIssuer(issuer), path: path, store: bearer.NewLocalStoreService(path)}, nil
}

// trimIssuer is an issuer as awctl compares it: without a trailing slash.
func trimIssuer(issuer string) string { return strings.TrimRight(issuer, "/") }

// awctlLoginPath is awctl's credentialPath:
// ~/.awctl.d/credentials/<sha256(issuer), first 16 hex>.json.
func awctlLoginPath(issuer string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(trimIssuer(issuer)))
	return filepath.Join(home, ".awctl.d", "credentials", hex.EncodeToString(sum[:8])+".json"), nil
}

// Get is the login's access token, renewed when it is about to expire. No
// error carries anything read from the file but the issuer it names.
func (l awctlLogin) Get(ctx context.Context) (string, error) {

	data, err := bearer.ReadData(l.path)
	var pathErr *fs.PathError
	switch {
	case errors.As(err, &pathErr):
		return "", fmt.Errorf("awctl's login for %s cannot be read: %w", l.issuer, err)
	case err != nil:
		// The parser's error may quote the file.
		return "", fmt.Errorf("awctl's login for %s is not valid JSON (%s): %s", l.issuer, l.path, l.signIn())
	case data == nil || (data.AccessToken == "" && data.RefreshToken == ""):
		return "", fmt.Errorf("not signed in to %s: %s", l.issuer, l.signIn())
	case trimIssuer(data.Issuer) != l.issuer:
		return "", fmt.Errorf("awctl's login file for %s holds a login for %q, so it is not used (%s): %s", l.issuer, data.Issuer, l.path, l.signIn())
	}

	token, err := l.store.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("awctl's login for %s could not be renewed: %w", l.issuer, err)
	}
	if token == "" {
		return "", fmt.Errorf("the login for %s has expired: %s", l.issuer, l.signIn())
	}
	return token, nil
}

func (l awctlLogin) signIn() string {
	return "run `awctl auth login --issuer " + l.issuer + "`"
}
