// Package cmdutil holds cobra helpers shared by the command packages.
package cmdutil

import "github.com/spf13/cobra"

// Quiet stops cobra from printing an error and the usage text. The root command
// then prints the error alone, or nothing for an error that reports itself as
// silent. The root command calls it before every RunE, so a command needs it
// only where an earlier hook (Args, a flag error func) reports its own error,
// or to stay quiet in a test that runs it without the root.
func Quiet(cmd *cobra.Command) {
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
}
