package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/plivo/plivo-cli/internal/docs"
	"github.com/plivo/plivo-cli/internal/output"
	"github.com/spf13/cobra"
)

// `plivo docs` reads the docs site's own llms.txt, sitemap and per-page Markdown, so it
// needs no credentials and no server-side search. Deliberately does not call
// getClient — asking someone to log in to read public docs would be absurd, and
// it means this works in a fresh container or CI job.

var (
	docsLimit   int
	docsRefresh bool

	docsFetcherForTest *docs.Fetcher
)

var docsCmd = &cobra.Command{
	Use:   "docs",
	Short: "Read the Plivo docs from the terminal",
	Long: `Read the Plivo documentation without leaving the shell.

Backed by the docs site's own machine-readable files (llms.txt, sitemap.xml and
each page's Markdown), so no credentials are needed. A search reads every page
once and caches the text under ~/.plivo/cache for a day; pass --refresh to
re-fetch.`,
	Args: cobra.NoArgs,
	RunE: groupRunE,
}

var docsSearchCmd = &cobra.Command{
	Use:   "search <keywords...>",
	Short: "Search the docs full text",
	Long: `Search every documentation page.

This covers every page in the site's sitemap, including pages that "plivo docs
list" does not show. The first search of the day reads all of them (up to 30
seconds); later ones use the cache. Pages are ranked by how many of your words
they match: pages matching more words come first, and ties go to the page where
the words appear more often. Matching is case-insensitive and substring-based,
so partial words and API field names both work.`,
	Example: `  plivo docs search audio streaming
  plivo docs search bidirectional
  plivo docs search 10dlc brand registration -o json`,
	Args: cobra.MinimumNArgs(1),
	RunE: runDocsSearch,
}

var docsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the pages in the docs index",
	Long: `List the pages in the docs site's index (llms.txt): title and URL, plus a
one-line summary with -o json.

The index shows about a third of the site. "plivo docs search" reads every page,
and "plivo docs show <path>" prints any page by its path.`,
	Args: cobra.NoArgs,
	RunE: runDocsList,
}

var docsShowCmd = &cobra.Command{
	Use:   "show <path-or-title>",
	Short: "Print one documentation page",
	Long: `Print a page's full text.

The reference can be a URL, a path such as voice/api/calls, or a page title. A
path or URL is read from the docs site directly; a title, or a path that is not
a page, is looked up in the index and the most specific match wins.`,
	Example: `  plivo docs show voice/api/calls
  plivo docs show "Account API"`,
	Args: cobra.ExactArgs(1),
	RunE: runDocsShow,
}

func init() {
	docsSearchCmd.Flags().IntVar(&docsLimit, "limit", 10, "maximum results")
	docsCmd.PersistentFlags().BoolVar(&docsRefresh, "refresh", false, "bypass the cache and re-fetch")
	docsCmd.AddCommand(docsSearchCmd, docsListCmd, docsShowCmd)
	rootCmd.AddCommand(docsCmd)
}

func docsFetcher() *docs.Fetcher {
	if docsFetcherForTest != nil {
		return docsFetcherForTest
	}
	f := docs.New()
	if quietFlag {
		f.Warn, f.Progress = nil, nil
	}
	return f
}

// docsDryRun reports whether --dry-run is set, after printing what the command
// would read: it fetches nothing and leaves the cache alone.
func docsDryRun(urls ...string) bool {
	if dryRunFlag {
		for _, u := range urls {
			fmt.Fprintf(os.Stderr, "[dry-run] GET %s\n", u)
		}
	}
	return dryRunFlag
}

func runDocsSearch(cmd *cobra.Command, args []string) error {
	f := docsFetcher()
	reads := []string{f.BaseIndex}
	if f.BaseSitemap != "" {
		reads = append(reads, f.BaseSitemap)
	}
	if docsDryRun(append(reads, f.BasePages+"<each page in the index and the sitemap>.md")...) {
		return nil
	}
	matches, err := f.Search(args, docsLimit, docsRefresh)
	if err != nil {
		return err
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONSuccess(os.Stdout, matches, map[string]any{"count": len(matches)})
	}
	if len(matches) == 0 {
		fmt.Fprintf(os.Stderr, "No docs matched %q.\n", strings.Join(args, " "))
		return nil
	}
	for _, m := range matches {
		fmt.Printf("%s\n  %s\n", m.Title, m.Source)
		if m.Snippet != "" {
			fmt.Printf("  %s\n", m.Snippet)
		}
		fmt.Println()
	}
	return nil
}

func runDocsList(cmd *cobra.Command, args []string) error {
	if docsDryRun(docsFetcher().BaseIndex) {
		return nil
	}
	pages, err := docsFetcher().Index(docsRefresh)
	if err != nil {
		return err
	}
	if pages == nil {
		pages = []docs.Page{} // -o json: [] rather than null
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONSuccess(os.Stdout, pages, map[string]any{"count": len(pages)})
	}
	rows := [][]string{{"TITLE", "URL"}}
	for _, p := range pages {
		rows = append(rows, []string{p.Title, p.Source})
	}
	return output.Table(os.Stdout, rows)
}

func runDocsShow(cmd *cobra.Command, args []string) error {
	if docsDryRun(docsFetcher().BasePages + "<page>.md") {
		return nil
	}
	page, err := docsFetcher().Get(args[0], docsRefresh)
	if err != nil {
		return err
	}
	if effectiveFormat() == output.FormatJSON {
		return output.JSONSuccess(os.Stdout, page, nil)
	}
	fmt.Printf("# %s\n%s\n\n%s\n", page.Title, page.Source, page.Body)
	return nil
}
