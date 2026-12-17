package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/plivo/plivo-cli/internal/plivosig"
)

// streamServer is a WebSocket endpoint for `streams test`. It records the
// event of every frame the CLI sends and the status the CLI closed with, and
// answers each media frame with reply(payload) when reply is set; with a nil
// reply it is a silent sink.
type streamServer struct {
	*httptest.Server
	mu     sync.Mutex
	events []string
	callID string // from the start frame
	status websocket.StatusCode
	done   chan struct{}
}

func newStreamServer(t *testing.T, reply func(payload string) string) *streamServer {
	t.Helper()
	s := &streamServer{done: make(chan struct{})}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer close(s.done)
		defer c.CloseNow()
		for {
			_, data, err := c.Read(r.Context())
			if err != nil {
				s.mu.Lock()
				s.status = websocket.CloseStatus(err)
				s.mu.Unlock()
				return
			}
			var ev struct {
				Event string `json:"event"`
				Start struct {
					CallID string `json:"callId"`
				} `json:"start"`
				Media struct {
					Payload string `json:"payload"`
				} `json:"media"`
			}
			_ = json.Unmarshal(data, &ev)
			s.mu.Lock()
			s.events = append(s.events, ev.Event)
			if ev.Event == "start" {
				s.callID = ev.Start.CallID
			}
			s.mu.Unlock()
			if reply != nil && ev.Event == "media" {
				if c.Write(r.Context(), websocket.MessageText, []byte(reply(ev.Media.Payload))) != nil {
					return
				}
			}
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *streamServer) wsURL() string { return "ws" + strings.TrimPrefix(s.URL, "http") }

// seen waits for the CLI to hang up, then returns the events it sent and the
// status it closed with.
func (s *streamServer) seen(t *testing.T) ([]string, websocket.StatusCode) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the CLI never closed the WebSocket")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.events, s.status
}

// assertStopThenClose checks the endpoint got a stop frame last and then a
// normal close, rather than a dropped connection.
func (s *streamServer) assertStopThenClose(t *testing.T) {
	t.Helper()
	events, status := s.seen(t)
	if len(events) == 0 || events[len(events)-1] != "stop" || status != websocket.StatusNormalClosure {
		last := ""
		if len(events) > 0 {
			last = events[len(events)-1]
		}
		t.Errorf("endpoint saw %d frames ending with %q, then close status %v; want stop, then a normal close",
			len(events), last, status)
	}
}

// echoPlayAudio answers like the audio-streaming skill's echo bot: the
// caller's audio straight back as playAudio.
func echoPlayAudio(payload string) string {
	return `{"event":"playAudio","media":{"contentType":"audio/x-mulaw","sampleRate":8000,"payload":"` + payload + `"}}`
}

// streamsTestJSON runs `voice streams test --duration 1 -o json` with args
// and decodes the summary on stdout, which is printed even when the command
// then fails.
func streamsTestJSON(t *testing.T, args ...string) (streamsTestResult, string, error) {
	t.Helper()
	err, stdout, _ := execCmd(t, append([]string{"voice", "streams", "test", "--duration", "1", "-o", "json"}, args...)...)
	var env struct {
		Data streamsTestResult `json:"data"`
	}
	if jsonErr := json.Unmarshal([]byte(stdout), &env); jsonErr != nil {
		t.Fatalf("stdout is not one JSON summary: %v (command error: %v)\nstdout: %q", jsonErr, err, stdout)
	}
	return env.Data, stdout, err
}

// -o json must emit a single parseable summary object on stdout instead of
// the human progress lines.
func TestVoiceStreamsTest_jsonSummary(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, nil)

	res, stdout, err := streamsTestJSON(t, "--to", srv.wsURL())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Connected {
		t.Error("connected should be true")
	}
	if !res.HandshakeSent {
		t.Error("handshake_sent should be true")
	}
	if res.FramesSent == 0 {
		t.Error("frames_sent should be > 0")
	}
	if res.Codec != "mulaw" {
		t.Errorf("codec = %q, want mulaw", res.Codec)
	}
	if res.Rate != 8000 {
		t.Errorf("rate = %d, want 8000", res.Rate)
	}
	if res.Errors != 0 {
		t.Errorf("errors = %d, want 0", res.Errors)
	}
	for _, want := range []string{`"latency_ms": `, `"first_response_ms": null`, `"play_audio_frames": 0`, `"warnings": []`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout should contain %s, got: %s", want, stdout)
		}
	}
	if strings.Contains(stdout, "✓") || strings.Contains(stdout, "Endpoint is ready") {
		t.Errorf("stdout should contain only the JSON summary, got: %q", stdout)
	}
}

// -o table (the human path) must be unaffected by the -o json changes.
func TestVoiceStreamsTest_humanOutputUnchangedWithTableFormat(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, nil)

	err, stdout, _ := execCmd(t, "-o", "table", "voice", "streams", "test", "--to", srv.wsURL(), "--duration", "1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(stdout, "Endpoint is ready to receive Plivo audio streams") {
		t.Errorf("expected human progress text with -o table, got: %q", stdout)
	}
}

// --expect-audio passes on an echo endpoint. Its playAudio is read while the
// audio still streams, so the first one is timed from the first send rather
// than after the whole stream, and stop goes out before the close.
func TestVoiceStreamsTest_expectAudioPassesOnEcho(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, echoPlayAudio)

	res, _, err := streamsTestJSON(t, "--to", srv.wsURL(), "--expect-audio")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Bidirectional {
		t.Error("--expect-audio should imply --bidirectional")
	}
	if res.PlayAudioFrames == 0 || res.FramesReadBack < res.PlayAudioFrames {
		t.Errorf("play_audio_frames = %d, frames_read_back = %d; want playAudio counted among the frames read back",
			res.PlayAudioFrames, res.FramesReadBack)
	}
	if res.FirstResponseMs == nil || *res.FirstResponseMs < 0 || *res.FirstResponseMs >= 1000 {
		t.Errorf("first_response_ms = %v, want the echo's round trip, well inside the 1s of audio", res.FirstResponseMs)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", res.Warnings)
	}
	srv.assertStopThenClose(t)
}

// --expect-audio counts playAudio only: an endpoint that answers with other
// events fails with exit 1, after the summary is printed.
func TestVoiceStreamsTest_expectAudioFailsWithoutPlayAudio(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, func(string) string {
		return `{"event":"checkpoint","streamId":"test-stream","name":"tick"}`
	})

	res, _, err := streamsTestJSON(t, "--to", srv.wsURL(), "--expect-audio")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.ExitCode() != ExitUserError {
		t.Fatalf("err = %v, want an exit-1 error", err)
	}
	if res.FramesReadBack == 0 || res.PlayAudioFrames != 0 || res.FirstResponseMs != nil {
		t.Errorf("frames_read_back = %d, play_audio_frames = %d, first_response_ms = %v; want frames read but no playAudio",
			res.FramesReadBack, res.PlayAudioFrames, res.FirstResponseMs)
	}
	if len(res.Warnings) == 0 {
		t.Error("warnings should say none of the frames was playAudio")
	}
	srv.assertStopThenClose(t)
}

// With --bidirectional the endpoint gets stop and then a normal close: the
// read timeout used to drop the socket before stop went out. Without
// --expect-audio a silent endpoint still exits 0, with a warning.
func TestVoiceStreamsTest_bidirectionalSilentStopsBeforeClose(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, nil)

	res, _, err := streamsTestJSON(t, "--to", srv.wsURL(), "--bidirectional")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Bidirectional || res.FramesReadBack != 0 {
		t.Errorf("bidirectional = %v, frames_read_back = %d; want true and nothing back", res.Bidirectional, res.FramesReadBack)
	}
	if res.FirstResponseMs != nil || len(res.Warnings) != 1 {
		t.Errorf("first_response_ms = %v, warnings = %q; want null and one warning", res.FirstResponseMs, res.Warnings)
	}
	srv.assertStopThenClose(t)
}

// The human summary is printed before --expect-audio fails, without the
// "ready" line.
func TestVoiceStreamsTest_expectAudioFailsInTableMode(t *testing.T) {
	setFakeCreds(t)
	srv := newStreamServer(t, nil)

	err, stdout, _ := execCmd(t, "-o", "table", "voice", "streams", "test", "--to", srv.wsURL(), "--duration", "1", "--expect-audio")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.ExitCode() != ExitUserError {
		t.Fatalf("err = %v, want an exit-1 error", err)
	}
	if !strings.Contains(stdout, "⚠ No frames received back") {
		t.Errorf("expected the no-frames warning, got: %q", stdout)
	}
	if strings.Contains(stdout, "Endpoint is ready") {
		t.Errorf("a failed --expect-audio must not claim the endpoint is ready: %q", stdout)
	}
}

// An endpoint that hangs up before the stop frame, mid-stream or after the
// last media frame, fails the test with its close code, in every mode.
func TestVoiceStreamsTest_reportsEndpointClose(t *testing.T) {
	for _, reads := range []int{1, 51} { // the start frame; it and all 50 of --duration 1
		for _, mode := range []string{"--bidirectional", "--bidirectional=false"} {
			t.Run(fmt.Sprint(reads, mode), func(t *testing.T) {
				setFakeCreds(t)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					conn, err := websocket.Accept(w, r, nil)
					if err != nil {
						return
					}
					for i := 0; i < reads; i++ {
						if _, _, err := conn.Read(r.Context()); err != nil {
							return
						}
					}
					_ = conn.Close(websocket.StatusPolicyViolation, "signature required")
				}))
				t.Cleanup(srv.Close)

				err, _, _ := execCmd(t, "voice", "streams", "test", "--to", "ws"+strings.TrimPrefix(srv.URL, "http"),
					"--duration", "1", mode, "-o", "json")
				var ce *clierr.Error
				if !errors.As(err, &ce) || ce.Code != clierr.CodeNetworkError {
					t.Fatalf("err = %v, want NETWORK_ERROR", err)
				}
				if !strings.Contains(ce.Message, `closed the stream`) || !strings.Contains(ce.Message, `code 1008, reason "signature required"`) || strings.Contains(ce.Hint, "internet") {
					t.Errorf("message = %q, hint = %q, want the endpoint's close code and reason, not a reach failure", ce.Message, ce.Hint)
				}
			})
		}
	}
}

// #136: an endpoint that checks Plivo's signature, over the stream URL as
// written, lets a logged-in test in. A refused upgrade says why instead of
// blaming the network.
func TestVoiceStreamsTest_signsLikePlivo(t *testing.T) {
	const profileToken = "ci-only-not-a-real-token" // setFakeCreds
	for _, tc := range []struct{ name, endpointToken, wantHint string }{
		{"signed", profileToken, ""},
		{"another account's token", authTestToken, "--profile"},
		{"logged out", profileToken, "plivo login"},
		{"profile on the sign-in", profileToken, "30-day sign-in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			switch tc.name {
			case "logged out":
				setEmptyHome(t)
			case "profile on the sign-in":
				profileOn(t, "session_server = \"https://gateway.example.test\"\n")
			default:
				setFakeCreds(t)
			}
			plain := newStreamServer(t, nil)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !plivosig.Validate(tc.endpointToken, "ws://"+r.Host+r.URL.RequestURI(), r.Method,
					r.Header.Get(plivosig.HeaderNonce), r.Header.Get(plivosig.HeaderSignature), nil) {
					http.Error(w, "invalid signature", http.StatusForbidden)
					return
				}
				plain.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			to := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?agent=1"

			if tc.wantHint == "" {
				if res, _, err := streamsTestJSON(t, "--to", to); err != nil || !res.Connected || !res.Signed {
					t.Fatalf("err = %v, connected = %v, signed = %v; want a signed connection", err, res.Connected, res.Signed)
				}
				return
			}
			err, _, _ := execCmd(t, "voice", "streams", "test", "--to", to, "--duration", "1", "-o", "json")
			var ce *clierr.Error
			if !errors.As(err, &ce) || ce.Code != clierr.CodeAuthForbidden || ce.StatusCode != http.StatusForbidden || !strings.Contains(ce.Hint, tc.wantHint) {
				t.Fatalf("err = %v; want AUTH_FORBIDDEN 403 with a hint naming %s", err, tc.wantHint)
			}
		})
	}
}

// A profile on the sign-in holds no key, so the upgrade goes unsigned: signed is
// false and a warning says why, rather than a silent difference.
func TestVoiceStreamsTest_profileOnTheSignInGoesUnsignedWithAWarning(t *testing.T) {
	profileOn(t, "session_server = \"https://gateway.example.test\"\n")
	res, _, err := streamsTestJSON(t, "--to", newStreamServer(t, nil).wsURL()+"/ws")
	if err != nil || !res.Connected || res.Signed || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "30-day sign-in") {
		t.Errorf("err %v, result %+v; want a connection, signed false and one warning", err, res)
	}
}

// The stream URL as Plivo's server signs it, from the vectors in plivosig:
// scheme kept, decoded path, query sorted by key. A key that repeats is signed
// by its first value only.
func TestStreamSignURL_matchesPlivoServer(t *testing.T) {
	const token, nonce = "test-auth-token", "12345678901234567890"
	for _, c := range []struct{ uri, sig string }{
		{"wss://example.com/media/stream?tenant=42&env=prod", "Ni6eSQI9zg/LjUt95Nlt5nTYA7FpL6CQuY2F+Yy3jyc="},
		{"ws://example.com/media/stream?tenant=42&env=prod", "De3cjnXuPrS4pSTyrva6wFEYh9CpRgvlyaQ1gct9auo="},
		{"wss://example.com:8443/ws/?b=2&a=1", "d4mqJrd9gtwO+Dfc7IT4u144WmmoPrnCjYUTmM3HBSk="},
		{"wss://example.com/s?sig=abc%3D%3D&name=John+Doe", "WkbN9mLc0kqBHtOjlD4GiUIvDkZ+cSfqUsEKrF8ixmY="},
		{"wss://example.com/my%20stream/ws?id=1", "5hGH/IknEopkorKviPg1OTVLJvkZ/oqs3GBHF9Si4mw="},
		{"wss://example.com/s?name=Jos%C3%A9", "j0fffZVummAvqXtvGPkEVhnNDmDeFaTPXDP4CedUaow="},
	} {
		u, _ := url.Parse(c.uri)
		got, err := plivosig.Compute(token, streamSignURL(u), http.MethodGet, nonce, nil)
		if err != nil || got != c.sig {
			t.Errorf("%s: signature %q (err %v), want Plivo's %q", c.uri, got, err, c.sig)
		}
	}
	u, _ := url.Parse("wss://h.example/s?b=2&a=1&a=9")
	if got, want := streamSignURL(u), "wss://h.example/s?a=1&b=2"; got != want {
		t.Errorf("a repeated key signed as %q, want %q (first value only)", got, want)
	}
}

// --sign-form picks the form the upgrade is signed in, once: an endpoint that
// checks the other form refuses it and the hint says how to test that form.
func TestVoiceStreamsTest_signForm(t *testing.T) {
	setFakeCreds(t)
	const profileToken = "ci-only-not-a-real-token"
	for _, tc := range []struct {
		name, endpointChecks, flag, wantForm, wantHint string
	}{
		{"stream endpoint, default", "stream", "", "stream", ""},
		{"legacy endpoint, default", "legacy", "", "", "which Plivo never signs on a real call"},
		{"legacy endpoint, legacy form", "legacy", "legacy", "legacy", ""},
		{"stream endpoint, legacy form", "stream", "legacy", "", "drop --sign-form legacy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tries atomic.Int64
			plain := newStreamServer(t, nil)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tries.Add(1)
				signedOver := "ws://" + r.Host + r.URL.RequestURI()
				if tc.endpointChecks == "legacy" {
					signedOver = "http://" + r.Host + r.URL.Path
				}
				if !plivosig.Validate(profileToken, signedOver, r.Method,
					r.Header.Get(plivosig.HeaderNonce), r.Header.Get(plivosig.HeaderSignature), nil) {
					http.Error(w, "invalid signature", http.StatusForbidden)
					return
				}
				plain.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			args := []string{"--to", "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?agent=1"}
			if tc.flag != "" {
				args = append(args, "--sign-form", tc.flag)
			}
			if tc.wantHint == "" {
				res, _, err := streamsTestJSON(t, args...)
				if err != nil || !res.Connected || res.SignedForm != tc.wantForm {
					t.Fatalf("err %v, connected %v, signed_form %q; want a connection signed in the %s form", err, res.Connected, res.SignedForm, tc.wantForm)
				}
				return
			}
			err, _, _ := execCmd(t, append([]string{"voice", "streams", "test", "--duration", "1", "-o", "json"}, args...)...)
			var ce *clierr.Error
			if !errors.As(err, &ce) || ce.Code != clierr.CodeAuthForbidden || !strings.Contains(ce.Hint, tc.wantHint) || tries.Load() != 1 {
				t.Fatalf("err = %v after %d tries; want AUTH_FORBIDDEN with a hint naming %q, after one try", err, tries.Load(), tc.wantHint)
			}
		})
	}
}

func TestVoiceStreamsTest_badSignFormConnectsToNothing(t *testing.T) {
	setFakeCreds(t)
	var tries atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { tries.Add(1) }))
	t.Cleanup(srv.Close)
	err, _, _ := execCmd(t, "voice", "streams", "test", "--to", "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", "--sign-form", "wss")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag || tries.Load() != 0 {
		t.Fatalf("err = %v, %d requests; want BAD_FLAG and none sent", err, tries.Load())
	}
}

// A target without a scheme or host is refused as --to, with a key profile and
// without one, before any signing or connection.
func TestVoiceStreamsTest_targetNeedsSchemeAndHost(t *testing.T) {
	setFakeCreds(t)
	for _, to := range []string{"example.com/ws", "ftp://example.com/ws", "wss:///ws", "//example.com/ws"} {
		err, _, _ := execCmd(t, "voice", "streams", "test", "--to", to, "--dry-run")
		var ce *clierr.Error
		if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag || ce.Context["flag"] != "to" {
			t.Errorf("--to %q: err = %v; want BAD_FLAG on --to", to, err)
		}
	}
}

func TestVoiceStreamsSimulate_badSignFormIsRefusedBeforeAnyRequest(t *testing.T) {
	var tries atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { tries.Add(1) }))
	t.Cleanup(srv.Close)
	err, _, _ := execCmd(t, "voice", "streams", "simulate", "--answer-url", srv.URL+"/answer", "--sign-form", "http")
	var ce *clierr.Error
	if !errors.As(err, &ce) || ce.Code != clierr.CodeBadFlag || tries.Load() != 0 {
		t.Fatalf("err = %v, %d requests; want BAD_FLAG and none sent", err, tries.Load())
	}
}
