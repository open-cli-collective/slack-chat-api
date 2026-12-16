package keychain

import (
	"fmt"
	"sync"

	"github.com/open-cli-collective/cli-common/profile"

	"github.com/open-cli-collective/slack-chat-api/internal/config"
)

// Backend-flag override lifecycle:
//
//   - Written by root.WireBackendSelection at cobra PersistentPreRunE time,
//     once per Execute(), from the parsed --backend flag.
//   - Read by openWith on every keychain.Open* call.
//   - Zero values (("", false)) mean "no --backend supplied" and openWith
//     falls through to env > config.Keyring.Backend > auto-detect via
//     credstore.BindBackendFlag.
//   - RWMutex defends against tests that read/write from parallel
//     goroutines; cobra itself dispatches PreRunE on the main goroutine
//     before any RunE, so there is no production race.
//
// Any new caller of openWith must run after PreRunE has fired (or
// explicitly call SetBackendFlagOverride first). Tests that mutate the
// override should defer a reset to keep state isolated.
var (
	backendMu         sync.RWMutex
	backendFlagValue  string
	backendFlagWasSet bool
)

// SetBackendFlagOverride records the user-supplied --backend flag for
// the next openWith call. Called by root.WireBackendSelection at
// PersistentPreRunE time. flagSet matches cobra's pflag.Flag.Changed —
// true when the user passed --backend on the command line, regardless
// of whether the value is empty.
func SetBackendFlagOverride(value string, flagSet bool) {
	backendMu.Lock()
	defer backendMu.Unlock()
	backendFlagValue = value
	backendFlagWasSet = flagSet
}

// GetBackendFlagOverride returns the current override.
func GetBackendFlagOverride() (value string, flagSet bool) {
	backendMu.RLock()
	defer backendMu.RUnlock()
	return backendFlagValue, backendFlagWasSet
}

// Profile lifecycle: written by the root command at PersistentPreRunE time
// with the profile its guard (profilecmd.Check) accepted, read by every Open
// call. Empty means no profile was given, which every Open refuses: there is
// no default.
var (
	profileMu   sync.RWMutex
	profileName string
)

// SetProfile records the configured profile every Open in this run uses. ""
// clears it. A name that cannot be a profile is refused.
func SetProfile(name string) error {
	if name != "" {
		if err := profile.ValidateName(name); err != nil {
			return err
		}
	}
	profileMu.Lock()
	defer profileMu.Unlock()
	profileName = name
	return nil
}

// Profile returns the profile this run acts on, or "" when none was given.
func Profile() string {
	profileMu.RLock()
	defer profileMu.RUnlock()
	return profileName
}

// selected is the profile this run acts on and its keyring ref.
func selected(cfg *config.Config) (name, ref string, err error) {
	name = Profile()
	if name == "" {
		return "", "", errNoProfile(cfg)
	}
	ref, err = cfg.Ref(name)
	if err != nil {
		return "", "", err
	}
	return name, ref, nil
}

// errNoProfile is the guard's own error, for a caller that reached a
// credential without passing through it.
func errNoProfile(cfg *config.Config) error {
	_, err := profile.Require("", cfg.ProfileNames(), config.Bin)
	if err == nil {
		err = fmt.Errorf("no profile selected")
	}
	return err
}

// StateProfile is the credential segment of the profile this run acts on:
// a command that keeps per-machine state (watch) keeps it under this name,
// so two workspaces' state never mixes and a renamed profile keeps its
// state with its credentials. It reads config.yml only, never the keyring.
func StateProfile() (string, error) {
	cfg, err := config.LoadForRuntime()
	if err != nil {
		return "", err
	}
	name := Profile()
	if name == "" {
		return "", errNoProfile(cfg)
	}
	return cfg.Segment(name)
}
