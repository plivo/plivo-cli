// Package api provides the Plivo REST API client and response types.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/cliupgrade"
	"github.com/plivo/plivo-cli/internal/version"

	"github.com/plivo/plivo-cli/internal/redact"
)

// CLICommand is process-global; cmd/root.go sets it at command-start so
// every outbound HTTP request carries the X-Plivo-CLI-Command header.
// Used to attribute traffic per cobra command for usage analytics.
var CLICommand string

// WriteSent is set once a request other than a GET gets a 2xx answer: from
// then on the run may have changed the account, so nothing after it may fail
// in a way that invites a second send. Process-global like CLICommand; cmd
// resets it before each command.
var WriteSent atomic.Bool

// addCLIHeaders injects the version + command + client-meta headers on
// every request. Called once per request from Do / DoMultipart / StreamSSE.
// OS/arch are forwarded so the server has the user's actual platform
// (not whatever the analytics pipeline auto-detects). Email (when present
// on the profile) is forwarded so per-user attribution works inside an
// org — auth_id alone is org-level.
//
// Email/Auth-ID/Region/AOM-UUID are gated on TelemetryEnabled. Version/OS/
// Arch/Command and Client-Type/Client-Version always go out: none identify a
// person, and the server needs Version for the upgrade nudge.
func (c *Client) addCLIHeaders(req *http.Request) {
	req.Header.Set(headerCLIVersion, version.Value)
	req.Header.Set(headerCLIOS, runtime.GOOS)
	req.Header.Set(headerCLIArch, runtime.GOARCH)
	req.Header.Set(headerClientType, ClientTypeCLI)
	req.Header.Set(headerClientVersion, version.Value)
	if CLICommand != "" {
		req.Header.Set(headerCLICommand, CLICommand)
	}
	if c == nil || !c.TelemetryEnabled {
		return
	}
	if c.Email != "" {
		req.Header.Set(headerCLIEmail, c.Email)
	}
	if c.AuthID != "" {
		req.Header.Set(headerCLIAuthID, c.AuthID)
	}
	if c.Region != "" {
		req.Header.Set(headerCLIRegion, c.Region)
	}
	if c.AomUUID != "" {
		req.Header.Set(headerCLIAomUUID, c.AomUUID)
	}
}

// ApplyCLIHeaders sets the standard X-Plivo-CLI-* headers on a request that
// was built outside Do / DoMultipart / StreamSSE.
//
// `plivo api` constructs its own *http.Request so it can pass an arbitrary
// method, path and body straight through, which means it does not get these
// for free. Without them the server records the request as cli_command
// "unknown" with a blank version, and — because the upgrade nudge is driven
// off X-Plivo-CLI-Version — never tells that user their CLI is out of date.
//
// Call this BEFORE layering caller-supplied headers, so `--header` still wins.
func (c *Client) ApplyCLIHeaders(req *http.Request) {
	c.addCLIHeaders(req)
}

// checkUpgradeWarn inspects response headers for the server-driven
// upgrade nudge. The print itself fires after rootCmd.Execute() returns.
func checkUpgradeWarn(resp *http.Response) {
	if resp == nil {
		return
	}
	if resp.Header.Get(headerUpgradeRequired) == "true" {
		cliupgrade.SignalUpgradeRequired(resp.Header.Get(headerMinVersion))
	}
}

// URL conventions:
//
//   - api.plivo.com / lookup.plivo.com — Plivo's customer REST APIs.
//   - The Plivo AI-assistant endpoint backing `plivo ask` / `plivo support`
//     lives at a separate base URL; resolved at runtime via env / config
//     (see applyBuddyURL in cmd/buddy.go), with a built-in default below.
const (
	// DefaultBaseURL is the gateway for CLI REST traffic.
	DefaultBaseURL = "https://hodor.plivo.com/v1/cli/api"
	// DefaultBuddyBase is the prod endpoint serving /v1/aiassist/buddy-ext
	// (Plivo's customer AI assistant). Plivo Basic auth.
	DefaultBuddyBase = "https://hodor.plivo.com"

	// Headers sent on every CLI request. Auth-ID + Region + AOM-UUID are
	// redundant for the authenticated chokepoint (which derives auth_id
	// from Basic auth) but are how the public feedback route gets the
	// same identity for unified PostHog Person stitching.
	headerCLIVersion = "X-Plivo-CLI-Version"
	headerCLICommand = "X-Plivo-CLI-Command"
	headerCLIOS      = "X-Plivo-CLI-OS"
	headerCLIArch    = "X-Plivo-CLI-Arch"
	headerCLIEmail   = "X-Plivo-CLI-Email"
	headerCLIAuthID  = "X-Plivo-CLI-Auth-ID"
	headerCLIRegion  = "X-Plivo-CLI-Region"
	headerCLIAomUUID = "X-Plivo-CLI-AOM-UUID"
	// Client-Type / Client-Version are hodor's own client-identification
	// headers, not CLI-specific ones: the console sends web_app. Without them
	// every CLI request is logged as client_type "undefined" with an empty
	// version, so CLI traffic can only be picked out of logs by knowing the
	// /v1/cli route prefix. Sent alongside the X-Plivo-CLI-* set rather than
	// replacing it, which feeds a different consumer (PostHog + the upgrade gate).
	headerClientType    = "Client-Type"
	headerClientVersion = "Client-Version"
	// ClientTypeCLI is the value hodor's ValidClientTypes allow-list accepts
	// for this client. An unrecognised value is normalised to "undefined"
	// rather than rejected on the /v1/cli group, so this is safe to send
	// before the server side knows about it.
	ClientTypeCLI = "cli"
	// Headers the server may return — version gate signals.
	headerUpgradeRequired = "X-Plivo-CLI-Upgrade-Required"
	headerMinVersion      = "X-Plivo-CLI-Min-Version"
)

// BinaryBody, passed as Do's out, takes a 2xx body as it came, for an answer
// that is not JSON (synthesized audio), and asks for any content type. Passed as
// Do's body, it is sent as it is (a recording), and previews show its size only.
type BinaryBody struct {
	Data        []byte
	ContentType string
}

type Client struct {
	BaseURL      string
	AdminBaseURL string // optional admin-override base URL
	BuddyBaseURL string // endpoint for /v1/aiassist/buddy-ext (Plivo Basic auth) — see applyBuddyURL
	AuthID       string
	AuthToken    string // a raw account key, sent as Basic: never the sign-in
	Email        string // optional human email from the profile; sent as X-Plivo-CLI-Email for per-user analytics
	Region       string // optional resolved region from the profile; sent as X-Plivo-CLI-Region so unauthenticated analytics routes (feedback) can tag events
	AomUUID      string // optional per-user identity row UUID from the profile; sent as X-Plivo-CLI-AOM-UUID for per-human analytics

	// Session is the 30-day sign-in a profile without a key runs on (see ApplyAuth).
	Session *Session

	// TelemetryEnabled gates the Email/AuthID/Region/AomUUID headers.
	// Defaults true via New(); cmd/root.go overrides it from the user's
	// config/env telemetry setting.
	TelemetryEnabled bool

	HTTP       *http.Client
	DryRun     bool
	LogRequest func(method, url string, body []byte)

	// badPart is the first path part AccountURL or LookupURL refused. Do and
	// DoMultipart return it instead of sending or printing anything, so the
	// commands building those URLs need no check of their own.
	badPart *clierr.Error
}

func New(authID, authToken string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		BaseURL:          DefaultBaseURL,
		BuddyBaseURL:     DefaultBuddyBase,
		AuthID:           authID,
		AuthToken:        authToken,
		TelemetryEnabled: true,
		HTTP:             &http.Client{Timeout: timeout, CheckRedirect: noRedirect},
	}
}

// noRedirect stops at a 3xx and returns it, which Do reports as an error.
// Following one re-sent the Authorization header to another port of the same
// host, and a 307's body to any host.
func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// AccountURL returns BaseURL + "/v1/Account/{auth_id}/" + parts + "/", each
// part path-escaped, so an ID holding '/', '?', '#' or a newline stays one
// segment: unescaped, `conferences hangup 'team#2'` ended conference team.
func (c *Client) AccountURL(parts ...string) string {
	u := c.BaseURL + "/v1/Account/" + url.PathEscape(c.AuthID) + "/"
	for _, p := range parts {
		u += c.pathPart(p) + "/"
	}
	return u
}

// LookupURL returns the Lookup API URL for a number, escaped as AccountURL
// escapes a part. No trailing slash; the caller appends ?type=carrier.
func (c *Client) LookupURL(number string) string {
	return c.BaseURL + "/v1/Lookup/Number/" + c.pathPart(number)
}

// pathPart escapes one path segment, all but its commas: member and
// participant IDs take a comma list (1,2). A blank, "." or ".." one names
// another resource (/Call//, /Conference/../), so the first is kept as badPart.
func (c *Client) pathPart(p string) string {
	if c.badPart == nil && (strings.TrimSpace(p) == "" || p == "." || p == "..") {
		c.badPart = clierr.BadInput(fmt.Sprintf("%q is not an ID or name", p))
		c.badPart.Hint = "IDs and names go into the request path, where a blank one, . or .. would reach a different resource."
	}
	return strings.ReplaceAll(url.PathEscape(p), "%2C", ",")
}

// Refused is the path part refused so far, or nil: for a caller that swallows
// Do's error, as a best-effort read does, and must not go on regardless.
func (c *Client) Refused() error {
	if c.badPart == nil {
		return nil
	}
	return c.badPart
}

// BuddyURL joins BuddyBaseURL with the given absolute path. AI surfaces
// (/v1/aiassist/...) route under /v1/cli/cx so they share the same auth +
// version-gate + analytics middleware as /v1/cli/api. Login surfaces
// (/v1/accounts/cli/...) stay at the root — those routes are intentionally
// unauthenticated (PKCE bootstrap).
func (c *Client) BuddyURL(path string) string {
	base := strings.TrimRight(c.BuddyBaseURL, "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if strings.HasPrefix(path, "/v1/aiassist/") {
		return base + "/v1/cli/cx" + path
	}
	return base + path
}

// Do executes an HTTP request with basic auth and JSON encoding.
//
// If body is non-nil it is marshalled to JSON, but a BinaryBody goes as it is.
// queryParams (if non-nil and non-empty) are appended to the URL.
// On success (2xx), response is unmarshalled into out (if non-nil).
// On API error (>=400) or a redirect, returns an *APIError with no Go error.
// On transport errors (no answer, or a cut-off one), returns a nil *APIError
// and, as the Go error, a NETWORK_ERROR or UPSTREAM_TIMEOUT *clierr.Error.
func (c *Client) Do(method, fullURL string, body any, queryParams url.Values, out any) (*APIError, error) {
	if c.badPart != nil {
		return nil, c.badPart
	}
	if len(queryParams) > 0 {
		sep := "?"
		if strings.Contains(fullURL, "?") {
			sep = "&"
		}
		fullURL = fullURL + sep + queryParams.Encode()
	}

	var bodyReader io.Reader
	var bodyBytes []byte
	contentType := "application/json"
	upload, isUpload := body.(BinaryBody)
	if isUpload {
		contentType = upload.ContentType
		bodyReader = bytes.NewReader(upload.Data)
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		bodyBytes = b
		bodyReader = bytes.NewReader(b)
	}

	if c.DryRun {
		fmt.Fprintf(os.Stderr, "[dry-run] %s %s\n", method, redact.URL(fullURL))
		if isUpload {
			fmt.Fprintf(os.Stderr, "  body: %d bytes of %s\n", len(upload.Data), contentType)
		}
		if len(bodyBytes) > 0 {
			// Redacted: --dry-run is routinely pasted into tickets and chat.
			safe := redact.Body(bodyBytes)
			var pretty bytes.Buffer
			if json.Indent(&pretty, safe, "  ", "  ") == nil {
				fmt.Fprintf(os.Stderr, "  body:\n  %s\n", pretty.String())
			} else {
				fmt.Fprintf(os.Stderr, "  body: %s\n", string(safe))
			}
		}
		return nil, nil
	}
	if c.LogRequest != nil {
		c.LogRequest(method, fullURL, bodyBytes)
	}

	req, err := http.NewRequest(method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	// With no credentials at all, no header is set: lets callers hit
	// unauthenticated endpoints (e.g. `plivo login --browser`'s
	// /v1/accounts/cli/token, which uses PKCE state+code+verifier as the
	// credential triple) without sending a stray `Authorization: Basic Og==`.
	auth, err := c.ApplyAuth(req)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	bin, wantBinary := out.(*BinaryBody)
	if wantBinary {
		req.Header.Set("Accept", "*/*")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	req.Header.Set("User-Agent", version.UserAgent())
	c.addCLIHeaders(req)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, transportError(method, req.URL.Host, err)
	}
	defer resp.Body.Close()

	checkUpgradeWarn(resp)

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, transportError(method, req.URL.Host, fmt.Errorf("read response: %w", err))
	}

	if resp.StatusCode >= 300 { // a redirect too, as none is followed
		if e := c.GateError(auth, resp, respBytes); e != nil {
			return e, nil
		}
		return parseError(resp, respBytes), nil
	}
	if method != http.MethodGet {
		WriteSent.Store(true)
	}

	if resp.StatusCode == 204 || len(respBytes) == 0 {
		return nil, nil
	}

	if wantBinary {
		bin.Data, bin.ContentType = respBytes, resp.Header.Get("Content-Type")
		return nil, nil
	}
	if out != nil {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return nil, fmt.Errorf("decode response: %w (body: %s)", err, string(respBytes))
		}
		// Keep the bytes so -o json can echo them; SetRaw hides credentials.
		if rc, ok := out.(RawCapturer); ok {
			rc.SetRaw(respBytes)
		}
	}
	return nil, nil
}

// DoMultipart sends a multipart/form-data request: a "data" form field set to
// dataJSON, plus one file part per files entry (form field name -> file path,
// e.g. "documents[0].file" -> "/path/passport.pdf"). Auth, headers, dry-run,
// and error handling mirror Do; used by the compliance create/update verbs.
func (c *Client) DoMultipart(method, fullURL string, dataJSON []byte, files map[string]string, out any) (*APIError, error) {
	if c.badPart != nil {
		return nil, c.badPart
	}
	if c.DryRun {
		fmt.Fprintf(os.Stderr, "[dry-run] %s %s (multipart/form-data)\n", method, redact.URL(fullURL))
		if len(dataJSON) > 0 {
			var pretty bytes.Buffer
			if json.Indent(&pretty, dataJSON, "  ", "  ") == nil {
				fmt.Fprintf(os.Stderr, "  data:\n  %s\n", pretty.String())
			} else {
				fmt.Fprintf(os.Stderr, "  data: %s\n", string(dataJSON))
			}
		}
		for field, path := range files {
			fmt.Fprintf(os.Stderr, "  file: %s=%s\n", field, path)
		}
		return nil, nil
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if len(dataJSON) > 0 {
		if err := w.WriteField("data", string(dataJSON)); err != nil {
			return nil, fmt.Errorf("write data field: %w", err)
		}
	}
	for field, path := range files {
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
		part, err := w.CreateFormFile(field, filepath.Base(path))
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("create form file %s: %w", field, err)
		}
		if _, err := io.Copy(part, f); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("copy %s: %w", path, err)
		}
		_ = f.Close()
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("close multipart writer: %w", err)
	}

	if c.LogRequest != nil {
		c.LogRequest(method, fullURL, nil)
	}

	req, err := http.NewRequest(method, fullURL, &buf)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	auth, err := c.ApplyAuth(req)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", version.UserAgent())
	c.addCLIHeaders(req)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, transportError(method, req.URL.Host, err)
	}
	defer resp.Body.Close()

	checkUpgradeWarn(resp)

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, transportError(method, req.URL.Host, fmt.Errorf("read response: %w", err))
	}
	if resp.StatusCode >= 300 { // a redirect too, as none is followed
		if e := c.GateError(auth, resp, respBytes); e != nil {
			return e, nil
		}
		return parseError(resp, respBytes), nil
	}
	if method != http.MethodGet {
		WriteSent.Store(true)
	}
	if resp.StatusCode == 204 || len(respBytes) == 0 {
		return nil, nil
	}
	if out != nil {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return nil, fmt.Errorf("decode response: %w (body: %s)", err, string(respBytes))
		}
		// Keep the bytes so -o json can echo them; SetRaw hides credentials.
		if rc, ok := out.(RawCapturer); ok {
			rc.SetRaw(respBytes)
		}
	}
	return nil, nil
}

// transportError is a request that got no complete answer: UPSTREAM_TIMEOUT
// when the time ran out, NETWORK_ERROR otherwise, both exit 3. Returned as a
// plain error it read as a usage mistake, exit 1. Only a GET is retryable: any
// other request may have reached Plivo and been carried out before the
// connection failed.
func transportError(method, host string, err error) *clierr.Error {
	var refused *clierr.Error
	if errors.As(err, &refused) { // a transport that declines to send, such as a dry-run with no login
		return refused
	}
	var ne net.Error
	timedOut := errors.As(err, &ne) && ne.Timeout()
	if ue, ok := err.(*url.Error); ok {
		err = ue.Err // its method and URL repeat what the command already says
	}
	e := clierr.NetworkError(host, err)
	if timedOut {
		e.Code = clierr.CodeUpstreamTimeout
		e.Message = fmt.Sprintf("No answer from %s in time: %v", host, err)
		e.Hint = "On a slow network, pass a longer --timeout (in seconds; the default is 30)."
	}
	if e.Retryable = method == http.MethodGet; !e.Retryable {
		e.Message += ". The request may have gone through: check before sending it again"
	}
	return e
}
