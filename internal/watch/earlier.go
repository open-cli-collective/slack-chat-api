package watch

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/open-cli-collective/slack-chat-api/internal/messageref"
)

// Earlier is state an earlier slck left in the legacy watches/ directory
// that the profile's store does not read: watches, and a listener that may
// still be updating them.
type Earlier struct {
	// Dir is the legacy directory; Into is the profile's store.
	Dir, Into string
	// Watches counts the watch files in Dir.
	Watches  int
	Listener Listener
	// Before4 is set when Listener is live without holding Dir's listener
	// lock. Only a listener from slck before 4.0 runs so, and its service
	// may not pass --profile, which slck 4 refuses.
	Before4 bool
}

// Earlier reports what the legacy watches/ directory holds that s does not
// read, or nil when s is that directory, when it records another profile,
// or when it has no watches and no live listener. A directory an earlier
// slck left without an owner record belongs to no profile now: slck cannot
// tell which workspace its watches were for, so it reports them rather than
// reading them.
func (s *Store) Earlier(now time.Time) (*Earlier, error) {
	if s.legacy == "" || s.legacy == s.dir {
		return nil, nil
	}
	entries, err := os.ReadDir(s.legacy)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec ownerRecord
	err = readJSON(filepath.Join(s.legacy, metaDir, ownerFile), &rec)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if rec.Profile != "" && rec.Profile != s.profile {
		return nil, nil
	}
	e := &Earlier{Dir: s.legacy, Into: s.dir}
	for _, entry := range entries {
		if !entry.IsDir() && isWatchFile(entry.Name()) {
			e.Watches++
		}
	}
	if err := readJSON(filepath.Join(s.legacy, listenerFile), &e.Listener); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	live := e.Listener.Live(now)
	if e.Watches == 0 && !live {
		return nil, nil
	}
	if live {
		held, err := listenerHeld(s.legacy)
		if err != nil {
			return nil, err
		}
		e.Before4 = !held
	}
	return e, nil
}

// Describe says what is left in Dir and how to keep it, for people.
func (e *Earlier) Describe(now time.Time) string {
	live := e.Listener.Live(now)
	var what string
	switch {
	case live && e.Watches > 0:
		what = fmt.Sprintf("%s holds %d watches this profile does not read, and a listener (pid %d) still updates them", e.Dir, e.Watches, e.Listener.PID)
	case live:
		what = fmt.Sprintf("a listener (pid %d) is running on %s, which this profile does not use", e.Listener.PID, e.Dir)
	default:
		what = fmt.Sprintf("%s holds %d watches this profile does not read and no listener follows", e.Dir, e.Watches)
	}
	if e.Before4 {
		what += ". That listener is from slck before 4.0: slck 4 refuses `watch listen` without --profile, so its service fails the next time it starts"
	}
	switch {
	case live && e.Watches > 0:
		return fmt.Sprintf("%s. To keep them, stop that listener, move the <channel>_<ts>.json files from %s into %s, and start `slck --profile <name> watch listen`, with --profile in its service", what, e.Dir, e.Into)
	case live:
		return fmt.Sprintf("%s. Stop it and start `slck --profile <name> watch listen`, with --profile in its service", what)
	}
	return fmt.Sprintf("%s. To keep them, move the <channel>_<ts>.json files from %s into %s, then restart the profile's listener so it reads what they missed", what, e.Dir, e.Into)
}

// Has reports whether Dir holds a watch of ref.
func (e *Earlier) Has(ref messageref.Ref) bool {
	_, err := os.Stat((&Store{dir: e.Dir}).path(ref))
	return err == nil
}

// ListenerBefore4 reports whether the store's listener is live without
// holding the store's listener lock, as only a listener from slck before
// 4.0 runs. Its service may not pass --profile, which slck 4 refuses.
func (s *Store) ListenerBefore4(now time.Time) (bool, error) {
	l, err := s.Listener()
	if err != nil || !l.Live(now) {
		return false, err
	}
	held, err := listenerHeld(s.dir)
	return !held, err
}
