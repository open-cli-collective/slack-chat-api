package root

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/open-cli-collective/cli-common/statedir"
	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

// newRootForProfileTests builds a root with only --profile and its wiring,
// with a probe command and a watch command shaped like the real one.
func newRootForProfileTests(t *testing.T) *cobra.Command {
	t.Helper()
	t.Cleanup(func() { _ = keychain.SetProfile("") })
	root := &cobra.Command{
		Use:           "root",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return WireProfileSelection(cmd)
		},
	}
	var profile string
	root.PersistentFlags().StringVar(&profile, "profile", "", "")
	root.SetOut(io.Discard)
	root.AddCommand(newProbeCmd("probe"))
	watch := &cobra.Command{Use: "watch"}
	watch.AddCommand(newProbeCmd("listen"))
	root.AddCommand(watch)
	return root
}

func TestWireProfileSelection(t *testing.T) {
	for name, tc := range map[string]struct {
		prior   string
		args    []string
		want    string
		wantErr string
	}{
		"selects the profile":        {args: []string{"probe", "--profile", "ci"}, want: "ci"},
		"no flag clears a prior one": {prior: "ci", args: []string{"probe"}, want: ""},
		"refuses a bad name":         {args: []string{"probe", "--profile", "a/b"}, wantErr: "--profile"},
		"watch takes a profile":      {args: []string{"watch", "listen", "--profile", "ci"}, want: "ci"},
		"watch runs without one":     {args: []string{"watch", "listen"}, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRootForProfileTests(t)
			if tc.prior != "" {
				if err := keychain.SetProfile(tc.prior); err != nil {
					t.Fatal(err)
				}
			}
			root.SetArgs(tc.args)

			err := root.Execute()

			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err=%v want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if got := keychain.Profile(); got != tc.want {
				t.Errorf("Profile()=%q want %q", got, tc.want)
			}
		})
	}
}

func TestRootSingletonRegistersProfile(t *testing.T) {
	if Command().PersistentFlags().Lookup("profile") == nil {
		t.Fatal("root is missing the --profile persistent flag")
	}
}

// TestRealWatchKeepsAProfilesStateApart runs the shipped command tree:
// watch takes --profile and keeps that profile's state in its own directory.
func TestRealWatchKeepsAProfilesStateApart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	root := Command()
	flag := root.PersistentFlags().Lookup("profile")
	if flag == nil {
		t.Fatal("root is missing the --profile persistent flag")
	}
	t.Cleanup(func() {
		_ = flag.Value.Set("")
		flag.Changed = false
		_ = keychain.SetProfile("")
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
	})
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.SetArgs([]string{"--profile", "ci", "watch", "list"})

	if err := root.Execute(); err != nil {
		t.Fatalf("watch list --profile ci: %v", err)
	}
	base, err := statedir.Data{Tool: "slck"}.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(base, home) {
		t.Fatalf("data dir %s is outside the test's home %s", base, home)
	}
	if _, err := os.Stat(filepath.Join(base, "profiles", "ci", "watches")); err != nil {
		t.Fatalf("the profile's store: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "watches")); !os.IsNotExist(err) {
		t.Fatalf("the default store was touched: %v", err)
	}
}
