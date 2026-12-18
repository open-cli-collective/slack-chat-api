// Package cmdutil holds cobra helpers shared by the command packages.
package cmdutil

import "github.com/spf13/cobra"

// Quiet stops cobra from printing an error and the usage text. The root command
// then prints the error alone, or nothing for an error that reports itself as
// silent. QuietRunErrors calls it before every RunE, so a command calls it
// itself only where an earlier hook (Args, a flag error func) reports its own
// error.
func Quiet(cmd *cobra.Command) {
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
}

// QuietRunErrors makes every command in cmd's tree quiet once its RunE starts:
// by then the flags and arguments parsed, so a failure is a runtime error that
// the root command prints alone. Flag and argument errors still print usage.
// It wraps the RunE each command has when called, so call it once the tree is
// complete.
func QuietRunErrors(cmd *cobra.Command) {
	if run := cmd.RunE; run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			Quiet(c)
			return run(c, args)
		}
	}
	for _, c := range cmd.Commands() {
		QuietRunErrors(c)
	}
}
