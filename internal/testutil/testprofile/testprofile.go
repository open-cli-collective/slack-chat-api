// Package testprofile sets up profiles for tests outside internal/keychain:
// it records them in the hermetic config.yml (as `slck profiles add` does)
// and selects one for the run (as the root command's guard does). Call it
// after testutil.Setup.
package testprofile

import (
	"testing"

	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

// Add records names in config.yml's profiles.
func Add(t *testing.T, names ...string) {
	t.Helper()
	cfg, err := appconfig.LoadForRuntime()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = appconfig.Profiles{}
	}
	for _, n := range names {
		if _, ok := cfg.Profiles[n]; ok {
			continue
		}
		if err := cfg.Profiles.Add(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
}

// Use records name and selects it for this run; the selection is cleared
// when the test ends.
func Use(t *testing.T, name string) {
	t.Helper()
	Add(t, name)
	if err := keychain.SetProfile(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = keychain.SetProfile("") })
}

// Open opens profile name's store (recording the profile first), leaving
// the run's selected profile as it was.
func Open(t *testing.T, name string) (*keychain.Store, error) {
	t.Helper()
	Add(t, name)
	prior := keychain.Profile()
	if err := keychain.SetProfile(name); err != nil {
		return nil, err
	}
	defer func() { _ = keychain.SetProfile(prior) }()
	return keychain.Open()
}
