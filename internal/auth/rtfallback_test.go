package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/cache"
	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"
)

// Synthetic identities only (see CLAUDE.md 安全).
const (
	fxTenant = "11111111-2222-3333-4444-555555555555"
	fxClient = "66666666-7777-8888-9999-000000000000"
	fxUID    = "test-user-oid" // opaque to MSAL; not GUID-shaped so the denylist stays quiet
	fxHome   = fxUID + "." + fxTenant
	fxEnv    = "login.microsoftonline.com"

	// Key shapes as each library writes them for the same logical token:
	// Python msal puts the target in the RT key, MSAL Go does not — which
	// is why a Go login never overwrites a Python-written RT.
	fxPyRTKey = fxHome + "-" + fxEnv + "-refreshtoken-" + fxClient + "--mail.read openid profile"
	fxGoRTKey = fxHome + "-" + fxEnv + "-refreshtoken-" + fxClient
	// A second Python-format key (different scope set): MSAL Go never
	// writes to it, so only our own code could drop or keep it.
	fxPyRTKey2 = fxHome + "-" + fxEnv + "-refreshtoken-" + fxClient + "--mail.read user.read openid profile"
)

func fxRT(secret, lastMod string) map[string]any {
	rt := map[string]any{
		"credential_type": "RefreshToken",
		"secret":          secret,
		"home_account_id": fxHome,
		"environment":     fxEnv,
		"client_id":       fxClient,
	}
	if lastMod != "" {
		rt["last_modification_time"] = lastMod
	}
	return rt
}

func fxAccount() map[string]any {
	return map[string]any{
		fxHome + "-" + fxEnv + "-" + fxTenant: map[string]any{
			"home_account_id":  fxHome,
			"environment":      fxEnv,
			"realm":            fxTenant,
			"local_account_id": fxUID,
			"username":         "user@example.com",
			"authority_type":   "MSSTS",
		},
	}
}

// writeCacheFixture writes a token cache with one account, its app
// metadata and the given
// refresh tokens (key -> entry), and no access token, so a silent call must
// redeem a refresh token.
func writeCacheFixture(t *testing.T, path string, rts map[string]any) {
	t.Helper()
	doc := map[string]any{
		"AccessToken":  map[string]any{},
		"RefreshToken": rts,
		"IdToken":      map[string]any{},
		"Account":      fxAccount(),
		// MSAL Go only looks up RTs after finding the app's metadata entry.
		"AppMetadata": map[string]any{
			"appmetadata-" + fxEnv + "-" + fxClient: map[string]any{"client_id": fxClient, "environment": fxEnv},
		},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readCacheRTs(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		RefreshToken map[string]map[string]any
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.RefreshToken
}

// fakeAAD answers MSAL Go's tenant discovery and token requests. A refresh
// with a secret in dead fails like an inactive RT does (AADSTS700082);
// any other refresh succeeds and rotates the RT to "rt-rotated".
type fakeAAD struct {
	mu        sync.Mutex
	dead      map[string]bool
	redeemed  []string
	discovery int
}

func (f *fakeAAD) RoundTrip(req *http.Request) (*http.Response, error) {
	base := "https://" + fxEnv + "/" + fxTenant
	switch {
	case strings.HasSuffix(req.URL.Path, "/.well-known/openid-configuration"):
		f.mu.Lock()
		f.discovery++
		f.mu.Unlock()
		return jsonResp(200, map[string]any{
			"authorization_endpoint": base + "/oauth2/v2.0/authorize",
			"token_endpoint":         base + "/oauth2/v2.0/token",
			"issuer":                 base + "/v2.0",
		}), nil
	case strings.HasSuffix(req.URL.Path, "/oauth2/v2.0/token"):
		body, _ := io.ReadAll(req.Body)
		form, _ := url.ParseQuery(string(body))
		secret := form.Get("refresh_token")
		f.mu.Lock()
		f.redeemed = append(f.redeemed, secret)
		isDead := f.dead[secret]
		f.mu.Unlock()
		if isDead {
			return jsonResp(400, map[string]any{
				"error":             "invalid_grant",
				"error_description": "AADSTS700082: The refresh token has expired due to inactivity.",
				"error_codes":       []int{700082},
			}), nil
		}
		return jsonResp(200, map[string]any{
			"token_type":     "Bearer",
			"scope":          "Mail.Read openid profile",
			"expires_in":     3600,
			"ext_expires_in": 3600,
			"access_token":   "at-from-" + secret,
			"refresh_token":  "rt-rotated",
			"id_token":       fakeJWT(map[string]any{"oid": fxUID, "tid": fxTenant, "sub": "s", "preferred_username": "user@example.com", "iss": "https://" + fxEnv + "/" + fxTenant + "/v2.0", "aud": fxClient, "ver": "2.0", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix()}),
			"client_info":    base64.RawURLEncoding.EncodeToString([]byte(`{"uid":"` + fxUID + `","utid":"` + fxTenant + `"}`)),
		}), nil
	}
	return jsonResp(404, map[string]any{"error": "unexpected " + req.URL.String()}), nil
}

func fakeJWT(claims map[string]any) string {
	enc := base64.RawURLEncoding
	h, _ := json.Marshal(map[string]any{"alg": "none", "typ": "JWT"})
	p, _ := json.Marshal(claims)
	return enc.EncodeToString(h) + "." + enc.EncodeToString(p) + ".sig"
}

func jsonResp(code int, v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(b))),
	}
}

func newFixtureProvider(t *testing.T, path string, aad *fakeAAD) *DeviceCodeProvider {
	t.Helper()
	fc := NewFileCache(path)
	app, err := public.New(fxClient,
		public.WithAuthority("https://"+fxEnv+"/"+fxTenant),
		public.WithCache(fc),
		public.WithInstanceDiscovery(false),
		public.WithHTTPClient(&http.Client{Transport: aad}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return &DeviceCodeProvider{app: app, cacheStore: fc, allowInteractive: false}
}

// Reproduces the 2026-12-06 field failure: a cache shared with Python holds
// two RTs for the same account+client under different keys, one of them
// revoked by AAD for inactivity. MSAL Go alone picks one at random (Go map
// order) and never tries the other, so roughly half of all silent calls
// failed. Token must instead try candidates (newest first, like Python
// msal) until one works. 20 fresh runs make a random pick fail this test
// with probability 1 - 2^-20.
func TestDeviceCodeProvider_Token_FallsBackToAnotherRefreshTokenWhenOneIsDead(t *testing.T) {
	for i := 0; i < 20; i++ {
		path := filepath.Join(t.TempDir(), "token_cache.bin")
		writeCacheFixture(t, path, map[string]any{
			// Python-written, newer timestamp, but revoked by AAD.
			fxPyRTKey: fxRT("rt-dead", "1788746402"),
			// Go-written (MSAL Go stores no last_modification_time), valid.
			fxGoRTKey: fxRT("rt-good", ""),
		})
		aad := &fakeAAD{dead: map[string]bool{"rt-dead": true}}
		p := newFixtureProvider(t, path, aad)

		tok, err := p.Token(context.Background(), false)
		if err != nil {
			t.Fatalf("run %d: Token() error = %v (redeemed %v)", i, err, aad.redeemed)
		}
		if tok != "at-from-rt-good" {
			t.Fatalf("run %d: Token() = %q, want %q", i, tok, "at-from-rt-good")
		}
	}
}

// Python msal deliberately never deletes an RT that got invalid_grant
// (msal/application.py: "invalid_grant could be caused by new MFA
// policy"); the Go side must not delete RTs it did not choose either, or
// it would silently drop the Python side's credentials.
func TestDeviceCodeProvider_Token_KeepsRefreshTokensItDidNotUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token_cache.bin")
	writeCacheFixture(t, path, map[string]any{
		fxPyRTKey:  fxRT("rt-py", "1788746402"),
		fxPyRTKey2: fxRT("rt-old", "1700000000"),
	})
	aad := &fakeAAD{}
	p := newFixtureProvider(t, path, aad)

	if _, err := p.Token(context.Background(), false); err != nil {
		t.Fatalf("Token() error = %v", err)
	}
	if len(aad.redeemed) != 1 || aad.redeemed[0] != "rt-py" {
		t.Fatalf("redeemed %v, want only the newest RT [rt-py]", aad.redeemed)
	}

	rts := readCacheRTs(t, path)
	secrets := map[string]bool{}
	for _, rt := range rts {
		secrets[rt["secret"].(string)] = true
	}
	for _, want := range []string{"rt-py", "rt-old", "rt-rotated"} {
		if !secrets[want] {
			t.Errorf("cache lost RT %q after Export; RTs on disk: %v", want, secrets)
		}
	}
}

// MSAL Go writes RTs without last_modification_time, so Python msal (which
// tries RTs newest-first by that field, missing = 0) would always try a
// Go-issued RT last. The rotated RT Go writes must carry a fresh timestamp.
func TestDeviceCodeProvider_Token_StampsRotatedRefreshTokenWithModificationTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token_cache.bin")
	writeCacheFixture(t, path, map[string]any{
		fxGoRTKey: fxRT("rt-go", ""),
	})
	p := newFixtureProvider(t, path, &fakeAAD{})

	before := time.Now().Unix()
	if _, err := p.Token(context.Background(), false); err != nil {
		t.Fatalf("Token() error = %v", err)
	}
	after := time.Now().Unix()

	var rotated map[string]any
	for _, rt := range readCacheRTs(t, path) {
		if rt["secret"] == "rt-rotated" {
			rotated = rt
		}
	}
	if rotated == nil {
		t.Fatal("rotated RT not written to cache")
	}
	s, ok := rotated["last_modification_time"].(string)
	if !ok {
		t.Fatalf("last_modification_time = %#v, want a decimal string like Python msal writes", rotated["last_modification_time"])
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < before || n > after {
		t.Fatalf("last_modification_time = %q, want unix seconds in [%d, %d]", s, before, after)
	}
}

// Logout removes the account through MSAL; refresh tokens the cache held
// back from MSAL must not be written back for an account that is gone.
func TestFileCache_Export_DoesNotRestoreRefreshTokensOfRemovedAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token_cache.bin")
	writeCacheFixture(t, path, map[string]any{
		fxPyRTKey: fxRT("rt-py", "1788746402"),
		fxGoRTKey: fxRT("rt-go", "1700000000"),
	})
	fc := NewFileCache(path)
	if err := fc.Replace(context.Background(), &fakeSerializer{}, cache.ReplaceHints{}); err != nil {
		t.Fatal(err)
	}

	empty := []byte(`{"AccessToken":{},"RefreshToken":{},"IdToken":{},"Account":{},"AppMetadata":{}}`)
	if err := fc.Export(context.Background(), &fakeSerializer{data: empty}, cache.ExportHints{}); err != nil {
		t.Fatal(err)
	}
	if rts := readCacheRTs(t, path); len(rts) != 0 {
		t.Fatalf("RTs on disk after removing the account = %d, want 0", len(rts))
	}
}
