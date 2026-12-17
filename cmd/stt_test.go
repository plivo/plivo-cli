package cmd

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/plivo/plivo-cli/internal/clierr"
	"github.com/spf13/pflag"
)

const (
	sttWAV    = "RIFF\x24\x00\x00\x00WAVEfmt audio"
	sttAnswer = `{"api_id": "a1", "request_id": "a1", "duration": 2.5, "language": "en", "channels": [{"transcript": "hello", "confidence": 0.9, "words": []}, {"transcript": "hi there", "confidence": 0.8, "words": []}], "message": "transcription done"}`
)

var sttWait time.Duration // the timeout of the client that sent the last request

// sttRun resets the transcribe flags, which persist between Execute calls, then
// runs. kind gets the Content-Type of the request.
func sttRun(t *testing.T, kind *string, stdin string, args ...string) qaResult {
	t.Helper()
	setFakeCreds(t)
	sttTranscribeCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	srv := newQAServer(t, map[string]string{
		"POST STT/*":      sttAnswer,
		"GET STT/Models/": `{"api_id": "a1", "meta": {"total_count": 1}, "objects": [{"model_id": "mayna-v1", "languages": ["en", "hi"]}]}`,
	})
	srv.handler = func(w http.ResponseWriter, r *http.Request) bool {
		*kind, sttWait = r.Header.Get("Content-Type"), clientForTest.HTTP.Timeout
		return false
	}
	return srv.run(t, stdin, append([]string{"stt"}, args...)...)
}

func sttTestFile(t *testing.T, name, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSTTTranscribe_sendsTheFileAsItIs(t *testing.T) {
	for _, c := range []struct {
		name, data, kind, query string
		flags                   []string
	}{
		{"a.bin", sttWAV, "audio/wav", "language=en", []string{"--language", "en"}},
		{"a.mp3", "\xff\xfb\x90\x00", "audio/mpeg", "", nil},
		{"a.bin", "ID3\x04tag", "audio/mpeg", "", nil},
		{"a.ulaw", "\xff\xff\x7f", "application/octet-stream", "channels=2&encoding=mulaw&sample_rate=8000",
			[]string{"--encoding", "mulaw", "--sample-rate", "8000", "--channels", "2"}},
		{"a.wav", sttWAV, "audio/wav", "keyterm=Plivo%2CMayna&language=multi&mayna_languages=hi%2Cen&utterances=true",
			[]string{"--language", "multi", "--languages", "hi,en", "--keyterm", "Plivo,Mayna", "--utterances"}},
	} {
		var kind string
		args := append([]string{"transcribe", "--yes", "--file", sttTestFile(t, c.name, c.data)}, c.flags...)
		r := sttRun(t, &kind, "", args...)
		if r.err != nil || len(r.reqs) != 1 || r.reqs[0].Method != "POST" || r.reqs[0].Path != "STT/" {
			t.Fatalf("%s %v: err %v, requests %v", c.name, c.flags, r.err, r.reqs)
		}
		if q := r.reqs[0]; q.Raw != c.data || q.Query != c.query || kind != c.kind {
			t.Errorf("%s %v: body %q, query %q, type %q; want query %q, type %q", c.name, c.flags, q.Raw, q.Query, kind, c.query, c.kind)
		}
	}
}

func TestSTTTranscribe_printsTheTranscript(t *testing.T) {
	var kind string
	r := sttRun(t, &kind, sttWAV, "transcribe", "--file", "-", "--yes", "-o", "table")
	if r.err != nil || sttWait != sttMinTimeout || r.stdout != "Channel 0: hello\nChannel 1: hi there\n" || r.reqs[0].Raw != sttWAV {
		t.Errorf("table: err %v, waits %s, stdout %q", r.err, sttWait, r.stdout)
	}
	r = sttRun(t, &kind, sttWAV, "transcribe", "--file", "-", "--yes", "-o", "json", "--timeout", "45")
	if r.err != nil || sttWait != 45*time.Second || !strings.Contains(r.stdout, `"request_id": "a1"`) {
		t.Errorf("json: err %v, waits %s, stdout %q", r.err, sttWait, r.stdout)
	}
}

func TestSTTTranscribe_refusedBeforeAnyRequest(t *testing.T) {
	wav := sttTestFile(t, "a.wav", sttWAV)
	raw := sttTestFile(t, "a.ulaw", "\xff\xff\x7f")
	big := sttTestFile(t, "big.wav", sttWAV+strings.Repeat("x", sttMaxFileBytes))
	for want, args := range map[string][]string{
		"--yes":                    {"--file", wav},
		"empty":                    {"--file", sttTestFile(t, "b.wav", ""), "--yes"},
		"8 MiB":                    {"--file", big, "--yes"},
		"--encoding and --sample-": {"--file", raw, "--encoding", "mulaw", "--yes"},
		"not a WAV or MP3 file":    {"--file", sttTestFile(t, "quiet.ulaw", "\xff\xfb\x7a\xfe"), "--yes"},
		"not one of linear16":      {"--file", raw, "--encoding", "opus", "--sample-rate", "8000", "--yes"},
		"needs --language multi":   {"--file", wav, "--languages", "hi,en", "--yes"},
		"no such file":             {"--file", wav + ".missing", "--yes"},
	} {
		var kind string
		r := sttRun(t, &kind, "", append([]string{"transcribe"}, args...)...)
		if r.err == nil || len(r.reqs) != 0 || !strings.Contains(r.stdout+r.stderr+r.err.Error(), want) {
			t.Errorf("%v: err %v, requests %v; want %q and none sent", args, r.err, r.reqs, want)
		}
	}
}

func TestSTTTranscribe_dryRunShowsTheSizeNotTheAudio(t *testing.T) {
	var kind string
	r := sttRun(t, &kind, sttWAV, "transcribe", "--file", "-", "--language", "en", "--dry-run")
	if r.err != nil || len(r.reqs) != 0 || !strings.Contains(r.stderr, "/STT/?language=en") ||
		!strings.Contains(r.stderr, "body: 21 bytes of audio/wav") || strings.Contains(r.stderr, "RIFF") {
		t.Errorf("err %v, requests %v, stderr %q", r.err, r.reqs, r.stderr)
	}
}

// Only a refusal for capacity is safe to send again: any other failure may have been billed.
func TestSTTTranscribe_retryOnlyWhenNotBilled(t *testing.T) {
	wav := sttTestFile(t, "a.wav", sttWAV)
	for answer, retry := range map[string]bool{
		`502 {"error": "no node"}`:                                      false,
		`200 {"api_id": "a1"}`:                                          false,
		`500 {"error": "at capacity"}`:                                  false,
		`503 {"error": "speech-to-text is at capacity, retry shortly"}`: true,
	} {
		setFakeCreds(t)
		r := newQAServer(t, map[string]string{"POST STT/": answer}).run(t, "", "stt", "transcribe", "--file", wav, "--yes")
		var ce *clierr.Error
		if !errors.As(r.err, &ce) || ce.Retryable != retry || strings.Contains(ce.Hint, "billed") == retry || len(r.reqs) != 1 {
			t.Errorf("%s: err %v, requests %v; want retryable %v, 1 request", answer, r.err, r.reqs, retry)
		}
	}
}

func TestSTTModels_listsLanguages(t *testing.T) {
	var kind string
	r := sttRun(t, &kind, "", "models", "-o", "table")
	if r.err != nil || r.reqs[0].String() != "GET STT/Models/" || !strings.Contains(r.stdout, "mayna-v1") || !strings.Contains(r.stdout, "en,hi") {
		t.Errorf("err %v, requests %v, stdout %q", r.err, r.reqs, r.stdout)
	}
}
