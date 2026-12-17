// Package docs reads the Plivo documentation from the docs site's own
// machine-readable files, so `plivo docs` needs no API credentials and no
// server-side search.
//
// Three sources, all public, all under https://plivo.com/docs/:
//
//	llms.txt        ~20KB  one line per page: title, URL, one-line summary (the index)
//	sitemap.xml     ~50KB  every page of the site, with no titles
//	<page URL>.md   ~13KB  one page's text as Markdown (every page has one)
//
// The index lists about a third of the pages, and the site no longer publishes
// one file with every page (llms-full.txt), so a search reads each page of the
// index and the sitemap once and keeps the result in ~/.plivo/cache for a day;
// `show` reads just the one page it is asked for.
package docs

import (
	"bufio"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// docsRoot is where every page lives and the form of every Source URL.
	docsRoot = "https://plivo.com/docs/"
	indexURL = docsRoot + "llms.txt"
	// sitemapURL lists every page, the ones the index leaves out too.
	sitemapURL = docsRoot + "sitemap.xml"

	// corpusName is the cached text of every page, in the "# Title" / "Source:
	// url" layout parsePages reads.
	corpusName = "docs-corpus.txt"

	// The docs change far slower than a day, and a stale hit is harmless: the
	// Source URL is always printed so the reader can see the live page.
	cacheTTL = 24 * time.Hour

	// Refuse an implausibly large body rather than filling the disk.
	maxDownload = 64 << 20

	// Pages read at once when a search builds the corpus. About 375 pages take
	// about 20 s at 16; every one answered 200 at that rate.
	fetchWorkers = 16
)

// Page is one documentation page.
type Page struct {
	Title   string `json:"title"`
	Source  string `json:"source"`
	Summary string `json:"summary,omitempty"`
	Body    string `json:"body,omitempty"`
}

// Match is a search hit: the page plus the line that matched.
type Match struct {
	Title   string `json:"title"`
	Source  string `json:"source"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
}

// Fetcher retrieves and caches the docs.
type Fetcher struct {
	HTTP     *http.Client
	CacheDir string
	// BaseIndex is the index's URL, BaseSitemap the sitemap's ("" reads no
	// sitemap) and BasePages the URL every page path is added to (it ends in a
	// slash). All three are overridable for tests.
	BaseIndex   string
	BaseSitemap string
	BasePages   string
	// Warn, when set, is told that a fetch failed and the cache was shown, or
	// that some pages could not be read.
	Warn io.Writer
	// Progress, when set, is told that a search is reading every page.
	Progress io.Writer
}

// New returns a Fetcher writing to ~/.plivo/cache.
func New() *Fetcher {
	dir := ""
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, ".plivo", "cache")
	}
	return &Fetcher{
		HTTP:        &http.Client{Timeout: 60 * time.Second},
		CacheDir:    dir,
		BaseIndex:   indexURL,
		BaseSitemap: sitemapURL,
		BasePages:   docsRoot,
		Warn:        os.Stderr,
		Progress:    os.Stderr,
	}
}

func (f *Fetcher) cachePath(name string) string {
	if f.CacheDir == "" {
		return ""
	}
	return filepath.Join(f.CacheDir, name)
}

// statusError is a reply other than 200.
type statusError struct {
	URL  string
	Code int
}

func (e *statusError) Error() string { return fmt.Sprintf("fetching %s: HTTP %d", e.URL, e.Code) }

// get downloads url.
func (f *Fetcher) get(url string) ([]byte, error) {
	resp, err := f.HTTP.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetching %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{URL: url, Code: resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	return b, nil
}

// fresh reports whether the cache file at path is younger than the TTL.
func fresh(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && time.Since(st.ModTime()) < cacheTTL
}

// stale returns the cache file at path when cause is a failure a cached copy
// may stand in for: the network is down or the server answered 5xx. A 404 is
// the page being gone, so it is not one. It says so, so that a --refresh that
// got nothing new does not pass for one.
func (f *Fetcher) stale(path string, cause error) (string, bool) {
	var se *statusError
	if path == "" || (errors.As(cause, &se) && se.Code < 500) {
		return "", false
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	if f.Warn != nil {
		fmt.Fprintf(f.Warn, "refresh failed (%v); showing the copy cached %s\n", cause, st.ModTime().Format(time.DateTime))
	}
	return string(b), true
}

// store writes the cache file at path.
func store(path string, b []byte) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	// Write via a temp file so a killed download cannot leave a truncated cache
	// that later reads treat as complete.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

// fetch returns the document body, from cache when it is fresh.
func (f *Fetcher) fetch(url, cacheName string, refresh bool) (string, error) {
	path := f.cachePath(cacheName)
	if !refresh && fresh(path) {
		if b, err := os.ReadFile(path); err == nil {
			return string(b), nil
		}
	}
	b, err := f.get(url)
	if err != nil {
		if s, ok := f.stale(path, err); ok {
			return s, nil
		}
		return "", err
	}
	store(path, b)
	return string(b), nil
}

// indexLine is "- [Title](url): summary"; the summary is optional.
var indexLine = regexp.MustCompile(`^- \[([^\]]+)\]\((https?://[^)]+)\)(?:: (.*))?`)

// Index returns every page listed in llms.txt, in document order.
func (f *Fetcher) Index(refresh bool) ([]Page, error) {
	body, err := f.fetch(f.BaseIndex, "llms.txt", refresh)
	if err != nil {
		return nil, err
	}
	var out []Page
	for _, line := range strings.Split(body, "\n") {
		if m := indexLine.FindStringSubmatch(line); m != nil {
			out = append(out, Page{Title: m[1], Source: m[2], Summary: strings.TrimSpace(m[3])})
		}
	}
	return out, nil
}

// sitemapLoc is one <loc> of the sitemap.
var sitemapLoc = regexp.MustCompile(`<loc>\s*([^<\s]+)\s*</loc>`)

// sitemap returns the path of every page the docs sitemap lists.
func (f *Fetcher) sitemap() ([]string, error) {
	b, err := f.get(f.BaseSitemap)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range sitemapLoc.FindAllStringSubmatch(string(b), -1) {
		if rel := pagePath(html.UnescapeString(m[1])); rel != "" {
			out = append(out, rel)
		}
	}
	return out, nil
}

// pathRef is a page path as the docs write it: "voice/api/calls".
var pathRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// Other spellings of the same pages that people paste.
var docsHosts = []string{"https://docs.plivo.com/docs/", "https://www.plivo.com/docs/", docsRoot}

// pagePath turns a URL or path into a page path under the docs root
// ("voice/api/calls"), or "" when ref is a title or anything else.
func pagePath(ref string) string {
	s := strings.TrimSpace(ref)
	for _, h := range docsHosts {
		if rest, ok := strings.CutPrefix(s, h); ok {
			s = rest
			break
		}
	}
	s, _, _ = strings.Cut(s, "#")
	s, _, _ = strings.Cut(s, "?")
	s = strings.TrimSuffix(strings.Trim(s, "/"), ".md")
	if !pathRef.MatchString(s) || strings.Contains(s, "..") {
		return ""
	}
	return s
}

// dropNote drops the quote block every page's Markdown opens with (a pointer to
// the index), so that a search for "documentation" is not a hit on every page.
func dropNote(md string) string {
	lines := strings.Split(md, "\n")
	i := 0
	for i < len(lines) && (strings.HasPrefix(lines[i], ">") || strings.TrimSpace(lines[i]) == "") {
		i++
	}
	return strings.Join(lines[i:], "\n")
}

// splitPage returns a page's title (its first "# " heading, else fallback) and
// the text after it.
func splitPage(md, fallback string) (title, body string) {
	md = dropNote(md)
	first, rest, _ := strings.Cut(md, "\n")
	if t, ok := strings.CutPrefix(first, "# "); ok {
		return strings.TrimSpace(t), strings.TrimSpace(rest)
	}
	return fallback, strings.TrimSpace(md)
}

// page reads one page's Markdown from the docs site.
func (f *Fetcher) page(rel, fallbackTitle string) (*Page, error) {
	b, err := f.get(f.BasePages + rel + ".md")
	if err != nil {
		return nil, err
	}
	if fallbackTitle == "" {
		fallbackTitle = rel
	}
	title, body := splitPage(string(b), fallbackTitle)
	return &Page{Title: title, Source: docsRoot + rel, Body: body}, nil
}

// Pages returns every page, bodies included. The text of every page is cached
// as one file for a day; building it reads each page in the index once.
func (f *Fetcher) Pages(refresh bool) ([]Page, error) {
	path := f.cachePath(corpusName)
	if !refresh && fresh(path) {
		if b, err := os.ReadFile(path); err == nil {
			return parsePages(string(b)), nil
		}
	}
	body, complete, err := f.buildCorpus(refresh)
	if err != nil {
		if s, ok := f.stale(path, err); ok {
			return parsePages(s), nil
		}
		return nil, err
	}
	if complete { // a partial corpus is not kept for a day: the next search retries
		store(path, []byte(body))
	}
	return parsePages(body), nil
}

// buildCorpus reads every page of the index and the sitemap, sixteen at a time,
// and joins them in the layout parsePages reads. complete is false when some
// page, or the sitemap, could not be read.
func (f *Fetcher) buildCorpus(refresh bool) (corpus string, complete bool, err error) {
	index, err := f.Index(refresh)
	if err != nil {
		return "", false, err
	}
	type job struct{ rel, title string }
	var jobs []job
	seen := map[string]bool{}
	for _, p := range index {
		if rel := pagePath(p.Source); rel != "" && !seen[rel] {
			seen[rel] = true
			jobs = append(jobs, job{rel, p.Title})
		}
	}
	// The sitemap adds the pages the index leaves out. One that cannot be read
	// leaves search with the index's pages, and that corpus is not kept, unless
	// the sitemap is gone (404).
	sitemapKept := true
	if f.BaseSitemap != "" {
		rels, err := f.sitemap()
		if err != nil {
			var se *statusError
			sitemapKept = errors.As(err, &se) && se.Code == http.StatusNotFound
			if f.Warn != nil {
				fmt.Fprintf(f.Warn, "the docs sitemap could not be read (%v), so search covers only the pages in the index\n", err)
			}
		}
		for _, rel := range rels {
			if !seen[rel] {
				seen[rel] = true
				jobs = append(jobs, job{rel: rel})
			}
		}
	}
	if len(jobs) == 0 {
		return "", false, fmt.Errorf("the docs index at %s lists no pages", f.BaseIndex)
	}
	if f.Progress != nil {
		fmt.Fprintf(f.Progress, "Reading %d docs pages (the first search of the day, up to 30 s)...\n", len(jobs))
	}

	type result struct {
		page *Page
		err  error
	}
	results := make([]result, len(jobs))
	sem := make(chan struct{}, fetchWorkers)
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			p, err := f.page(j.rel, j.title)
			results[i] = result{p, err}
		}()
	}
	wg.Wait()

	// A page that answers 404 is gone: skipped, and the corpus is still kept, or
	// one dead link in the index would rebuild everything on every search. Any
	// other failure (the network, a 5xx, a 429) may pass, so that corpus is not kept.
	var sb strings.Builder
	failed, gone := 0, 0
	var lastErr error
	for _, r := range results {
		if r.err != nil {
			failed++
			lastErr = r.err
			var se *statusError
			if errors.As(r.err, &se) && se.Code == http.StatusNotFound {
				gone++
			}
			continue
		}
		fmt.Fprintf(&sb, "# %s\nSource: %s\n%s\n\n", r.page.Title, r.page.Source, r.page.Body)
	}
	if failed == len(jobs) {
		return "", false, fmt.Errorf("none of the %d docs pages could be read: %w", len(jobs), lastErr)
	}
	if failed > 0 && f.Warn != nil {
		fmt.Fprintf(f.Warn, "%d of %d docs pages could not be read, so search skips them (last: %v)\n", failed, len(jobs), lastErr)
	}
	return sb.String(), failed == gone && sitemapKept, nil
}

// parsePages splits the corpus on its "# Title" / "Source: url" headers.
func parsePages(body string) []Page {
	var out []Page
	var cur *Page
	var sb strings.Builder
	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(sb.String())
			out = append(out, *cur)
			sb.Reset()
		}
	}
	write := func(line string) {
		if cur != nil {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
	// A page starts at "# Title" only when the next line is "Source: url".
	// Any other "# " line is body text, such as a comment in a code sample.
	var title string
	held := false
	sc := bufio.NewScanner(strings.NewReader(body))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if held {
			held = false
			if strings.HasPrefix(line, "Source: ") {
				flush()
				cur = &Page{Title: strings.TrimSpace(title[2:]), Source: strings.TrimSpace(line[len("Source: "):])}
				continue
			}
			write(title)
		}
		if strings.HasPrefix(line, "# ") {
			title, held = line, true
			continue
		}
		write(line)
	}
	if held {
		write(title)
	}
	flush()
	return out
}

// mdEscape is a Markdown backslash escape. The export writes field names that
// way (subaccount\_auth), so search compares text with the escapes removed.
var mdEscape = regexp.MustCompile(`\\([[:punct:]])`)

func unescape(s string) string { return mdEscape.ReplaceAllString(s, "$1") }

// Search returns the pages that contain at least one keyword. Pages matching
// more distinct keywords come first (a match in the title counts); ties go to
// the page where the keywords appear more often, then to document order.
// Case-insensitive, substring match, so partial words and API field names both
// hit. The line and snippet come from the first keyword the page matched in its
// body.
func (f *Fetcher) Search(keywords []string, limit int, refresh bool) ([]Match, error) {
	lower := make([]string, 0, len(keywords))
	for _, k := range keywords {
		if k = strings.ToLower(strings.TrimSpace(unescape(k))); k != "" && !slices.Contains(lower, k) {
			lower = append(lower, k)
		}
	}
	if len(lower) == 0 {
		return nil, fmt.Errorf("pass at least one keyword")
	}
	pages, err := f.Pages(refresh)
	if err != nil {
		return nil, err
	}

	type scored struct {
		Match
		matched, score int
	}
	var hits []scored
	for _, p := range pages {
		hay := strings.ToLower(unescape(p.Title + "\n" + p.Body))
		h := scored{Match: Match{Title: p.Title, Source: p.Source}}
		for _, k := range lower {
			n := strings.Count(hay, k)
			if n == 0 {
				continue
			}
			h.matched++
			h.score += n
			if h.Line == 0 { // a title-only match has no body line; try the next word
				h.Line, h.Snippet = firstHit(p.Body, k)
			}
		}
		if h.matched > 0 {
			hits = append(hits, h)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].matched != hits[j].matched {
			return hits[i].matched > hits[j].matched
		}
		return hits[i].score > hits[j].score
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Match, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.Match)
	}
	return out, nil
}

// firstHit returns the 1-based line number and trimmed text of the first line
// containing needle, ignoring Markdown escapes. The text is the line as written.
func firstHit(body, needle string) (int, string) {
	for i, line := range strings.Split(body, "\n") {
		if strings.Contains(strings.ToLower(unescape(line)), needle) {
			s := strings.TrimSpace(line)
			if len(s) > 240 {
				s = s[:240] + "…"
			}
			return i + 1, s
		}
	}
	return 0, ""
}

// Get returns the page whose Source URL or title best matches ref. ref may be a
// full URL, a path such as "voice/api/calls", or a title. A path is read from
// the docs site directly, which reaches pages the index does not list; a title,
// or a path that is not a page, is looked up in the index. It reads one page
// and never builds the corpus.
func (f *Fetcher) Get(ref string, refresh bool) (*Page, error) {
	if rel := pagePath(ref); rel != "" {
		p, err := f.page(rel, "")
		if err == nil {
			return p, nil
		}
		var se *statusError
		if !errors.As(err, &se) || se.Code != http.StatusNotFound {
			return nil, err
		}
	}
	index, err := f.Index(refresh)
	if err != nil {
		return nil, err
	}
	if m, ok := matchIndex(index, ref); ok {
		if rel := pagePath(m.Source); rel != "" {
			return f.page(rel, m.Title)
		}
	}
	return nil, fmt.Errorf("no doc matching %q — try `plivo docs search %s`", ref, ref)
}

// matchIndex finds the index entry for ref. Exact source or title first, then a
// path-fragment match, so a specific ref never loses to a longer page that
// merely contains it.
func matchIndex(index []Page, ref string) (Page, bool) {
	needle := strings.ToLower(strings.Trim(ref, "/"))
	for _, p := range index {
		if strings.ToLower(p.Source) == needle || strings.ToLower(p.Title) == needle {
			return p, true
		}
	}
	for _, p := range index {
		if strings.Contains(strings.ToLower(p.Source), needle) {
			return p, true
		}
	}
	for _, p := range index {
		if strings.Contains(strings.ToLower(p.Title), needle) {
			return p, true
		}
	}
	return Page{}, false
}
