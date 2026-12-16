package cli

import (
	"runtime"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/version"
)

func cliCmd(root *cobra.Command) *cobra.Command {
	c := &cobra.Command{Use: "cli", Short: "Find tpfn commands"}
	var limit int
	search := &cobra.Command{
		Use:   "search <what you want to do>",
		Short: "Find the commands for a task (works offline, no credentials)",
		Long:  "Search all tpfn commands by intent. Returns up to five matches as JSON with the command, a summary and its usage. Then run <command> --help for details.",
		Example: `  tpfn cli search "upload a new build"
  tpfn cli search "verify callback signature"`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return output.Std.JSON(searchCommands(root, strings.Join(args, " "), limit))
		},
	}
	search.Flags().IntVar(&limit, "limit", 5, "how many results")
	c.AddCommand(with(search, &Schema{API: "local"}, "search find command discover help how"))
	return c
}

type searchResult struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
	Usage   string `json:"usage"`
	score   float64
}

func normalize(w string) string {
	w = strings.ToLower(strings.Trim(w, `"'.,:;!?()[]{}`))
	if len(w) > 4 && strings.HasSuffix(w, "ies") {
		return w[:len(w)-3] + "y"
	}
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		return w[:len(w)-1]
	}
	return w
}

func words(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r > 0x7f)
	})
	out := make([]string, 0, len(f))
	for _, w := range f {
		if w = normalize(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

var stopWords = map[string]bool{"a": true, "an": true, "the": true, "to": true, "of": true, "for": true, "my": true, "i": true, "how": true, "do": true, "and": true, "with": true, "in": true, "on": true, "it": true, "is": true, "can": true, "from": true}

// phrases that mean one word
var phrases = strings.NewReplacer("log in", "login", "sign in", "login", "log out", "logout", "sign out", "logout", "api key", "apikey", "sig key", "sigkey", "save data", "savedata")

func searchCommands(root *cobra.Command, query string, limit int) []searchResult {
	q := []string{}
	for _, w := range words(phrases.Replace(strings.ToLower(query))) {
		if !stopWords[w] {
			q = append(q, w)
		}
	}
	var results []searchResult
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, s := range c.Commands() {
			if s.Hidden || s.Name() == "help" || s.Name() == "completion" {
				continue
			}
			if s.Runnable() && !s.HasAvailableSubCommands() {
				path := strings.TrimPrefix(s.CommandPath(), "tpfn ")
				fields := []struct {
					text   string
					weight float64
				}{
					{path + " " + strings.Join(s.Aliases, " "), 10},
					{s.Annotations[annKeywords], 6},
					{s.Short, 4},
					{s.Long, 1},
				}
				score := 0.0
				matched := 0
				for _, w := range q {
					best := 0.0
					for _, f := range fields {
						for _, fw := range words(f.text) {
							switch {
							case fw == w:
								best = max(best, f.weight)
							case len(w) >= 4 && (strings.HasPrefix(fw, w) || strings.HasPrefix(w, fw) && len(fw) >= 4):
								best = max(best, f.weight/2)
							}
						}
					}
					if best > 0 {
						matched++
					}
					score += best
				}
				if score > 0 {
					score *= float64(matched) / float64(len(q))
					// Between equal matches, prefer the command whose own name the
					// query covers best ("purchases list" over "api purchases list").
					pathWords := words(strings.ReplaceAll(path, "-", " "))
					covered := 0
					for _, pw := range pathWords {
						for _, w := range q {
							if pw == w {
								covered++
								break
							}
						}
					}
					if len(pathWords) > 0 {
						score += float64(covered) / float64(len(pathWords))
					}
					// and then the one that only reads
					if sc := schemaOf(s); sc != nil && (sc.Method == "GET" || sc.API == "local") {
						score += 0.01
					}
					results = append(results, searchResult{Command: s.CommandPath(), Summary: s.Short, Usage: s.UseLine(), score: score})
				}
			}
			walk(s)
		}
	}
	walk(root)
	sort.SliceStable(results, func(i, j int) bool { return results[i].score > results[j].score })
	if len(results) > limit {
		results = results[:limit]
	}
	if results == nil {
		results = []searchResult{}
	}
	return results
}

type flagInfo struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Default string `json:"default,omitempty"`
	Usage   string `json:"usage"`
}

func schemaCmd(root *cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "schema <command...>",
		Short:   "Show the HTTP request a command makes and its flags, as JSON",
		Example: "  tpfn schema builds upload\n  tpfn schema api leaderboard post",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] == "tpfn" {
				args = args[1:]
			}
			target, rest, err := root.Find(args)
			if err != nil || len(rest) > 0 || target == root {
				return output.New(output.ExitNotFound, "command_not_found", "No command tpfn "+strings.Join(args, " ")+".", `Run tpfn cli search "<what you want to do>".`)
			}
			flags := []flagInfo{}
			target.LocalFlags().VisitAll(func(f *pflag.Flag) {
				if f.Hidden || f.Name == "help" {
					return
				}
				flags = append(flags, flagInfo{Name: "--" + f.Name, Type: f.Value.Type(), Default: f.DefValue, Usage: f.Usage})
			})
			s := schemaOf(target)
			if s == nil {
				s = &Schema{API: "local"}
			}
			return output.Std.JSON(map[string]any{
				"command": target.CommandPath(),
				"usage":   target.UseLine(),
				"summary": target.Short,
				"request": s,
				"flags":   flags,
			})
		},
	}
	return with(cmd, &Schema{API: "local"}, "schema request http api endpoint parameters flags")
}

func versionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show the tpfn version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return output.Std.JSON(map[string]string{
				"version": version.Get(), "commit": version.Revision(), "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
			})
		},
	}
	return with(cmd, &Schema{API: "local"}, "version update")
}

// truncate cuts s to n runes.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
