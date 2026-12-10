package cmd

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/cliupgrade"
	"github.com/plivo/plivo-cli/internal/config"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/plivo/plivo-cli/internal/redact"
	"github.com/plivo/plivo-cli/internal/version"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
	"regexp"
)

var (
	profileFlag  string
	outputFormat string
	quietFlag    bool
	noColorFlag  bool
	logLevel     string
	yesFlag      bool
	dryRunFlag   bool
	// showSecretsFlag backs --show-secrets; see api.ShowSecrets.
	showSecretsFlag bool
	// explainFlag backs --explain. Registered locally (not persistent) by
	// registerExplainFlag, only on the commands that actually read it.
	explainFlag bool
	timeoutFlag time.Duration // --timeout; see secondsOrDuration
	adminServer string
	// allFlag backs --all. Registered locally (not persistent) by
	// registerAllFlag — see the removal note on that function for why this
	// is not a persistent flag.
	allFlag bool
)

var rootCmd = &cobra.Command{
	Use:   "plivo",
	Short: "Plivo CLI — manage messaging, voice, numbers, applications",
	Long: `plivo is a command-line interface for the Plivo REST API.

Credentials come from browser OAuth/PKCE login and resolve in order:
  1. --profile flag
  2. active profile in ~/.plivo/config.toml

Run "plivo login" if you have no profile yet.

Output is a table on a terminal and JSON otherwise. -o jsonl writes one JSON
record per line (a list's objects, or the one result), -o csv one row per
record, -o yaml the whole JSON envelope. --query filters that envelope with
JMESPath first, e.g. --query 'data.objects[].number'.`,
	SilenceUsage:  true,
	SilenceErrors: true,
	Version:       version.Value,
}

func Execute() {
	ran, cmdErr := execute(os.Args[1:])
	if cmdErr != nil {
		handleError(ran, cmdErr)
	}
	firstWord := firstCmdWord(os.Args[1:])
	// Server-driven upgrade nudge (from server warn response headers) wins
	// over the GitHub-cache nudge — when the server has spoken, we trust it
	// and skip the local check.
	if printUpgradeNudge() {
		return
	}
	// Success path only: print a quiet "newer version available" nudge if
	// the upgrade cache has seen a fresher release tag. No-op on errors
	// (don't drown a real failure under nudge noise), in scripts/CI (not a
	// TTY), or when invoked as `plivo upgrade …` itself.
	maybePrintUpdateHint(firstWord)
	// Auto-prompt for feedback once per PromptInterval (24h) on TTY
	// sessions only. Silent no-op for failed commands, scripts, CI,
	// metadata-only invocations (--help/--version/bare plivo),
	// skip-listed commands (feedback/login/logout/upgrade/completion/
	// help/version), and users who haven't yet hit the activity floor.
	if cmdErr == nil {
		maybePromptFeedback(firstWord, os.Args[1:])
	}
}

// commandPath flattens cmd.CommandPath() to a dotted form
// ("plivo voice calls list" → "voice.calls.list") and strips the "plivo"
// root. Lower-cased so analytics dimensions stay consistent.
func commandPath(cmd *cobra.Command) string {
	full := cmd.CommandPath()
	full = strings.TrimPrefix(full, rootCmd.Name())
	full = strings.TrimLeft(full, " ")
	return strings.ReplaceAll(full, " ", ".")
}

// printUpgradeNudge emits the server-driven upgrade-required nudge
// once per invocation. Returns true if it fired (caller skips the
// GitHub-cache nudge). TTY-gated + respects PLIVO_NO_UPDATE_CHECK.
func printUpgradeNudge() bool {
	if os.Getenv("PLIVO_NO_UPDATE_CHECK") != "" {
		return false
	}
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return false
	}
	pending, minVer := cliupgrade.Pending()
	if !pending {
		return false
	}
	if minVer != "" {
		fmt.Fprintf(os.Stderr, "> Your Plivo CLI is below the recommended minimum (%s). Run `plivo upgrade` to update.\n", minVer)
	} else {
		fmt.Fprintln(os.Stderr, "> Your Plivo CLI is out of date. Run `plivo upgrade` to update.")
	}
	return true
}

// firstCmdWord returns the first non-flag arg from argv (without the
// program name). Used to identify which subcommand the user invoked so
// `plivo upgrade` can skip its own nudge.
func firstCmdWord(args []string) string {
	for i, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if i > 0 && valueFlags[args[i-1]] {
			continue
		}
		return a
	}
	return ""
}

// Root returns the fully constructed root command. Used by tools/gendocs to
// render the command reference; it is not part of the runtime path.
func Root() *cobra.Command { return rootCmd }

// valueFlags are the global flags that consume the following token as their
// value. Used by firstCmdWord (powering the post-success update-hint) to
// skip over `--profile staging` so `staging` isn't mistaken for the
// invoked subcommand name.
var valueFlags = map[string]bool{
	"--profile": true, "--output": true, "-o": true,
	"--log-level": true, "--timeout": true, "--query": true,
}

func init() {
	// Single early hook: capture the cobra command path for analytics, and
	// reject unsupported --output values before any RunE fires. Defined here
	// (rather than inside Execute()) so tests that drive rootCmd.Execute()
	// directly see the same gate humans do.
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		api.CLICommand = commandPath(cmd)
		api.ShowSecrets = showSecretsFlag
		if err := configureOutput(cmd); err != nil {
			return err
		}
		return refuseBlankRequired(cmd)
	}
	// Set here, not in the literal: runRoot walks rootCmd itself.
	rootCmd.RunE = runRoot
	// A --query that fails after a write prints the result instead of an error.
	output.Committed = api.WriteSent.Load

	rootCmd.PersistentFlags().StringVar(&profileFlag, "profile", "", "named profile from ~/.plivo/config.toml")
	rootCmd.PersistentFlags().StringVarP(&outputFormat, "output", "o", "", "output format: table|json|jsonl|yaml|csv (default: table for TTY, json otherwise)")
	rootCmd.PersistentFlags().StringVar(&queryFlag, "query", "", "JMESPath filter on the JSON output, e.g. 'data.objects[].call_uuid' (implies -o json)")
	rootCmd.PersistentFlags().BoolVar(&schemaFlag, "schema", false, "describe the command (arguments, flags, output fields) instead of running it")
	rootCmd.Flags().BoolVar(&mapFlag, "map", false, "print every command with its arguments and flags")
	rootCmd.PersistentFlags().BoolVarP(&quietFlag, "quiet", "q", false, "suppress non-data output")
	rootCmd.PersistentFlags().BoolVar(&noColorFlag, "no-color", false, "disable colored output")
	rootCmd.PersistentFlags().StringVar(&logLevel, "log-level", "warn", "log level: debug|info|warn|error|none")
	rootCmd.PersistentFlags().BoolVarP(&yesFlag, "yes", "y", false, "skip confirmation prompts")
	rootCmd.PersistentFlags().BoolVar(&dryRunFlag, "dry-run", false, "preview requests and local changes without sending or writing anything")
	rootCmd.PersistentFlags().BoolVar(&showSecretsFlag, "show-secrets", false, "show auth tokens and passwords in API responses instead of [REDACTED]")
	timeoutFlag = 30 * time.Second
	rootCmd.PersistentFlags().Var(secondsOrDuration{&timeoutFlag}, "timeout", "request timeout: seconds, or a duration such as 90s or 2m")
	// Additional admin-only flags are registered in build-tag-gated files;
	// the backing var (adminServer) lives above and stays "" in the public
	// build.
	//
	// --explain is intentionally NOT here. It used to be persistent, so all
	// 172 commands silently accepted it whether or not they implemented it.
	// It's registered locally, per command, via registerExplainFlag — see
	// call sites in api.go, application.go, auth.go, call.go, message.go,
	// number.go, verify.go.
}

// refuseBlankRequired refuses a flag marked required that was given an empty
// or all-space value: cobra checks only that it is there, so an empty --dst
// built a request. Flags a command checks by hand keep their own messages.
func refuseBlankRequired(cmd *cobra.Command) (err error) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if err != nil || !f.Changed || len(f.Annotations[cobra.BashCompOneRequiredFlag]) == 0 || strings.TrimSpace(f.Value.String()) != "" {
			return
		}
		if with := f.Annotations[emptyWith]; len(with) > 0 && filled(cmd.Flags().Lookup(with[0])) {
			return
		}
		err = clierr.BadFlag(f.Name, "is required and can't be empty")
	})
	return err
}

// emptyWith lets a required flag be empty once the flag it names is filled.
const emptyWith = "plivo_empty_with"

// filled reports whether f was given a value that is not blank, or for a list
// flag, at least one.
func filled(f *pflag.Flag) bool {
	vals := []string{f.Value.String()}
	if list, ok := f.Value.(pflag.SliceValue); ok {
		vals = list.GetSlice()
	}
	return f.Changed && slices.ContainsFunc(vals, func(v string) bool { return strings.TrimSpace(v) != "" })
}

// secondsOrDuration is --timeout's value: a bare integer is seconds, the form
// the flag always took, and anything else a Go duration such as 90s or 2m.
// Zero or less is refused: the request client read it as its 30s default.
type secondsOrDuration struct{ *time.Duration }

func (d secondsOrDuration) Set(s string) error {
	if _, err := strconv.Atoi(s); err == nil {
		s += "s" // seconds, parsed as a duration so an overflow is refused
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return errors.New("want seconds, such as 30, or a duration, such as 90s or 2m")
	}
	if v <= 0 {
		return errors.New("must be more than 0")
	}
	*d.Duration = v
	return nil
}

func (secondsOrDuration) Type() string { return "duration" }

// registerExplainFlag adds a local (non-persistent) --explain flag to cmd.
// Call this only on commands whose RunE actually reads explainFlag —
// everything else should reject the flag rather than silently ignore it.
func registerExplainFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&explainFlag, "explain", false, "narrate in plain English before executing")
}

// registerAllFlag adds a local (non-persistent) --all flag to cmd. --all used
// to be persistent on rootCmd and silently did nothing on the commands that
// never read it. It is now registered by registerListFlags, on the lists whose
// fetch goes through fetchList's page walk.
func registerAllFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&allFlag, "all", false, fmt.Sprintf("fetch every page (stops after %d pages)", maxListPages))
}

// ignoredFlag keeps a flag the API never read, so scripts that pass it keep
// running: cobra hides it from help and --schema, and on use prints "Flag
// --<name> has been deprecated, <note>", where note says what to use instead.
// Nothing reads its value, so none is sent. bare is for a bool, passed
// without a value.
func ignoredFlag(cmd *cobra.Command, name string, bare bool, note string) {
	if bare {
		cmd.Flags().Bool(name, false, "")
	} else {
		cmd.Flags().String(name, "", "")
	}
	_ = cmd.Flags().MarkDeprecated(name, note)
}

// credSource records which source supplied the credentials ("env" or a profile
// name), so a rejected-credentials error can point at the right thing.
var credSource string

// credAuthID records the auth ID those credentials carried, so a rejected
// credential can be checked for the shape mistakes that look identical to a
// wrong password in the server's reply. Not a secret: the auth ID is the
// username half and already appears in every request URL.
var credAuthID string

// clientForTest is a package-level test hook, mirroring apiClientForTest in
// api.go. When non-nil every command gets this client, so tests can point a
// command at an httptest server without real credentials.
var clientForTest *api.Client

// getClient resolves credentials and returns a configured API client.
func getClient() (*api.Client, string, error) {
	if clientForTest != nil {
		return clientForTest, "test", nil
	}
	base, err := apiBaseURL()
	if err != nil {
		return nil, "", err
	}
	p, name, err := config.Resolve(profileFlag)
	if err != nil {
		if why, cause := dryRunStandIn(err); cause != nil {
			return dryRunClient(base, why, cause), "dry-run", nil
		}
		return nil, "", err
	}
	credSource = name
	credAuthID = p.AuthID
	c := api.New(p.AuthID, p.AuthToken, timeoutFlag)
	c.BaseURL = base
	if p.AuthToken == "" { // no key: the profile runs on the 30-day sign-in
		if err := runOnSession(c, p, name); err != nil {
			if why, cause := dryRunStandIn(err); cause != nil {
				credSource, credAuthID = "", "" // a preview names no profile and carries no real ID
				return dryRunClient(base, why, cause), "dry-run", nil
			}
			return nil, "", err
		}
	}
	c.AdminBaseURL = adminServer
	c.Email = p.Email
	c.Region = p.Region
	c.AomUUID = p.AomUUID
	c.TelemetryEnabled = config.TelemetryEnabled()
	c.DryRun = dryRunFlag
	if logLevel == "debug" {
		c.LogRequest = func(method, url string, body []byte) {
			fmt.Fprintf(os.Stderr, "[%s] %s\n", method, redact.URL(url))
			if len(body) > 0 {
				// Redacted: debug output lands in terminal recordings,
				// CI logs, support attachments and agent transcripts.
				fmt.Fprintf(os.Stderr, "  body: %s\n", string(redact.Body(body)))
			}
		}
	}
	return c, name, nil
}

// dryRunAuthID stands in for the auth ID in a --dry-run preview when nobody is
// logged in. A preview sends nothing, so it needs no credential. A plain word,
// not <auth_id>, so the URL path is not percent-encoded.
const dryRunAuthID = "YOUR_AUTH_ID"

// dryRunStandIn reports whether err, from resolving the login, is one a
// --dry-run can go on past with a placeholder auth ID: no login at all (and no
// --profile named, so a typo still fails), or a 30-day sign-in that ran out. It
// returns the note for stderr and the error a read would be refused with. A real
// call, a named profile that does not exist, and a sign-in the CLI will not send
// (wrong server) still fail.
func dryRunStandIn(err error) (why string, cause *clierr.Error) {
	var ce *clierr.Error
	if !dryRunFlag || !errors.As(err, &ce) {
		return "", nil
	}
	switch {
	case ce.Code == clierr.CodeAuthMissing && profileFlag == "":
		return "not logged in", ce
	case ce.Code == clierr.CodeAuthExpired:
		return "sign-in expired", ce
	}
	return "", nil
}

// noLoginTransport refuses every request with the error that stood in for the
// login. A --dry-run without one previews requests and sends none, but a few
// commands read first, even under --dry-run (readThrough, voice streams
// forward): they must stop with AUTH_MISSING or AUTH_EXPIRED, not send a
// request that carries a stand-in auth ID.
type noLoginTransport struct{ err *clierr.Error }

func (t noLoginTransport) RoundTrip(*http.Request) (*http.Response, error) {
	e := *t.err
	return nil, &e
}

// noLoginErr is why c holds no login (the client of a --dry-run without one), or
// nil for any other client.
func noLoginErr(c *api.Client) *clierr.Error {
	if t, ok := c.HTTP.Transport.(noLoginTransport); ok {
		e := *t.err
		return &e
	}
	return nil
}

// dryRunClient is the client of a --dry-run with no usable login: it holds no
// credential and, like every dry-run client, sends nothing.
func dryRunClient(base, why string, cause *clierr.Error) *api.Client {
	if !quietFlag {
		fmt.Fprintf(os.Stderr, "[dry-run] %s: %s stands in for your auth ID; nothing is read from your account\n", why, dryRunAuthID)
	}
	c := api.New(dryRunAuthID, "", timeoutFlag)
	c.BaseURL = base
	c.AdminBaseURL = adminServer
	c.DryRun = true
	c.HTTP = &http.Client{Transport: noLoginTransport{err: cause}}
	return c
}

// apiBaseURL is api.DefaultBaseURL, or PLIVO_API_URL when set, to point the CLI
// at a local capture server. The requests carry the account's credentials, so
// only an http or https URL on this machine is taken, and with no user, query
// or fragment, as the request path is appended to it. Anything else is refused,
// never ignored, and not echoed: it may hold a password.
func apiBaseURL() (string, error) {
	u := os.Getenv("PLIVO_API_URL")
	if u == "" {
		return api.DefaultBaseURL, nil
	}
	if p, err := url.Parse(u); err == nil && (p.Scheme == "http" || p.Scheme == "https") && onThisMachine(p) &&
		p.User == nil && !strings.ContainsAny(u, "?#") {
		return strings.TrimRight(u, "/"), nil
	}
	e := clierr.BadInput("PLIVO_API_URL must be an http or https URL on this machine, with no user, query or fragment")
	e.Hint = "Use host 127.0.0.1, [::1] or localhost with any port, e.g. http://127.0.0.1:18555/v1/cli/api, or unset it to reach the Plivo API."
	return "", e
}

// effectiveFormat returns the resolved output format for stdout.
func effectiveFormat() output.Format {
	return output.Resolve(outputFormat, os.Stdout)
}

// handleError is the single place every command error is rendered. It picks
// JSON (stable schema for AI/scripts when stdout is piped) vs plain (human
// terminal output), then exits with a category-stable exit code.
// credentialHint names the profile the rejected credentials came from, so the
// user is sent to the one the CLI actually read.
func credentialHint() string {
	if credSource == "" {
		return "No credentials resolved. Run `plivo login`."
	}
	return fmt.Sprintf("Profile %q was rejected. Run `plivo login --name %s` to re-authenticate it.", credSource, credSource)
}

// nonCredentialAuthHint returns a hint for a 401 that is NOT about the
// credential, or "" to fall back to credentialHint.
//
// Some 401s mean the account could not be resolved server-side rather than
// that the credential was wrong. Telling the user to re-run `plivo login`
// there sends them in a circle: the credential is fine and logging in again
// changes nothing.
func nonCredentialAuthHint(msg string) string {
	if strings.Contains(strings.ToLower(msg), "region resolution") {
		return "Not a credential problem: the account's region could not be resolved server-side. " +
			"Re-running `plivo login` will not change this — quote the request id above to support."
	}
	return ""
}

// authIDShape is the format of a Plivo auth ID: MA (account) or SA
// (subaccount) followed by 18 uppercase alphanumerics. Same shape the
// feedback sanitiser already redacts on.
var authIDShape = regexp.MustCompile(`^[MS]A[A-Z0-9]{18}$`)

// allSameChar reports whether s is one character repeated, which is the shape
// of the MAXXXXXXXXXXXXXXXXXX placeholders documentation uses. Written out
// rather than as a regex because Go's RE2 has no backreferences.
func allSameChar(s string) bool {
	if s == "" {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			return false
		}
	}
	return true
}

// malformedAuthIDHint returns a hint when a rejected auth ID is visibly the
// wrong shape, or "" when it looks real and the password is simply wrong.
//
// The server answers every one of these with the same "invalid credentials",
// so a typo, a truncated paste and a genuinely wrong token are indistinguishable
// to the user. Prod logs for the CLI's first fortnight show every auth failure
// was a shape problem, not a wrong secret: a lowercased auth ID, and two
// placeholder IDs copied out of documentation.
//
// Hint only. This runs after the server has already rejected the credential,
// so it can never block a valid one that simply looks unusual.
func malformedAuthIDHint(authID string) string {
	if authID == "" {
		return ""
	}
	if !authIDShape.MatchString(authID) {
		if authIDShape.MatchString(strings.ToUpper(authID)) {
			return "Auth IDs are uppercase; this one is not. Try " + strings.ToUpper(authID) + "."
		}
		if n := len(authID); n != 20 {
			return fmt.Sprintf("That auth ID is %d characters; Plivo auth IDs are 20 (MA followed by 18). "+
				"Check for a truncated or partly-pasted value.", n)
		}
		return "That auth ID is not in Plivo's format (MA followed by 18 uppercase letters or digits)."
	}
	// Right shape, but the well-known documentation fillers.
	body := authID[2:]
	if allSameChar(body) || strings.HasPrefix("ABCDEFGHIJKLMNOPQRSTUVWXYZ", body) {
		return "That looks like a placeholder auth ID from documentation rather than a real one. " +
			"Copy yours from the Plivo console, or run `plivo login`."
	}
	return ""
}

func handleError(ran *cobra.Command, err error) {
	os.Exit(reportError(ran, err))
}

// reportError renders err, records it for `feedback --bug` and returns the
// exit code, which handleError exits with. ran is the command that failed, or
// the one the arguments reached.
func reportError(ran *cobra.Command, err error) int {
	f := output.Resolve(outputFormat, os.Stderr)

	// Convert any error into a *clierr.Error so we render a structured
	// envelope no matter what the source was. A --query that failed while
	// running is still a flag error.
	err = queryFlagError(err)
	apiErr, ok := err.(*api.APIError)
	if !ok {
		apiErr = clierr.Wrap(err)
	}
	if apiErr.Code == clierr.CodeAuthInvalid {
		switch {
		case nonCredentialAuthHint(apiErr.Message) != "":
			apiErr.Hint = nonCredentialAuthHint(apiErr.Message)
		case malformedAuthIDHint(credAuthID) != "":
			apiErr.Hint = malformedAuthIDHint(credAuthID)
		default:
			apiErr.Hint = credentialHint()
		}
	}

	if f == output.FormatJSON {
		output.JSONError(os.Stderr,
			string(apiErr.Code),
			apiErr.Message,
			apiErr.Hint,
			apiErr.RequestID,
			apiErr.DocsURL,
			apiErr.Retryable,
			apiErr.StatusCode,
			apiErr.Context,
		)
	} else {
		// Context is JSON-only. A diagnose result that could not be built keeps
		// the assistant's prose there, the only copy of the analysis.
		if answer, _ := apiErr.Context["answer"].(string); answer != "" {
			fmt.Fprintf(os.Stderr, "%s\n\n", output.SafeText(strings.TrimSpace(answer)))
		}
		output.PlainError(os.Stderr,
			string(apiErr.Code),
			apiErr.Message,
			apiErr.Hint,
			apiErr.RequestID,
			apiErr.DocsURL,
			apiErr.Retryable,
			apiErr.StatusCode,
		)
	}
	code := exitCodeForAPI(apiErr)
	// After the output, and best effort: it never changes either.
	recordLastError(ran, apiErr, code)
	return code
}
