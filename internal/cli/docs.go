package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/api"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

// The developer portal publishes each spec as Markdown at /<lang>/<page>/index.md.
// list and search read the pages below; --page reads one page by name, which
// may be a page TapFun gave you that is not linked from the portal.
var docPages = []struct {
	Name, Title string
}{
	{"cloudgaming", "Cloud gaming"},
	{"webapp", "Web App"},
}

var pageNameRE = regexp.MustCompile(`^[a-z0-9-]+$`)

// pagesFor returns the pages to read: the one named, or all of docPages.
func pagesFor(page string) ([]string, error) {
	if page != "" {
		if !pageNameRE.MatchString(page) {
			return nil, output.New(output.ExitNotFound, "doc_not_found", "No spec page "+page+".", "Pages: cloudgaming, webapp.")
		}
		return []string{page}, nil
	}
	var out []string
	for _, p := range docPages {
		out = append(out, p.Name)
	}
	return out, nil
}

func pageTitle(name string) string {
	for _, p := range docPages {
		if p.Name == name {
			return p.Title
		}
	}
	return name
}

func docsBase() string {
	if b := os.Getenv("TAPFUN_DOCS_URL"); b != "" {
		return strings.TrimRight(b, "/")
	}
	return "https://tapfun.dev"
}

type section struct {
	Page   string
	Anchor string
	Title  string
	Level  int
	Body   string
}

var headingRE = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*\{#([A-Za-z0-9_-]+)\}\s*$`)

func fetchDoc(ctx context.Context, lang, page string) (string, error) {
	u := fmt.Sprintf("%s/%s/%s/index.md", docsBase(), lang, page)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", api.UserAgent())
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", output.New(output.ExitNetwork, "network", err.Error(), "")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", output.New(output.ExitNotFound, "doc_not_found", fmt.Sprintf("%s: HTTP %d", u, res.StatusCode), "Run `tpfn docs list`.")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return string(b), err
}

// sections splits a page at headings that carry an {#anchor}.
func sections(page, md string) []section {
	var out []section
	var cur *section
	var body strings.Builder
	inCode := false
	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(body.String())
			out = append(out, *cur)
		}
		body.Reset()
	}
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inCode = !inCode
		}
		if !inCode {
			if m := headingRE.FindStringSubmatch(line); m != nil {
				flush()
				cur = &section{Page: page, Anchor: m[3], Title: m[2], Level: len(m[1])}
			}
		}
		body.WriteString(line + "\n")
	}
	flush()
	return out
}

// sectionText returns the section with its subsections.
func sectionText(all []section, anchor string) (string, bool) {
	for i, s := range all {
		if s.Anchor != anchor {
			continue
		}
		var b strings.Builder
		b.WriteString(s.Body + "\n")
		for _, t := range all[i+1:] {
			if t.Level <= s.Level {
				break
			}
			b.WriteString("\n" + t.Body + "\n")
		}
		return b.String(), true
	}
	return "", false
}

func docsCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "docs", Short: "Read the integration spec from the developer portal (tapfun.dev)"}
	var lang, onlyPage string
	c.PersistentFlags().StringVar(&lang, "lang", "en", "en or ja")

	list := &cobra.Command{
		Use:   "list",
		Short: "List the spec pages and their sections",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			names, err := pagesFor(onlyPage)
			if err != nil {
				return err
			}
			pages := []map[string]any{}
			for _, name := range names {
				md, err := fetchDoc(cmd.Context(), lang, name)
				if err != nil {
					return err
				}
				secs := []map[string]string{}
				for _, s := range sections(name, md) {
					if s.Level <= 3 {
						secs = append(secs, map[string]string{"id": name + "#" + s.Anchor, "title": s.Title})
					}
				}
				pages = append(pages, map[string]any{"page": name, "title": pageTitle(name), "url": fmt.Sprintf("%s/%s/%s/", docsBase(), lang, name), "sections": secs})
			}
			return output.Std.JSON(map[string]any{"pages": pages})
		},
	}

	get := &cobra.Command{
		Use:     "get <page>[#section]",
		Short:   "Print a spec page or one section of it as Markdown",
		Long:    "Print a page (cloudgaming, webapp) or one section (page#anchor, e.g. webapp#callback-api) of the spec as Markdown on stdout. Find sections with tpfn docs search.",
		Example: "  tpfn docs get webapp#purchaseitem-sig\n  tpfn docs get cloudgaming#runtime-launch-params --lang ja",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			page, anchor, _ := strings.Cut(args[0], "#")
			md, err := fetchDoc(cmd.Context(), lang, page)
			if err != nil {
				return err
			}
			if anchor == "" {
				_, err := io.WriteString(os.Stdout, md)
				return err
			}
			text, ok := sectionText(sections(page, md), anchor)
			if !ok {
				return output.New(output.ExitNotFound, "section_not_found", "No section #"+anchor+" in "+page+".", "Run `tpfn docs search <words>` or `tpfn docs list`.")
			}
			_, err = io.WriteString(os.Stdout, text)
			return err
		},
	}

	var limit int
	search := &cobra.Command{
		Use:   "search <words>",
		Short: "Find spec sections about something",
		Example: `  tpfn docs search "callback signature"
  tpfn docs search "save data"`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			words := strings.Fields(strings.ToLower(strings.Join(args, " ")))
			type hit struct {
				ID      string `json:"id"`
				Title   string `json:"title"`
				URL     string `json:"url"`
				Snippet string `json:"snippet"`
				score   int
			}
			names, err := pagesFor(onlyPage)
			if err != nil {
				return err
			}
			var hits []hit
			for _, name := range names {
				md, err := fetchDoc(cmd.Context(), lang, name)
				if err != nil {
					return err
				}
				for _, s := range sections(name, md) {
					title, body := strings.ToLower(s.Title), strings.ToLower(s.Body)
					score, all := 0, true
					for _, w := range words {
						t, b := strings.Count(title, w), strings.Count(body, w)
						if t+b == 0 && !strings.Contains(strings.ToLower(s.Anchor), w) {
							all = false
						}
						score += 5*t + b
						if strings.Contains(strings.ToLower(s.Anchor), w) {
							score += 3
						}
					}
					if score == 0 {
						continue
					}
					if all {
						score += 10
					}
					hits = append(hits, hit{ID: name + "#" + s.Anchor, Title: s.Title, URL: fmt.Sprintf("%s/%s/%s/#%s", docsBase(), lang, name, s.Anchor),
						Snippet: snippet(s.Body, words), score: score})
				}
			}
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
			if len(hits) > limit {
				hits = hits[:limit]
			}
			if hits == nil {
				hits = []hit{}
			}
			return output.Std.JSON(map[string]any{"results": hits, "next": "tpfn docs get <id>"})
		},
	}
	search.Flags().IntVar(&limit, "limit", 5, "how many results")
	c.PersistentFlags().StringVar(&onlyPage, "page", "", "only this page (cloudgaming, webapp, or another page you were given)")

	c.AddCommand(
		with(list, &Schema{API: "external", Method: "GET", Path: "https://tapfun.dev/{lang}/{page}/index.md"}, "docs documentation spec pages sections portal"),
		with(get, &Schema{API: "external", Method: "GET", Path: "https://tapfun.dev/{lang}/{page}/index.md"}, "docs read spec section specification how does it work reference"),
		with(search, &Schema{API: "external", Method: "GET", Path: "https://tapfun.dev/{lang}/{page}/index.md"}, "docs search spec find documentation how to question"),
	)
	return c
}

func snippet(body string, words []string) string {
	lines := strings.Split(body, "\n")
	for _, l := range lines[1:] {
		ll := strings.ToLower(l)
		for _, w := range words {
			if strings.Contains(ll, w) {
				return truncate(strings.TrimSpace(l), 200)
			}
		}
	}
	if len(lines) > 2 {
		return truncate(strings.TrimSpace(lines[2]), 200)
	}
	return ""
}
