package cmd

import (
	"strings"
	"testing"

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
