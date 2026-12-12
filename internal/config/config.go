// Package config holds slck's non-secret on-disk configuration per the Open
// CLI Collective Secret-Handling Standard §1.2 / §2.4 and the
// working-with-state.md state-component standard. No access secret is ever
// written here — secrets live only in the OS keyring via cli-common's
// credstore. This file owns config.yml: the profiles (each one account, with
// its non-secret workspace identifier) and the optional §1.4 file-backend
// opt-in.
//
// There is no default profile (scriptability.md §6): every command that
// touches an account is told which profile with --profile. The top-level
// credential_ref and workspace that selected a bundle before profiles are
// retired: Load turns them into the profile they named, and Save writes in
// their place a credential_ref no release before 4.0 can parse
// (RetiredRefMarker), so a downgraded slck fails loudly instead of falling
// back to slack-chat-api/default. A retired ref that cannot become a profile
// is kept as it was, and Load warns about it.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/open-cli-collective/cli-common/credstore"
	"github.com/open-cli-collective/cli-common/profile"
	"github.com/open-cli-collective/cli-common/statedir"
	"gopkg.in/yaml.v3"

	"github.com/open-cli-collective/slack-chat-api/internal/filelock"
)

const (
	// Service is slck's keyring service: every profile's credentials are
	// the bundle <Service>/<profile segment>.
	Service = "slack-chat-api"

	// Bin is the binary's name, for messages.
	Bin = "slck"

	// RetiredRefMarker is the credential_ref Save writes. slck 4 reads no
	// credential_ref; a release before it fails on this value ("invalid
	// credential_ref"), naming why, rather than acting on its default
	// bundle, slack-chat-api/default.
	RetiredRefMarker = "retired: slck 4 names a profile with --profile"

	// retiredDefaultRef is the bundle an older config.yml without
	// credential_ref used. Read only to carry such a config over to a
	// profile; nothing is selected by it.
	retiredDefaultRef = Service + "/default"

	// AppDirName is the credential-scope name for this CLI (working-with-
	// state.md §3). Single-binary → tool/repo name. Exposed so the
	// relocation helpers can compose paths off it.
	AppDirName     = "slack-chat-api"
	configFileName = "config.yml"

	// DirPerm / FilePerm match working-with-state.md §3 (0700 dirs, 0600
	// files). slck was already at these perms; statedir's ConfigDirEnsured
	// enforces 0700 on new creations.
	DirPerm  = 0o700
	FilePerm = 0o600
)

// configScope is the cli-common state-scope for slck's config dir. Resolution
// is os.UserConfigDir + AppDirName: Linux $XDG_CONFIG_HOME (or ~/.config),
// macOS ~/Library/Application Support, Windows %APPDATA%. A relative
// $XDG_CONFIG_HOME on Linux now yields an error (§1.1 intentional tightening).
var configScope = statedir.Scope{Name: AppDirName}

// Config is slck's config.yml. Everything here is safe for an org to commit
// to a private/MDM-controlled store (§1.2); none of it is an access secret.
type Config struct {
	// Keyring carries the optional §1.4 explicit file-backend opt-in.
	Keyring KeyringConfig `yaml:"keyring,omitempty"`
	// Profiles are the accounts slck knows, by name. A profile's
	// credentials are the keyring bundle <Service>/<segment>, where the
	// segment is the name unless a rename recorded another
	// (credential_profile).
	Profiles Profiles `yaml:"profiles,omitempty"`

	// kept is a retired credential_ref (and its workspace) that could not
	// become a profile. Save writes it back unchanged, so nothing the
	// person set is lost; it selects nothing.
	kept retired
	// unadopted says why kept could not become a profile, for the warning.
	unadopted string
}

// onDisk is config.yml as Save writes it: the retired keys first (the
// marker, or a ref that could not become a profile), then the settings.
type onDisk struct {
	CredentialRef string        `yaml:"credential_ref,omitempty"`
	Workspace     string        `yaml:"workspace,omitempty"`
	Keyring       KeyringConfig `yaml:"keyring,omitempty"`
	Profiles      Profiles      `yaml:"profiles,omitempty"`
}

// Unadopted is the warning for a retired credential_ref that could not
// become a profile, or "".
func (c *Config) Unadopted() string { return c.unadopted }

// Profile is one account's non-secret settings.
type Profile struct {
	profile.Record `yaml:",inline"`
	// Workspace is the non-secret Slack workspace identifier captured at
	// init (shown in `config show`, assertable by org deployment scripts).
	// Not needed for API calls.
	Workspace string `yaml:"workspace,omitempty"`
}

// Profiles is config.yml's `profiles:`.
type Profiles = profile.Set[Profile, *Profile]

// ProfileNames lists the configured profiles, sorted. It reads config.yml
// only, never the keyring.
func (c *Config) ProfileNames() []string { return c.Profiles.Names() }

// Segment is the credential segment of the configured profile name.
func (c *Config) Segment(name string) (string, error) { return c.Profiles.Segment(name, Bin) }

// Ref is the keyring ref of the configured profile name.
func (c *Config) Ref(name string) (string, error) {
	seg, err := c.Segment(name)
	if err != nil {
		return "", err
	}
	return credstore.FormatRef(Service, seg)
}

// retired is what config.yml held before profiles: the bundle every command
// used (credential_ref, default slack-chat-api/default) and its workspace.
type retired struct {
	CredentialRef string `yaml:"credential_ref"`
	Workspace     string `yaml:"workspace"`
}

// parse reads config.yml's bytes. A retired credential_ref (or a workspace
// without one, which meant slack-chat-api/default) becomes the profile it
// named, holding the workspace, unless a profile already keeps its
// credentials under that segment. It selects nothing: the profile is used
// only when a command names it with --profile. A ref that cannot become a
// profile is kept for Save to write back, with a warning (Unadopted).
func parse(data []byte) (*Config, error) {
	c := &Config{}
	if err := yaml.Unmarshal(data, c); err != nil {
		return nil, err
	}
	var old retired
	if err := yaml.Unmarshal(data, &old); err != nil {
		return nil, err
	}
	c.adoptRetired(old)
	return c, nil
}

func (c *Config) adoptRetired(old retired) {
	if old.CredentialRef == RetiredRefMarker || (old.CredentialRef == "" && old.Workspace == "") {
		return
	}
	ref := old.CredentialRef
	if ref == "" {
		ref = retiredDefaultRef
	}
	keep := func(why string) {
		c.kept = old
		c.unadopted = fmt.Sprintf("config.yml's credential_ref %q is not read and selects nothing: %s. It is kept as it is; "+
			"add the account as a profile with `%s profiles add <name>` (its credentials go under %s/<name>)", old.CredentialRef, why, Bin, Service)
	}
	service, seg, err := credstore.ParseRef(ref)
	switch {
	case err != nil:
		keep("it is not a <service>/<profile> ref")
		return
	case service != Service:
		keep(fmt.Sprintf("profiles keep their credentials under %s, not %s", Service, service))
		return
	}
	for _, name := range c.Profiles.Names() {
		if s, _ := c.Segment(name); s == seg {
			return
		}
	}
	if c.Profiles == nil {
		c.Profiles = Profiles{}
	}
	if err := c.Profiles.Add(seg); err != nil {
		keep(err.Error())
		return
	}
	p := c.Profiles[seg]
	p.Workspace = old.Workspace
	c.Profiles[seg] = p
}

// KeyringConfig is the §1.4 backend selector. Backend == "file" forces the
// encrypted-file backend unconditionally (the supported path for users who
// genuinely prefer it / headless Linux); empty means OS default selection.
type KeyringConfig struct {
	Backend string `yaml:"backend,omitempty"`
}

// Dir resolves the config directory WITHOUT creating it. Delegated to
// cli-common/statedir; native per OS. A relative $XDG_CONFIG_HOME on Linux
// is rejected (§1.1).
func Dir() (string, error) {
	return configScope.ConfigDir()
}

// dirEnsured resolves and creates the config dir at 0700. Used by Save.
func dirEnsured() (string, error) {
	return configScope.ConfigDirEnsured()
}

// Path is the config.yml location (resolved but not created).
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFileName), nil
}

// Load reads config.yml. The strict variant — used by `slck init`'s
// relocation gate. Returns ErrRelocationConflict (with a wrapped detail
// message) when both the old hand-rolled and new statedir-resolved dirs
// contain materially-different config.yml files.
//
// DUAL-RETURN CONTRACT: on a relocation conflict, Load can return BOTH a
// non-nil *Config (the canonical new-dir config, if readable) AND a non-nil
// error wrapping ErrRelocationConflict — so the caller can choose to
// soft-degrade. The standard `if err != nil { return err }` idiom would
// silently DISCARD a valid config in the conflict case; callers must check
// `errors.Is(err, ErrRelocationConflict)` explicitly, or use the
// LoadForRuntime wrapper which encodes the right discipline. Runtime call
// sites have all been migrated to LoadForRuntime; init uses Load directly
// only AFTER its own DetectConfigRelocation gate succeeded (so no conflict
// can be observed at that callsite). If Load couldn't populate cfg (e.g.
// malformed canonical YAML), returns (nil, ErrRelocationConflict) so
// LoadForRuntime hard-fails instead of warning-and-defaulting (MON-5371
// lesson). An absent file is not an error: defaults are applied and a
// usable Config is returned.
func Load() (*Config, error) {
	newDir, err := Dir()
	if err != nil {
		return nil, err
	}
	return loadFromNewDir(newDir)
}

// loadFromNewDir is the testable seam Load and the tests both call. Taking
// an injected newDir is the only way to exercise the divergent/malformed
// branches on Linux where os.UserConfigDir == $XDG_CONFIG_HOME (and so
// would collapse old == new at the public Load entry point).
func loadFromNewDir(newDir string) (*Config, error) {
	relErr := error(nil)
	reloc, derr := detectRelocation(newDir)
	if derr != nil && errors.Is(derr, ErrRelocationConflict) {
		relErr = derr
	} else if derr != nil {
		return nil, derr
	}

	var c *Config
	read := false
	// Attempt new-dir read unconditionally so soft-degrading callers get the
	// user's actual settings alongside relErr. Under conflict we don't
	// re-surface a bare parse error (LoadForRuntime needs the wrapped
	// ErrRelocationConflict so it can soft-degrade), but we DO append the
	// parse diagnostic to relErr so the user sees both the conflict path
	// and the corruption detail in one message.
	if reloc.NewPath != "" {
		newYML := filepath.Join(reloc.NewPath, configFileName)
		if data, err := os.ReadFile(newYML); err == nil { //nolint:gosec // path from validated dir
			if parsed, uerr := parse(data); uerr != nil {
				if relErr == nil {
					return nil, fmt.Errorf("parse config %s: %w", newYML, uerr)
				}
				relErr = fmt.Errorf("%w; canonical also malformed: %v", relErr, uerr)
			} else {
				c, read = parsed, true
			}
		} else if !os.IsNotExist(err) {
			if relErr == nil {
				return nil, fmt.Errorf("read config %s: %w", newYML, err)
			}
			relErr = fmt.Errorf("%w; canonical also unreadable: %v", relErr, err)
		}
	}
	if !read && reloc.Kind == relocOldOnly && reloc.OldPath != "" {
		oldYML := filepath.Join(reloc.OldPath, configFileName)
		if data, err := os.ReadFile(oldYML); err == nil { //nolint:gosec // hand-rolled legacy dir
			if parsed, uerr := parse(data); uerr != nil {
				if relErr == nil {
					return nil, fmt.Errorf("parse config %s: %w", oldYML, uerr)
				}
				relErr = fmt.Errorf("%w; old also malformed: %v", relErr, uerr)
			} else {
				c, read = parsed, true
			}
		} else if !os.IsNotExist(err) {
			if relErr == nil {
				return nil, fmt.Errorf("read config %s: %w", oldYML, err)
			}
			relErr = fmt.Errorf("%w; old also unreadable: %v", relErr, err)
		}
	}
	// Malformed canonical under conflict: soft-degrade is unsafe (would
	// drop every profile and mask the corruption). Return nil.
	if !read && relErr != nil {
		return nil, relErr
	}
	if c == nil {
		c = &Config{}
	}
	return c, relErr
}

// lockFileName serializes config.yml's writers across processes.
const lockFileName = "config.yml.lock"

// editLockWait bounds how long Edit waits for another slck's edit. An edit
// holds the lock only to read, change and write config.yml, so a holder
// past this is stopped or stuck, and a script gets an error, not a hang.
var editLockWait = 10 * time.Second

// Edit loads config.yml, applies edit and saves it, holding an exclusive
// lock on config.yml.lock in the config directory for the whole
// read-modify-write, so two slck processes editing profiles at once (an agent
// adding several) never lose each other's change. A failed edit saves
// nothing. Every writer of config.yml goes through Edit. edit must only
// change cfg: keyring, network and other file work belongs outside it. Edit
// waits at most editLockWait for another holder.
func Edit(edit func(*Config) error) error {
	dir, err := dirEnsured()
	if err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	lockPath := filepath.Join(dir, lockFileName)
	unlock, err := filelock.LockWithin(lockPath, editLockWait)
	if errors.Is(err, filelock.ErrBusy) {
		return fmt.Errorf("config.yml is being changed by another %s process, which has held %s for over %s; try again when it finishes", Bin, lockPath, editLockWait)
	}
	if err != nil {
		return fmt.Errorf("locking config.yml: %w", err)
	}
	defer unlock()
	cfg, err := LoadForRuntime()
	if err != nil {
		return err
	}
	if cfg.Profiles == nil {
		cfg.Profiles = Profiles{}
	}
	if err := edit(cfg); err != nil {
		return err
	}
	return cfg.Save()
}

// Save writes config.yml atomically (temp+chmod+rename) at 0600 under a 0700
// directory. Non-secret, but there is no reason for it to be world-readable.
// Unique temp name from os.CreateTemp so same-process concurrent saves and
// crash-leftover orphans never collide; orphan-tmp from a host crash is
// harmless (never read as config).
func (c *Config) Save() error {
	dir, err := dirEnsured()
	if err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	out := onDisk{CredentialRef: RetiredRefMarker, Keyring: c.Keyring, Profiles: c.Profiles}
	if c.kept.CredentialRef != "" || c.kept.Workspace != "" {
		out.CredentialRef, out.Workspace = c.kept.CredentialRef, c.kept.Workspace
	}
	data, err := yaml.Marshal(out)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	final := filepath.Join(dir, configFileName)
	tmp, err := os.CreateTemp(dir, "config-*.yml.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Chmod(tmpPath, FilePerm); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("set config file mode: %w", err)
	}
	if err := os.Rename(tmpPath, final); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("finalize config %s: %w", final, err)
	}
	return nil
}

// RemoveIfSegment drops profile name's entry when its credentials still
// live under seg, the segment `profiles remove` read before it deleted them
// without the lock. Between that read and this locked edit another slck may
// have changed the profiles:
//   - name gone and no profile under seg: removed meanwhile; nothing to do.
//   - name gone and another profile under seg: renamed meanwhile; an error.
//   - name now under another segment: an error.
//
// Both errors say that seg's credentials are already deleted.
func (c *Config) RemoveIfSegment(name, seg string) error {
	changed := fmt.Errorf("profile %q was changed while it was being removed; "+
		"its credentials under %s/%s are deleted; check `%s profiles list`",
		name, Service, seg, Bin)
	if _, ok := c.Profiles[name]; !ok {
		for _, other := range c.ProfileNames() {
			if s, _ := c.Profiles.Segment(other, Bin); s == seg {
				return changed
			}
		}
		return nil
	}
	if now, _ := c.Profiles.Segment(name, Bin); now != seg {
		return changed
	}
	_, err := c.Profiles.Remove(name, Bin)
	return err
}
