package cli

import "github.com/spf13/cobra"

// allCommands returns the runnable leaf commands.
func allCommands(c *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, s := range c.Commands() {
		if s.Name() == "help" {
			continue
		}
		if s.HasAvailableSubCommands() {
			out = append(out, allCommands(s)...)
		} else if s.Runnable() {
			out = append(out, s)
		}
	}
	return out
}
