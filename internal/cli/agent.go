package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
)

const (
	agentBegin = "<!-- tpfn:begin (written by `tpfn agent setup`; it replaces what is between these lines) -->"
	agentEnd   = "<!-- tpfn:end -->"
)

// agentInstructions is what `tpfn agent setup` puts in a project's AGENTS.md.
const agentInstructions = `## TapFun (tpfn)

Use the ` + "`tpfn`" + ` CLI for TapFun work: builds, app settings, sales and records, the Web API, callbacks and the integration spec.

- Find the command first: ` + "`tpfn cli search \"<task>\"`" + `. See the request with ` + "`tpfn schema <command>`" + ` or ` + "`--dry-run`" + `.
- Results are JSON on stdout. Errors are ` + "`{\"error\":{\"code\",\"message\",\"hint\"}}`" + ` on stderr: follow the hint.
- Log in with ` + "`tpfn auth login --start`" + `, show the URL and code to the user, and after they approve run ` + "`tpfn auth login --finish`" + `. The first login of a profile needs ` + "`--host`" + `.
- ` + "`tpfn apps credentials`" + ` sends a code by email: ask the user for it and run the command again with ` + "`--code`" + `.
- Do not pass ` + "`--force`" + ` (release, delete, removing keys or images) without the user's OK.
- For long waits use ` + "`--progress json`" + `; for lists, ` + "`--fields`" + ` and ` + "`--all`" + `.
- The spec: ` + "`tpfn docs search \"<topic>\"`" + `, then ` + "`tpfn docs get <page>#<section>`" + `.`

func agentCmd(g *Globals) *cobra.Command {
	c := &cobra.Command{Use: "agent", Short: "Set up AI coding agents (Claude Code, Codex, Cursor, ...) to use tpfn"}
	var file string
	var print bool
	setup := &cobra.Command{
		Use:   "setup",
		Short: "Write instructions for AI coding agents on how to use tpfn into the project's AGENTS.md",
		Long: `Writes a short section on how to use tpfn (find commands, log in, email codes, confirmations,
the spec) into AGENTS.md in the current directory, between tpfn's own marker lines. Running it again
replaces that section and leaves the rest of the file alone. --file picks another file (CLAUDE.md,
.cursor/rules/tapfun.md, ...); --print only prints the section.`,
		Example: "  tpfn agent setup\n  tpfn agent setup --file CLAUDE.md",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			block := agentBegin + "\n" + agentInstructions + "\n" + agentEnd + "\n"
			if print {
				_, err := output.Std.Out.Write([]byte(block))
				return err
			}
			action, err := writeAgentBlock(file, block)
			if err != nil {
				return err
			}
			abs, _ := filepath.Abs(file)
			return output.Std.JSON(map[string]string{"file": abs, "action": action})
		},
	}
	setup.Flags().StringVar(&file, "file", "AGENTS.md", "the file to write the section into")
	setup.Flags().BoolVar(&print, "print", false, "print the section instead of writing it")
	c.AddCommand(with(setup, &Schema{API: "local", Notes: []string{"action: created (new file), added (appended to the file), updated (section replaced) or unchanged."}},
		"agent ai claude code codex cursor instructions AGENTS.md CLAUDE.md setup rules teach"))
	return c
}

// writeAgentBlock puts block into file: replacing the section between the
// markers, appending it, or creating the file.
func writeAgentBlock(file, block string) (string, error) {
	old, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return "", err
		}
		return "created", os.WriteFile(file, []byte(block), 0o644)
	case err != nil:
		return "", err
	}
	s := string(old)
	i := strings.Index(s, "<!-- tpfn:begin")
	j := strings.Index(s, agentEnd)
	if i >= 0 && j > i {
		end := j + len(agentEnd)
		if end < len(s) && s[end] == '\n' {
			end++
		}
		updated := s[:i] + block + s[end:]
		if updated == s {
			return "unchanged", nil
		}
		return "updated", os.WriteFile(file, []byte(updated), 0o644)
	}
	sep := "\n"
	if s != "" && !strings.HasSuffix(s, "\n") {
		sep = "\n\n"
	}
	if s == "" {
		sep = ""
	}
	return "added", os.WriteFile(file, []byte(s+sep+block), 0o644)
}
