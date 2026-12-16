package cmd

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plivo/plivo-cli/internal/docs"
)

// The skills send an agent to `plivo docs show <path>`, and the docs site names
// skills in `plivo skill install <name>`. Either side can drift: a page is
// renamed, a skill is retired. These tests catch it. The offline test runs
// everywhere; the live ones read plivo.com and run only with
// PLIVO_DOCS_CHECK=1 (the skill-docs CI job), so a docs outage never fails
// `go test ./...`.

// docsShowPath is a docs page path in skill text.
var docsShowPath = regexp.MustCompile("plivo docs show ([a-z0-9][a-z0-9/_-]*[a-z0-9])")

// skillInstallName is a skill named on a docs page.
var skillInstallName = regexp.MustCompile(`plivo skill install ([a-z][a-z-]*)`)

// skillDocPaths returns each docs path the bundled skills name, with the skills
// that name it. A path that goes on into a placeholder (`.../<slug>`) names no
// page, so it is left out.
func skillDocPaths() map[string][]string {
	out := map[string][]string{}
	for _, s := range bundledSkills {
		seen := map[string]bool{}
		for _, text := range s.files {
			for _, m := range docsShowPath.FindAllStringSubmatchIndex(text, -1) {
				if m[3] < len(text) && (text[m[3]] == '/' || text[m[3]] == '<') {
					continue
				}
				if path := text[m[2]:m[3]]; !seen[path] {
					seen[path] = true
					out[path] = append(out[path], s.dirName)
				}
			}
		}
	}
	return out
}

// redirectsFail names the skills whose docs paths must be the page itself. The
// other skills still name a few paths that redirect, which the docs site and
// `plivo docs show` follow: those are logged, not failed.
var redirectsFail = map[string]bool{"plivo-voice-agent": true}

// checkDocPaths asks base for each path as <path>.md and returns one line per
// problem and per note, sorted. A page that answers 404 or fails is a problem.
// A redirect is a problem for a skill in redirectsFail, else a note: a skill
// should name the page where it lives. A path in pending must not exist yet
// (its page is still in review): once it does, the entry is a problem too, so
// the list does not outlive its reason.
func checkDocPaths(client *http.Client, base string, paths map[string][]string, pending map[string]bool) (problems, notes []string) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, 8)
	)
	report := func(format string, args ...any) {
		mu.Lock()
		problems = append(problems, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	for path, by := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			resp, err := client.Get(base + path + ".md")
			if err != nil {
				report("%s (%s): %v", path, strings.Join(by, ", "), err)
				return
			}
			_ = resp.Body.Close()
			switch {
			case pending[path] && resp.StatusCode == http.StatusOK:
				report("%s is in the pending list but its page exists now: remove it from the list", path)
			case pending[path]:
			case resp.StatusCode == http.StatusOK:
			case resp.StatusCode/100 == 3:
				line := fmt.Sprintf("%s (%s) redirects to %s: name the page where it lives", path, strings.Join(by, ", "), resp.Header.Get("Location"))
				strict := false
				for _, skill := range by {
					strict = strict || redirectsFail[skill]
				}
				if strict {
					report("%s", line)
					return
				}
				mu.Lock()
				notes = append(notes, line)
				mu.Unlock()
			default:
				report("%s (%s) has no docs page (HTTP %d)", path, strings.Join(by, ", "), resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	sort.Strings(problems)
	sort.Strings(notes)
	return problems, notes
}

func noRedirects() *http.Client {
	return &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func TestCheckDocPaths(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/docs/voice/good.md", "/docs/voice/now-live.md":
			_, _ = io.WriteString(w, "# page")
		case "/docs/voice/moved.md", "/docs/voice/moved-too.md":
			http.Redirect(w, r, "/docs/voice/new-home.md", http.StatusPermanentRedirect)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	paths := map[string][]string{
		"voice/good": {"plivo-a"}, "voice/moved": {"plivo-voice-agent"}, "voice/moved-too": {"plivo-a"}, "voice/gone": {"plivo-b"},
		"voice/coming": {"plivo-a"}, "voice/now-live": {"plivo-a"},
	}
	problems, notes := checkDocPaths(noRedirects(), srv.URL+"/docs/", paths, map[string]bool{"voice/coming": true, "voice/now-live": true})
	got := strings.Join(problems, "\n")
	if len(notes) != 1 || !strings.Contains(notes[0], "voice/moved-too (plivo-a) redirects") {
		t.Errorf("a redirect named by an ordinary skill is a note, not a problem: %v", notes)
	}
	for _, want := range []string{"voice/gone (plivo-b) has no docs page (HTTP 404)", "voice/moved (plivo-voice-agent) redirects to /docs/voice/new-home.md", "voice/now-live is in the pending list"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "voice/good") || strings.Contains(got, "voice/coming") {
		t.Errorf("a live page and a pending one are not problems:\n%s", got)
	}
}

// Every docs page a skill names exists on plivo.com. choose-models and any
// other page still in review sit in testdata/skill_docs_pending.txt.
func TestSkillDocPathsExist_live(t *testing.T) {
	if os.Getenv("PLIVO_DOCS_CHECK") != "1" {
		t.Skip("reads plivo.com: set PLIVO_DOCS_CHECK=1 (the skill-docs CI job does)")
	}
	pending := map[string]bool{}
	data, err := os.ReadFile("testdata/skill_docs_pending.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line, _, _ = strings.Cut(line, "#"); strings.TrimSpace(line) != "" {
			pending[strings.TrimSpace(line)] = true
		}
	}
	paths := skillDocPaths()
	if len(paths) < 40 {
		t.Fatalf("found only %d docs paths in the skills: the pattern no longer matches", len(paths))
	}
	problems, notes := checkDocPaths(noRedirects(), "https://www.plivo.com/docs/", paths, pending)
	for _, n := range notes {
		t.Log("note: " + n)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// Every skill a docs page tells the reader to install is one this CLI ships.
func TestDocsNameBundledSkills_live(t *testing.T) {
	if os.Getenv("PLIVO_DOCS_CHECK") != "1" {
		t.Skip("reads plivo.com: set PLIVO_DOCS_CHECK=1 (the skill-docs CI job does)")
	}
	f := docs.New()
	f.CacheDir, f.Warn, f.Progress = t.TempDir(), io.Discard, io.Discard
	pages, err := f.Pages(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) < 300 {
		t.Fatalf("read only %d docs pages", len(pages))
	}
	for _, p := range pages {
		for _, m := range skillInstallName.FindAllStringSubmatch(p.Title+"\n"+p.Body, -1) {
			if _, err := lookupSkill(m[1]); err != nil && m[1] != "all" {
				t.Errorf("%s says `plivo skill install %s`, which this CLI does not ship", p.Source, m[1])
			}
		}
	}
}
