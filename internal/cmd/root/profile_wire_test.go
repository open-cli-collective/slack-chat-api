package root

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/cli-common/profile"
	"github.com/open-cli-collective/cli-common/statedir"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

// resetFlags puts every flag of cmd's tree back to its default, since the
// root is a package singleton and cobra keeps flag values between Executes.
func resetFlags(cmd *cobra.Command) {
	reset := func(f *pflag.Flag) {
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			_ = sv.Replace(nil)
		} else {
			_ = f.Value.Set(f.DefValue)
		}
		f.Changed = false
	}
	cmd.PersistentFlags().VisitAll(reset)
	cmd.Flags().VisitAll(reset)
	for _, c := range cmd.Commands() {
		resetFlags(c)
	}
}

// keepSilence restores the Silence fields of cmd's tree when t ends, since a
// RunE leaves its command quiet on the singleton tree.
func keepSilence(t *testing.T, cmd *cobra.Command) {
	usage, errs := cmd.SilenceUsage, cmd.SilenceErrors
	t.Cleanup(func() { cmd.SilenceUsage, cmd.SilenceErrors = usage, errs })
	for _, c := range cmd.Commands() {
		keepSilence(t, c)
	}
}

// run executes the shipped command tree as the binary would, returning its
// output and the exit status Execute would end with.
func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	root := Command()
	resetFlags(root)
	keepSilence(t, root)
	t.Cleanup(func() {
		resetFlags(root)
		_ = keychain.SetProfile("")
		keychain.SetBackendFlagOverride("", false)
		client.ResetTokenMode()
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
		root.SetIn(nil)
	})
	var out, errOut bytes.Buffer
	priorWriter := output.Writer
	output.Writer = &out
	t.Cleanup(func() { output.Writer = priorWriter })
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)
	err := root.Execute()
	if err != nil {
		code = exitCode(err, &errOut)
	}
	return out.String(), errOut.String(), code
}

// An account command without --profile exits 2 before any keyring work,
// listing the profiles by name and how to pass one.
func TestAccountCommandWithoutProfileExits2(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work", "home")

	for _, args := range [][]string{
		{"channels", "list"},
		{"me"},
		{"init", "--bot-token-from-env", "X"},
		{"set-credential", "--key", "bot_token", "--stdin"},
		{"config", "show"},
		{"auth", "key", "--no-dialog", "--json"},
		{"watch", "listen"},
		{"watch", "status", "C1/1.1"},
	} {
		_, stderr, code := run(t, args...)
		assert.Equal(t, 2, code, "%v: %s", args, stderr)
		assert.Contains(t, stderr, "needs --profile <name>; there is no default profile; profiles: home, work", args)
		assert.Contains(t, stderr, "slck --profile home", args)
		assert.Equal(t, 1, strings.Count(stderr, "there is no default profile"), "%v printed the error more than once: %s", args, stderr)
	}
}

// With no profile configured the error says how to add one.
func TestAccountCommandWithNoProfilesConfigured(t *testing.T) {
	testutil.Setup(t)
	_, stderr, code := run(t, "me")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "no profile is configured")
	assert.Contains(t, stderr, "slck profiles add <name>")
}

// A config.yml from before profiles names no profile implicitly: its
// credential_ref becomes a profile that must still be passed.
func TestRetiredCredentialRefSelectsNothing(t *testing.T) {
	testutil.Setup(t)
	dir := testutil.ConfigDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yml"),
		[]byte("credential_ref: slack-chat-api/default\nworkspace: T1\n"), 0o600))

	_, stderr, code := run(t, "me")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "profiles: default")

	out, _, code := run(t, "profiles", "list")
	assert.Equal(t, 0, code)
	assert.Equal(t, "default\n", out)
}

// An unknown profile exits 2 and names `profiles add`, which is how a
// profile whose credentials are only in the keyring is registered.
func TestUnknownProfileNamesProfilesAdd(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	_, stderr, code := run(t, "--profile", "home", "me")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, `no profile "home"; profiles: work`)
	assert.Contains(t, stderr, "slck profiles add home")
	assert.Contains(t, stderr, "slack-chat-api/home are used as they are")

	_, stderr, code = run(t, "--profile", "a/b", "me")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "is not a profile name")
}

// A keyring-only profile works once `profiles add` records it: its stored
// credentials are found under its name, nothing re-entered.
func TestProfilesAddRegistersAKeyringOnlyProfile(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "home")
	st, err := testprofile.Open(t, "home")
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken("xoxb-keyring-only-1234"))
	_ = st.Close()
	// Drop the config entry: the bundle is in the keyring only.
	require.NoError(t, appconfig.Edit(func(cfg *appconfig.Config) error {
		delete(cfg.Profiles, "home")
		return nil
	}))

	_, _, code := run(t, "--profile", "home", "config", "show")
	assert.Equal(t, 2, code)

	_, stderr, code := run(t, "profiles", "add", "home")
	require.Equal(t, 0, code, stderr)
	out, stderr, code := run(t, "--profile", "home", "config", "show")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, out, "bot_token:      present")
}

// Each retired selector, set without --profile, is refused by name; its
// value is never read.
func TestRetiredEnvIsRefusedByName(t *testing.T) {
	for _, v := range retiredEnv {
		t.Run(v, func(t *testing.T) {
			testutil.Setup(t)
			testprofile.Add(t, "work")
			t.Setenv(v, "slack-chat-api/work")
			_, stderr, code := run(t, "me")
			assert.Equal(t, 2, code)
			assert.Contains(t, stderr, v+" is no longer read")
		})
	}
}

// Commands that touch no account run without --profile.
func TestExemptCommandsRunWithoutProfile(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	for _, args := range [][]string{
		{"--help"},
		{"--version"},
		{"channels", "--help"},
		{"completion", "zsh"},
		{"profiles", "list"},
		{"profiles", "--help"},
	} {
		_, stderr, code := run(t, args...)
		assert.Equal(t, 0, code, "%v: %s", args, stderr)
	}
	// set-token runs (to say what replaced it) without a profile.
	_, stderr, code := run(t, "config", "set-token", "x")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "has been removed")
	assert.NotContains(t, stderr, "needs --profile")
}

// The retired `profiles use` (an unknown profiles subcommand) is a usage
// error, exit 2, naming the profiles commands; it does not print help and
// succeed. Bare `profiles` still prints help.
func TestProfilesUnknownSubcommandExits2(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	out, stderr, code := run(t, "profiles", "use", "x")
	assert.Equal(t, 2, code, stderr)
	assert.Contains(t, stderr, `unknown command "use"`)
	assert.Contains(t, stderr, "list, add, rename and remove")
	assert.Empty(t, out)

	out, stderr, code = run(t, "profiles")
	assert.Equal(t, 0, code, stderr)
	assert.Contains(t, out+stderr, "Usage:")
}

// profiles add, list (text and profile-list/v1), rename and remove. A rename
// keeps the credential segment, so the keychain items keep their names.
func TestProfilesLifecycle(t *testing.T) {
	testutil.Setup(t)

	for _, n := range []string{"work", "home"} {
		_, stderr, code := run(t, "profiles", "add", n)
		require.Equal(t, 0, code, stderr)
	}
	_, stderr, code := run(t, "profiles", "add", "work")
	assert.Equal(t, 2, code, stderr)

	out, _, code := run(t, "profiles", "list")
	require.Equal(t, 0, code)
	assert.Equal(t, "home\nwork\n", out)

	out, _, code = run(t, "profiles", "list", "--json")
	require.Equal(t, 0, code)
	var doc struct {
		Schema   string `json:"schema"`
		Profiles []struct {
			Name string `json:"name"`
		} `json:"profiles"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.Equal(t, "profile-list/v1", doc.Schema)
	require.Len(t, doc.Profiles, 2)

	st, err := testprofile.Open(t, "work")
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken("xoxb-work-1234"))
	_ = st.Close()

	_, stderr, code = run(t, "profiles", "rename", "work", "office")
	require.Equal(t, 0, code, stderr)
	cfg, err := appconfig.LoadForRuntime()
	require.NoError(t, err)
	seg, err := cfg.Segment("office")
	require.NoError(t, err)
	assert.Equal(t, "work", seg, "the renamed profile keeps its credential segment")
	out, stderr, code = run(t, "--profile", "office", "config", "show")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, out, "Credential ref: slack-chat-api/work\n")
	assert.Contains(t, out, "bot_token:      present")

	// A new profile may not take the segment the renamed one keeps.
	_, stderr, code = run(t, "profiles", "add", "work")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "keeps its credentials under")

	_, stderr, code = run(t, "profiles", "remove", "office")
	assert.Equal(t, 1, code, "declined: nothing answered yes")
	assert.Contains(t, stderr, "cancelled, nothing changed")

	_, stderr, code = run(t, "--profile", "office", "watch", "list")
	require.Equal(t, 0, code, stderr)
	base, err := statedir.Data{Tool: "slck"}.DataDir()
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(base, "profiles", "work", "watches"))
	require.NoError(t, err, "the renamed profile's watch state is under its segment")

	_, stderr, code = run(t, "profiles", "remove", "office", "--force")
	require.Equal(t, 0, code, stderr)
	_, err = os.Stat(filepath.Join(base, "profiles", "work"))
	assert.True(t, os.IsNotExist(err), "profiles remove left the watch state: %v", err)
	out, _, _ = run(t, "profiles", "list")
	assert.Equal(t, "home\n", out)
	removed, err := keychain.DeleteBundle(&appconfig.Config{}, "work")
	require.NoError(t, err)
	assert.Empty(t, removed, "profiles remove left the credentials")

	_, _, code = run(t, "profiles", "remove", "office", "--force")
	assert.Equal(t, 2, code, "removing an unknown profile")
}

// A credential delete that fails (a locked keychain, a denied dialog)
// leaves the profile whole: its watch state, its credentials and its entry.
func TestProfilesRemoveKeepsEverythingWhenTheCredentialDeleteFails(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	st, err := testprofile.Open(t, "work")
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken("xoxb-kept-1234"))
	_ = st.Close()
	_, stderr, code := run(t, "--profile", "work", "watch", "list")
	require.Equal(t, 0, code, stderr)
	base, err := statedir.Data{Tool: "slck"}.DataDir()
	require.NoError(t, err)
	watches := filepath.Join(base, "profiles", "work", "watches")
	_, err = os.Stat(watches)
	require.NoError(t, err)

	host := profileHost{deleteBundle: func(*appconfig.Config, string) ([]string, error) {
		return nil, errors.New("the keychain is locked")
	}}
	err = host.Remove("work")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the keychain is locked")
	_, err = os.Stat(watches)
	assert.NoError(t, err, "the watch state was deleted before the credentials")
	out, _, _ := run(t, "profiles", "list")
	assert.Equal(t, "work\n", out)
	out, stderr, code = run(t, "--profile", "work", "config", "show")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, out, "bot_token:      present")
}

// launchd runs `slck --profile <name> watch listen`; that form, and every
// watch command, keeps the profile's state under profiles/<segment>/watches.
func TestWatchKeepsEachProfilesStateApart(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work", "home")

	_, stderr, code := run(t, "--profile", "work", "watch", "list")
	require.Equal(t, 0, code, stderr)
	base, err := statedir.Data{Tool: "slck"}.DataDir()
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(base, "profiles", "work", "watches"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(base, "watches"))
	assert.True(t, os.IsNotExist(err), "the unnamed store was touched: %v", err)

	// listen gets past the guard and fails for want of the app token.
	_, stderr, code = run(t, "--profile", "home", "watch", "listen")
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr, "app-level token")
}

// The scheduler runs `slck --profile <name> auth key --no-dialog`: the guard
// lets it through to the command, which reads that profile's item.
func TestAuthKeyTakesTheProfile(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	out, stderr, code := run(t, "--profile", "work", "auth", "key", "--json")
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, out, `"account": "work/bot_token"`)
	assert.Contains(t, out, `"outcome": "absent"`)

	// The file backend tests use cannot be read without possibly asking,
	// so --no-dialog is the command's own usage error, not the guard's.
	_, stderr, code = run(t, "--profile", "work", "auth", "key", "--no-dialog")
	assert.Equal(t, 2, code)
	assert.Contains(t, stderr, "--no-dialog needs a keychain")
}

// The guard's error is a profile.UsageError (exit 2).
func TestWireProfileSelectionError(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")
	cmd := &cobra.Command{Use: "probe", RunE: func(*cobra.Command, []string) error { return nil }}
	parent := &cobra.Command{Use: "root"}
	parent.PersistentFlags().String("profile", "", "")
	parent.AddCommand(cmd)
	err := WireProfileSelection(cmd)
	var usage *profile.UsageError
	require.True(t, errors.As(err, &usage), "%v", err)
	assert.Equal(t, 2, usage.ExitCode())
}

func TestRootSingletonRegistersProfile(t *testing.T) {
	if Command().PersistentFlags().Lookup("profile") == nil {
		t.Fatal("root is missing the --profile persistent flag")
	}
}
