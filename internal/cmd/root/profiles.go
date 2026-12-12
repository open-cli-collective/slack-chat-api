package root

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/cli-common/profile"
	"github.com/open-cli-collective/cli-common/profile/profilecmd"

	"github.com/open-cli-collective/slack-chat-api/internal/cmd/cmdutil"
	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/watch"
)

// retiredEnv are environment variables that would have picked a profile.
// slck never read them; set without --profile they are refused by name, so
// a script relying on one learns why at once.
var retiredEnv = []string{"SLACK_CHAT_API_CREDENTIAL_REF", "SLACK_CHAT_API_PROFILE"}

// configuredProfiles lists config.yml's profiles. It reads no keyring item.
func configuredProfiles() ([]string, error) {
	cfg, err := appconfig.LoadForRuntime()
	if err != nil {
		return nil, err
	}
	return cfg.ProfileNames(), nil
}

// WireProfileSelection is the required-profile guard (scriptability.md §6):
// a command that touches an account runs only with --profile naming a
// configured profile, which every keychain open then uses. It fails before
// any keyring or network work. Exempt commands (help, completion, profiles,
// config set-token) pass with no profile.
func WireProfileSelection(cmd *cobra.Command) error {
	name, err := profilecmd.Check(cmd, profilecmd.Options{
		Bin:        appconfig.Bin,
		Configured: configuredProfiles,
		RetiredEnv: retiredEnv,
	})
	if err != nil {
		cmdutil.Quiet(cmd)
		return explainUnknown(err, profilecmd.Given(cmd))
	}
	return keychain.SetProfile(name)
}

// explainUnknown adds to the unknown-profile error that a profile whose
// credentials are already in the keyring is registered the same way: slck
// never reads the keyring to find profiles.
func explainUnknown(err error, given string) error {
	var usage *profile.UsageError
	if given == "" || !errors.As(err, &usage) || usage.Remedy == "" {
		return err
	}
	names, lerr := configuredProfiles()
	if lerr != nil {
		return err
	}
	for _, n := range names {
		if n == given {
			return err
		}
	}
	return &profile.UsageError{
		Msg: usage.Msg,
		Remedy: fmt.Sprintf("add it with `%s profiles add %s`; credentials already stored under %s/%s are used as they are, nothing is re-entered",
			appconfig.Bin, given, appconfig.Service, given),
	}
}

// profileHost is the `profiles` command's view of config.yml.
type profileHost struct{}

func (profileHost) List() ([]string, error) { return configuredProfiles() }

func (profileHost) Add(name string) error {
	return appconfig.Edit(func(cfg *appconfig.Config) error { return cfg.Profiles.Add(name) })
}

func (profileHost) Rename(from, to string) error {
	return appconfig.Edit(func(cfg *appconfig.Config) error { return cfg.Profiles.Rename(from, to, appconfig.Bin) })
}

// Remove deletes the profile's per-machine state (its watches, clicks and
// listener record; refused while its listener runs), then its credentials
// under its credential segment, then its config entry. Each step treats
// what is already gone as done, so a remove that failed part way finishes
// when run again. Only the last step holds config.yml's lock: deleting
// credentials can wait on a keychain dialog, and other slck processes must
// not wait on it to change config.yml.
func (profileHost) Remove(name string) error {
	cfg, err := appconfig.LoadForRuntime()
	if err != nil {
		return err
	}
	seg, err := cfg.Profiles.Segment(name, appconfig.Bin)
	if err != nil {
		return err
	}
	if err := watch.RemoveState(seg, time.Now()); err != nil {
		return err
	}
	if _, err := keychain.DeleteBundle(cfg, seg); err != nil {
		return err
	}
	return appconfig.Edit(func(cfg *appconfig.Config) error {
		// Another slck may have changed the profiles since the load above.
		changed := fmt.Errorf("profile %q was changed while it was being removed; "+
			"its credentials under %s/%s are deleted; check `%s profiles list`",
			name, appconfig.Service, seg, appconfig.Bin)
		if _, ok := cfg.Profiles[name]; !ok {
			for _, other := range cfg.ProfileNames() {
				if s, _ := cfg.Profiles.Segment(other, appconfig.Bin); s == seg {
					return changed // renamed meanwhile
				}
			}
			return nil // removed meanwhile by another `profiles remove`
		}
		if now, _ := cfg.Profiles.Segment(name, appconfig.Bin); now != seg {
			return changed
		}
		_, err := cfg.Profiles.Remove(name, appconfig.Bin)
		return err
	})
}
