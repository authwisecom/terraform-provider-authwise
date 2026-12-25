package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.authwise.com/authwise/api-client-support/credentials/bearer"
	"github.com/hashicorp/terraform-plugin-framework/types"
	homedir "github.com/mitchellh/go-homedir"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testIssuer = "https://auth.test.example"
	// testIssuerFile is awctl's name for testIssuer's login:
	// printf %s https://auth.test.example | shasum -a 256 | cut -c1-16
	testIssuerFile = "5d97fc69d7a8632c.json"

	secretAccess  = "secret-access-token"
	secretRefresh = "secret-refresh-token"
)

// loginHome is an empty home directory, and its credentials directory.
func loginHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, env := range []string{authIssuerEnv, "AUTHWISE_TOKEN_URL", "AUTHWISE_CLIENT_ID", "AUTHWISE_CLIENT_SECRET", "AUTHWISE_AUDIENCE"} {
		t.Setenv(env, "")
	}
	return filepath.Join(home, ".awctl.d", "credentials")
}

func validLogin(issuer string) *bearer.Data {
	return &bearer.Data{Issuer: issuer, AccessToken: secretAccess, ExpiresAt: time.Now().Add(time.Hour).Unix(), RefreshToken: secretRefresh}
}

func expiredLogin(tokenEndpoint string) *bearer.Data {
	return &bearer.Data{Issuer: testIssuer, AccessToken: secretAccess, ExpiresAt: 1, RefreshToken: secretRefresh, TokenEndpoint: tokenEndpoint, ClientID: "c-cli"}
}

func signedInTo(t *testing.T, issuer string) bearer.Service {
	t.Helper()
	svc, err := bearerServiceFor(authwiseProviderModel{AuthIssuer: types.StringValue(issuer)})
	require.NoError(t, err)
	return svc
}

// refused is Get's error, which must hold neither token.
func refused(t *testing.T, svc bearer.Service) string {
	t.Helper()
	token, err := svc.Get(t.Context())
	require.Error(t, err)
	assert.Empty(t, token)
	assert.NotContains(t, err.Error(), secretAccess)
	assert.NotContains(t, err.Error(), secretRefresh)
	return err.Error()
}

func TestAwctlLogin_ReadsTheIssuersFile(t *testing.T) {
	dir := loginHome(t)
	require.NoError(t, bearer.WriteData(filepath.Join(dir, testIssuerFile), validLogin(testIssuer)))

	for _, issuer := range []string{testIssuer, testIssuer + "/"} {
		token, err := signedInTo(t, issuer).Get(t.Context())
		require.NoError(t, err)
		assert.Equal(t, secretAccess, token)
	}

	t.Setenv(authIssuerEnv, testIssuer)
	svc, err := bearerServiceFor(authwiseProviderModel{})
	require.NoError(t, err)
	token, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secretAccess, token)
}

// Another issuer's login, and the old single file, are never used in place
// of the one asked for.
func TestAwctlLogin_NoFallback(t *testing.T) {
	dir := loginHome(t)
	other, err := awctlLoginPath("https://auth.other.example")
	require.NoError(t, err)
	require.NoError(t, bearer.WriteData(other, validLogin("https://auth.other.example")))
	require.NoError(t, bearer.WriteData(filepath.Join(dir, "credentials.json"), validLogin(testIssuer)))

	msg := refused(t, signedInTo(t, testIssuer))
	assert.Contains(t, msg, "not signed in to "+testIssuer)
	assert.Contains(t, msg, "awctl auth login --issuer "+testIssuer)
}

func TestAwctlLogin_Refused(t *testing.T) {
	for name, tc := range map[string]struct{ file, want string }{
		"another issuer inside": {mustJSON(t, validLogin("https://auth.other.example")), `holds a login for "https://auth.other.example"`},
		"no issuer inside":      {mustJSON(t, validLogin("")), `holds a login for ""`},
		"signed out":            {`{}`, "not signed in to"},
		"not JSON":              {`{"access_token": ` + secretAccess, "not valid JSON"},
		"wrong type":            {`{"access_token": "` + secretAccess + `", "expires_at": "` + secretRefresh + `"}`, "not valid JSON"},
		"expired, no refresh":   {`{"issuer": "` + testIssuer + `", "access_token": "` + secretAccess + `", "expires_at": 1}`, "has expired"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := loginHome(t)
			require.NoError(t, os.MkdirAll(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, testIssuerFile), []byte(tc.file), 0o600))
			assert.Contains(t, refused(t, signedInTo(t, testIssuer)), tc.want)
		})
	}
}

func mustJSON(t *testing.T, d *bearer.Data) string {
	t.Helper()
	b, err := json.Marshal(d)
	require.NoError(t, err)
	return string(b)
}

// Many calls at once, as Terraform makes them, renew once: a refresh token
// presented twice ends the login. The renewed file stays 0600.
func TestAwctlLogin_RenewsOnce(t *testing.T) {
	dir := loginHome(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, secretRefresh, r.FormValue("refresh_token"))
		time.Sleep(50 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"renewed","refresh_token":"rotated","expires_in":900}`))
	}))
	defer srv.Close()
	file := filepath.Join(dir, testIssuerFile)
	require.NoError(t, bearer.WriteData(file, expiredLogin(srv.URL)))

	var wg sync.WaitGroup
	for range 8 {
		// A service each, as separate processes have.
		svc := signedInTo(t, testIssuer)
		wg.Go(func() {
			token, err := svc.Get(t.Context())
			if assert.NoError(t, err) {
				assert.Equal(t, "renewed", token)
			}
		})
	}
	wg.Wait()

	assert.EqualValues(t, 1, calls.Load())
	data, err := bearer.ReadData(file)
	require.NoError(t, err)
	assert.Equal(t, "rotated", data.RefreshToken)
	assert.Equal(t, testIssuer, data.Issuer)
	for _, f := range []string{file, file + ".lock"} {
		info, err := os.Stat(f)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), f)
	}
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}

// While awctl holds the lock on the login, the provider does not renew it.
func TestAwctlLogin_WaitsForAwctlsLock(t *testing.T) {
	dir := loginHome(t)
	file := filepath.Join(dir, testIssuerFile)
	require.NoError(t, bearer.WriteData(file, expiredLogin("http://127.0.0.1:1")))

	got := make(chan string, 1)
	require.NoError(t, bearer.WithLock(file, func() error {
		svc := signedInTo(t, testIssuer)
		go func() {
			token, err := svc.Get(t.Context())
			assert.NoError(t, err)
			got <- token
		}()
		select {
		case <-got:
			t.Error("the provider did not wait for the lock")
		case <-time.After(100 * time.Millisecond):
		}
		return bearer.WriteData(file, validLogin(testIssuer))
	}))
	assert.Equal(t, secretAccess, <-got, "awctl's renewal is used")
}

// A renewal that fails leaves the login as it was, to be tried again. One
// the issuer refuses for good (invalid_grant) ends it, as in awctl.
func TestAwctlLogin_RenewalFails(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
		ends   bool
	}{
		"server error":   {http.StatusInternalServerError, `oops`, "could not be renewed", false},
		"other refusal":  {http.StatusBadRequest, `{"error":"invalid_client"}`, "could not be renewed", false},
		"no token":       {http.StatusOK, `{}`, "could not be renewed", false},
		"connection cut": {0, "", "could not be renewed", false},
		"login ended":    {http.StatusBadRequest, `{"error":"invalid_grant"}`, "has expired", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := loginHome(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.status == 0 {
					panic(http.ErrAbortHandler)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			file := filepath.Join(dir, testIssuerFile)
			require.NoError(t, bearer.WriteData(file, expiredLogin(srv.URL)))
			before, err := os.ReadFile(file)
			require.NoError(t, err)

			assert.Contains(t, refused(t, signedInTo(t, testIssuer)), tc.want)

			after, err := os.ReadFile(file)
			require.NoError(t, err)
			if tc.ends {
				assert.JSONEq(t, `{}`, string(after))
				return
			}
			assert.Equal(t, string(before), string(after))
		})
	}
}

func TestBearerServiceFor_AuthIssuerRefused(t *testing.T) {
	loginHome(t)
	issuer := types.StringValue(testIssuer)
	for name, tc := range map[string]struct {
		config authwiseProviderModel
		want   string
	}{
		"with client credentials": {authwiseProviderModel{AuthIssuer: issuer, TokenURL: types.StringValue("https://x/oauth/token"), ClientID: types.StringValue("c-1"), ClientSecret: types.StringValue("s")}, "set one or the other"},
		"with one of them":        {authwiseProviderModel{AuthIssuer: issuer, ClientID: types.StringValue("c-1")}, "set one or the other"},
		"unknown":                 {authwiseProviderModel{AuthIssuer: types.StringUnknown()}, "not known until apply"},
		"plain http":              {authwiseProviderModel{AuthIssuer: types.StringValue("http://auth.test.example")}, "plain http"},
		"not a URL":               {authwiseProviderModel{AuthIssuer: types.StringValue("auth.test.example")}, "must be an absolute https:// URL"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := bearerServiceFor(tc.config)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Setenv("AUTHWISE_CLIENT_SECRET", "s")
	_, err := bearerServiceFor(authwiseProviderModel{AuthIssuer: issuer})
	assert.ErrorContains(t, err, "set one or the other", "the environment counts")
}

// With neither, the file awctl wrote before v0.12.0 is still read, and
// without it the error names both ways to sign in.
func TestBearerServiceFor_OldLoginFile(t *testing.T) {
	homedir.DisableCache = true
	t.Cleanup(func() { homedir.DisableCache = false; homedir.Reset() })
	dir := loginHome(t)
	svc, err := bearerServiceFor(authwiseProviderModel{})
	require.NoError(t, err)
	msg := refused(t, svc)
	assert.Contains(t, msg, "auth_issuer")
	assert.Contains(t, msg, "client_secret")

	require.NoError(t, bearer.WriteData(filepath.Join(dir, "credentials.json"), validLogin(testIssuer)))
	svc, err = bearerServiceFor(authwiseProviderModel{})
	require.NoError(t, err)
	token, err := svc.Get(t.Context())
	require.NoError(t, err)
	assert.Equal(t, secretAccess, token)
}
