// Package cli defines tpfn's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tapfuncojp/tapfun-cli/internal/output"
	"github.com/tapfuncojp/tapfun-cli/internal/version"
)

// agentBanner is printed at the top of the root and group help. It is the
// first thing an agent sees when it runs `tpfn --help`.
const agentBanner = `AGENTS: do not explore commands with nested --help. Start with
  tpfn cli search "<what you want to do>"
It returns up to five matching commands as JSON. Then run "<command> --help".
For the HTTP request a command makes, run "tpfn schema <command>", or add --dry-run.
Results are JSON on stdout. Errors are {"error":{"code","message","hint"}} on stderr.
`

// Globals are the persistent flags.
type Globals struct {
	Profile  string
	Host     string
	App      string
	DryRun   bool
	Quiet    bool
	Force    bool
	Progress string
	Fields   string
}

// NewRoot builds the command tree.
func NewRoot() (*cobra.Command, *Globals) {
	g := &Globals{}
	root := &cobra.Command{
		Use:   "tpfn",
		Short: "Command-line tool for TapFun publishers",
		Long: agentBanner + `
tpfn manages your games on TapFun (cloud gaming and Web Apps):
builds, app settings, credentials, the Web API, signatures and callbacks, and the
integration spec on https://tapfun.dev.

Authentication (in this order):
  1. TAPFUN_PUBLISHER_TOKEN      a publisher token from the Publisher Console (for CI)
  2. the profile's login         tpfn auth login (selected by --profile, TPFN_PROFILE,
                                 a directory bound with tpfn auth activate, or "default")
App credentials for the Web API and signatures:
  TAPFUN_BEARER_TOKEN / TAPFUN_SIG_KEY, or saved with tpfn apps credentials <app> --save
Host: tpfn has no default host. Give it once at setup (tpfn auth login --host <TapFun host>);
it is kept in the profile. --host and TAPFUN_HOST override it.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Get(),
	}
	root.SetVersionTemplate(`{{.Version}}` + "\n")
	pf := root.PersistentFlags()
	pf.StringVar(&g.Profile, "profile", "", "auth profile to use (env TPFN_PROFILE)")
	pf.StringVar(&g.Host, "host", "", "TapFun host, e.g. https://tapfun.co.jp (env TAPFUN_HOST)")
	pf.StringVar(&g.App, "app", "", "app ID or path for app commands (env TAPFUN_APP)")
	pf.BoolVar(&g.DryRun, "dry-run", false, "print the HTTP request as JSON instead of sending it (needs no credentials)")
	pf.BoolVarP(&g.Quiet, "quiet", "q", false, "suppress notices and progress on stderr (env TPFN_QUIET=1)")
	pf.StringVar(&g.Progress, "progress", "", "how notices and progress go to stderr: text (default) or json, one JSON object per line (env TPFN_PROGRESS)")
	pf.StringVar(&g.Fields, "fields", "", "print only these fields of the result, comma-separated (of each row of a list), e.g. id,amount,createdAt")
	pf.BoolVar(&g.Force, "force", false, "do not ask for confirmation (required for destructive commands without a terminal)")

	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		if g.Quiet {
			output.Std.Quiet = true
		}
		if g.Fields != "" {
			for _, f := range strings.Split(g.Fields, ",") {
				if f = strings.TrimSpace(f); f != "" {
					output.Std.Fields = append(output.Std.Fields, f)
				}
			}
		}
		switch g.Progress {
		case "json":
			output.Std.JSONEvents = true
		case "text":
			output.Std.JSONEvents = false
		}
	}
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return output.Usage(err.Error(), "Run `"+cmd.CommandPath()+" --help`.")
	})

	add := func(cmds ...*cobra.Command) { root.AddCommand(cmds...) }
	add(
		authCmd(g),
		appsCmd(g),
		buildsCmd(g),
		savedataCmd(g),
		eventsCmd(g),
		statsCmd(g),
		salesCmd(g),
		purchasesCmd(g),
		subscriptionsCmd(g),
		subscriptionEventsCmd(g),
		playersCmd(g),
		energyCmd(g),
		timesCmd(g),
		leaderboardsCmd(g),
		viaPublisherUsersCmd(g),
		mediaCmd(g),
		webapiCmd(g),
		signCmd(g),
		callbackCmd(g),
		docsCmd(g),
		agentCmd(g),
		cliCmd(root),
		schemaCmd(root),
		versionCmd(),
	)
	// stdout carries results, --version and completion scripts; help goes to
	// stderr. Set before the completion command, which keeps the writer it sees.
	root.SetOut(output.Std.Out)
	root.SetErr(os.Stderr)
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, a []string) {
		c.SetOut(os.Stderr)
		help(c, a)
	})
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		if c.HasSubCommands() && c.Long == "" {
			c.Long = agentBanner + "\n" + c.Short
		}
		requireSubcommand(c)
	}
	return root, g
}

// requireSubcommand makes a group without a subcommand an error rather than
// printing help on stdout (stdout is reserved for JSON results).
func requireSubcommand(c *cobra.Command) {
	if !c.HasSubCommands() {
		return
	}
	if c.RunE == nil && c.Run == nil {
		c.Args = cobra.ArbitraryArgs
		c.RunE = func(cmd *cobra.Command, args []string) error {
			names := []string{}
			for _, s := range cmd.Commands() {
				if s.IsAvailableCommand() {
					names = append(names, s.Name())
				}
			}
			msg := fmt.Sprintf("%s needs a subcommand: %s", cmd.CommandPath(), strings.Join(names, ", "))
			if len(args) > 0 {
				msg = fmt.Sprintf("unknown command %q for %s (subcommands: %s)", args[0], cmd.CommandPath(), strings.Join(names, ", "))
			}
			return output.Usage(msg, `Run tpfn cli search "<what you want to do>".`)
		}
	}
	for _, s := range c.Commands() {
		requireSubcommand(s)
	}
}

// Execute runs tpfn and returns the process exit code.
func Execute(ctx context.Context, args []string) int {
	root, _ := NewRoot()
	root.SetArgs(args)

	cmd, err := root.ExecuteContextC(ctx)
	if err == nil || errors.Is(err, errDryRun) {
		return output.ExitOK
	}
	var oe *output.Error
	if !errors.As(err, &oe) {
		msg := err.Error()
		switch {
		case strings.HasPrefix(msg, "unknown command"), strings.HasPrefix(msg, "unknown flag"),
			strings.HasPrefix(msg, "unknown shorthand flag"), strings.Contains(msg, "arg(s)"),
			strings.HasPrefix(msg, "required flag"), strings.HasPrefix(msg, "invalid argument"):
			hint := `Run tpfn cli search "<what you want to do>".`
			if cmd != nil && cmd != root && !strings.HasPrefix(msg, "unknown command") {
				hint = "Run `" + cmd.CommandPath() + " --help`."
			}
			err = output.Usage(msg, hint)
		}
	}
	return output.Std.Fail(err)
}
