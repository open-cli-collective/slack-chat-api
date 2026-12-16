// Package watch keeps the messages `slck watch` follows and applies Slack
// events to them. One listener process (`slck watch listen`) holds a Socket
// Mode connection and writes each watched message's thread, reactions
// included, to a file; `slck watch status` and `slck watch wait` read those
// files and never call Slack.
package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/open-cli-collective/cli-common/statedir"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/filelock"
	"github.com/open-cli-collective/slack-chat-api/internal/messageref"
)

// LiveWithin is how recently the listener must have confirmed its connection
// for status and wait to trust the watch files. The listener confirms every
// PingEvery, so this allows for a missed ping and a reconnect.
const LiveWithin = 75 * time.Second

// ErrNotWatched is returned for a ref that has no watch.
var ErrNotWatched = errors.New("not watched")

// Watch is one followed message: its thread from that message on, and the
// rendered text status and wait print.
type Watch struct {
	Channel string `json:"channel"`
	TS      string `json:"ts"`
	// ThreadTS is the thread the message belongs to: its own ts for a
	// top-level message, the parent's for a reply.
	ThreadTS  string           `json:"thread_ts"`
	AddedAt   time.Time        `json:"added_at"`
	ExpiresAt time.Time        `json:"expires_at"`
	Messages  []client.Message `json:"messages"`
	// Clicks are the button clicks on the watched message, oldest first.
	Clicks []Click `json:"clicks,omitempty"`
	// Activity is Messages rendered as `slck messages read` prints them,
	// then the clicks. It changes only when the thread or the clicks do.
	Activity string `json:"activity"`
}

// render renders the watch's thread and clicks with r.
func (w *Watch) render(r Render) string {
	return r(w.Messages) + renderClicks(w.Clicks)
}

// Ref is the watched message's ref.
func (w *Watch) Ref() messageref.Ref {
	return messageref.Ref{ChannelID: w.Channel, TS: w.TS}
}

// SetMessages keeps the messages of the thread from the watched one on, in
// order.
func (w *Watch) SetMessages(messages []client.Message) {
	kept := make([]client.Message, 0, len(messages))
	for _, m := range messages {
		if m.TS >= w.TS {
			kept = append(kept, m)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].TS < kept[j].TS })
	w.Messages = kept
}

// Listener is the state the listener process publishes.
type Listener struct {
	PID            int       `json:"pid"`
	ConnectedSince time.Time `json:"connected_since,omitempty"`
	// LastOK is when the connection last answered a ping. A stopped
	// listener clears it.
	LastOK time.Time `json:"last_ok,omitempty"`
	// ClicksLost is why the listener could not keep a click it received,
	// and ClicksLostAt when. Slack does not send an acknowledged click
	// again, so clicks after that time may be missing.
	ClicksLost   string    `json:"clicks_lost,omitempty"`
	ClicksLostAt time.Time `json:"clicks_lost_at,omitempty"`
}

// Live reports whether the listener confirmed its connection recently.
func (l Listener) Live(now time.Time) bool {
	return !l.LastOK.IsZero() && now.Sub(l.LastOK) < LiveWithin
}

// Describe says whether the listener is running, for people.
func (l Listener) Describe(now time.Time) string {
	if l.Live(now) {
		return fmt.Sprintf("connected since %s (pid %d)", l.ConnectedSince.Local().Format("2006-01-02 15:04"), l.PID)
	}
	if l.LastOK.IsZero() {
		return "not running; start it with `slck --profile <name> watch listen`"
	}
	return fmt.Sprintf("not connected since %s; start it with `slck --profile <name> watch listen`", l.LastOK.Local().Format("2006-01-02 15:04"))
}

// Store is the directory of watch files.
type Store struct {
	dir string
	// profile is the credential segment Open opened the store for, and
	// legacy the directory an earlier slck kept its default bundle's store
	// in. OpenDir sets neither.
	profile, legacy string
}

// Open returns the store of the profile whose credential segment is
// segment, creating it: `profiles/<segment>/watches/` in slck's data
// directory, so each workspace keeps its own watches, clicks and listener.
//
// An earlier slck kept the state of config.yml's credential_ref bundle in
// `watches/`, recording its profile in meta/owner.json. While
// `profiles/<segment>/watches/` does not exist and `watches/` belongs to
// segment, that directory stays the profile's store, so its watches and a
// listener already running keep working. The store records its profile on
// first use and refuses another's.
func Open(segment string) (*Store, error) {
	if segment == "" {
		return nil, errors.New("watch: no profile")
	}
	sub, err := storeDir(segment)
	if err != nil {
		return nil, err
	}
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	if err != nil {
		return nil, err
	}
	dir, err := resolveDir(base, sub, segment)
	if err != nil {
		return nil, err
	}
	s, err := OpenDir(dir)
	if err != nil {
		return nil, err
	}
	if err := s.claim(segment); err != nil {
		return nil, err
	}
	s.profile, s.legacy = segment, filepath.Join(base, legacyDir)
	return s, nil
}

// legacyDir is where an earlier slck kept its default bundle's store.
const legacyDir = "watches"

// resolveDir is the store directory of segment under base: sub, unless sub
// does not exist yet and the legacy directory belongs to segment. A stat or
// owner file that cannot be read is an error, not a reason to start afresh.
func resolveDir(base, sub, segment string) (string, error) {
	dir := filepath.Join(base, sub)
	have, err := exists(dir)
	if err != nil || have {
		return dir, err
	}
	legacy := filepath.Join(base, legacyDir)
	owned, err := ownedBy(legacy, segment)
	if err != nil {
		return "", err
	}
	if owned {
		return legacy, nil
	}
	return dir, nil
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	}
	return false, fmt.Errorf("checking the watch directory: %w", err)
}

// ownedBy reports whether the store in dir records profile as its owner. A
// missing directory or owner file is not owned; an unreadable one is an
// error.
func ownedBy(dir, profile string) (bool, error) {
	var rec ownerRecord
	err := readJSON(filepath.Join(dir, metaDir, ownerFile), &rec)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", filepath.Join(dir, metaDir, ownerFile), err)
	}
	return rec.Profile == profile, nil
}

// CheckRemovable refuses, changing nothing, while the listener of the
// profile whose credential segment is segment runs (it holds its lock, or
// its heartbeat is recent). `slck profiles remove` calls it before deleting
// anything.
func CheckRemovable(segment string, now time.Time) error {
	_, _, err := stateDirs(segment, now)
	return err
}

// RemoveState deletes the watches, clicks and listener record of the
// profile whose credential segment is segment (`slck profiles remove`):
// profiles/<segment>/ in slck's data directory, and the legacy watches/
// when it belongs to segment. State that is already gone is success. It
// checks again as CheckRemovable does, and refuses, changing nothing, while
// that profile's listener runs.
func RemoveState(segment string, now time.Time) error {
	base, dirs, err := stateDirs(segment, now)
	if err != nil {
		return err
	}
	sub, _ := storeDir(segment)
	legacy := filepath.Join(base, legacyDir)
	if len(dirs) > 0 && dirs[len(dirs)-1] == legacy {
		if err := os.RemoveAll(legacy); err != nil {
			return fmt.Errorf("removing %s: %w", legacy, err)
		}
	}
	profileDir := filepath.Join(base, filepath.Dir(sub))
	if err := os.RemoveAll(profileDir); err != nil {
		return fmt.Errorf("removing %s: %w", profileDir, err)
	}
	return nil
}

// stateDirs returns slck's data directory and segment's existing state
// directories (its own, then the legacy one when it owns it), or an error
// when its listener runs.
func stateDirs(segment string, now time.Time) (base string, dirs []string, err error) {
	sub, err := storeDir(segment)
	if err != nil {
		return "", nil, err
	}
	base, err = statedir.Data{Tool: "slck"}.DataDir()
	if err != nil {
		return "", nil, err
	}
	if have, err := exists(filepath.Join(base, sub)); err != nil {
		return "", nil, err
	} else if have {
		dirs = append(dirs, filepath.Join(base, sub))
	}
	legacy := filepath.Join(base, legacyDir)
	if owned, err := ownedBy(legacy, segment); err != nil {
		return "", nil, err
	} else if owned {
		dirs = append(dirs, legacy)
	}
	for _, d := range dirs {
		var l Listener
		err := readJSON(filepath.Join(d, listenerFile), &l)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", nil, err
		}
		running, err := listenerHeld(d)
		if err != nil {
			return "", nil, err
		}
		if running || l.Live(now) {
			return "", nil, fmt.Errorf("profile's watch listener is running (pid %d); stop `slck --profile <name> watch listen` first", l.PID)
		}
	}
	return base, dirs, nil
}

const ownerFile = "owner.json"

type ownerRecord struct {
	Profile string `json:"profile"`
}

// claim records owner as the store's profile, or refuses when another
// profile's state is there.
func (s *Store) claim(owner string) error {
	if owner == "" {
		return nil
	}
	return s.withLock(func() error {
		var rec ownerRecord
		err := readJSON(s.meta(ownerFile), &rec)
		if errors.Is(err, os.ErrNotExist) || (err == nil && rec.Profile == "") {
			return writeJSON(s.meta(ownerFile), ownerRecord{Profile: owner})
		}
		if err != nil {
			return err
		}
		if rec.Profile != owner {
			return fmt.Errorf("%s holds profile %q's watches and clicks, not profile %q's. Stop any `slck --profile <name> watch listen` running for either profile, move the directory to profiles/%s/watches in slck's data directory, and start the listeners again", s.dir, rec.Profile, owner, rec.Profile)
		}
		return nil
	})
}

// storeDir is a profile's store under slck's data directory.
func storeDir(profile string) (string, error) {
	if profile == "." || profile == ".." || filepath.Base(profile) != profile {
		return "", fmt.Errorf("profile %q cannot name a directory", profile)
	}
	return filepath.Join("profiles", profile, "watches"), nil
}

// OpenDir returns the store in dir, creating it.
func OpenDir(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, metaDir), 0o700); err != nil {
		return nil, fmt.Errorf("creating watch directory: %w", err)
	}
	return &Store{dir: dir}, nil
}

// metaDir holds the store's files that are not watches (the clicks, the
// owner), apart from the watch files: an earlier slck lists every .json file
// beside listener.json as a watch, and skips directories.
const metaDir = "meta"

func (s *Store) meta(name string) string {
	return filepath.Join(s.dir, metaDir, name)
}

// isWatchFile reports whether name is a watch's file: <channel>_<ts>.json.
func isWatchFile(name string) bool {
	base, ok := strings.CutSuffix(name, ".json")
	if !ok || strings.HasPrefix(base, ".") {
		return false
	}
	i := strings.LastIndex(base, "_")
	return i > 0 && ValidTS(base[i+1:])
}

const listenerFile = "listener.json"

func (s *Store) path(ref messageref.Ref) string {
	return filepath.Join(s.dir, ref.ChannelID+"_"+ref.TS+".json")
}

// Load reads one watch. ErrNotWatched when there is none.
func (s *Store) Load(ref messageref.Ref) (*Watch, error) {
	var w Watch
	if err := readJSON(s.path(ref), &w); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", ref, ErrNotWatched)
		}
		return nil, err
	}
	return &w, nil
}

// List reads every watch, oldest first.
func (s *Store) List() ([]*Watch, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var watches []*Watch
	for _, e := range entries {
		if e.IsDir() || !isWatchFile(e.Name()) {
			continue
		}
		var w Watch
		if err := readJSON(filepath.Join(s.dir, e.Name()), &w); err != nil {
			// Removed between ReadDir and the read.
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		watches = append(watches, &w)
	}
	sort.Slice(watches, func(i, j int) bool { return watches[i].AddedAt.Before(watches[j].AddedAt) })
	return watches, nil
}

// Save writes a watch, replacing any watch of the same message.
func (s *Store) Save(w *Watch) error {
	return s.withLock(func() error { return s.write(w) })
}

// Remove deletes a watch. ErrNotWatched when there is none.
func (s *Store) Remove(ref messageref.Ref) error {
	return s.withLock(func() error {
		err := os.Remove(s.path(ref))
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s: %w", ref, ErrNotWatched)
		}
		return err
	})
}

// Modify changes one watch under the store lock and writes it when change
// reports a change. A watch removed meanwhile stays removed:
// ErrNotWatched.
func (s *Store) Modify(ref messageref.Ref, change func(*Watch) bool) error {
	return s.withLock(func() error {
		w, err := s.Load(ref)
		if err != nil {
			return err
		}
		if !change(w) {
			return nil
		}
		return s.write(w)
	})
}

// ModifyAll offers every watch to change under the store lock and writes
// the ones it changed. It returns the changed watches.
func (s *Store) ModifyAll(change func(*Watch) bool) ([]*Watch, error) {
	var changed []*Watch
	err := s.withLock(func() error {
		watches, err := s.List()
		if err != nil {
			return err
		}
		for _, w := range watches {
			if !change(w) {
				continue
			}
			if err := s.write(w); err != nil {
				return err
			}
			changed = append(changed, w)
		}
		return nil
	})
	return changed, err
}

func (s *Store) write(w *Watch) error {
	return writeJSON(s.path(w.Ref()), w)
}

const storeLock = ".lock"

// listenerLock is held by a running listener for its whole life, connected
// or not, so RemoveState sees a listener whose heartbeat has gone stale
// while it reconnects.
const listenerLock = "listener.lock"

// HoldListener marks the store as having a running listener until release
// is called (or the process exits). A second listener on the store is
// refused.
func (s *Store) HoldListener() (release func(), err error) {
	release, err = filelock.TryLock(s.meta(listenerLock))
	if errors.Is(err, filelock.ErrBusy) {
		return nil, errors.New("another `watch listen` is running for this profile")
	}
	if err != nil {
		return nil, fmt.Errorf("locking the listener: %w", err)
	}
	return release, nil
}

// listenerHeld reports whether a listener holds the store in dir. It takes
// the lock and lets it go at once: Windows cannot delete a file held open.
func listenerHeld(dir string) (bool, error) {
	path := filepath.Join(dir, metaDir, listenerLock)
	if have, err := exists(path); err != nil || !have {
		return false, err
	}
	release, err := filelock.TryLock(path)
	if errors.Is(err, filelock.ErrBusy) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking the listener: %w", err)
	}
	release()
	return false, nil
}

// withLock runs fn holding the store's lock file, which serializes writers
// across processes: the listener, and add and remove from the CLI. Holders
// only read and write files; nothing that waits on the network runs under
// it.
func (s *Store) withLock(fn func() error) error {
	unlock, err := filelock.Lock(filepath.Join(s.dir, storeLock))
	if err != nil {
		return fmt.Errorf("locking the watch store: %w", err)
	}
	defer unlock()
	return fn()
}

// Listener reads the listener's state; a listener that never ran has none.
func (s *Store) Listener() (Listener, error) {
	var l Listener
	err := readJSON(filepath.Join(s.dir, listenerFile), &l)
	if errors.Is(err, os.ErrNotExist) {
		return Listener{}, nil
	}
	return l, err
}

// SaveListener publishes the listener's state.
func (s *Store) SaveListener(l Listener) error {
	return writeJSON(filepath.Join(s.dir, listenerFile), l)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s does not parse: %w", path, err)
	}
	return nil
}

// writeJSON replaces path in one rename, so a reader never sees half a file.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
