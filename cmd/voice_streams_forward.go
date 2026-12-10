package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/plivo/plivo-cli/internal/api"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/config"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/plivo/plivo-cli/internal/tunnel"
	"github.com/plivo/plivo-cli/internal/wsproxy"

	"github.com/coder/websocket"
	"github.com/spf13/cobra"

	"github.com/plivo/plivo-cli/internal/plivosig"
)

var (
	streamsFwdNumber        string
	streamsFwdAppID         string
	streamsFwdTo            string
	streamsFwdYes           bool
	streamsFwdKeep          bool
	streamsFwdCodec         string
	streamsFwdRate          int
	streamsFwdBidirectional bool
	streamsFwdPrintPayload  bool
	streamsFwdSkipSignature bool
	streamsFwdTunnel        string

	// streamsFwdClientForTest is a package-level test hook, mirroring
	// apiClientForTest in cmd/api.go — lets tests inject a client pointed at
	// an httptest server instead of going through getClient().
	streamsFwdClientForTest *api.Client

	// startTunnel is swapped in tests so the teardown path runs without a
	// real tunnel.
	startTunnel = tunnel.Start
)

var voiceStreamsForwardCmd = &cobra.Command{
	Use:   "forward",
	Short: "Redirect an app's answer_url to a local tunnel so calls stream into your local handler",
	Long: `One-command local-dev experience for voice streaming.

Saves the app's current answer_url, starts a tunnel + a local
HTTP/WebSocket server, points the app at the tunnel, and forwards
incoming call audio to your local WebSocket handler. Restores the
original answer_url on Ctrl+C, or when the tunnel stops (then exits 3).
The original is saved in ~/.plivo first, so after a killed run the next
one restores it and, on macOS and Linux, stops the tunnel it left running;
a second forward on the app is refused while one runs.
A localhost.run or trycloudflare.com answer_url is never taken as the
original. An ngrok one is, with a warning: ngrok also gives fixed domains.

No setup required: defaults to localhost.run over ssh, which needs no
install and no account. Uses ngrok instead when it is already on PATH
(or at ~/.plivo/bin/ngrok), and localhost.run when ngrok can't start.
Force either with --tunnel.

Nothing is purchased, created, or deleted — the only mutation is one
field on one app, restored on exit.

Requests on the tunnel are checked against Plivo's signature, which needs the
account key. A profile on the 30-day sign-in (from ` + "`plivo login`" + `) holds no key, so
forward refuses it with RAW_KEY_REQUIRED, before sending anything. A profile
that still holds a key from an earlier login works as before.
--insecure-skip-signature skips the check: pass it only if you accept that
anyone with the tunnel URL can drive your handler.`,
	Example: `  plivo voice streams forward \
    --number +14155550142 \
    --app abc-uuid-def-456 \
    --to ws://localhost:7860/ws

  # Don't restore answer_url on exit (advanced):
  plivo voice streams forward --number +14155550142 --app abc --to ws://localhost:7860/ws --keep`,
	Args: cobra.NoArgs,
	RunE: runVoiceStreamsForward,
}

// streamsFwdResult is the -o json summary for `plivo voice streams
// forward` — one final object instead of the run's progress narration.
type streamsFwdResult struct {
	AppID          string `json:"app_id"`
	TunnelURL      string `json:"tunnel_url"`
	Restored       bool   `json:"restored"`
	EventsObserved int64  `json:"events_observed"`
}

func init() {
	voiceStreamsForwardCmd.Flags().StringVar(&streamsFwdNumber, "number", "", "E.164 number attached to --app (required)")
	voiceStreamsForwardCmd.Flags().StringVar(&streamsFwdAppID, "app", "", "Plivo Application UUID whose answer_url will be temporarily redirected (required)")
	voiceStreamsForwardCmd.Flags().StringVar(&streamsFwdTo, "to", "", "local WebSocket URL to forward call audio to, e.g. ws://localhost:7860/ws (required)")
	voiceStreamsForwardCmd.Flags().BoolVarP(&streamsFwdYes, "yes", "y", false, "skip the confirmation prompt")
	voiceStreamsForwardCmd.Flags().BoolVar(&streamsFwdKeep, "keep", false, "do NOT restore the original answer_url on exit (advanced)")
	voiceStreamsForwardCmd.Flags().StringVar(&streamsFwdCodec, "codec", "mulaw", "audio codec advertised to Plivo: mulaw | l16")
	voiceStreamsForwardCmd.Flags().IntVar(&streamsFwdRate, "rate", 8000, "sample rate in Hz (mulaw: 8000; l16: 8000 or 16000)")
	voiceStreamsForwardCmd.Flags().BoolVar(&streamsFwdBidirectional, "bidirectional", true, "allow bot to send audio back to the caller")
	voiceStreamsForwardCmd.Flags().BoolVar(&streamsFwdPrintPayload, "print-payload", false, "dump full webhook bodies to terminal (verbose)")
	voiceStreamsForwardCmd.Flags().BoolVar(&streamsFwdSkipSignature, "insecure-skip-signature", false,
		"accept unsigned requests on the tunnel (anyone with the URL can drive your handler)")
	voiceStreamsForwardCmd.Flags().StringVar(&streamsFwdTunnel, "tunnel", "auto", "tunnel provider: auto | ngrok | localhost.run")
	_ = voiceStreamsForwardCmd.MarkFlagRequired("number")
	_ = voiceStreamsForwardCmd.MarkFlagRequired("app")
	_ = voiceStreamsForwardCmd.MarkFlagRequired("to")

	voiceStreamsCmd.AddCommand(voiceStreamsForwardCmd)
}

func runVoiceStreamsForward(cmd *cobra.Command, _ []string) error {
	if !strings.HasPrefix(streamsFwdTo, "ws://") && !strings.HasPrefix(streamsFwdTo, "wss://") {
		return clierr.BadFlag("to", "must be a WebSocket URL (ws:// or wss://)")
	}
	if err := wsproxy.ValidateCodecRate(streamsFwdCodec, streamsFwdRate); err != nil {
		return clierr.BadFlag("codec", err.Error())
	}

	out := cmd.OutOrStdout()
	jsonOut := effectiveFormat() == output.FormatJSON
	client := streamsFwdClientForTest
	if client == nil {
		c, _, err := getClient()
		if err != nil {
			return err
		}
		client = c
	}
	if isNoLoginClient(client) { // the preview below reads the app, which needs a login
		return clierr.AuthMissing()
	}
	// The tunnel verifies Plivo's signature with the account key, which a profile
	// on the 30-day sign-in does not hold. Refused before anything is sent or saved.
	if client.AuthToken == "" && !streamsFwdSkipSignature {
		return &clierr.Error{
			Code:    clierr.CodeRawKeyRequired,
			Message: "this profile holds no account key, so the tunnel cannot verify Plivo's signature on the requests it forwards",
			Hint: "Nothing was sent or changed. --insecure-skip-signature forwards them without the check, so anyone with the tunnel URL can drive your handler: " +
				"never pass it without asking the human first. A profile that holds a key from an earlier login verifies signatures.",
		}
	}

	// --- Read current app + save the answer_url ---
	// Always a real read, even under --dry-run: client.DryRun would otherwise
	// short-circuit this GET too, leaving the preview below blank.
	wasDryRun := client.DryRun
	client.DryRun = false
	var app api.Application
	apiErr, err := client.Do("GET", client.AccountURL("Application", streamsFwdAppID), nil, nil, &app)
	client.DryRun = wasDryRun
	if err != nil {
		return err
	}
	if apiErr != nil {
		return apiErr
	}

	// --- The answer URL to restore on exit ---
	// A forward saves its state before it points the app at its tunnel, so
	// while the app is still on that tunnel the state is the original: from a
	// killed run, or a live one, which is refused. Without such a state, a
	// throwaway tunnel URL is never restored to; an ngrok one may be a fixed
	// domain, so it is.
	statePath, err := forwardStatePath(streamsFwdAppID)
	if err != nil {
		return clierr.Wrap(err)
	}
	original := &forwardState{AnswerURL: app.AnswerURL, AnswerMethod: app.AnswerMethod}
	manualRestore := restoreCommand(streamsFwdAppID, "<url>", "")
	onTunnel, throwaway := tunnel.IsTunnelURL(app.AnswerURL)
	saved := readForwardState(statePath)
	switch {
	case saved != nil && saved.TunnelAnswerURL == app.AnswerURL:
		if processAlive(saved.PID) {
			return &clierr.Error{
				Code:    clierr.CodeResourceConflict,
				Message: fmt.Sprintf("another forward (pid %d) is running on app %s", saved.PID, streamsFwdAppID),
				Hint:    "Stop that one first: Ctrl+C in its terminal restores the app.",
			}
		}
		original = saved
		fmt.Fprintf(os.Stderr, "⚠ An earlier forward left this app on its stopped tunnel; %s is restored on exit.\n", saved.AnswerURL)
	case throwaway:
		original = nil
		fmt.Fprintf(os.Stderr, "⚠ answer_url %s is a tunnel URL, so it is not restored on exit. Set the app's own after: %s\n",
			app.AnswerURL, manualRestore)
	case onTunnel:
		fmt.Fprintf(os.Stderr, "⚠ answer_url %s is an ngrok URL. It is restored on exit, but if a killed run left it there, set the app's own after: %s\n",
			app.AnswerURL, manualRestore)
	}
	if original != nil {
		manualRestore = restoreCommand(streamsFwdAppID, original.AnswerURL, original.AnswerMethod)
	}

	if dryRunFlag {
		if jsonOut {
			return output.JSONSuccess(os.Stdout, map[string]any{
				"dry_run":         true,
				"app_id":          streamsFwdAppID,
				"from_answer_url": app.AnswerURL,
				"to":              streamsFwdTo,
			}, nil)
		}
		fmt.Fprintf(out, "[dry-run] Would redirect app %q (%s) answer_url:\n", app.AppName, streamsFwdAppID)
		fmt.Fprintf(out, "  from: %s\n", app.AnswerURL)
		fmt.Fprintf(out, "  to:   https://<ngrok-tunnel>/answer (via local server)\n")
		fmt.Fprintf(out, "  Tunnel would forward call audio to: %s\n", streamsFwdTo)
		return nil
	}

	// --- Confirm (unless --yes) ---
	if !streamsFwdYes {
		fmt.Fprintf(out, "⚠  About to modify app %q (%s):\n", app.AppName, streamsFwdAppID)
		fmt.Fprintf(out, "   - answer_url: %s\n     → https://<ngrok-tunnel>/answer (your local handler)\n", app.AnswerURL)
		fmt.Fprintf(out, "   - %s\n", numbersAffectedWarning(client, streamsFwdAppID))
		restoreNote := "Restored on Ctrl+C (use --keep to skip restore)"
		if original == nil {
			restoreNote = "Not restored on exit: there is no original to restore"
		}
		fmt.Fprintf(out, "   - %s\n\n", restoreNote)
		if !confirmInteractive(out, "Continue? [y/N] ") {
			return clierr.BadInput("aborted by user")
		}
	}

	// A forward killed before its teardown leaves its tunnel process running.
	if saved != nil && !processAlive(saved.PID) && tunnel.StopLeftover(saved.TunnelPID, saved.TunnelArgs) {
		fmt.Fprintf(os.Stderr, "Stopped the tunnel an earlier forward left running (pid %d).\n", saved.TunnelPID)
	}

	// --- Bind local server on random port ---
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return clierr.Wrap(fmt.Errorf("bind local port: %w", err))
	}
	localPort := listener.Addr().(*net.TCPAddr).Port
	if !jsonOut {
		fmt.Fprintf(out, "⠋ Local server on :%d\n", localPort)
	}

	// Cancel context drives a clean teardown end-to-end. Closing the terminal
	// restores too, unless SIGHUP is ignored (nohup), which keeps it running.
	stopSignals := []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		stopSignals = append(stopSignals, syscall.SIGHUP)
	}
	ctx, cancel := signal.NotifyContext(cmd.Context(), stopSignals...)
	defer cancel()

	// --- Start the tunnel ---
	if !jsonOut {
		fmt.Fprintf(out, "⠋ Starting tunnel via %s...\n", tunnel.Describe(streamsFwdTunnel))
	}
	tn, err := startTunnel(ctx, localPort, streamsFwdTunnel)
	if err != nil {
		listener.Close()
		return clierr.Wrap(err)
	}
	defer tn.Close()
	if !jsonOut {
		fmt.Fprintf(out, "⠋ Tunnel: %s → :%d\n", tn.PublicURL, localPort)
	}

	// --- PATCH app's answer_url to the tunnel ---
	// Saved first, so a run that dies before restoring leaves it for the next.
	tunnelAnswerURL := tn.PublicURL + "/answer"
	if original != nil {
		state := *original
		state.TunnelAnswerURL, state.PID = tunnelAnswerURL, os.Getpid()
		state.TunnelPID, state.TunnelArgs = tn.PID, tn.Args
		if err := writeForwardState(statePath, state); err != nil {
			listener.Close()
			return clierr.Wrap(fmt.Errorf("save the app's answer URL before changing it: %w", err))
		}
	}
	patchBody := map[string]interface{}{
		"answer_url":    tunnelAnswerURL,
		"answer_method": "POST",
	}
	if apiErr, err := client.Do("POST", client.AccountURL("Application", streamsFwdAppID), patchBody, nil, nil); err != nil {
		listener.Close()
		return err
	} else if apiErr != nil {
		listener.Close()
		return apiErr
	}
	if !jsonOut {
		fmt.Fprintf(out, "⠋ App answer_url updated → %s\n\n", tunnelAnswerURL)
		fmt.Fprintf(out, "✓ Ready. Dial %s — events stream below.\n\n", streamsFwdNumber)
	}

	// --- Start serving (HTTP for answer webhook, /ws for streaming) ---
	var events atomic.Int64
	wsTunnelURL := strings.Replace(tn.PublicURL, "https://", "wss://", 1) + "/ws"
	auth := newStreamAuth(client.AuthToken, tn.PublicURL, streamsFwdSkipSignature)
	if streamsFwdSkipSignature && !jsonOut {
		fmt.Fprintln(out, "⚠ --insecure-skip-signature: anyone with this tunnel URL can drive your handler.")
	}
	srv := buildLocalStreamServer(out, wsTunnelURL, streamsFwdTo, streamsFwdBidirectional, streamsFwdCodec, streamsFwdRate, streamsFwdPrintPayload, jsonOut, &events, auth)
	srvErrCh := make(chan error, 1)
	go func() {
		err := srv.Serve(listener)
		if err != nil && err != http.ErrServerClosed {
			srvErrCh <- err
		}
		close(srvErrCh)
	}()

	// --- Wait for SIGINT, a fatal server error or the tunnel stopping ---
	var tunnelErr *clierr.Error
	select {
	case <-ctx.Done():
	case err := <-srvErrCh:
		if !jsonOut {
			fmt.Fprintf(out, "\nlocal server error: %v\n", err)
		}
	case <-tn.Done:
		// Ctrl-C reaches the tunnel process too: give that signal a moment to
		// land here before calling the tunnel dead.
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			tunnelErr = tunnelStopped(tn.Err())
		}
	}
	if !jsonOut {
		switch {
		case tunnelErr != nil:
			fmt.Fprintf(out, "\n✗ %s. Tearing down...\n", tunnelErr.Message)
		case ctx.Err() != nil:
			fmt.Fprintf(out, "\n^C — tearing down...\n")
		}
	}

	// --- Teardown: stop server, restore answer_url, kill ngrok ---
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = srv.Shutdown(shutdownCtx)
	shutdownCancel()

	restored := false
	switch {
	case streamsFwdKeep:
		if !jsonOut {
			fmt.Fprintf(out, "  --keep set; answer_url left at %s\n", tunnelAnswerURL)
			fmt.Fprintf(out, "  Manual restore: %s\n", manualRestore)
		}
	case original == nil:
		if !jsonOut {
			fmt.Fprintf(out, "  No original answer_url to restore; set it: %s\n", manualRestore)
		}
	default:
		if !jsonOut {
			fmt.Fprintf(out, "  Restoring answer_url on %q...", app.AppName)
		}
		if err := restoreAnswerURL(client, streamsFwdAppID, original.AnswerURL, original.AnswerMethod); err != nil {
			if !jsonOut {
				fmt.Fprintln(out, " ✗ failed.")
			}
			return err
		}
		_ = os.Remove(statePath)
		restored = true
		if !jsonOut {
			fmt.Fprintln(out, " done.")
		}
	}

	if tunnelErr != nil {
		tunnelErr.Context = map[string]any{"restored": restored}
		return tunnelErr
	}
	if jsonOut {
		return output.JSONSuccess(os.Stdout, streamsFwdResult{
			AppID:          streamsFwdAppID,
			TunnelURL:      tn.PublicURL,
			Restored:       restored,
			EventsObserved: events.Load(),
		}, nil)
	}
	fmt.Fprintf(out, "✓ All cleaned up.\n")
	return nil
}

// tunnelStopped is the error for a tunnel process that exited on its own: its
// URL is gone, so calls to the app could not reach the handler.
func tunnelStopped(reason error) *clierr.Error {
	msg := "the tunnel stopped"
	if reason != nil {
		msg += " (" + reason.Error() + ")"
	}
	return &clierr.Error{
		Code:      clierr.CodeNetworkError,
		Message:   msg,
		Hint:      "Run the command again to open a new tunnel.",
		Retryable: true,
	}
}

// restoreAnswerURL puts the app's original answer URL and method back. If it
// fails, every number on the app still points at the stopped tunnel, so the
// error carries the command that restores it by hand.
func restoreAnswerURL(client *api.Client, appID, answerURL, method string) error {
	target := client.AccountURL("Application", appID)
	body := map[string]interface{}{"answer_url": answerURL, "answer_method": method}
	apiErr, err := client.Do("POST", target, body, nil, nil)
	if err != nil {
		apiErr = clierr.Wrap(err) // already the client's own error when the POST got no answer
	}
	if apiErr == nil {
		return nil
	}
	apiErr.Message = "Could not restore the app's answer URL: " + apiErr.Message
	apiErr.Hint = "Every number on the app still points at the stopped tunnel. Restore it: " +
		restoreCommand(appID, answerURL, method)
	return apiErr
}

// forwardState is the app's own answer URL and method, saved with the tunnel
// URL and pid of the run before it points the app at that tunnel, and removed
// once they are restored. A run killed in between leaves it, so the next run
// restores them, not the dead tunnel, and stops that tunnel's process.
type forwardState struct {
	AnswerURL       string   `json:"answer_url"`
	AnswerMethod    string   `json:"answer_method"`
	TunnelAnswerURL string   `json:"tunnel_answer_url"` // what that run pointed the app at
	PID             int      `json:"pid"`               // that run's process
	TunnelPID       int      `json:"tunnel_pid,omitempty"`
	TunnelArgs      []string `json:"tunnel_args,omitempty"` // its command line, checked before it is stopped
}

// forwardStatePath is the app's state file in the CLI's config directory.
func forwardStatePath(appID string) (string, error) {
	p, err := config.Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "streams-forward", url.PathEscape(appID)+".json"), nil
}

// readForwardState returns the saved state, or nil when there is none.
func readForwardState(path string) *forwardState {
	var s forwardState
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &s) != nil || s.TunnelAnswerURL == "" {
		return nil
	}
	return &s
}

// processAlive reports whether pid is a running process other than this one.
func processAlive(pid int) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	defer func() { _ = p.Release() }()
	if runtime.GOOS == "windows" {
		return true // FindProcess could open it, so it is still there
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// writeForwardState saves s where only the user can read it: an answer URL
// can carry credentials.
func writeForwardState(path string, s forwardState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// restoreCommand is the CLI command that sets the app's answer URL and method
// back by hand.
func restoreCommand(appID, answerURL, method string) string {
	c := fmt.Sprintf("plivo account applications update %s --answer-url %s", appID, answerURL)
	if method != "" {
		c += " --answer-method " + method
	}
	return c
}

// streamAuth validates Plivo's V3 signature on the tunnel-exposed handlers.
//
// SA-01: /answer and /ws were reachable by anyone who learned the tunnel URL.
// Neither checked a signature, and after any successful WebSocket upgrade the
// CLI dialled --to and forwarded frames both ways, so an unauthenticated caller
// could drive the configured local handler and read its replies. Origin
// checking does not help: a non-browser caller simply omits Origin.
//
// The URL matters. The request arrives through the tunnel, so r.Host is the
// local listener, not the address Plivo signed. Verification therefore uses the
// public tunnel URL the application's answer_url was set to.
type streamAuth struct {
	authToken   string
	answerURL   string // public https URL Plivo POSTs the answer webhook to
	wsURL       string // wss:// stream URL from the XML, which Plivo signs
	legacyWSURL string // http:// form Plivo signed the stream upgrade over before then
	skip        bool   // --insecure-skip-signature
}

// newStreamAuth derives the signed URLs from the tunnel's public https URL.
// Plivo signs the stream upgrade over the <Stream> URL as
// written, wss://<tunnel>/ws. Before that it signed http://<tunnel>/ws (seen
// on live calls), so both are accepted during the transition. legacyWSURL can be
// removed once the transition is over.
func newStreamAuth(authToken, tunnelURL string, skip bool) *streamAuth {
	return &streamAuth{
		authToken:   authToken,
		answerURL:   tunnelURL + "/answer",
		wsURL:       strings.Replace(tunnelURL, "https://", "wss://", 1) + "/ws",
		legacyWSURL: strings.Replace(tunnelURL, "https://", "http://", 1) + "/ws",
		skip:        skip,
	}
}

// ok reports whether r carries a valid signature for publicURL.
func (a *streamAuth) ok(r *http.Request, publicURL string) bool {
	if a.skip {
		return true
	}
	sig := r.Header.Get(plivosig.HeaderSignature)
	if sig == "" {
		sig = r.Header.Get(plivosig.HeaderSignatureMA)
	}
	nonce := r.Header.Get(plivosig.HeaderNonce)

	params := map[string]string{}
	if r.Method == http.MethodPost {
		// ParseForm consumes the body; these handlers do not read it again.
		if err := r.ParseForm(); err == nil {
			for k, v := range r.PostForm {
				if len(v) > 0 {
					params[k] = v[0]
				}
			}
		}
	}
	return plivosig.Validate(a.authToken, publicURL, r.Method, nonce, sig, params)
}

// reject writes the 403 and records the event.
func (a *streamAuth) reject(w http.ResponseWriter, out io.Writer, jsonOut bool, events *atomic.Int64, route string) {
	events.Add(1)
	if !jsonOut {
		fmt.Fprintf(out, "[%s] %s ✗ rejected: bad or missing Plivo signature\n",
			time.Now().Format("15:04:05"), route)
	}
	http.Error(w, "forbidden: invalid Plivo signature", http.StatusForbidden)
}

// buildLocalStreamServer returns an http.Server handling two routes:
//
//	POST /answer  → returns PlivoXML with <Stream url="wssTunnel"/>
//	GET  /ws      → upgrades to WebSocket and bridges Plivo ↔ customer's --to
//
// Lifecycle events on the answer webhook + WS connect/disconnect are
// printed to out, unless jsonOut suppresses them for a clean summary at
// the end of the run; events is incremented on each one regardless so the
// summary can still report an events_observed count.
func buildLocalStreamServer(out io.Writer, wssTunnelURL, customerWS string, bidir bool, codec string, rate int, printPayload, jsonOut bool, events *atomic.Int64, auth *streamAuth) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/answer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !auth.ok(r, auth.answerURL) {
			auth.reject(w, out, jsonOut, events, "/answer")
			return
		}
		events.Add(1)
		if !jsonOut {
			fmt.Fprintf(out, "[%s] answer webhook from %s\n", time.Now().Format("15:04:05"), r.RemoteAddr)
			if printPayload {
				body := make([]byte, 4096)
				n, _ := r.Body.Read(body)
				fmt.Fprintf(out, "  body (%d bytes): %s\n", n, string(body[:n]))
			}
		}
		w.Header().Set("Content-Type", "application/xml; charset=UTF-8")
		bidiAttr := ""
		if bidir {
			bidiAttr = ` bidirectional="true"`
		}
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<Response>
  <Stream%s keepCallAlive="true" contentType="%s">%s</Stream>
</Response>`, bidiAttr, wsproxy.ContentType(codec, rate), wssTunnelURL)
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		// Before the upgrade: once accepted, this bridges straight through to
		// --to in both directions.
		if !auth.ok(r, auth.wsURL) && !auth.ok(r, auth.legacyWSURL) {
			auth.reject(w, out, jsonOut, events, "/ws")
			return
		}
		events.Add(1)
		if !jsonOut {
			fmt.Fprintf(out, "[%s] StreamConnect ← Plivo\n", time.Now().Format("15:04:05"))
		}
		plivoConn, err := websocket.Accept(w, r, nil)
		if err != nil {
			events.Add(1)
			if !jsonOut {
				fmt.Fprintf(out, "  WS accept failed: %v\n", err)
			}
			return
		}
		defer plivoConn.Close(websocket.StatusNormalClosure, "")

		dialCtx, dialCancel := context.WithTimeout(r.Context(), 10*time.Second)
		customerConn, _, err := websocket.Dial(dialCtx, customerWS, nil)
		dialCancel()
		if err != nil {
			events.Add(1)
			if !jsonOut {
				fmt.Fprintf(out, "  dial customer WS %s failed: %v\n", customerWS, err)
			}
			plivoConn.Close(websocket.StatusInternalError, "customer endpoint unreachable")
			return
		}
		defer customerConn.Close(websocket.StatusNormalClosure, "")
		events.Add(1)
		if !jsonOut {
			fmt.Fprintf(out, "[%s] StreamForwarding plivo ↔ %s (bidi=%v)\n", time.Now().Format("15:04:05"), customerWS, bidir)
		}

		bridgeStart := time.Now()
		_ = wsproxy.Bridge(r.Context(), plivoConn, customerConn)
		events.Add(1)
		if !jsonOut {
			fmt.Fprintf(out, "[%s] StreamDisconnect (after %s)\n", time.Now().Format("15:04:05"), time.Since(bridgeStart).Round(time.Millisecond))
		}
	})

	return &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
}

// confirmInteractive prints prompt to out and reads y/n from stdin.
// Defaults to no on any other input or read error.
func confirmInteractive(out io.Writer, prompt string) bool {
	fmt.Fprint(out, prompt)
	var answer string
	if _, err := fmt.Fscan(os.Stdin, &answer); err != nil {
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

// numbersAffectedWarning reports how many phone numbers are attached to
// appID — every one of them starts routing through the tunnel, not just
// --number, since the redirect is on the app's answer_url. A failure to
// fetch the count degrades to a generic warning instead of blocking the
// command.
func numbersAffectedWarning(client *api.Client, appID string) string {
	q := url.Values{"application": {appID}, "limit": {"1"}}
	var resp api.NumberList
	apiErr, err := client.Do("GET", client.AccountURL("Number"), nil, q, &resp)
	if err != nil || apiErr != nil {
		return "could not determine how many phone numbers are attached to this app — ALL of them will forward through the tunnel while it runs"
	}
	n := resp.Meta.TotalCount
	noun := "phone numbers"
	if n == 1 {
		noun = "phone number"
	}
	return fmt.Sprintf("%d %s attached to this app will forward through the tunnel", n, noun)
}
