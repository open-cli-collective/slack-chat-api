package root

import (
	"io"
	"strings"
	"testing"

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
		"watch refuses a profile":    {args: []string{"watch", "listen", "--profile", "ci"}, wantErr: "slck watch does not take --profile"},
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
