package cmd

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/config"
)

// cliTokenEnvelope is the response shape from the auth server's
// /v1/accounts/cli/token endpoint. Standard Plivo envelope (api_id +
// data); we only need the `data` block. An account key the reply may still
// carry (plivo_auth_token, for older clients) is deliberately not read.
//
// Keep this as a package-level type — the round-trip test in
// login_browser_test.go uses it to lock in the wire shape and fail fast
// if the envelope wrapper drifts.
type cliTokenEnvelope struct {
	Data cliTokenEnvelopeData `json:"data"`
}

type cliTokenEnvelopeData struct {
	PlivoAuthID string `json:"plivo_auth_id"`
	AomUUID     string `json:"aom_uuid"` // optional
	Region      string `json:"region"`
	Email       string `json:"email,omitempty"`    // populated by the auth server when the dashboard session has it — may be empty
	Name        string `json:"name,omitempty"`     // human display name from the user record
	OrgName     string `json:"org_name,omitempty"` // organization display name — drives profile auto-naming; may be empty (older server, or an org with no name)
	OrgUUID     string `json:"org_uuid,omitempty"` // organization's stable identifier; may be empty alongside org_name
	// AccessToken and ExpiresAt are the 30-day sign-in every profile runs on
	// (see org_session.go). A reply without them saves nothing.
	AccessToken string          `json:"access_token,omitempty"`
	ExpiresAt   json.RawMessage `json:"expires_at,omitempty"` // an RFC 3339 time; read leniently (expiryOf) so a bad one costs the sign-in, not the login
}

// runLoginBrowser implements `plivo login --browser`: the loopback-OAuth
// (PKCE) flow that hands off to the auth server's
// /v1/accounts/cli/{authorize, exchange, token} endpoints + the Console's
// /cli/authorize consent page.
//
// Sequence:
//  1. Generate PKCE verifier + S256 challenge + state.
//  2. Bind 127.0.0.1:0 (kernel picks an ephemeral port).
//  3. Open the user's default browser to
//     ${buddyBase}/v1/accounts/cli/authorize with the loopback cb URL.
//  4. Wait (5m) for the browser to land back on our local listener with
//     ?state=…&code=…. Matches the auth server's 10-min state TTL with
//     comfortable headroom for login / 2FA / consent click-through.
//  5. Validate state; POST /v1/accounts/cli/token with the verifier.
//  6. Save the profile to ~/.plivo/config.toml and the 30-day sign-in to the
//     OS keychain; no account key is stored.
func runLoginBrowser(nameExplicit bool) error {
	verifier, challenge, err := pkcePair()
	if err != nil {
		return fmt.Errorf("generate PKCE pair: %w", err)
	}
	state, err := randomURLToken(32)
	if err != nil {
		return fmt.Errorf("generate state: %w", err)
	}

	// Bind first so we know the port to include in the cb URL.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("bind loopback listener: %w", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port

	// Auth-server URL: resolve the same way `ask` / `support` do — flag,
	// env, config, default. The CLI's --buddy-url override applies here too
	// since both surfaces share the same edge.
	client := api.New("", "", 30*time.Second) // creds-less; auth happens in /token
	if err := applyBuddyURL(client); err != nil {
		return err
	}

	// Send only the loopback port (see buildAuthorizeURL — dodges the WAF SSRF block).
	authURL := buildAuthorizeURL(client.BuddyBaseURL, port, state, challenge, deviceHint())
	fmt.Fprintln(os.Stderr, "Opening your browser to:")
	fmt.Fprintln(os.Stderr, "  "+authURL)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "If the browser didn't open, copy-paste that URL above.")
	fmt.Fprintln(os.Stderr)
	if err := browserOpener(authURL); err != nil {
		// Non-fatal — the URL is printed above so the user can paste it.
		fmt.Fprintf(os.Stderr, "(could not auto-open the browser: %v)\n", err)
	}

	// Wait up to 5m for the callback from the Console redirect chain.
	// The auth server's state TTL is 10 min — 5 min on the CLI side
	// leaves plenty of room for login + 2FA + consent without the CLI
	// giving up first.
	cbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	code, err := awaitCallback(cbCtx, listener, state, pasteSource(), os.Stderr)
	if err != nil {
		return err
	}

	// Redeem the code for the creds bundle, then persist.
	return redeemAndPersist(client, state, code, verifier, loginName, nameExplicit)
}

// sourceIPMismatch starts the 400 the auth server answers when a code is
// redeemed from another address than the browser that approved it. The refusal
// has no error code, only a message that goes on to name both addresses.
const sourceIPMismatch = "source IP mismatch"

// explainRedeemRefusal says what the one refusal a person can act on means: the
// approval is tied to the network of the browser, so a login pasted in from a
// machine on another network (a cloud server, a CI runner) is refused. The code
// is spent by the attempt, so the hint starts a new login. The addresses in the
// server's message are not shown. Any other refusal is returned as it came.
func explainRedeemRefusal(e *clierr.Error) *clierr.Error {
	if e.StatusCode != http.StatusBadRequest || !strings.HasPrefix(e.Message, sourceIPMismatch) {
		return e
	}
	e.Message = "the login was approved from a different network than this machine's"
	e.Hint = "Plivo ties an approval to the network of the browser that gave it, and this attempt used it up. Run `plivo login` again on a machine whose browser is on the same network, with no VPN or proxy on only one of them. A server or CI runner on another network cannot sign in yet."
	e.Context = nil
	return e
}

// redeemAndPersist performs the second half of the loopback-OAuth flow: POST
// /v1/accounts/cli/token with the (state, code, code_verifier) triple, then
// drop the returned bundle into ~/.plivo/config.toml + the OS keychain.
//
// requestedName + nameExplicit carry the -n/--name flag through to
// persistProfile, which resolves the actual profile name (explicit name,
// org-derived slug, or "default") and refuses/renames on a conflict — see
// persistProfile's doc comment.
//
// Split out from runLoginBrowser so the wire + persistence half is
// independently testable against an httptest auth-server mock without
// having to drive a real browser. The exact behaviour (error wrapping,
// empty-bundle guard, keychain fallback, "first profile becomes active"
// rule, stderr confirmation) matches what runLoginBrowser used to do
// inline — keep them in sync if you touch one.
func redeemAndPersist(client *api.Client, state, code, verifier, requestedName string, nameExplicit bool) error {
	tokenURL := client.BuddyURL("/v1/accounts/cli/token")
	body := map[string]string{
		"state":         state,
		"code":          code,
		"code_verifier": verifier,
	}
	var resp cliTokenEnvelope
	apiErr, gerr := client.Do("POST", tokenURL, body, nil, &resp)
	if gerr != nil {
		return serviceError("redeeming CLI token", gerr)
	}
	if apiErr != nil {
		return explainRedeemRefusal(apiErr)
	}
	if resp.Data.PlivoAuthID == "" {
		return fmt.Errorf("token redemption returned an empty bundle")
	}
	exp, err := sessionFrom(resp.Data, time.Now())
	if err != nil {
		return err
	}

	// Shared persistence — same code path as the manual + email flows so
	// storage layer changes don't drift between methods.
	server := serverKey(client.BuddyBaseURL)
	b := loginBundle{
		AuthID:        resp.Data.PlivoAuthID,
		Email:         resp.Data.Email,
		Name:          resp.Data.Name,
		AomUUID:       resp.Data.AomUUID,
		Region:        resp.Data.Region,
		OrgName:       resp.Data.OrgName,
		OrgUUID:       resp.Data.OrgUUID,
		SessionServer: server,
	}
	var name string
	var hadKey keyPlace
	var holders []string
	var inKeychain bool
	var prev *config.UserSession // the sign-in this login replaces, and its token, read before the keychain takes the new one
	var prevTok string
	prevSession, _ := config.GetSessionToken()
	if err := config.Update(func(cfg *config.Config) (err error) {
		if name, hadKey, err = persistProfile(cfg, requestedName, nameExplicit, b); err != nil {
			return err
		}
		if prev = cfg.User; prev != nil {
			prevTok, _ = prev.Secret()
		}
		inKeychain = config.SetSession(cfg, resp.Data.AccessToken, config.UserSession{
			ExpiresAt: exp, Email: b.Email, Name: b.Name, Server: server,
		})
		holders = keyHolders(cfg, name)
		return nil
	}); err != nil {
		restoreSessionToken(prevSession) // the closure may have written the keychain before the save failed
		return err
	}
	printProfileSaved(name, inKeychain, exp, b)
	if prevTok != resp.Data.AccessToken { // never end the sign-in just issued
		endSignIn(prev, prevTok, true)
	}
	removeKey(name, hadKey)
	if len(holders) > 0 {
		fmt.Fprintf(os.Stderr, "  Still holding a raw key: %s. They keep working and are not deleted: `plivo logout <name>` removes one, `plivo org use <name>` moves one to the 30-day sign-in.\n", strings.Join(holders, ", "))
	}
	fmt.Fprintln(os.Stderr, "  The sign-in lasts 30 days. Other organizations you approved: `plivo org list`, then `plivo org use <name>`.")
	return nil
}

// pkcePair generates a PKCE (RFC 7636) verifier + S256 challenge pair.
// Verifier is 43 chars (32 bytes base64url no-pad); challenge is also 43
// chars (SHA256 of the verifier, base64url no-pad).
func pkcePair() (verifier, challenge string, err error) {
	verifier, err = randomURLToken(32)
	if err != nil {
		return "", "", err
	}
	h := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(h[:])
	return
}

// randomURLToken returns N bytes of crypto/rand encoded as base64url (no
// padding). N=32 → 43-char output (the PKCE / state minimum).
func randomURLToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// buildAuthorizeURL composes the GET URL the browser opens. It sends cb_port
// (not a full cb URL) so hodor pins http://127.0.0.1:<port> server-side and the
// AWS WAF won't 403 the loopback URL as SSRF. device is optional (consent label).
func buildAuthorizeURL(buddyBase string, port int, state, challenge, device string) string {
	base := strings.TrimRight(buddyBase, "/")
	q := url.Values{}
	q.Set("cb_port", strconv.Itoa(port))
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("client", cliClient)
	if device != "" {
		q.Set("device", device)
	}
	return base + "/v1/accounts/cli/authorize?" + q.Encode()
}

// deviceHint returns a friendly label for this machine so the Console
// consent screen can render "Mac MacBook-Pro is requesting access" instead
// of the generic "your machine". Best-effort: if os.Hostname() fails or
// returns empty we return "" and Console falls back to the generic copy.
//
// Hostname is locally-resolvable PII — visible to the user clicking the
// consent screen, included in server access logs as a query param. Users
// who'd rather not surface it can rely on the fallback by setting their
// machine's hostname to an empty string (rare).
func deviceHint() string {
	h, _ := os.Hostname()
	h = strings.TrimSuffix(h, ".local") // macOS appends this; strip for readability
	if h == "" {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		return "Mac " + h
	case "windows":
		return "Windows " + h
	default:
		return h
	}
}

// errLoginRejected turns an OAuth error parameter into the message the user
// sees. Cancelling is a deliberate act, not a failure, so it does not tell them
// to retry the thing they just declined.
func errLoginRejected(code string) error {
	if code == "access_denied" {
		return clierr.BadInput("Sign-in was cancelled in the browser. Nothing was granted. " +
			"Run `plivo login` again when you want to sign in.")
	}
	return clierr.BadInput(fmt.Sprintf(
		"Sign-in did not complete: the browser returned %q. Run `plivo login` again to retry.", code))
}

var (
	errStateMismatch = errors.New("state mismatch on loopback callback")
	errMissingCode   = errors.New("missing code in callback URL")
)

// callbackCode checks a callback's query string, however it arrived, and
// returns its code.
func callbackCode(q url.Values, expectedState string) (string, error) {
	if q.Get("state") != expectedState {
		return "", errStateMismatch
	}
	// Declined in the browser. access_denied is OAuth's denial code (RFC 6749
	// 4.1.2.1); any other value is surfaced as-is.
	if authErr := q.Get("error"); authErr != "" {
		return "", errLoginRejected(authErr)
	}
	code := q.Get("code")
	if code == "" {
		return "", errMissingCode
	}
	return code, nil
}

// errNotThisCallback marks pasted text that isn't this login's callback URL.
var errNotThisCallback = errors.New("not this login's callback URL")

// pastedCallbackCode accepts only the full callback URL for the listener at
// addr, checked like the browser's redirect. A bare code is refused: without
// the URL's state nothing ties it to this login.
func pastedCallbackCode(pasted, addr, expectedState string) (string, error) {
	u, err := url.Parse(pasted)
	if err != nil || u.Scheme != "http" || u.Host != addr || u.Path != "/" {
		return "", errNotThisCallback
	}
	code, err := callbackCode(u.Query(), expectedState)
	if errors.Is(err, errStateMismatch) || errors.Is(err, errMissingCode) {
		return "", errNotThisCallback
	}
	return code, err
}

// readPastedLine checks one line typed while waiting. ended reports that it
// was this login's callback URL; anything else is passed over, saying what's
// wrong with it unless it is blank.
func readPastedLine(line string, out io.Writer, addr, expectedState string) (code string, ended bool, err error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", false, nil
	}
	code, err = pastedCallbackCode(line, addr, expectedState)
	if errors.Is(err, errNotThisCallback) {
		fmt.Fprintf(out, "That isn't this login's callback URL. Paste the full URL from the browser's address bar; it starts with http://%s/?\n", addr)
		return "", false, nil
	}
	return code, true, err
}

// pasteSource returns stdinLines if the callback URL can be pasted into stdin:
// a terminal this process can read without being stopped. Otherwise nil, and
// stdin is never read.
func pasteSource() <-chan string {
	if isTTY(os.Stdin) && inForeground(os.Stdin) {
		return stdinLines()
	}
	return nil
}

// stdinLines is stdin read a line at a time, shared by every question one run
// asks. Each line goes to whoever is waiting for one, so the first line typed
// after the login stopped waiting for a pasted URL reaches the question after
// it instead of a reader nobody listens to.
var stdinLines = sync.OnceValue(func() <-chan string { return lineFeed(os.Stdin) })

// lineFeed reads r a line at a time on its own goroutine, handing each line to
// the next receiver. The channel closes at the end of r.
func lineFeed(r io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(r)
		for s.Scan() {
			lines <- s.Text()
		}
	}()
	return lines
}

// awaitCallback returns the code from whichever arrives first: the browser's
// redirect to listener or the same URL pasted as a line of paste (nil turns
// pasting off). Times out via the context. The browser tab sees a tiny "you
// can close this" confirmation page on success.
func awaitCallback(ctx context.Context, listener net.Listener, expectedState string, paste <-chan string, out io.Writer) (string, error) {
	type result struct {
		code string
		err  error
	}
	done := make(chan result, 1)
	// The first delivery wins; a later one is dropped instead of blocking.
	finish := func(code string, err error) {
		select {
		case done <- result{code: code, err: err}:
		default:
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Anti-favicon noise: don't process /favicon.ico hits.
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		code, err := callbackCode(r.URL.Query(), expectedState)
		switch {
		case errors.Is(err, errStateMismatch):
			http.Error(w, "state mismatch — possible CSRF; close this tab and retry", http.StatusBadRequest)
		case errors.Is(err, errMissingCode):
			http.Error(w, "missing code in callback", http.StatusBadRequest)
		case err != nil:
			writePage(w, "Sign-in cancelled", "Nothing was granted. You can close this tab.")
		default:
			writePage(w, "✓ Authenticated", "You can close this tab. The CLI now has your credentials.")
		}
		finish(code, err)
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	// Lines are taken only while this waits, so once the browser wins the
	// next one is left for whatever asks next.
	canPaste := paste != nil
	if canPaste {
		fmt.Fprintln(out, "If the browser can't reach this terminal (SSH, WSL, containers), copy the full URL from its address bar after approving and paste it here.")
	}
	for {
		select {
		case r := <-done:
			return r.code, r.err
		case line, ok := <-paste:
			if !ok {
				paste = nil // stdin closed; the browser can still finish
				continue
			}
			if code, ended, err := readPastedLine(line, out, listener.Addr().String(), expectedState); ended {
				return code, err
			}
		case <-ctx.Done():
			msg := "timed out waiting for browser callback (5m); finish signing in and approving access in the browser, then run `plivo login` again"
			if canPaste {
				msg += ". If the browser can't connect back after you approve, paste the full URL from its address bar into the terminal"
			}
			return "", errors.New(msg)
		}
	}
}

// writePage sends the small status page the browser tab lands on.
func writePage(w http.ResponseWriter, heading, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Plivo CLI</title></head>`+
		`<body style="font-family: -apple-system, system-ui, sans-serif; padding: 2rem; max-width: 480px; margin: 4rem auto; line-height: 1.5;">`+
		`<h1 style="font-size: 1.5rem;">%s</h1><p>%s</p></body></html>`, heading, msg)
}

// openBrowser opens the URL in the user's default browser. Platform-
// specific: open / xdg-open / start. Failure is non-fatal — the caller
// printed the URL beforehand so the user can copy-paste.
func openBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "linux":
		cmd = exec.Command("xdg-open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		return fmt.Errorf("unsupported GOOS %q for browser open", runtime.GOOS)
	}
	return cmd.Start()
}
