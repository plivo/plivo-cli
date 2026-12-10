package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/plivo/plivo-cli/internal/clierr"
)

// --dry-run sends nothing, so it needs no login: with none, the preview shows
// YOUR_AUTH_ID in place of the auth ID. A real call still needs the login.
func TestDryRun_withoutLogin(t *testing.T) {
	list := []string{"voice", "calls", "list"}
	with := func(extra ...string) []string { return append(append([]string{}, list...), extra...) }

	t.Run("no profile at all", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		setEmptyHome(t)
		err, _, stderr := execCmd(t, with("--dry-run")...)
		if err != nil {
			t.Fatalf("dry-run without a login: %v", err)
		}
		if want := "[dry-run] GET " + h.srv.URL + "/v1/Account/YOUR_AUTH_ID/Call/"; !strings.Contains(stderr, want) {
			t.Errorf("stderr %q lacks %q", stderr, want)
		}
		if !strings.Contains(stderr, "not logged in: YOUR_AUTH_ID stands in for your auth ID") {
			t.Errorf("stderr %q lacks the not-logged-in note", stderr)
		}
		if n := h.count(); n != 0 {
			t.Errorf("a dry-run sent %d requests", n)
		}
	})

	t.Run("a profile with no key and no sign-in", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		profileOn(t, "")
		err, _, stderr := execCmd(t, with("--dry-run")...)
		if err != nil || !strings.Contains(stderr, "/v1/Account/YOUR_AUTH_ID/Call/") || h.count() != 0 {
			t.Errorf("err %v, stderr %q, requests %d; want a preview with YOUR_AUTH_ID and no request", err, stderr, h.count())
		}
	})

	t.Run("quiet drops the note, not the preview", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		setEmptyHome(t)
		err, _, stderr := execCmd(t, with("--dry-run", "-q")...)
		if err != nil || strings.Contains(stderr, "not logged in") || !strings.Contains(stderr, "YOUR_AUTH_ID/Call/") {
			t.Errorf("err %v, stderr %q; want the preview without the note", err, stderr)
		}
	})

	t.Run("a real call still needs the login", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		setEmptyHome(t)
		err, _, _ := execCmd(t, list...)
		if !isCode(err, clierr.CodeAuthMissing) || h.count() != 0 {
			t.Errorf("err %v, requests %d; want AUTH_MISSING and no request", err, h.count())
		}
	})

	// plivo api sends through its own path: a GET under --dry-run is a preview too.
	t.Run("plivo api GET is previewed, not sent", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		setEmptyHome(t)
		err, _, stderr := execCmd(t, "api", "GET", "/v1/Account/x/Call/", "--dry-run")
		if err != nil || !strings.Contains(stderr, "[dry-run] GET ") || h.count() != 0 {
			t.Errorf("err %v, stderr %q, requests %d; want a preview and no request", err, stderr, h.count())
		}
	})

	// A few commands read before they preview, even under --dry-run. With no
	// login that read is refused, so nothing carries the stand-in auth ID.
	// Most stop with AUTH_MISSING; numbers update treats a failed trunk check as
	// "let the API decide" and previews without it. None sends anything.
	t.Run("a command that reads first sends nothing", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			args    []string
			refused bool // AUTH_MISSING, else a preview
		}{
			{"numbers update --trunk-id", []string{"numbers", "update", "+14155550100", "--trunk-id", "12345678901234567", "--dry-run"}, false},
			{"streams forward", []string{"voice", "streams", "forward", "--number", "+14155550142", "--app", "abc", "--to", "ws://localhost:7860/ws", "--dry-run"}, true},
			{"streams forward, unsigned", []string{"voice", "streams", "forward", "--number", "+14155550142", "--app", "abc", "--to", "ws://localhost:7860/ws", "--dry-run", "--insecure-skip-signature"}, true},
			{"sip ip-acl delete", []string{"sip", "ip-acl", "delete", "00000000-0000-0000-0000-000000000001", "--dry-run"}, true},
		} {
			h := newGateway(t)
			t.Setenv("PLIVO_API_URL", h.srv.URL)
			home := setEmptyHome(t)
			err, _, stderr := execCmd(t, tc.args...)
			switch {
			case tc.refused && !isCode(err, clierr.CodeAuthMissing):
				t.Errorf("%s: err %v; want AUTH_MISSING", tc.name, err)
			case !tc.refused && (err != nil || !strings.Contains(stderr, "[dry-run] ") || !strings.Contains(stderr, "YOUR_AUTH_ID")):
				t.Errorf("%s: err %v, stderr %q; want a preview", tc.name, err, stderr)
			}
			if h.count() != 0 {
				t.Errorf("%s: %d requests were sent", tc.name, h.count())
			}
			if _, statErr := os.Stat(filepath.Join(home, ".plivo", "config.toml")); statErr == nil {
				t.Errorf("%s: a config.toml was written", tc.name)
			}
		}
	})

	t.Run("a named profile that is not there still fails", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		setEmptyHome(t)
		err, _, _ := execCmd(t, with("--profile", "nope", "--dry-run")...)
		if err == nil || h.count() != 0 {
			t.Errorf("err %v, requests %d; want an error for the unknown profile and no request", err, h.count())
		}
	})
}

// A sign-in that ran out leaves a profile that cannot call, but --dry-run sends
// nothing, so it previews with the placeholder, like a machine with no login.
func TestDryRun_withExpiredSignIn(t *testing.T) {
	list := []string{"voice", "calls", "list"}
	expired := func(t *testing.T, h *gateway) {
		profileOn(t, onServer(h.srv.URL))
		signInFrom(t, h.srv.URL, -time.Hour)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"the active profile", append(append([]string{}, list...), "--dry-run")},
		{"a named profile", append(append([]string{}, list...), "--profile", "acme", "--dry-run")},
	} {
		t.Run(tc.name+" previews with the placeholder", func(t *testing.T) {
			h := newGateway(t)
			t.Setenv("PLIVO_API_URL", h.srv.URL)
			expired(t, h)
			err, _, stderr := execCmd(t, tc.args...)
			if err != nil {
				t.Fatalf("dry-run with an expired sign-in: %v", err)
			}
			if want := "[dry-run] GET " + h.srv.URL + "/v1/Account/YOUR_AUTH_ID/Call/"; !strings.Contains(stderr, want) {
				t.Errorf("stderr %q lacks %q", stderr, want)
			}
			if !strings.Contains(stderr, "sign-in expired: YOUR_AUTH_ID stands in for your auth ID") {
				t.Errorf("stderr %q lacks the expired note", stderr)
			}
			if strings.Contains(stderr, "CIFAKEA") {
				t.Errorf("stderr %q names the profile's real auth ID", stderr)
			}
			if credSource != "" || credAuthID != "" {
				t.Errorf("credSource %q, credAuthID %q: a preview must name no profile", credSource, credAuthID)
			}
			if n := h.count(); n != 0 {
				t.Errorf("a dry-run sent %d requests", n)
			}
		})
	}

	t.Run("quiet drops the note, not the preview", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		expired(t, h)
		err, _, stderr := execCmd(t, append(append([]string{}, list...), "--dry-run", "-q")...)
		if err != nil || strings.Contains(stderr, "sign-in expired") || !strings.Contains(stderr, "YOUR_AUTH_ID/Call/") {
			t.Errorf("err %v, stderr %q; want the preview without the note", err, stderr)
		}
	})

	t.Run("a real call still says the sign-in expired", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		expired(t, h)
		err, _, _ := execCmd(t, list...)
		if !isCode(err, clierr.CodeAuthExpired) || h.count() != 0 {
			t.Errorf("err %v, requests %d; want AUTH_EXPIRED and no request", err, h.count())
		}
	})

	t.Run("a sign-in from another server also previews", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		profileOn(t, onServer(h.srv.URL))
		signInFrom(t, "https://other.example.com", time.Hour)
		err, _, stderr := execCmd(t, append(append([]string{}, list...), "--dry-run")...)
		if err != nil || !strings.Contains(stderr, "YOUR_AUTH_ID/Call/") || h.count() != 0 {
			t.Errorf("err %v, stderr %q, requests %d; want a preview and no request", err, stderr, h.count())
		}
	})

	// A server the sign-in may not be sent to is a different failure: the preview
	// does not hide it.
	t.Run("an unsafe sign-in server still fails", func(t *testing.T) {
		h := newGateway(t)
		t.Setenv("PLIVO_API_URL", h.srv.URL)
		profileOn(t, onServer("http://example.com"))
		signInFrom(t, "http://example.com", time.Hour)
		err, _, _ := execCmd(t, append(append([]string{}, list...), "--dry-run")...)
		if err == nil || isCode(err, clierr.CodeAuthExpired) || h.count() != 0 {
			t.Errorf("err %v, requests %d; want the unsafe-server error and no request", err, h.count())
		}
	})

	// Commands that read before they preview refuse with the real reason, not
	// "No Plivo credentials configured".
	t.Run("a command that reads first is refused as expired", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			args    []string
			refused bool // AUTH_EXPIRED, else a preview
		}{
			{"numbers update --trunk-id", []string{"numbers", "update", "+14155550100", "--trunk-id", "12345678901234567", "--dry-run"}, false},
			{"streams forward", []string{"voice", "streams", "forward", "--number", "+14155550142", "--app", "abc", "--to", "ws://localhost:7860/ws", "--dry-run"}, true},
			{"sip ip-acl delete", []string{"sip", "ip-acl", "delete", "00000000-0000-0000-0000-000000000001", "--dry-run"}, true},
		} {
			h := newGateway(t)
			t.Setenv("PLIVO_API_URL", h.srv.URL)
			expired(t, h)
			err, _, stderr := execCmd(t, tc.args...)
			switch {
			case tc.refused && !isCode(err, clierr.CodeAuthExpired):
				t.Errorf("%s: err %v; want AUTH_EXPIRED", tc.name, err)
			case !tc.refused && (err != nil || !strings.Contains(stderr, "YOUR_AUTH_ID")):
				t.Errorf("%s: err %v, stderr %q; want a preview", tc.name, err, stderr)
			}
			if h.count() != 0 {
				t.Errorf("%s: %d requests were sent", tc.name, h.count())
			}
		}
	})
}
