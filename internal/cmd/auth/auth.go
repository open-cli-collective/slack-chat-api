// Package auth holds `slck auth`, the credential diagnostics that are not
// configuration: today `auth key`, the family's auth-key/v1 read.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/authkey"
	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/cmdutil"
	"github.com/open-cli-collective/slack-chat-api/internal/codesign"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

// NewCmd creates the auth command.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "Check how slck reads its credentials",
	}
	cmd.AddCommand(newKeyCmd(nil))
	return cmd
}

type keyOptions struct {
	json     bool
	noDialog bool
	wait     int
}

// opener returns the reader for the token this run would use. Tests inject
// one; nil opens the real store.
type opener func(key string) (keychain.ItemReader, func(), error)

func openStore(key string) (keychain.ItemReader, func(), error) {
	// OpenNoMigrate: the one-time legacy migration reads other items, and
	// this command reads exactly one.
	st, err := keychain.OpenNoMigrate()
	if err != nil {
		return nil, nil, err
	}
	r, err := st.ItemReader(key)
	if err != nil {
		_ = st.Close()
		return nil, nil, err
	}
	return r, func() { _ = st.Close() }, nil
}

func newKeyCmd(open opener) *cobra.Command {
	opts := &keyOptions{}
	cmd := &cobra.Command{
		Use:   "key",
		Short: "Read the token from the keychain and say whether macOS had to ask (auth-key/v1)",
		Long: `Read the token from the keychain past every cache and say whether macOS had
to ask (auth-key/v1). It reads the bot token, or the user token with
--as-user (or SLCK_AS_USER), of the configured credentials or --profile's.
The token itself is never printed.

The first command to run after an install or upgrade: a new build of slck may
need a person to answer the keychain's dialog once. --no-dialog says whether a
scheduled job could read the token with nobody at the screen: it raises no
dialog and exits 3 when reading would need one. Without it, the read may ask
once, and "grant" says whether the answer was Always Allow ("always") or Allow
("once"); macOS lets this build read again without asking only after Always
Allow.

Outcomes: read, absent, needs_dialog, refused, no_answer, failed.
Exit codes: 0 when the token was read or none is stored; 3 when a person is
needed (needs_dialog, refused, no_answer); 1 when the keychain failed or the
configuration could not be read; 2 on a usage error.`,
		Example: `  slck auth key
  slck --profile ops auth key --no-dialog --json
  slck --as-user auth key --wait 60`,
		// A stray argument is a usage error (exit 2), with the error document
		// in JSON mode, like every other usage error here.
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			cmdutil.Quiet(cmd)
			return exitError(fail(&authkey.Failure{
				Code: authkey.CodeUsage,
				Base: fmt.Sprintf("unexpected argument '%s': `auth key` takes none", args[0]),
			}, opts.json, cmd.OutOrStdout(), cmd.ErrOrStderr()))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cmdutil.Quiet(cmd)
			if open == nil {
				open = openStore
			}
			code := runKey(opts, cmd.Flags().Changed("wait"), open, cmd.OutOrStdout(), cmd.ErrOrStderr())
			if code != 0 {
				return exitError(code)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&opts.json, "json", false, "Emit the auth-key/v1 JSON document on stdout (diagnostics go to stderr)")
	cmd.Flags().BoolVar(&opts.noDialog, "no-dialog", false, "Raise no keychain dialog: exit 3 if reading the token would need one")
	cmd.Flags().IntVar(&opts.wait, "wait", 0, "Wait this long (`SECONDS`) for the keychain dialog to be answered (default: until it is)")
	// A flag error is a usage error (exit 2), as in the family CLIs.
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		cmdutil.Quiet(c)
		_, _ = fmt.Fprintf(c.ErrOrStderr(), "error: %v\n", err)
		return exitError(2)
	})
	return cmd
}

// exitError ends the command with its code, having printed everything.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit %d", int(e)) }
func (e exitError) ExitCode() int { return int(e) }
func (e exitError) Silent() bool  { return true }

func runKey(opts *keyOptions, waitSet bool, open opener, stdout, stderr io.Writer) int {
	usage := func(message string) int {
		return fail(&authkey.Failure{Code: authkey.CodeUsage, Base: message}, opts.json, stdout, stderr)
	}
	if waitSet && opts.wait < 1 {
		return usage(fmt.Sprintf("invalid value '%d' for '--wait <SECONDS>': must be at least 1", opts.wait))
	}
	if waitSet && opts.noDialog {
		return usage("the argument '--no-dialog' cannot be used with '--wait <SECONDS>'")
	}

	key := keychain.KeyBotToken
	if client.UsesUserToken() {
		key = keychain.KeyUserToken
	}
	r, closeStore, err := open(key)
	if err != nil {
		return fail(&authkey.Failure{Code: authkey.CodeOther, Base: err.Error()}, opts.json, stdout, stderr)
	}
	defer closeStore()

	check, err := authkey.CheckItem(r, authkey.Args{
		NoDialog: opts.noDialog,
		Wait:     time.Duration(opts.wait) * time.Second,
	}, codesign.RunningBinary())
	var f *authkey.Failure
	if errors.As(err, &f) {
		return fail(f, opts.json, stdout, stderr)
	}
	if err != nil {
		return fail(&authkey.Failure{Code: authkey.CodeOther, Base: err.Error()}, opts.json, stdout, stderr)
	}

	if opts.json {
		writeJSON(stdout, check)
	} else {
		_, _ = io.WriteString(stdout, check.Text())
	}
	if f := check.Failure(); f != nil {
		_, _ = fmt.Fprintf(stderr, "error: %s\n", f.Error())
	}
	return check.ExitCode()
}

// fail is the family's terminal error path: the error document on stdout in
// JSON mode, the message on stderr always.
func fail(f *authkey.Failure, jsonMode bool, stdout, stderr io.Writer) int {
	if jsonMode {
		writeJSON(stdout, map[string]any{"error": f.JSONObject()})
	}
	_, _ = fmt.Fprintf(stderr, "error: %s\n", f.Error())
	return f.ExitCode()
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: encoding JSON: %v\n", err)
	}
}
