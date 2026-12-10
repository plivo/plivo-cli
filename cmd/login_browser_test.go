package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/config"
	"github.com/zalando/go-keyring"
)

// TestCLITokenEnvelope_unmarshalsResponse locks in the wire shape we
// expect from the auth server's /v1/accounts/cli/token: the standard
// {api_id, data} envelope. If the response wrapper drifts (data → result,
// or no envelope at all), this fails loudly before the silent empty-bundle
// path in runLoginBrowser surfaces it as 'token redemption returned an empty bundle'.
func TestCLITokenEnvelope_unmarshalsResponse(t *testing.T) {
	// Wire shape emitted today by the auth server's standard envelope helper.
	raw := `{
		"api_id": "abc-123",
		"data": {
			"plivo_auth_id":   "MA_TEST_FIXTURE",
			"plivo_auth_token": "tok-xyz",
			"aom_uuid":         "aom-uuid-1",
			"region":           "us-east-1"
		}
	}`

	var got cliTokenEnvelope
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if got.Data.PlivoAuthID != "MA_TEST_FIXTURE" {
		t.Errorf("PlivoAuthID = %q", got.Data.PlivoAuthID)
	}
	if got.Data.AomUUID != "aom-uuid-1" {
		t.Errorf("AomUUID = %q", got.Data.AomUUID)
	}
	if got.Data.Region != "us-east-1" {
		t.Errorf("Region = %q", got.Data.Region)
	}
}

// TestCLITokenEnvelope_emptyDataYieldsBlankBundle guards the "data wrapper
// is missing or empty" failure mode — runLoginBrowser must NOT silently
// store a blank profile. The empty-bundle guard in runLoginBrowser handles
// this; this test just locks the unmarshal half of the contract.
func TestCLITokenEnvelope_emptyDataYieldsBlankBundle(t *testing.T) {
	var got cliTokenEnvelope
	if err := json.Unmarshal([]byte(`{"api_id":"x","data":{}}`), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Data.PlivoAuthID != "" {
		t.Errorf("expected blank fields on empty data block, got: %+v", got)
	}
}

// TestCLITokenEnvelope_parsesOrgFields locks in org_name/org_uuid — the
// fields a companion auth-server change adds to this same envelope so the
// CLI can name a profile after its organization. Both are optional
// (omitempty on the wire): an older server, or an org with no name, sends
// neither, and that must unmarshal to blank rather than error.
func TestCLITokenEnvelope_parsesOrgFields(t *testing.T) {
	raw := `{
		"api_id": "abc-123",
		"data": {
			"plivo_auth_id":   "MA_TEST_FIXTURE",
			"plivo_auth_token": "tok-xyz",
			"aom_uuid":         "aom-uuid-1",
			"region":           "us-east-1",
			"org_name":         "Acme, Inc.",
			"org_uuid":         "org-uuid-1"
		}
	}`
	var got cliTokenEnvelope
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if got.Data.OrgName != "Acme, Inc." {
		t.Errorf("OrgName = %q", got.Data.OrgName)
	}
	if got.Data.OrgUUID != "org-uuid-1" {
		t.Errorf("OrgUUID = %q", got.Data.OrgUUID)
	}

	// Degrade gracefully when the server doesn't send them.
	var noOrg cliTokenEnvelope
	if err := json.Unmarshal([]byte(`{"api_id":"x","data":{"plivo_auth_id":"MA","plivo_auth_token":"t","aom_uuid":"a","region":"r"}}`), &noOrg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if noOrg.Data.OrgName != "" || noOrg.Data.OrgUUID != "" {
		t.Errorf("expected blank org fields when absent, got: %+v", noOrg.Data)
	}
}

// TestPkcePair_satisfiesS256_relation: the verifier returned must hash
// (via SHA256 → base64url no-pad) to exactly the challenge. This is what
// the auth server's PKCE check on /v1/cli/token enforces — if this test
// fails, no CLI invocation can ever succeed.
func TestPkcePair_satisfiesS256_relation(t *testing.T) {
	for i := 0; i < 20; i++ {
		verifier, challenge, err := pkcePair()
		if err != nil {
			t.Fatalf("pkcePair: %v", err)
		}
		if len(verifier) != 43 {
			t.Errorf("verifier len = %d, want 43 (32 bytes base64url no-pad)", len(verifier))
		}
		h := sha256.Sum256([]byte(verifier))
		got := base64.RawURLEncoding.EncodeToString(h[:])
		if got != challenge {
			t.Errorf("challenge mismatch: SHA256(verifier)=%s but challenge=%s", got, challenge)
		}
	}
}

func TestRandomURLToken_uniqueAndLength(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		tok, err := randomURLToken(32)
		if err != nil {
			t.Fatalf("randomURLToken: %v", err)
		}
		if len(tok) != 43 {
			t.Errorf("len = %d, want 43", len(tok))
		}
		if seen[tok] {
			t.Errorf("duplicate token: %s", tok)
		}
		seen[tok] = true
	}
}

func TestBuildAuthorizeURL_hasRequiredParams(t *testing.T) {
	got := buildAuthorizeURL(
		"https://api.example.com/",
		54321,
		"my-state",
		"my-challenge",
		"Mac MacBook-Pro",
	)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if u.Host != "api.example.com" {
		t.Errorf("host = %q", u.Host)
	}
	if u.Path != "/v1/accounts/cli/authorize" {
		t.Errorf("path = %q", u.Path)
	}
	q := u.Query()
	for _, k := range []string{"cb_port", "state", "code_challenge", "code_challenge_method", "device", "client"} {
		if q.Get(k) == "" {
			t.Errorf("missing query param: %s", k)
		}
	}
	if q.Get("code_challenge_method") != "S256" {
		t.Errorf("code_challenge_method = %q, want S256", q.Get("code_challenge_method"))
	}
	if q.Get("client") != "cli" {
		t.Errorf("client = %q, want cli", q.Get("client"))
	}
	if got := q.Get("device"); got != "Mac MacBook-Pro" {
		t.Errorf("device = %q, want %q", got, "Mac MacBook-Pro")
	}
	// We send the raw loopback port, not a full cb URL — hodor reconstructs
	// "http://127.0.0.1:<port>" server-side (AWS WAF blocks 127.0.0.1 in the
	// query string as SSRF).
	if q.Get("cb_port") != "54321" {
		t.Errorf("cb_port = %q, want 54321", q.Get("cb_port"))
	}
	// The old full-URL cb param must be gone — its presence is exactly what
	// trips the WAF.
	if _, ok := q["cb"]; ok {
		t.Errorf("cb key must be absent, got %q", q.Get("cb"))
	}
}

// Empty device hint must not surface as `?device=` in the URL — the
// server's fallback copy ("your machine") relies on the param being
// absent, not empty-but-present.
func TestBuildAuthorizeURL_omitsEmptyDevice(t *testing.T) {
	got := buildAuthorizeURL(
		"https://api.example.com/",
		54321,
		"my-state",
		"my-challenge",
		"",
	)
	if strings.Contains(got, "device=") {
		t.Errorf("URL must omit device when empty, got %q", got)
	}
}

// TestAwaitLoopbackCallback_happyPath drives a real ephemeral listener +
// fires a fake browser GET at it. The callback should return the code
// when state matches.
func TestAwaitLoopbackCallback_happyPath(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan struct {
		code string
		err  error
	}, 1)
	go func() {
		c, e := awaitCallback(ctx, listener, "expected-state-value", nil, io.Discard)
		done <- struct {
			code string
			err  error
		}{c, e}
	}()

	// Give the listener a beat to be accept-ready.
	time.Sleep(50 * time.Millisecond)
	resp, err := http.Get("http://127.0.0.1:" + itoa(port) + "/?state=expected-state-value&code=test-code-123")
	if err != nil {
		t.Fatalf("client get: %v", err)
	}
	_ = resp.Body.Close()

	r := <-done
	if r.err != nil {
		t.Fatalf("callback returned err: %v", r.err)
	}
	if r.code != "test-code-123" {
		t.Errorf("code = %q, want test-code-123", r.code)
	}
}

func TestAwaitLoopbackCallback_rejectsStateMismatch(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, e := awaitCallback(ctx, listener, "expected-state", nil, io.Discard)
		done <- e
	}()

	time.Sleep(50 * time.Millisecond)
	resp, _ := http.Get("http://127.0.0.1:" + itoa(port) + "/?state=wrong-state&code=x")
	if resp != nil {
		_ = resp.Body.Close()
	}

	err = <-done
	if err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Errorf("want state-mismatch err, got: %v", err)
	}
}

func TestAwaitLoopbackCallback_timesOutAfterContextDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = awaitCallback(ctx, listener, "state", nil, io.Discard)
	elapsed := time.Since(start)

	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("want timeout err, got: %v", err)
	}
	if elapsed > 1*time.Second {
		t.Errorf("returned slow (%s) — context deadline didn't propagate", elapsed)
	}
}

// itoa is a small helper to avoid the import bloat of strconv just for
// one int → string conversion in the tests.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [10]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[pos:])
}

// ─── End-to-end coverage for redeemAndPersist ────────────────────────────────
//
// These tests exercise the second half of `plivo login --browser`: POST to
// the auth server's /v1/accounts/cli/token, validate the envelope, and
// persist the bundle to ~/.plivo/config.toml + the OS keychain. They use a
// real httptest.Server as the auth-server mock and an in-memory keyring +
// temp HOME so the developer's real config / Keychain never gets touched.
//
// The browser + loopback half is already covered by
// TestAwaitLoopbackCallback_* above; CSRF state-mismatch lives there.

// tokenServerMock returns an httptest.Server that mimics the auth server's
// /v1/accounts/cli/token endpoint. It records each POST body (so a test can
// assert on the PKCE verifier round-trip) and replies with status / body
// supplied by the caller.
type tokenServerMock struct {
	srv      *httptest.Server
	mu       sync.Mutex
	hits     []map[string]string // each entry is the decoded JSON body of one POST
	respCode int
	respBody string
}

func newTokenServerMock(t *testing.T, respCode int, respBody string) *tokenServerMock {
	t.Helper()
	m := &tokenServerMock{respCode: respCode, respBody: respBody}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/accounts/cli/token" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		var got map[string]string
		_ = json.Unmarshal(raw, &got)
		m.mu.Lock()
		m.hits = append(m.hits, got)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(m.respCode)
		_, _ = w.Write([]byte(m.respBody))
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *tokenServerMock) snapshot() []map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]map[string]string, len(m.hits))
	copy(out, m.hits)
	return out
}

// setupBrowserLoginTestEnv wires up the bits redeemAndPersist needs:
//   - in-memory keychain so SetToken doesn't pop a real macOS Keychain prompt
//   - temp HOME so config.Save writes to t.TempDir() instead of ~/.plivo
//   - an api.Client pointed at the supplied mock auth server
//
// Returns the client + a deterministic profile name to use in assertions.
func setupBrowserLoginTestEnv(t *testing.T, mockURL string) (*api.Client, string) {
	t.Helper()
	keyring.MockInit()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)

	client := api.New("", "", 5*time.Second)
	client.BuddyBaseURL = mockURL
	return client, "browser-login-test"
}

// TestRedeemAndPersist_happyPath drives redeemAndPersist against a mock
// auth server that returns the success envelope, then asserts the bundle
// landed in config + keychain AND that the POST body carried the same
// code_verifier the test handed in (the PKCE round-trip the auth server
// enforces).
func TestRedeemAndPersist_happyPath(t *testing.T) {
	const (
		state    = "state-abc"
		code     = "code-xyz"
		verifier = "verifier-deadbeef"
		authID   = "MA_FAKE_ID"
		token    = "fake_token_for_testing"
		aomUUID  = "aom-uuid-7"
		region   = "us-east-1"
	)

	// The reply still carries a key, as it does for older clients: it is ignored.
	mock := newTokenServerMock(t, http.StatusOK, `{
		"api_id": "req-id-1",
		"data": {
			"plivo_auth_id":   "`+authID+`",
			"plivo_auth_token": "`+token+`",
			"aom_uuid":         "`+aomUUID+`",
			"region":           "`+region+`",
			`+signInFields()+`
		},
		"errors": null,
		"message": ""
	}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	if err := redeemAndPersist(client, state, code, verifier, profileName, true); err != nil {
		t.Fatalf("redeemAndPersist: %v", err)
	}

	// 1. The request hit the auth server exactly once with the right
	//    (state, code, code_verifier) triple. The PKCE verifier round-trip
	//    is the security invariant the auth server checks before issuing
	//    the bundle.
	hits := mock.snapshot()
	if len(hits) != 1 {
		t.Fatalf("auth-server hits = %d, want 1", len(hits))
	}
	if hits[0]["state"] != state {
		t.Errorf("state on wire = %q, want %q", hits[0]["state"], state)
	}
	if hits[0]["code"] != code {
		t.Errorf("code on wire = %q, want %q", hits[0]["code"], code)
	}
	if hits[0]["code_verifier"] != verifier {
		t.Errorf("code_verifier on wire = %q, want %q (PKCE verifier never leaves the CLI between authorize + token phases)", hits[0]["code_verifier"], verifier)
	}

	// 2. The profile landed in config.toml with the right auth_id + region
	//    and became the active profile (first-profile-wins).
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	prof, ok := cfg.Profiles[profileName]
	if !ok {
		t.Fatalf("profile %q not saved to config", profileName)
	}
	if prof.AuthID != authID {
		t.Errorf("Profile.AuthID = %q, want %q", prof.AuthID, authID)
	}
	if prof.Region != region {
		t.Errorf("Profile.Region = %q, want %q", prof.Region, region)
	}
	if prof.Env != "" {
		t.Errorf("Profile.Env = %q, want \"\" for prod default", prof.Env)
	}
	if cfg.Active != profileName {
		t.Errorf("cfg.Active = %q, want %q (first profile wins)", cfg.Active, profileName)
	}

	// 3. No key is stored anywhere, inline or in the keychain: the profile
	//    names the sign-in it runs on, and the sign-in is in the keychain.
	if got, _ := config.GetToken(profileName); got != "" || prof.AuthToken != "" {
		t.Errorf("a key was stored: keychain %q, inline %q", got, prof.AuthToken)
	}
	if tok, _ := config.GetSessionToken(); tok != "stk_fake" || cfg.User == nil || prof.SessionServer != cfg.User.Server || prof.Credential() != config.CredentialSession {
		t.Errorf("sign-in %q, user %+v, profile %+v: want a keyless profile on the sign-in", tok, cfg.User, prof)
	}
}

// TestRedeemAndPersist_derivesProfileNameFromOrg drives the full wire →
// persistence path with no -n passed (nameExplicit=false): the profile
// should land under a slug of org_name, not the literal "default" flag
// default, and the org name should be readable back off the saved
// profile (it feeds `plivo auth list` + the login confirmation line).
func TestRedeemAndPersist_derivesProfileNameFromOrg(t *testing.T) {
	mock := newTokenServerMock(t, http.StatusOK, `{
		"api_id": "req-id-org",
		"data": {
			"plivo_auth_id":    "MA_ACME_FIXTURE",
			"aom_uuid":         "aom-uuid-9",
			"region":           "us-east-1",
			"org_name":         "Acme, Inc.",
			"org_uuid":         "org-uuid-9",
			`+signInFields()+`
		},
		"errors": null,
		"message": ""
	}`)
	client, _ := setupBrowserLoginTestEnv(t, mock.srv.URL)

	// "default" is exactly what loginName's cobra flag default is — the
	// point of nameExplicit=false is that this requested value is
	// overridden by the org-derived slug instead of being taken literally.
	if err := redeemAndPersist(client, "s", "c", "v", "default", false); err != nil {
		t.Fatalf("redeemAndPersist: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if _, ok := cfg.Profiles["default"]; ok {
		t.Errorf(`profile landed on the literal "default" instead of the org-derived slug, got profiles: %v`, cfg.Profiles)
	}
	prof, ok := cfg.Profiles["acme-inc"]
	if !ok {
		t.Fatalf(`expected profile "acme-inc", got profiles: %v`, cfg.Profiles)
	}
	if prof.OrgName != "Acme, Inc." {
		t.Errorf("Profile.OrgName = %q, want %q", prof.OrgName, "Acme, Inc.")
	}
	if prof.OrgUUID != "org-uuid-9" {
		t.Errorf("Profile.OrgUUID = %q, want %q", prof.OrgUUID, "org-uuid-9")
	}
}

// TestRedeemAndPersist_brokenEnvelopeShape_returnsEmptyBundle is a regression
// test for the auth-server envelope-shape bug: the success payload landed
// under `errors` instead of `data`. The CLI must NOT silently persist a
// blank profile in that case — it must surface "empty bundle". If a future
// auth-server refactor moves the bundle key around again, this test fails
// first.
func TestRedeemAndPersist_brokenEnvelopeShape_returnsEmptyBundle(t *testing.T) {
	// Buggy shape: success fields under `errors`, data is null.
	mock := newTokenServerMock(t, http.StatusOK, `{
		"api_id": "req-id-2",
		"data": null,
		"errors": {
			"plivo_auth_id":   "MA_FAKE_ID",
			"plivo_auth_token": "fake_token_for_testing",
			"aom_uuid":         "aom-uuid-7",
			"region":           "us-east-1"
		},
		"message": ""
	}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	err := redeemAndPersist(client, "s", "c", "v", profileName, true)
	if err == nil {
		t.Fatal("want error on broken envelope shape, got nil (would have silently saved a blank profile)")
	}
	if !strings.Contains(err.Error(), "empty bundle") {
		t.Errorf("error message = %q, want it to contain 'empty bundle'", err.Error())
	}

	// And critically: nothing was persisted. A regression here means we
	// silently wrote a profile with empty auth_id which would then fail
	// every subsequent command with a confusing "auth missing".
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if _, ok := cfg.Profiles[profileName]; ok {
		t.Error("profile saved despite empty bundle — should have aborted before config.Save")
	}
	if tok, _ := config.GetToken(profileName); tok != "" {
		t.Errorf("token in keychain = %q, want empty (nothing should have been stored)", tok)
	}
}

// TestRedeemAndPersist_4xxWithGlobalError surfaces the upstream
// `errors.global_error` message cleanly via the api.Client → clierr.Error
// path, instead of dropping it on the floor or printing a raw HTTP-400.
// This is the typical "state expired" / "code already redeemed" failure
// shape from the auth server's CLI-auth controller.
func TestRedeemAndPersist_4xxWithGlobalError(t *testing.T) {
	const upstreamMsg = "state not found or expired"
	mock := newTokenServerMock(t, http.StatusBadRequest, `{
		"api_id": "req-id-3",
		"data": null,
		"errors": {"global_error": "`+upstreamMsg+`"},
		"message": ""
	}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	err := redeemAndPersist(client, "s", "c", "v", profileName, true)
	if err == nil {
		t.Fatal("want error from auth-server 4xx, got nil")
	}

	// The clierr.Error should carry the upstream message verbatim — that's
	// the actionable bit the user sees ("state expired → retry login").
	if !strings.Contains(err.Error(), upstreamMsg) {
		t.Errorf("err = %q, want it to contain upstream message %q", err.Error(), upstreamMsg)
	}
	// And it should be the structured clierr.Error, not a plain Go error —
	// downstream renderers branch on Code / StatusCode.
	var ce *clierr.Error
	if !errorsAs(err, &ce) {
		t.Fatalf("err type = %T, want *clierr.Error", err)
	}
	if ce.StatusCode != http.StatusBadRequest {
		t.Errorf("clierr.StatusCode = %d, want 400", ce.StatusCode)
	}

	// 4xx → no persistence.
	cfg, _ := config.Load()
	if _, ok := cfg.Profiles[profileName]; ok {
		t.Error("profile saved despite auth-server 4xx")
	}
}

// A login the gate refuses with organization_not_allowed (a role without access to
// API credentials) says the account can't use the CLI
// with that organization, not the generic "lacks permission", and saves nothing.
func TestRedeemAndPersist_organizationNotAllowed(t *testing.T) {
	mock := newTokenServerMock(t, http.StatusForbidden, `{"api_id":"x","errors":{"error":"organization_not_allowed","global_error":"x"}}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	err := redeemAndPersist(client, "s", "c", "v", profileName, true)
	var ce *clierr.Error
	if !errorsAs(err, &ce) || ce.Code != clierr.CodeAuthForbidden || !strings.Contains(ce.Message, "can't use the CLI") || !strings.Contains(ce.Hint, "API credentials") {
		t.Fatalf("err = %v, want the organization refusal", err)
	}
	if cfg, _ := config.Load(); len(cfg.Profiles) != 0 || cfg.User != nil {
		t.Errorf("refused login saved %+v", cfg)
	}
}

// The auth server refuses a code redeemed from another network than the
// browser that approved it, in a 400 whose message names both addresses. The
// login says what happened and what to do, shows neither address, and saves
// nothing.
func TestRedeemAndPersist_sourceIPMismatchSaysNetwork(t *testing.T) {
	mock := newTokenServerMock(t, http.StatusBadRequest, `{"api_id":"x","errors":{"global_error":"source IP mismatch (expected 203.0.113.7, got 198.51.100.9)"}}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	err := redeemAndPersist(client, "s", "c", "v", profileName, true)
	var ce *clierr.Error
	if !errorsAs(err, &ce) || !strings.Contains(ce.Message, "different network") || !strings.Contains(ce.Hint, "same network") || !strings.Contains(ce.Hint, "plivo login") {
		t.Fatalf("err = %v, want the network explanation", err)
	}
	if shown := fmt.Sprint(ce.Message, ce.Hint, ce.Context); strings.Contains(shown, "203.0.113.7") || strings.Contains(shown, "198.51.100.9") {
		t.Errorf("the refusal shows an address: %s", shown)
	}
	if cfg, _ := config.Load(); len(cfg.Profiles) != 0 || cfg.User != nil {
		t.Errorf("refused login saved %+v", cfg)
	}
}

// Any other 400 from the token endpoint keeps its own message.
func TestRedeemAndPersist_otherBadRequestIsLeftAlone(t *testing.T) {
	mock := newTokenServerMock(t, http.StatusBadRequest, `{"api_id":"x","errors":{"global_error":"invalid request"}}`)
	client, profileName := setupBrowserLoginTestEnv(t, mock.srv.URL)

	err := redeemAndPersist(client, "s", "c", "v", profileName, true)
	var ce *clierr.Error
	if !errorsAs(err, &ce) || !strings.Contains(ce.Message, "invalid request") || strings.Contains(ce.Hint, "network") {
		t.Fatalf("err = %v, want the server's own message", err)
	}
}

// errorsAs is a tiny shim to keep the test file's import surface small
// (errors.As would otherwise require importing "errors", which collides
// optically with internal/clierr.Error). Behaviour matches stdlib errors.As
// for the two-deep wrap chain we care about here.
func errorsAs(err error, target **clierr.Error) bool {
	for err != nil {
		if e, ok := err.(*clierr.Error); ok {
			*target = e
			return true
		}
		type wrapper interface{ Unwrap() error }
		w, ok := err.(wrapper)
		if !ok {
			return false
		}
		err = w.Unwrap()
	}
	return false
}

// signInFields is the 30-day sign-in a login's reply carries.
func signInFields() string {
	return `"access_token":"stk_fake","expires_at":"` + time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339) + `"`
}

// A login whose reply carries no usable sign-in saves nothing, and never falls
// back to the key the reply may hold.
func TestRedeemAndPersist_noUsableSignInSavesNothing(t *testing.T) {
	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for _, c := range []struct{ name, extra string }{
		{"none returned", `"region":"r"`},
		{"not a bearer token", `"access_token":"abc","expires_at":"` + future + `"`},
		{"no expiry", `"access_token":"stk_fake"`},
		{"already expired", `"access_token":"stk_fake","expires_at":"` + past + `"`},
		{"expiry without a zone", `"access_token":"stk_fake","expires_at":"2099-12-01T10:00:00.123456"`},
		{"expiry as a number", `"access_token":"stk_fake","expires_at":4070908800`},
	} {
		t.Run(c.name, func(t *testing.T) {
			mock := newTokenServerMock(t, http.StatusOK, `{"data":{"plivo_auth_id":"MA_FAKE_ID","plivo_auth_token":"fake_token","org_name":"Acme",`+c.extra+`}}`)
			client, name := setupBrowserLoginTestEnv(t, mock.srv.URL)
			var ce *clierr.Error
			err := redeemAndPersist(client, "s", "c", "v", name, true)
			if !errorsAs(err, &ce) || ce.Code != clierr.CodeUpstreamError || ce.ExitCode() != 3 {
				t.Fatalf("err = %v, want UPSTREAM_ERROR (exit 3)", err)
			}
			cfg, _ := config.Load()
			key, _ := config.GetToken(name)
			tok, _ := config.GetSessionToken()
			if len(cfg.Profiles) != 0 || cfg.User != nil || key != "" || tok != "" {
				t.Errorf("saved something: profiles %v, user %v, key %q, sign-in %q", cfg.Profiles, cfg.User, key, tok)
			}
		})
	}
}

// A reply the CLI cannot decode must not be echoed back: it can hold credentials.
func TestServiceReplyThatDoesNotDecodeIsNotEchoed(t *testing.T) {
	mock := newTokenServerMock(t, http.StatusOK, `{"data":{"plivo_auth_id":"MA_FAKE_ID","plivo_auth_token":"SECRET_ORG_TOKEN","aom_uuid":12345}}`)
	client, name := setupBrowserLoginTestEnv(t, mock.srv.URL)
	err := redeemAndPersist(client, "s", "c", "v", name, true)
	if err == nil || strings.Contains(err.Error(), "SECRET_ORG_TOKEN") {
		t.Errorf("err = %v, want a failure that does not quote the reply", err)
	}
}
