package keychain

import (
	"fmt"
	"sync"

	"github.com/open-cli-collective/cli-common/credstore"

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

// Profile override lifecycle: written by the root command from --profile at
// PersistentPreRunE time, read by every Open* call. Empty means config.yml's
// credential_ref.
var (
	profileMu       sync.RWMutex
	profileOverride string
)

// SetProfile selects the credential bundle every Open* call uses: the
// profile segment of config.yml's credential_ref is replaced, so
// --profile ci reads slack-chat-api/ci. An empty profile restores
// config.yml's ref. A profile that cannot be a ref segment is refused.
func SetProfile(profile string) error {
	if profile != "" {
		service, _, err := credstore.ParseRef(config.DefaultCredentialRef)
		if err == nil {
			_, _, err = credstore.ParseRef(service + "/" + profile)
		}
		if err != nil {
			return fmt.Errorf("--profile %q: %w", profile, err)
		}
	}
	profileMu.Lock()
	defer profileMu.Unlock()
	profileOverride = profile
	return nil
}

// Profile returns the name --profile selected, or "" when it was not given.
// Whether a store holds config.yml's own credentials is Store.Profiled.
func Profile() string {
	profileMu.RLock()
	defer profileMu.RUnlock()
	return profileOverride
}

// StateProfile names the profile whose per-machine state a command keeps
// apart, and the profile the bundle is. key is "" for config.yml's own
// bundle (no --profile, or --profile naming the configured profile), else
// the --profile name; owner is the bundle's profile name either way, so a
// store can tell when config.yml's credential_ref moved to another profile.
// It reads config.yml only, never the keyring.
func StateProfile() (key, owner string, err error) {
	cfg, err := config.LoadForRuntime()
	if err != nil {
		return "", "", err
	}
	_, configured, err := credstore.ParseRef(cfg.CredentialRef)
	if err != nil {
		return "", "", fmt.Errorf("invalid credential_ref %q: %w", cfg.CredentialRef, err)
	}
	p := Profile()
	if p == "" || p == configured {
		return "", configured, nil
	}
	return p, p, nil
}

// applyProfile points cfg at the selected profile's bundle under the same
// keyring service. It reports whether that bundle is another than
// config.yml's own, so --profile naming the configured profile behaves
// exactly like no --profile.
func applyProfile(cfg *config.Config) (bool, error) {
	p := Profile()
	if p == "" {
		return false, nil
	}
	service, _, err := credstore.ParseRef(cfg.CredentialRef)
	if err != nil {
		return false, fmt.Errorf("invalid credential_ref %q: %w", cfg.CredentialRef, err)
	}
	ref := service + "/" + p
	if ref == cfg.CredentialRef {
		return false, nil
	}
	cfg.CredentialRef = ref
	return true, nil
}
