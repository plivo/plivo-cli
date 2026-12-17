package docs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Every page's Markdown opens with this quote block, as on the real site.
const pageNote = "> ## Documentation Index\n> Fetch the documentation index at: https://plivo.com/docs/llms.txt\n> Use this file to discover all available pages before exploring further.\n\n"

// The pages the test site serves, by path. The last one is not in the index:
// the real site serves pages the index leaves out.
var pageFixtures = map[string]string{
	"account/api/account":       pageNote + "# Account API\n\n> Retrieve and update the account.\n\nThe auth_id identifies the account.\n",
	"voice/api/audio-streams":   pageNote + "# Audio Streams\n\n| `bidirectional` | boolean | Whether stream supports two-way audio |\n**audio\\_track** `string`\nStreaming uses a WebSocket.\n",
	"voice/api/calls":           pageNote + "# Calls\n\nMake and manage calls.\n",
	"messaging/overview":        pageNote + "# Messaging Overview\n\nSend SMS and MMS. WebSocket is not used here.\n",
	"voice/concepts/off-index":  pageNote + "# Not In The Index\n\nA page the index does not list.\n",
	"voice/concepts/map-only":   pageNote + "# Only In The Sitemap\n\nThe sitemap lists this page and the index does not: sitemaptoken.\n",
	"voice/concepts/with-title": pageNote + "Text with no heading.\n",
	"sip/all":                   pageNote + "# Everything\n\nsip refer transfer\n",
	"sip/title":                 pageNote + "# Transfer Pages\n\nUse refer here.\n",
	"sip/one":                   pageNote + "# Plain\n\nrefer refer refer refer\n",
}

// Four entries with their own URL and one that repeats a URL.
const indexFixture = `# Plivo Documentation

## Voice
- [Account API](https://plivo.com/docs/account/api/account): account reference
- [Audio Streams](https://plivo.com/docs/voice/api/audio-streams): streaming reference
- [Calls](https://plivo.com/docs/voice/api/calls): call management
- [Calls API](https://plivo.com/docs/voice/api/calls): the same page again

## Messaging
- [Messaging Overview](https://plivo.com/docs/messaging/overview): sms and mms
not-a-link line
`

// newTestFetcher serves the index and pages, counts every request in hits and
// answers 404 for each path in missing. A path written "500:<path>" answers 500.
// It has no sitemap.
func newTestFetcher(t *testing.T, hits *int32, missing ...string) *Fetcher {
	t.Helper()
	return newSite(t, hits, indexFixture, nil, missing...)
}

// sitemapFixture lists the page the index lacks twice (once with a trailing
// slash), one the index has, the site root, and a page that does not exist.
const sitemapFixture = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>https://plivo.com/docs</loc></url>
  <url><loc>https://plivo.com/docs/voice/api/calls</loc><lastmod>2026-07-05T13:00:39.076Z</lastmod></url>
  <url><loc>https://plivo.com/docs/voice/concepts/off-index</loc></url>
  <url><loc>https://plivo.com/docs/voice/concepts/map-only/</loc></url>
  <url><loc>https://plivo.com/docs/voice/concepts/map-only</loc></url>
</urlset>
`

// newSite is newTestFetcher with its own index, and a sitemap: when sitemap is
// not nil it answers /sitemap.xml and the Fetcher reads it.
func newSite(t *testing.T, hits *int32, index string, sitemap http.HandlerFunc, missing ...string) *Fetcher {
	t.Helper()
	gone := map[string]bool{}
	broken := map[string]bool{}
	for _, m := range missing {
		if p, ok := strings.CutPrefix(m, "500:"); ok {
			broken[p] = true
			continue
		}
		gone[m] = true
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			atomic.AddInt32(hits, 1)
		}
		if r.URL.Path == "/llms.txt" {
			_, _ = w.Write([]byte(index))
			return
		}
		if r.URL.Path == "/sitemap.xml" && sitemap != nil {
			sitemap(w, r)
			return
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/docs/"), ".md")
		if broken[rel] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		body, ok := pageFixtures[rel]
		if !ok || gone[rel] || !strings.HasPrefix(r.URL.Path, "/docs/") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	f := &Fetcher{
		HTTP:      srv.Client(),
		CacheDir:  t.TempDir(),
		BaseIndex: srv.URL + "/llms.txt",
		BasePages: srv.URL + "/docs/",
	}
	if sitemap != nil {
		f.BaseSitemap = srv.URL + "/sitemap.xml"
	}
	return f
}

func TestIndex_parsesLinkLinesAndSummaries(t *testing.T) {
	pages, err := newTestFetcher(t, nil).Index(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 5 {
		t.Fatalf("expected 5 indexed pages, got %d: %+v", len(pages), pages)
	}
	if pages[0].Title != "Account API" || !strings.HasSuffix(pages[0].Source, "/account/api/account") || pages[0].Summary != "account reference" {
		t.Errorf("first page wrong: %+v", pages[0])
	}
}

func TestPages_buildsTheCorpusFromEachPage(t *testing.T) {
	pages, err := newTestFetcher(t, nil).Pages(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 4 { // the repeated URL is read once
		t.Fatalf("expected 4 pages, got %d", len(pages))
	}
	p := pages[0]
	if p.Title != "Account API" || p.Source != "https://plivo.com/docs/account/api/account" {
		t.Errorf("first page = %q %q", p.Title, p.Source)
	}
	if strings.Contains(p.Body, "Documentation Index") || strings.HasPrefix(p.Body, "# ") {
		t.Errorf("the note or the heading leaked into the body: %q", p.Body)
	}
	if !strings.Contains(p.Body, "auth_id identifies") {
		t.Errorf("body missing content: %q", p.Body)
	}
	// Every page opens with the same note: it must not make every page a hit.
	if got, _ := newTestFetcher(t, nil).Search([]string{"documentation"}, 10, false); len(got) != 0 {
		t.Errorf("the note is searchable: %+v", got)
	}
}

// A page that answers 404 is gone: skipped, said so, and the corpus is still
// kept, or one dead link in the index would rebuild everything on every search.
func TestPages_aPageThatIsGoneIsSkippedAndTheCorpusKept(t *testing.T) {
	var hits int32
	f := newTestFetcher(t, &hits, "voice/api/calls")
	var warn strings.Builder
	f.Warn = &warn

	pages, err := f.Pages(false)
	if err != nil || len(pages) != 3 {
		t.Fatalf("pages %d, err %v; want 3 and no error", len(pages), err)
	}
	if !strings.Contains(warn.String(), "1 of 4 docs pages could not be read") {
		t.Errorf("warning %q", warn.String())
	}
	first := atomic.LoadInt32(&hits)
	if _, err := f.Pages(false); err != nil || atomic.LoadInt32(&hits) != first {
		t.Errorf("the corpus was rebuilt (requests %d then %d, err %v)", first, atomic.LoadInt32(&hits), err)
	}
}

// A page that fails for another reason may pass next time: used, but not kept.
// The index lists a third of the pages. The sitemap adds the rest, once each,
// whatever its spelling of the URL, and the corpus is kept like any other.
func TestPages_theSitemapAddsThePagesTheIndexLeavesOut(t *testing.T) {
	var hits int32
	f := newSite(t, &hits, indexFixture, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(sitemapFixture)) })
	var progress strings.Builder
	f.Progress = &progress

	pages, err := f.Pages(false)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]int{}
	for _, p := range pages {
		titles[p.Title]++
	}
	if len(pages) != 6 || titles["Only In The Sitemap"] != 1 || titles["Not In The Index"] != 1 || titles["Calls"] != 1 {
		t.Errorf("want the 4 indexed pages, off-index and map-only once each; got %d pages: %v", len(pages), titles)
	}
	if !strings.Contains(progress.String(), "Reading 6 docs pages") {
		t.Errorf("progress %q does not give the count of the index and the sitemap", progress.String())
	}
	got, err := f.Search([]string{"sitemaptoken"}, 10, false)
	if err != nil || len(got) != 1 || got[0].Source != "https://plivo.com/docs/voice/concepts/map-only" {
		t.Errorf("search for a word only a sitemap page holds: %+v, err %v", got, err)
	}
	first := atomic.LoadInt32(&hits)
	if _, err := f.Pages(false); err != nil || atomic.LoadInt32(&hits) != first {
		t.Errorf("a cached corpus made requests (%d then %d, err %v)", first, atomic.LoadInt32(&hits), err)
	}
}

// A sitemap that cannot be read leaves the index's pages, said so, and that
// corpus is not kept: the next search tries the sitemap again.
func TestPages_aSitemapThatCannotBeReadIsNotKept(t *testing.T) {
	var hits int32
	f := newSite(t, &hits, indexFixture, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	var warn strings.Builder
	f.Warn = &warn

	pages, err := f.Pages(false)
	if err != nil || len(pages) != 4 {
		t.Fatalf("pages %d, err %v; want the index's 4 and no error", len(pages), err)
	}
	if !strings.Contains(warn.String(), "sitemap could not be read") {
		t.Errorf("warning %q does not mention the sitemap", warn.String())
	}
	first := atomic.LoadInt32(&hits)
	if _, err := f.Pages(false); err != nil || atomic.LoadInt32(&hits) == first {
		t.Errorf("the corpus without the sitemap was kept (requests %d then %d, err %v)", first, atomic.LoadInt32(&hits), err)
	}
}

// A sitemap that answers 404 is gone, not down: the index's corpus is kept.
func TestPages_aSitemapThatIsGoneIsKept(t *testing.T) {
	var hits int32
	f := newSite(t, &hits, indexFixture, http.NotFound)
	if pages, err := f.Pages(false); err != nil || len(pages) != 4 {
		t.Fatalf("pages %d, err %v; want the index's 4 and no error", len(pages), err)
	}
	first := atomic.LoadInt32(&hits)
	if _, err := f.Pages(false); err != nil || atomic.LoadInt32(&hits) != first {
		t.Errorf("the corpus was rebuilt (requests %d then %d, err %v)", first, atomic.LoadInt32(&hits), err)
	}
}

// An index that lists nothing does not stop the sitemap's pages from being read.
func TestPages_aSitemapAloneIsEnough(t *testing.T) {
	f := newSite(t, nil, "# Plivo Documentation\n", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(sitemapFixture)) })
	pages, err := f.Pages(false)
	if err != nil || len(pages) != 3 { // calls, off-index and map-only
		t.Fatalf("pages %d, err %v; want the sitemap's 3", len(pages), err)
	}
}

func TestPages_aPageThatFailsIsSkippedAndTheCorpusNotKept(t *testing.T) {
	var hits int32
	f := newTestFetcher(t, &hits, "500:voice/api/calls")
	var warn strings.Builder
	f.Warn = &warn

	pages, err := f.Pages(false)
	if err != nil || len(pages) != 3 {
		t.Fatalf("pages %d, err %v; want 3 and no error", len(pages), err)
	}
	if !strings.Contains(warn.String(), "1 of 4 docs pages could not be read") || !strings.Contains(warn.String(), "500") {
		t.Errorf("warning %q", warn.String())
	}
	first := atomic.LoadInt32(&hits)
	if _, err := f.Pages(false); err != nil || atomic.LoadInt32(&hits) <= first {
		t.Errorf("a partial corpus was served from the cache (requests %d then %d, err %v)", first, atomic.LoadInt32(&hits), err)
	}
}

func TestPages_noPageReadableIsAnError(t *testing.T) {
	f := newTestFetcher(t, nil)
	f.BasePages = "http://127.0.0.1:1/docs/" // nothing listening
	if _, err := f.Pages(false); err == nil || !strings.Contains(err.Error(), "none of the 4 docs pages") {
		t.Errorf("err %v", err)
	}
}

// Losing the network should not lose the docs you already have.
func TestPages_fallsBackToStaleCorpusWhenOffline(t *testing.T) {
	f := newTestFetcher(t, nil)
	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * cacheTTL)
	if err := os.Chtimes(filepath.Join(f.CacheDir, corpusName), old, old); err != nil {
		t.Fatal(err)
	}
	f.BasePages = "http://127.0.0.1:1/docs/"
	var warn strings.Builder
	f.Warn = &warn
	pages, err := f.Pages(false)
	if err != nil || len(pages) != 4 {
		t.Fatalf("should have served the stale corpus: %d pages, %v", len(pages), err)
	}
	if !strings.Contains(warn.String(), "refresh failed (") || !strings.Contains(warn.String(), "showing the copy cached") {
		t.Errorf("warning %q", warn.String())
	}
}

func TestPages_saysItIsReadingEveryPage(t *testing.T) {
	f := newTestFetcher(t, nil)
	var progress strings.Builder
	f.Progress = &progress
	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(progress.String(), "Reading 4 docs pages") {
		t.Errorf("progress %q", progress.String())
	}
	progress.Reset()
	if _, err := f.Pages(false); err != nil || progress.Len() != 0 {
		t.Errorf("a cached search said %q (err %v)", progress.String(), err)
	}
}

// A "# " line is a page title only when "Source:" follows it. Comments in code
// samples start with "# " too; splitting on them cut the page short and added
// junk pages named after the comment.
func TestParsePages_commentInCodeBlockIsBody(t *testing.T) {
	body := "# Input\nSource: https://plivo.com/docs/voice/xml/input\nGetDigits collects keys.\n" +
		"```bash\n# zsh\nplivo completion zsh\n```\nGetInput collects speech.\n\n" +
		"# Record\nSource: https://plivo.com/docs/voice/xml/record\nRecord audio.\n"
	pages := parsePages(body)
	var titles []string
	for _, p := range pages {
		titles = append(titles, p.Title)
	}
	if len(pages) != 2 {
		t.Fatalf("expected 2 pages, got %d: %q", len(pages), titles)
	}
	if !strings.Contains(pages[0].Body, "GetInput collects speech.") {
		t.Errorf("page cut short at the code comment: %q", pages[0].Body)
	}
	if !strings.Contains(pages[0].Body, "# zsh") {
		t.Errorf("code comment dropped from the body: %q", pages[0].Body)
	}
	if pages[1].Title != "Record" || pages[1].Source != "https://plivo.com/docs/voice/xml/record" {
		t.Errorf("second page = %q %q", pages[1].Title, pages[1].Source)
	}
}

// A page with every word comes before one with fewer, and the page that lacks
// a word is still returned.
func TestSearch_pageMissingAWordStillFollows(t *testing.T) {
	f := newTestFetcher(t, nil)

	got, err := f.Search([]string{"websocket"}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 pages mentioning websocket, got %d", len(got))
	}

	got, err = f.Search([]string{"websocket", "bidirectional"}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "Audio Streams" || got[1].Title != "Messaging Overview" {
		t.Fatalf("expected Audio Streams then Messaging Overview, got %+v", got)
	}
}

// Words matched outrank occurrences: "plain" holds one word four times, "title"
// holds two words (one only in its title), and neither holds "sip". The snippet
// comes from a word the page has.
func TestSearch_ranksByWordsMatchedBeforeCount(t *testing.T) {
	idx := "- [Plain](https://plivo.com/docs/sip/one): a\n- [Title](https://plivo.com/docs/sip/title): b\n- [All](https://plivo.com/docs/sip/all): c\n"
	got, err := newSite(t, nil, idx, nil).Search([]string{"sip", "refer", "transfer"}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Title != "Everything" || got[1].Title != "Transfer Pages" || got[2].Title != "Plain" {
		t.Fatalf("wrong order: %+v", got)
	}
	if got[1].Snippet != "Use refer here." {
		t.Errorf("snippet = %q, want the refer line", got[1].Snippet)
	}
}

func TestSearch_matchesFieldNamesAndReportsLine(t *testing.T) {
	got, err := newTestFetcher(t, nil).Search([]string{"bidirectional"}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 hit, got %d", len(got))
	}
	if got[0].Line == 0 {
		t.Error("no line number reported")
	}
	if !strings.Contains(got[0].Snippet, "bidirectional") {
		t.Errorf("snippet missing the match: %q", got[0].Snippet)
	}
	// The pages escape field names (audio\_track); the literal name must hit.
	if got, _ := newTestFetcher(t, nil).Search([]string{"audio_track"}, 10, false); len(got) != 1 || got[0].Snippet != "**audio\\_track** `string`" {
		t.Errorf("escaped field name: %+v", got)
	}
}

func TestSearch_limitCaps(t *testing.T) {
	got, err := newTestFetcher(t, nil).Search([]string{"a"}, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > 1 {
		t.Fatalf("limit ignored: %d results", len(got))
	}
}

// No keywords, or only blank ones (an empty shell variable), is an error before
// any page is read: an empty needle would match every page.
func TestSearch_noKeywordsIsAnError(t *testing.T) {
	for _, kw := range [][]string{nil, {""}, {"  ", ""}} {
		var hits int32
		if _, err := newTestFetcher(t, &hits).Search(kw, 10, false); err == nil {
			t.Errorf("%q: expected an error with no keywords", kw)
		} else if got := atomic.LoadInt32(&hits); got != 0 {
			t.Errorf("%q: made %d requests, want none", kw, got)
		}
	}
}

func TestSearch_blankKeywordIsIgnored(t *testing.T) {
	got, err := newTestFetcher(t, nil).Search([]string{"", "bidirectional"}, 10, false)
	if err != nil || len(got) != 1 {
		t.Fatalf("a blank word next to a real one must not widen the match: %v, %+v", err, got)
	}
}

func TestPagePath(t *testing.T) {
	for ref, want := range map[string]string{
		"voice/api/calls":                                  "voice/api/calls",
		"/voice/api/calls/":                                "voice/api/calls",
		"voice/api/calls.md":                               "voice/api/calls",
		"https://plivo.com/docs/voice/api/calls":           "voice/api/calls",
		"https://docs.plivo.com/docs/voice/api/calls":      "voice/api/calls",
		"https://www.plivo.com/docs/voice/api/calls.md#id": "voice/api/calls",
		"https://plivo.com/docs/voice/api/calls?x=1":       "voice/api/calls",
		"sip-trunking":                                     "sip-trunking",
		"Account API":                                      "",
		"../etc/passwd":                                    "",
		"voice/../x":                                       "",
		"https://evil.example/docs/voice/api/calls":        "",
		"": "",
	} {
		if got := pagePath(ref); got != want {
			t.Errorf("pagePath(%q) = %q, want %q", ref, got, want)
		}
	}
}

// show reads the one page it is asked for: it must not build the corpus.
func TestGet_readsOnePageFromAPathOrUrl(t *testing.T) {
	for _, ref := range []string{
		"voice/api/audio-streams",
		"https://plivo.com/docs/voice/api/audio-streams",
		"https://docs.plivo.com/docs/voice/api/audio-streams",
		"voice/api/audio-streams.md",
	} {
		var hits int32
		p, err := newTestFetcher(t, &hits).Get(ref, false)
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		if p.Title != "Audio Streams" || p.Source != "https://plivo.com/docs/voice/api/audio-streams" || !strings.Contains(p.Body, "two-way audio") {
			t.Errorf("%s: got %+v", ref, p)
		}
		if strings.Contains(p.Body, "Documentation Index") {
			t.Errorf("%s: the note is in the body", ref)
		}
		if n := atomic.LoadInt32(&hits); n != 1 {
			t.Errorf("%s: %d requests, want the one page", ref, n)
		}
	}
}

// A page the index does not list is still a page.
func TestGet_readsAPageTheIndexLeavesOut(t *testing.T) {
	p, err := newTestFetcher(t, nil).Get("voice/concepts/off-index", false)
	if err != nil || p.Title != "Not In The Index" {
		t.Errorf("got %+v, %v", p, err)
	}
	// With no heading, the page is named by its path.
	if p, err := newTestFetcher(t, nil).Get("voice/concepts/with-title", false); err != nil || p.Title != "voice/concepts/with-title" || !strings.Contains(p.Body, "Text with no heading") {
		t.Errorf("headless page: %+v, %v", p, err)
	}
}

// A title, or a path that is not a page, is found through the index, and a
// specific reference must not lose to a longer page that merely contains it.
func TestGet_looksUpTitlesAndFragmentsInTheIndex(t *testing.T) {
	f := newTestFetcher(t, nil)

	p, err := f.Get("Account API", false)
	if err != nil || p.Title != "Account API" {
		t.Errorf("title lookup: %+v, %v", p, err)
	}
	// "voice/api/audio" is no page: the first indexed path containing it is.
	p, err = f.Get("voice/api/audio", false)
	if err != nil || p.Title != "Audio Streams" {
		t.Errorf("fragment lookup: %+v, %v", p, err)
	}
	p, err = f.Get("calls api", false)
	if err != nil || p.Title != "Calls" {
		t.Errorf("title-contains lookup: %+v, %v", p, err)
	}
}

func TestGet_unknownRefSuggestsSearch(t *testing.T) {
	_, err := newTestFetcher(t, nil).Get("nope-not-here", false)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "docs search") {
		t.Errorf("error should point at search, got: %v", err)
	}
}

// Reading every page is slow, so a second search must not do it again.
func TestPages_usesCacheOnSecondCall(t *testing.T) {
	var hits int32
	f := newTestFetcher(t, &hits)

	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	first := atomic.LoadInt32(&hits)
	if first != 5 { // the index and four pages
		t.Errorf("a build made %d requests, want 5", first)
	}
	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != first {
		t.Errorf("the second call made %d more requests — cache not used", got-first)
	}
}

func TestPages_refreshBypassesCache(t *testing.T) {
	var hits int32
	f := newTestFetcher(t, &hits)

	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pages(true); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 10 {
		t.Errorf("--refresh should read everything again, got %d requests", got)
	}
}

func TestPages_staleCorpusIsRebuilt(t *testing.T) {
	var hits int32
	f := newTestFetcher(t, &hits)

	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * cacheTTL)
	if err := os.Chtimes(filepath.Join(f.CacheDir, corpusName), old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pages(false); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&hits); got != 9 { // the index is still fresh: four more pages
		t.Errorf("a stale corpus should be rebuilt, got %d requests", got)
	}
}

// The cache stands in for a server that is down, not for a page that is gone.
func TestFetch_staleCacheOnlyForNetworkAnd5xx(t *testing.T) {
	for _, tc := range []struct {
		status    int
		wantStale bool
	}{{http.StatusInternalServerError, true}, {http.StatusNotFound, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
		f := &Fetcher{HTTP: srv.Client(), CacheDir: t.TempDir(), BaseIndex: srv.URL, BasePages: srv.URL + "/"}
		path := filepath.Join(f.CacheDir, "llms.txt")
		if err := os.WriteFile(path, []byte("- [Old](https://plivo.com/docs/old)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * cacheTTL)
		_ = os.Chtimes(path, old, old)
		var warn strings.Builder
		f.Warn = &warn

		pages, err := f.Index(false)
		if tc.wantStale && (err != nil || len(pages) != 1 || !strings.Contains(warn.String(), "refresh failed")) {
			t.Errorf("HTTP %d: want the cached index and a warning, got %v, %v, %q", tc.status, pages, err, warn.String())
		}
		if !tc.wantStale && (err == nil || !strings.Contains(err.Error(), "404")) {
			t.Errorf("HTTP %d: want the 404, got %v, %v", tc.status, pages, err)
		}
		srv.Close()
	}
}

func TestFetch_httpErrorIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	f := &Fetcher{HTTP: srv.Client(), CacheDir: t.TempDir(), BaseIndex: srv.URL, BasePages: srv.URL + "/"}

	if _, err := f.Pages(false); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("expected the status in the error, got: %v", err)
	}
}
