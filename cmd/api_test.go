package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
)

// ─── Pure helpers ────────────────────────────────────────────────────────────

func TestResolveAPIMethodAndPath(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		methodFlag  string
		wantMethod  string
		wantPath    string
		wantErrFrag string // substring of err message; "" means no error expected
	}{
		{"positional both", []string{"GET", "/Account/"}, "", "GET", "/Account/", ""},
		{"lowercase normalises", []string{"get", "/Account/"}, "", "GET", "/Account/", ""},
		{"mixed case normalises", []string{"Post", "/Message/"}, "", "POST", "/Message/", ""},
		{"flag method + positional path", []string{"/Message/"}, "POST", "POST", "/Message/", ""},
		{"flag method lower", []string{"/Message/"}, "patch", "PATCH", "/Message/", ""},
		{"matching positional + flag", []string{"DELETE", "/Foo/"}, "DELETE", "DELETE", "/Foo/", ""},
		{"conflicting positional + flag", []string{"DELETE", "/Foo/"}, "POST", "", "", "conflicts"},
		{"missing both", nil, "", "", "", "missing"},
		{"missing path with method only positional", []string{"GET"}, "", "", "", "missing path"},
		{"unknown method", []string{"FOO", "/Bar/"}, "", "", "", "unknown HTTP method"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMethod, gotPath, err := resolveAPIMethodAndPath(tc.args, tc.methodFlag)
			if tc.wantErrFrag != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.wantErrFrag)
				}
				if !strings.Contains(err.Error(), tc.wantErrFrag) {
					t.Errorf("error %q does not contain %q", err.Error(), tc.wantErrFrag)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotMethod != tc.wantMethod {
				t.Errorf("method = %q, want %q", gotMethod, tc.wantMethod)
			}
			if gotPath != tc.wantPath {
				t.Errorf("path = %q, want %q", gotPath, tc.wantPath)
			}
		})
	}
}

func TestValidateAPIPath(t *testing.T) {
	cases := []struct {
		path    string
		wantErr bool
	}{
		{"/Account/", false},
		{"/v1/Account/MAxxx/Message/", false},
		{"https://api.plivo.com/v1/Account/", true},
		{"http://evil.example.com/", true},
		{"ftp://host/path", true},
		{"/Message/\n[dry-run] GET /Account/", true},
		{"/Message/\x7f", true},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			err := validateAPIPath(tc.path)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateAPIPath(%q) err = %v, wantErr = %v", tc.path, err, tc.wantErr)
			}
		})
	}
}

func TestExpandAPIPath(t *testing.T) {
	c := &api.Client{
		BaseURL: "https://api.example.com/v1/cli/api",
		AuthID:  "MAFAKE001",
	}
	cases := []struct {
		path string
		want string
	}{
		{"/Message/", "https://api.example.com/v1/cli/api/v1/Account/MAFAKE001/Message/"},
		{"Application/", "https://api.example.com/v1/cli/api/v1/Account/MAFAKE001/Application/"},
		{"/v1/Account/MAOTHER/Message/", "https://api.example.com/v1/cli/api/v1/Account/MAOTHER/Message/"},
		{"/v1/Lookup/Number/+14155551234", "https://api.example.com/v1/cli/api/v1/Lookup/Number/+14155551234"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			got := expandAPIPath(c, tc.path)
			if got != tc.want {
				t.Errorf("expandAPIPath(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

// Git Bash rewrites an argument that starts with / into a path under its own
// install folder, so the CLI sees C:/Program Files/Git/Application/ and, not
// finding /v1/, puts the account prefix in front of it.
func TestUndoMSYSPath(t *testing.T) {
	cases := []struct {
		name, exepath, path, want string
		fixed                     bool
	}{
		{"default install, account-relative", "", "C:/Program Files/Git/Application/", "/Application/", true},
		{"default install, absolute", "", "C:/Program Files/Git/v1/Account/MA1/Application/", "/v1/Account/MA1/Application/", true},
		{"default install, query kept", "", "C:/Program Files/Git/Application/?app_name=x", "/Application/?app_name=x", true},
		{"x86 install", "", "C:/Program Files (x86)/Git/Pricing/", "/Pricing/", true},
		{"per-user install", "", "C:/Users/dev/AppData/Local/Programs/Git/Number/", "/Number/", true},
		{"install folder in any case", "", "c:/program files/git/Application/", "/Application/", true},
		{"EXEPATH names a custom install", `D:\tools\Git`, "D:/tools/Git/Application/", "/Application/", true},
		{"EXEPATH with backslashes in the path", `D:\tools\Git`, `D:\tools\Git\Application\`, "/Application/", true},
		{"the install folder alone", "", "C:/Program Files/Git/", "/", true},
		{"unknown install, no EXEPATH", "", "C:/Users/me/scoop/apps/git/current/Application/", "C:/Users/me/scoop/apps/git/current/Application/", false},
		{"another drive path", "", "D:/data/file.json", "D:/data/file.json", false},
		{"already right", "", "/Application/", "/Application/", false},
		{"no leading slash", "", "Application/", "Application/", false},
		{"colon later in the path", "", "/Number/+1415:5551234", "/Number/+1415:5551234", false},
		{"folder name only prefixes another", "", "C:/Program Files/GitHub/Application/", "C:/Program Files/GitHub/Application/", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EXEPATH", tc.exepath)
			got, fixed := undoMSYSPath(tc.path)
			if got != tc.want || fixed != tc.fixed {
				t.Errorf("undoMSYSPath(%q) = %q, %v; want %q, %v", tc.path, got, fixed, tc.want, tc.fixed)
			}
		})
	}
}

func TestRefuseDrivePath(t *testing.T) {
	for _, p := range []string{"C:/Users/me/scoop/apps/git/current/Application/", `D:\data\Application\`} {
		err := refuseDrivePath(p)
		var ce *clierr.Error
		if !errors.As(err, &ce) || !strings.Contains(ce.Hint, "MSYS_NO_PATHCONV=1") {
			t.Errorf("refuseDrivePath(%q) = %v, want a bad-input error whose hint names MSYS_NO_PATHCONV=1", p, err)
		}
	}
	for _, p := range []string{"/Application/", "Application/", "/v1/Account/MA1/", "/Number/+1415:5551234"} {
		if err := refuseDrivePath(p); err != nil {
			t.Errorf("refuseDrivePath(%q) = %v, want nil", p, err)
		}
	}
}

func TestParseAPIQueryFlags(t *testing.T) {
	cases := []struct {
		name    string
		flags   []string
		want    url.Values
		wantErr bool
	}{
		{"single", []string{"limit=10"}, url.Values{"limit": {"10"}}, false},
		{"repeated key", []string{"k=v1", "k=v2"}, url.Values{"k": {"v1", "v2"}}, false},
		{"value with =", []string{"filter=a=b"}, url.Values{"filter": {"a=b"}}, false},
		{"empty", nil, url.Values{}, false},
		{"missing equals", []string{"badflag"}, nil, true},
		{"empty key", []string{"=value"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAPIQueryFlags(tc.flags)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if err == nil && !equalValues(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func equalValues(a, b url.Values) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if va[i] != vb[i] {
				return false
			}
		}
	}
	return true
}

func TestParseAPIHeaderFlags(t *testing.T) {
	cases := []struct {
		name    string
		flags   []string
		want    http.Header
		wantErr bool
	}{
		{"single", []string{"X-Foo: bar"}, http.Header{"X-Foo": {"bar"}}, false},
		{"trims whitespace", []string{"X-Foo:bar"}, http.Header{"X-Foo": {"bar"}}, false},
		{"repeated", []string{"X-Foo: a", "X-Foo: b"}, http.Header{"X-Foo": {"a", "b"}}, false},
		{"empty value allowed", []string{"X-Empty:"}, http.Header{"X-Empty": {""}}, false},
		{"no colon", []string{"X-Foo bar"}, nil, true},
		{"empty key", []string{": value"}, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAPIHeaderFlags(tc.flags)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if err != nil {
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("len(got) = %d, want %d (%v vs %v)", len(got), len(tc.want), got, tc.want)
			}
			for k, vs := range tc.want {
				gv := got[http.CanonicalHeaderKey(k)]
				if len(gv) != len(vs) {
					t.Errorf("header %s: got %v, want %v", k, gv, vs)
					continue
				}
				for i := range vs {
					if gv[i] != vs[i] {
						t.Errorf("header %s[%d]: got %q, want %q", k, i, gv[i], vs[i])
					}
				}
			}
		})
	}
}

func TestReadAPIBody(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		got, err := readAPIBody("", strings.NewReader(""))
		if err != nil {
			t.Fatal(err)
		}
		if got != nil {
			t.Errorf("empty body should be nil, got %q", got)
		}
	})

	t.Run("literal", func(t *testing.T) {
		got, err := readAPIBody(`{"k":"v"}`, strings.NewReader(""))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"k":"v"}` {
			t.Errorf("got %q", got)
		}
	})

	t.Run("file", func(t *testing.T) {
		dir := t.TempDir()
		fp := filepath.Join(dir, "body.json")
		_ = os.WriteFile(fp, []byte(`{"from":"file"}`), 0o644)
		got, err := readAPIBody("@"+fp, strings.NewReader(""))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"from":"file"}` {
			t.Errorf("got %q", got)
		}
	})

	t.Run("stdin", func(t *testing.T) {
		got, err := readAPIBody("@-", strings.NewReader(`{"from":"stdin"}`))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"from":"stdin"}` {
			t.Errorf("got %q", got)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := readAPIBody("@/nope/missing.json", strings.NewReader(""))
		if err == nil {
			t.Fatal("expected error for missing file")
		}
	})
}

func TestIsMutatingMethod(t *testing.T) {
	cases := map[string]bool{
		"GET":     false,
		"HEAD":    false,
		"OPTIONS": false,
		"POST":    true,
		"PUT":     true,
		"PATCH":   true,
		"DELETE":  true,
	}
	for m, want := range cases {
		if got := isMutatingMethod(m); got != want {
			t.Errorf("isMutatingMethod(%q) = %v, want %v", m, got, want)
		}
	}
}

func TestLooksLikeJSON(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`{"k":"v"}`, true},
		{`[1,2,3]`, true},
		{`  {"k":"v"}`, true},
		{"\n\t[]", true},
		{"hello", false},
		{"", false},
		{"   ", false},
	}
	for _, tc := range cases {
		if got := looksLikeJSON([]byte(tc.in)); got != tc.want {
			t.Errorf("looksLikeJSON(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// ─── End-to-end via execCmd + httptest ───────────────────────────────────────

// startAPIServer returns an httptest server that records all requests
// (method, path, query, body, headers) and replies with the given body +
// status + Content-Type. Mutex-guarded for safe access from the handler
// goroutine.
func startAPIServer(t *testing.T, status int, contentType, body string) (*httptest.Server, func() []*http.Request) {
	t.Helper()
	var mu sync.Mutex
	reqs := []*http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read + restore the body so the test can inspect it after the request.
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		// Stash the body as a request header so we can read it later without race.
		r.Header.Set("X-Test-Captured-Body", string(b))
		mu.Lock()
		reqs = append(reqs, r.Clone(r.Context()))
		mu.Unlock()
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	getter := func() []*http.Request {
		mu.Lock()
		defer mu.Unlock()
		out := make([]*http.Request, len(reqs))
		copy(out, reqs)
		return out
	}
	return srv, getter
}

// pointAPIAtTestServer installs an api.Client into the apiClientForTest hook
// so `plivo api` reaches the httptest server with realistic auth + BaseURL
// behaviour. The hook is automatically cleared on test cleanup so later tests
// fall back to the normal getClient path.
func pointAPIAtTestServer(t *testing.T, srv *httptest.Server) {
	t.Helper()
	c := &api.Client{
		BaseURL:   srv.URL,
		AuthID:    "MAFAKEFORTEST",
		AuthToken: "fake-token",
		HTTP:      &http.Client{},
	}
	apiClientForTest = c
	t.Cleanup(func() { apiClientForTest = nil })
}

func TestAPICmd_GET_passthroughJSON(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{"name":"acme"}`)
	pointAPIAtTestServer(t, srv)

	err, stdout, _ := execCmd(t, "api", "GET", "/Account/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	if got[0].Method != "GET" {
		t.Errorf("method = %q, want GET", got[0].Method)
	}
	// Default JSON output (non-TTY) wraps the upstream body in {"data": ...}
	if !strings.Contains(stdout, `"name"`) || !strings.Contains(stdout, `"acme"`) {
		t.Errorf("stdout missing upstream payload, got: %s", stdout)
	}
}

func TestAPICmd_GET_gitBashPath(t *testing.T) {
	setFakeCreds(t)
	t.Setenv("EXEPATH", "")
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	// What Git Bash hands the CLI for `plivo api GET /Application/`.
	err, _, stderr := execCmd(t, "api", "GET", "C:/Program Files/Git/Application/", "--query", "app_name=x")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 || got[0].URL.Path != "/v1/Account/MAFAKEFORTEST/Application/" || got[0].URL.Query().Get("app_name") != "x" {
		t.Fatalf("want one GET of /v1/Account/MAFAKEFORTEST/Application/?app_name=x, got %v", got)
	}
	if !strings.Contains(stderr, "MSYS_NO_PATHCONV=1") {
		t.Errorf("stderr should say how to stop Git Bash rewriting the path, got: %s", stderr)
	}

	// A drive path the CLI cannot place is refused before any request.
	err, _, _ = execCmd(t, "api", "GET", "C:/Users/me/scoop/apps/git/current/Application/")
	if err == nil || !strings.Contains(err.Error(), "drive letter") {
		t.Errorf("want a drive-letter error, got %v", err)
	}
	if len(hits()) != 1 {
		t.Errorf("a drive path reached the network: %d hits", len(hits()))
	}
}

func TestAPICmd_POST_refusesWithoutYes(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "POST", "/Message/", "--body", `{"src":"+1","dst":"+1","text":"hi"}`)
	if err == nil {
		t.Fatal("expected DESTRUCTIVE_REFUSED, got nil")
	}
	if !strings.Contains(err.Error(), "DESTRUCTIVE_REFUSED") {
		t.Errorf("expected DESTRUCTIVE_REFUSED in error, got: %v", err)
	}
	if len(hits()) != 0 {
		t.Errorf("mutating verb hit the network without --yes (hits=%d)", len(hits()))
	}
}

func TestAPICmd_DELETE_refusesWithoutYes(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 204, "", "")
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "DELETE", "/Application/APP-123/")
	if err == nil {
		t.Fatal("expected DESTRUCTIVE_REFUSED, got nil")
	}
	if !strings.Contains(err.Error(), "DESTRUCTIVE_REFUSED") {
		t.Errorf("expected DESTRUCTIVE_REFUSED in error, got: %v", err)
	}
	if len(hits()) != 0 {
		t.Errorf("DELETE hit the network without --yes")
	}
}

func TestAPICmd_POST_dryRunSkipsNetwork(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	err, _, stderr := execCmd(t, "api", "POST", "/Message/", "--body", `{"src":"+1","dst":"+1"}`, "--dry-run")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hits()) != 0 {
		t.Errorf("dry-run hit the network (hits=%d)", len(hits()))
	}
	if !strings.Contains(stderr, "[dry-run]") || !strings.Contains(stderr, "POST") {
		t.Errorf("stderr should mention dry-run + method, got: %s", stderr)
	}
}

// The printed copies of the body (--dry-run, --explain, --log-level debug) show
// credential values as [REDACTED] at any depth and in a form body, and a body
// that is neither JSON nor a form as it is; the request carries it as given.
func TestAPICmd_bodyPrintsRedacted(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)
	for _, tc := range []struct {
		body, secret string
		hidden       bool
	}{
		{`{"username":"u1","password":"fake-pw-flat"}`, "fake-pw-flat", true},
		{`{"a":{"b":{"password":"fake-pw-nested"}}}`, "fake-pw-nested", true},
		{`{"list":[{"x":1},{"sip_password":"fake-pw-array"}]}`, "fake-pw-array", true},
		{`username=u1&password=fake-pw-form`, "fake-pw-form", true},
		{`just text, fake-pw-plain`, "fake-pw-plain", false},
	} {
		shows := func(stderr string) bool {
			return strings.Contains(stderr, tc.secret) != tc.hidden && strings.Contains(stderr, "[REDACTED]") == tc.hidden
		}
		before := len(hits())
		err, _, dry := execCmd(t, "api", "POST", "/SipAuth/Credential/", "--body", tc.body, "--dry-run")
		if err != nil || len(hits()) != before || !shows(dry) {
			t.Errorf("%s --dry-run: err %v, %d request(s), printed %q", tc.body, err, len(hits())-before, dry)
		}
		err, _, sent := execCmd(t, "api", "POST", "/SipAuth/Credential/", "--body", tc.body, "--yes", "--explain", "--log-level", "debug")
		got := hits()[before:]
		if err != nil || len(got) != 1 || got[0].Header.Get("X-Test-Captured-Body") != tc.body || !shows(sent) || strings.Count(sent, "body:") != 2 {
			t.Errorf("%s --yes --explain --log-level debug: err %v, sent %d request(s), printed %q", tc.body, err, len(got), sent)
		}
	}
}

// A credential in the query string is printed masked too, in --dry-run,
// --explain and debug output; the request still carries it as given.
func TestAPICmd_queryPrintsRedacted(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)
	before := len(hits())
	err, _, dry := execCmd(t, "api", "GET", "/Number/", "--query", "token=fake-tok-query", "--query", "limit=5", "--dry-run")
	if err != nil || len(hits()) != before || strings.Contains(dry, "fake-tok-query") || !strings.Contains(dry, "token=[REDACTED]") || !strings.Contains(dry, "limit=5") {
		t.Errorf("--dry-run: err %v, %d request(s), printed %q", err, len(hits())-before, dry)
	}
	err, _, out := execCmd(t, "api", "GET", "/Number/", "--query", "token=fake-tok-query", "--explain", "--log-level", "debug")
	got := hits()[before:]
	if err != nil || len(got) != 1 || !strings.Contains(got[0].URL.RawQuery, "token=fake-tok-query") || strings.Contains(out, "fake-tok-query") {
		t.Errorf("--explain --log-level debug: err %v, %d request(s), printed %q", err, len(got), out)
	}
}

// A network error shows the request URL as the HTTP client printed it, escaped
// again and quoted; the credential in its query is masked there too.
func TestAPICmd_networkErrorMasksTheQuery(t *testing.T) {
	setFakeCreds(t)
	srv, _ := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)
	srv.Close()
	for _, path := range []string{"/Number/", "/Number/\u00e9", `/Number/a"b`, "/Number/a b"} {
		err, _, _ := execCmd(t, "api", "GET", path, "--query", "token=fake-tok-neterr")
		var ce *clierr.Error
		if !errors.As(err, &ce) || ce.Code != clierr.CodeNetworkError {
			t.Fatalf("%s: want a network error, got %v", path, err)
		}
		if strings.Contains(ce.Message+" "+fmt.Sprint(ce.Context), "fake-tok-neterr") {
			t.Errorf("%s: the credential is in the error: %s %v", path, ce.Message, ce.Context)
		}
	}
	// A quote or backslash in the query itself is escaped by the client's own
	// quoting, a third spelling of the URL.
	for _, value := range []string{`fake"tok-neterr`, `fake\tok-neterr`, "fake\u200btok-neterr"} {
		err, _, _ := execCmd(t, "api", "GET", "/Number/", "--query", "token="+value)
		var ce *clierr.Error
		if !errors.As(err, &ce) || strings.Contains(ce.Message+" "+fmt.Sprint(ce.Context), "tok-neterr") {
			t.Errorf("token=%q: the credential is in the error or it is not a network error: %v", value, err)
		}
	}
}

func TestAPICmd_POST_withYes_callsUpstream(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 201, "application/json", `{"api_id":"abc","message_uuid":["uuid-1"]}`)
	pointAPIAtTestServer(t, srv)

	err, stdout, _ := execCmd(t, "api", "POST", "/Message/",
		"--body", `{"src":"+1","dst":"+1","text":"hi"}`,
		"--yes")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	if got[0].Method != "POST" {
		t.Errorf("method = %q, want POST", got[0].Method)
	}
	// Body was forwarded
	bodyCaptured := got[0].Header.Get("X-Test-Captured-Body")
	if !strings.Contains(bodyCaptured, `"src"`) || !strings.Contains(bodyCaptured, `"+1"`) {
		t.Errorf("body not forwarded, got: %s", bodyCaptured)
	}
	// JSON Content-Type was auto-set
	if !strings.Contains(got[0].Header.Get("Content-Type"), "application/json") {
		t.Errorf("Content-Type not set, got: %s", got[0].Header.Get("Content-Type"))
	}
	if !strings.Contains(stdout, `"api_id"`) {
		t.Errorf("stdout missing upstream payload, got: %s", stdout)
	}
}

func TestAPICmd_4xxEmitsTypedErrorEnvelope(t *testing.T) {
	setFakeCreds(t)
	srv, _ := startAPIServer(t, 422, "application/json", `{"error":"validation failed","field":"src"}`)
	pointAPIAtTestServer(t, srv)

	err, _, stderr := execCmd(t, "api", "GET", "/Message/", "--query", "limit=10")
	if err == nil {
		t.Fatal("expected error on 422, got nil")
	}
	// The renderer prints the structured envelope to stderr; the err itself
	// carries the code so we can assert on both. A 422 is VALIDATION_ERROR,
	// as on typed commands.
	if !strings.Contains(err.Error(), "VALIDATION_ERROR") {
		t.Errorf("expected VALIDATION_ERROR code in err: %v", err)
	}
	// Default JSON output for non-TTY → error envelope should contain
	// "upstream" context including the body. Stderr (JSON envelope) is what
	// the renderer writes; the err itself is the underlying *clierr.Error.
	_ = stderr
}

func TestAPICmd_5xxEmitsRetryableEnvelope(t *testing.T) {
	setFakeCreds(t)
	srv, _ := startAPIServer(t, 503, "application/json", `{"error":"upstream unavailable"}`)
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "GET", "/Account/")
	if err == nil {
		t.Fatal("expected error on 503, got nil")
	}
	if !strings.Contains(err.Error(), "UPSTREAM_UNAVAILABLE") {
		t.Errorf("expected UPSTREAM_UNAVAILABLE code, got: %v", err)
	}
}

// The client follows no redirect, so a 3xx is the answer, and an error.
func TestAPICmd_redirectIsAnError(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, http.StatusTemporaryRedirect, "", "")
	apiClientForTest = api.New("MAFAKEFORTEST", "fake-token", 0)
	apiClientForTest.BaseURL = srv.URL
	t.Cleanup(func() { apiClientForTest = nil })
	err, _, _ := execCmd(t, "api", "GET", "/Account")
	if e, ok := err.(*clierr.Error); !ok || e.StatusCode != http.StatusTemporaryRedirect || len(hits()) != 1 || !strings.Contains(e.Hint, "end in a slash") {
		t.Errorf("got %v after %d requests, want the 307 as an error after 1", err, len(hits()))
	}
}

func TestAPICmd_QueryParamsForwarded(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "GET", "/Message/",
		"--query", "limit=10",
		"--query", "offset=5")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	// Proxied through; the path the server sees includes the scheme/host
	// because the proxy is applied at the transport level. Inspect URL.RawQuery.
	if !strings.Contains(got[0].URL.RawQuery, "limit=10") || !strings.Contains(got[0].URL.RawQuery, "offset=5") {
		t.Errorf("query params not forwarded: %s", got[0].URL.RawQuery)
	}
}

func TestAPICmd_HeadersForwarded(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "GET", "/Account/", "--header", "X-Trace-ID: abc123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	if got[0].Header.Get("X-Trace-Id") != "abc123" {
		t.Errorf("custom header not forwarded: %v", got[0].Header)
	}
}

func TestAPICmd_BodyFromFile(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	dir := t.TempDir()
	bodyPath := filepath.Join(dir, "msg.json")
	if err := os.WriteFile(bodyPath, []byte(`{"src":"+1","dst":"+2","text":"hi"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	err, _, _ := execCmd(t, "api", "POST", "/Message/", "--body", "@"+bodyPath, "--yes")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	body := got[0].Header.Get("X-Test-Captured-Body")
	if !strings.Contains(body, `"src"`) {
		t.Errorf("file body not forwarded: %s", body)
	}
}

func TestAPICmd_AbsolutePathPreserved(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	err, _, _ := execCmd(t, "api", "GET", "/v1/Account/MAOTHER999/Message/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	if !strings.Contains(got[0].URL.Path, "/v1/Account/MAOTHER999/Message/") {
		t.Errorf("absolute path not preserved: %s", got[0].URL.Path)
	}
}

func TestAPICmd_RejectsFullURL(t *testing.T) {
	setFakeCreds(t)
	err, _, _ := execCmd(t, "api", "GET", "https://evil.example.com/something")
	if err == nil {
		t.Fatal("expected error when path contains scheme, got nil")
	}
	// BAD_INPUT envelope
	if !strings.Contains(err.Error(), "BAD_INPUT") && !strings.Contains(err.Error(), "scheme") {
		t.Errorf("expected BAD_INPUT (scheme rejection) in err: %v", err)
	}
}

func TestAPICmd_PipedBodyFromStdin(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{}`)
	pointAPIAtTestServer(t, srv)

	stdinTokenFn(t, `{"piped":true}`, func() {
		err, _, _ := execCmd(t, "api", "--method", "POST", "/Message/", "--body", "@-", "--yes")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	body := got[0].Header.Get("X-Test-Captured-Body")
	if !strings.Contains(body, `"piped"`) {
		t.Errorf("stdin body not forwarded: %s", body)
	}
}

func TestAPICmd_UnknownMethodFails(t *testing.T) {
	setFakeCreds(t)
	err, _, _ := execCmd(t, "api", "FOOBAR", "/Account/")
	if err == nil {
		t.Fatal("expected error for unknown method, got nil")
	}
	if !strings.Contains(err.Error(), "method") {
		t.Errorf("expected method-related error, got: %v", err)
	}
}

// Smoke: response renders even when upstream returns non-JSON content.
func TestAPICmd_NonJSONUpstreamPassesThrough(t *testing.T) {
	setFakeCreds(t)
	srv, _ := startAPIServer(t, 200, "text/plain", "plain text response\n")
	pointAPIAtTestServer(t, srv)

	err, stdout, _ := execCmd(t, "api", "GET", "/Account/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Default format is JSON for non-TTY → wrapped in {"data": "..."}
	if !strings.Contains(stdout, "plain text response") {
		t.Errorf("body not forwarded to stdout: %s", stdout)
	}
}

// Sanity: upstream JSON error body shows up in the envelope's context.upstream.body
func TestAPICmd_UpstreamErrorBodyPreservedInEnvelope(t *testing.T) {
	// Directly exercise the helper so we can inspect the Context map without
	// going through the full execCmd→renderer round-trip (which strips Context
	// down to whatever the JSON envelope writer chose to keep).
	gotErr := apiErrorFromUpstream(400, "req-1", []byte(`{"error":"missing src"}`), true)
	cerr, ok := gotErr.(*clierr.Error)
	if !ok {
		t.Fatalf("expected *clierr.Error, got %T", gotErr)
	}
	if cerr.Code != clierr.CodeValidation {
		t.Errorf("code = %s, want VALIDATION_ERROR", cerr.Code)
	}
	if cerr.StatusCode != 400 {
		t.Errorf("status_code = %d, want 400", cerr.StatusCode)
	}
	// The upstream body should be parsed and tucked into context.upstream.body.
	js, _ := json.Marshal(cerr)
	if !strings.Contains(string(js), "missing src") {
		t.Errorf("envelope JSON missing upstream body: %s", string(js))
	}
	if !strings.Contains(string(js), "upstream") {
		t.Errorf("envelope JSON missing upstream context: %s", string(js))
	}
}

// TestAPICmd_sendsCLITelemetryHeaders guards a gap found in prod telemetry:
// 46 of 543 requests since v1.0.0 arrived with no X-Plivo-CLI-Command and no
// X-Plivo-CLI-Version, recorded server-side as cli_command="unknown" with a
// blank version, while the User-Agent still read Plivo-CLI/v1.0.1.
//
// The cause is that `plivo api` builds its own *http.Request and calls
// c.HTTP.Do directly, so it never reaches Client.addCLIHeaders. Beyond losing
// attribution, the server drives the upgrade nudge off X-Plivo-CLI-Version,
// so a user living in `plivo api` is never told their CLI is out of date.
func TestAPICmd_sendsCLITelemetryHeaders(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{"ok":true}`)
	pointAPIAtTestServer(t, srv)

	if err, _, _ := execCmd(t, "api", "GET", "/Account/"); err != nil {
		t.Fatalf("api GET failed: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 request, got %d", len(got))
	}
	h := got[0].Header

	// Version is what the server's upgrade nudge keys on.
	if h.Get("X-Plivo-CLI-Version") == "" {
		t.Error("X-Plivo-CLI-Version is missing; the server cannot drive the upgrade nudge for `plivo api`")
	}
	// Command is what makes the request attributable in analytics.
	if h.Get("X-Plivo-CLI-Command") != "api" {
		t.Errorf("X-Plivo-CLI-Command = %q, want \"api\" (blank is recorded as \"unknown\")", h.Get("X-Plivo-CLI-Command"))
	}
	for _, k := range []string{"X-Plivo-CLI-OS", "X-Plivo-CLI-Arch"} {
		if h.Get(k) == "" {
			t.Errorf("%s is missing", k)
		}
	}
	// The User-Agent was never the problem; assert it still survives.
	if ua := h.Get("User-Agent"); !strings.HasPrefix(ua, "Plivo-CLI/") {
		t.Errorf("User-Agent = %q, want a Plivo-CLI/ prefix", ua)
	}
}

// TestAPICmd_userHeaderStillOverridesCLIHeaders guards the ordering: the
// CLI headers are applied before caller-supplied ones, so --header keeps
// winning. Applying them after would silently ignore an explicit override.
func TestAPICmd_userHeaderStillOverridesCLIHeaders(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{"ok":true}`)
	pointAPIAtTestServer(t, srv)

	if err, _, _ := execCmd(t, "api", "GET", "/Account/",
		"--header", "X-Plivo-CLI-Command: custom-value",
		"--header", "User-Agent: my-own-agent"); err != nil {
		t.Fatalf("api GET failed: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 request, got %d", len(got))
	}
	if v := got[0].Header.Get("X-Plivo-CLI-Command"); v != "custom-value" {
		t.Errorf("X-Plivo-CLI-Command = %q, want the caller's \"custom-value\"", v)
	}
	if v := got[0].Header.Get("User-Agent"); v != "my-own-agent" {
		t.Errorf("User-Agent = %q, want the caller's \"my-own-agent\"", v)
	}
}

// TestAPICmd_telemetryOptOutDropsIdentityHeaders keeps `plivo api` on the same
// privacy contract as every other command: with telemetry off the four
// identity headers must be ABSENT (not blank), while Version/OS/Arch/Command
// still go out because the server needs Version for the upgrade nudge.
func TestAPICmd_telemetryOptOutDropsIdentityHeaders(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{"ok":true}`)

	c := &api.Client{
		BaseURL: srv.URL, AuthID: "MAFAKEFORTEST", AuthToken: "fake-token",
		Email: "someone@example.com", Region: "us-east-1", AomUUID: "aom-1",
		TelemetryEnabled: false,
		HTTP:             &http.Client{},
	}
	apiClientForTest = c
	t.Cleanup(func() { apiClientForTest = nil })

	if err, _, _ := execCmd(t, "api", "GET", "/Account/"); err != nil {
		t.Fatalf("api GET failed: %v", err)
	}
	got := hits()
	if len(got) != 1 {
		t.Fatalf("expected 1 request, got %d", len(got))
	}
	h := got[0].Header
	for _, k := range []string{"X-Plivo-CLI-Email", "X-Plivo-CLI-Auth-ID", "X-Plivo-CLI-Region", "X-Plivo-CLI-AOM-UUID"} {
		if _, present := h[http.CanonicalHeaderKey(k)]; present {
			t.Errorf("%s present with telemetry off; it must be omitted entirely, not blank", k)
		}
	}
	if h.Get("X-Plivo-CLI-Version") == "" {
		t.Error("X-Plivo-CLI-Version must survive telemetry opt-out; the upgrade nudge depends on it")
	}
}

// TestAPICmd_sendsClientTypeHeaders checks the hand-built `plivo api` request
// picks up hodor's client-identification headers too. It reaches them via
// ApplyCLIHeaders, so this is really a guard that the two fixes compose.
func TestAPICmd_sendsClientTypeHeaders(t *testing.T) {
	setFakeCreds(t)
	srv, hits := startAPIServer(t, 200, "application/json", `{"ok":true}`)
	pointAPIAtTestServer(t, srv)

	if err, _, _ := execCmd(t, "api", "GET", "/Account/"); err != nil {
		t.Fatalf("api GET failed: %v", err)
	}
	h := hits()[0].Header
	if got := h.Get("Client-Type"); got != "cli" {
		t.Errorf("Client-Type = %q on `plivo api`, want \"cli\"", got)
	}
	if h.Get("Client-Version") == "" {
		t.Error("Client-Version missing on `plivo api`")
	}
}

// -o json shows auth tokens and passwords only with --show-secrets, on typed
// commands, a merged --all list and plivo api alike; subaccounts create still
// shows the new token, as that is what it is run for, and agent flows come out
// as sent, as agents update writes them back.
func TestJSONOutput_hidesSecretsUnlessShowSecrets(t *testing.T) {
	setFakeCreds(t)
	srv, _ := startAPIServer(t, 200, "application/json", `{"auth_id":"SA1","auth_token":"tok1","objects":[{"new_auth_token":"tok2"}]}`)
	pointAPIAtTestServer(t, srv)
	clientForTest = apiClientForTest
	t.Cleanup(func() { clientForTest = nil })
	for _, tc := range []struct {
		args string
		show bool
	}{
		{"account subaccounts list", false}, {"account subaccounts list --all", false}, {"api GET /Subaccount/", false},
		{"account subaccounts list --show-secrets", true}, {"account subaccounts create --name x", true},
		{"agents get d1e2f3a4-0000-4000-8000-000000000001", true}, {"api GET /AgentFlow/d1e2f3a4-0000-4000-8000-000000000001/", true},
		{"agents list", true}, {"agents runs list d1e2f3a4-0000-4000-8000-000000000001", true}, {"agents nodes list", true},
	} {
		err, stdout, _ := execCmd(t, append(strings.Fields(tc.args), "-o", "json")...)
		if err != nil || strings.Contains(stdout, "tok2") != tc.show || strings.Contains(stdout, "[REDACTED]") == tc.show {
			t.Errorf("%s: err %v, stdout %s", tc.args, err, stdout)
		}
	}
}
