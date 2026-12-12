// Package keychain is slck's credential adapter. Despite the historical
// package name, it no longer shells out to macOS `security` or writes a
// plaintext file: it is a thin wrapper over cli-common's credstore, which
// owns OS-keyring storage, §1.4 backend selection (incl. Linux fail-closed
// and the encrypted-file fallback), and the §1.5.2 allowed-key allowlist.
// The name is retained only to avoid churning every importer during the
// Phase B pilot (Open CLI Collective Secret-Handling Standard §2.4).
//
// All runtime credential resolution goes through here. Secret material
// (tokens) is read from the OS keyring only — never an environment
// variable, never a config field (§1.11 acceptance item 2). Environment
// variables carry secret material into slck solely as *ingress* during
// `init` / `set-credential`. The non-secret keyring backend *selector*
// is the documented exception: --backend, SLACK_CHAT_API_KEYRING_BACKEND,
// and keyring.backend in config.yml are routing inputs (which store to
// open), not secret material.
package keychain

import (
	"errors"
	"fmt"
	"strings"

	"github.com/open-cli-collective/cli-common/credstore"

	"github.com/open-cli-collective/slack-chat-api/internal/config"
)

// Bundle key names (§2.4). Note bot_token, not the legacy api_token — the
// rename is performed by the one-time migration (migrate.go).
const (
	KeyBotToken  = "bot_token"
	KeyUserToken = "user_token"
	// KeyAppConfigToken holds the app configuration token pair (access
	// token, refresh token and expiry) as one JSON value, so a rotation
	// replaces the pair in a single write. See internal/apptoken.
	KeyAppConfigToken = "app_config_token"
	// KeyAppToken holds the app-level token (xapp-) that opens a Socket
	// Mode connection for `slck watch listen`.
	KeyAppToken = "app_token"
)

// allowedKeys is slck's §1.5.2 allowlist.
var allowedKeys = []string{KeyBotToken, KeyUserToken, KeyAppConfigToken, KeyAppToken}

// Store is an open handle to one profile's credential bundle. Construct with
// Open, always Close. It carries the resolved ref so callers can report it in
// `config show` / errors without re-deriving it (§1.12: ref is not secret).
type Store struct {
	cs      *credstore.Store
	service string
	// profile is the credential segment: the bundle's profile in the
	// keyring, which a renamed profile keeps.
	profile string
	ref     string
	// name is the configured profile the store was opened for.
	name string
}

// Name is the configured profile the store holds the credentials of.
func (s *Store) Name() string { return s.name }

// Open opens the credential bundle of the profile this run acts on (the
// --profile the root command's guard accepted; SetProfile): the keyring
// ref <Service>/<segment>, where the segment is the profile's credential
// segment from config.yml. There is no fallback: with no profile selected it
// fails. The returned Store reads/writes the OS keyring only.
func Open() (*Store, error) { return open(false, false) }

// OpenForInit is Open for `slck init`, which also runs the one-time legacy
// migration (§1.8) into the profile it names. With overwrite (`init
// --overwrite`) a legacy value is forced over an existing keyring entry; it
// still cannot resolve a legacy-vs-legacy disagreement (the user must pick).
// Only init migrates, because only init is told by the person that this
// profile is the one the old credentials belong to.
func OpenForInit(overwrite bool) (*Store, error) { return open(overwrite, true) }

func open(overwrite, runMigration bool) (*Store, error) {
	cfg, err := config.LoadForRuntime()
	if err != nil {
		return nil, err
	}
	name, ref, err := selected(cfg)
	if err != nil {
		return nil, err
	}
	st, err := openWith(cfg, ref, overwrite, runMigration)
	if err != nil {
		return nil, err
	}
	st.name = name
	return st, nil
}

// DeleteBundle removes every credential under the keyring profile segment
// (`slck profiles remove`). An absent bundle is success, so a remove
// interrupted after this step finishes when run again. It returns the keys
// removed.
func DeleteBundle(segment string) ([]string, error) {
	cfg, err := config.LoadForRuntime()
	if err != nil {
		return nil, err
	}
	ref, err := credstore.FormatRef(config.Service, segment)
	if err != nil {
		return nil, err
	}
	st, err := openWith(cfg, ref, false, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	return st.Clear()
}

// openWith is the seam unit tests drive with an injected config (e.g. a
// file-backend opt-in via Keyring.Backend) so they never touch a real
// keyring (§1.12 test obligation, and hermeticity).
func openWith(cfg *config.Config, ref string, overwrite, runMigration bool) (*Store, error) {
	service, profile, err := credstore.ParseRef(ref)
	if err != nil {
		return nil, fmt.Errorf("invalid credential ref %q: %w", ref, err)
	}

	opts := &credstore.Options{AllowedKeys: allowedKeys}
	flagValue, flagSet := GetBackendFlagOverride()
	if err := credstore.BindBackendFlag(opts, flagValue, flagSet, cfg.Keyring.Backend); err != nil {
		// BindBackendFlag only validates the flag value; an invalid
		// keyring.backend in config.yml or SLACK_CHAT_API_KEYRING_BACKEND
		// surfaces inside credstore.Open below with credstore's own
		// (knob-named) attribution. So an error here unambiguously means
		// --backend was passed with a bogus value.
		return nil, fmt.Errorf("--%s: %w", credstore.BackendFlagName, err)
	}
	opts.FilePassphrase = passphraseFunc(service)

	cs, err := credstore.Open(service, opts)
	if err != nil {
		return nil, err
	}

	s := &Store{cs: cs, service: service, profile: profile, ref: ref}

	if runMigration {
		if err := migrateLegacyOverwrite(s, cfg, overwrite); err != nil {
			_ = cs.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close releases the backing store. Safe on a nil receiver.
func (s *Store) Close() error {
	if s == nil || s.cs == nil {
		return nil
	}
	return s.cs.Close()
}

// Ref returns the resolved credential ref (non-secret; safe to display).
func (s *Store) Ref() string { return s.ref }

// Backend reports the credstore backend and how it was selected, for
// `config show` (§1.11 item 7). Neither value is secret.
func (s *Store) Backend() (credstore.Backend, credstore.Source) { return s.cs.Backend() }

// BotToken returns the bot token from the keyring. ErrMissingBotToken (an
// errors.Is-matchable wrapper of credstore.ErrNotFound) when unset.
func (s *Store) BotToken() (string, error) { return s.get(KeyBotToken, ErrMissingBotToken) }

// UserToken returns the user token from the keyring.
func (s *Store) UserToken() (string, error) { return s.get(KeyUserToken, ErrMissingUserToken) }

// AppConfigToken returns the stored app configuration token pair as its
// JSON value.
func (s *Store) AppConfigToken() (string, error) {
	return s.get(KeyAppConfigToken, ErrMissingAppConfigToken)
}

// AppToken returns the app-level token used for Socket Mode.
func (s *Store) AppToken() (string, error) { return s.get(KeyAppToken, ErrMissingAppToken) }

func (s *Store) get(key string, missing error) (string, error) {
	v, err := s.cs.Get(s.profile, key)
	if errors.Is(err, credstore.ErrNotFound) || (err == nil && v == "") {
		return "", missing
	}
	if err != nil {
		// Never embed the value; naming ref/key/op is allowed (§1.12).
		return "", fmt.Errorf("read %s from %s: %w", key, s.ref, err)
	}
	return v, nil
}

// SetBotToken / SetUserToken are ingress-only writes (called from init /
// set-credential after the value arrived via stdin/env per §1.5).
func (s *Store) SetBotToken(v string) error  { return s.set(KeyBotToken, v) }
func (s *Store) SetUserToken(v string) error { return s.set(KeyUserToken, v) }

// SetAppConfigToken stores the app configuration token pair. It is written
// by set-credential and again after every rotation.
func (s *Store) SetAppConfigToken(v string) error { return s.set(KeyAppConfigToken, v) }

// SetAppToken stores the app-level token used for Socket Mode.
func (s *Store) SetAppToken(v string) error { return s.set(KeyAppToken, v) }

func (s *Store) set(key, v string) error {
	if err := s.cs.Set(s.profile, key, v, credstore.WithOverwrite()); err != nil {
		return fmt.Errorf("store %s at %s: %w", key, s.ref, err)
	}
	return nil
}

// DeleteBotToken / DeleteUserToken remove a single key (idempotent: a
// missing key is not an error — §1.7).
func (s *Store) DeleteBotToken() error  { return s.del(KeyBotToken) }
func (s *Store) DeleteUserToken() error { return s.del(KeyUserToken) }

func (s *Store) del(key string) error {
	// Idempotent by construction (§1.7): an absent key is success. The
	// Exists pre-check is backend-agnostic — credstore's file backend
	// surfaces a raw os "not found" rather than ErrNotFound on Delete.
	if ok, _ := s.cs.Exists(s.profile, key); !ok {
		return nil
	}
	if err := s.cs.Delete(s.profile, key); err != nil && !errors.Is(err, credstore.ErrNotFound) {
		return fmt.Errorf("delete %s at %s: %w", key, s.ref, err)
	}
	return nil
}

// HasBotToken / HasUserToken report presence without returning the value
// (used by `config show` / `init` overwrite prompts — §1.11 item 3).
func (s *Store) HasBotToken() bool  { return s.has(KeyBotToken) }
func (s *Store) HasUserToken() bool { return s.has(KeyUserToken) }

// HasAppConfigToken reports whether an app configuration token pair is stored.
func (s *Store) HasAppConfigToken() bool { return s.has(KeyAppConfigToken) }

// HasAppToken reports whether an app-level token is stored.
func (s *Store) HasAppToken() bool { return s.has(KeyAppToken) }

func (s *Store) has(key string) bool {
	ok, err := s.cs.Exists(s.profile, key)
	return err == nil && ok
}

// Clear removes the whole bundle of the store's profile (config clear,
// §1.7). Idempotent; scope is that profile only.
func (s *Store) Clear() ([]string, error) {
	return s.cs.DeleteBundle(s.profile)
}

// Sentinel "missing" errors. errors.Is(err, ErrMissingBotToken) lets the
// CLI print an actionable setup hint without leaking anything.
var (
	ErrMissingBotToken  = errors.New("slck: no bot token in keyring for this profile — run `slck --profile <name> init` or `slck --profile <name> set-credential --key bot_token --stdin`")
	ErrMissingUserToken = errors.New("slck: no user token in keyring for this profile — run `slck --profile <name> init` or `slck --profile <name> set-credential --key user_token --stdin`")
	// ErrMissingAppConfigToken is returned by the apps commands when no
	// app configuration token pair is stored.
	ErrMissingAppConfigToken = errors.New("slck: no app configuration token in keyring; generate one at api.slack.com/apps and pipe {\"token\", \"refresh_token\", \"exp\"} JSON to `slck --profile <name> set-credential --key app_config_token --stdin`")
	// ErrMissingAppToken is returned by `slck watch listen` when no
	// app-level token is stored.
	ErrMissingAppToken = errors.New("slck: no app-level token in keyring; generate one with the connections:write scope under the app's Basic Information at api.slack.com/apps and pipe it to `slck --profile <name> set-credential --key app_token --stdin`")
)

// DetectTokenType returns "bot" for xoxb-*, "user" for xoxp-*, else
// "unknown". Pure; used by init to validate the slot a token was given to.
func DetectTokenType(token string) string {
	switch {
	case strings.HasPrefix(token, "xoxb-"):
		return "bot"
	case strings.HasPrefix(token, "xoxp-"):
		return "user"
	default:
		return "unknown"
	}
}
