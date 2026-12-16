package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/cli-common/statedir"
	"github.com/open-cli-collective/cli-common/statedirtest"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/messageref"
)

func blockActions(t *testing.T) json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "block-actions.json"))
	require.NoError(t, err)
	return data
}

func add(t *testing.T, store *Store, clicks []Click, now time.Time) []Click {
	t.Helper()
	added, err := store.AddClicks(clicks, now)
	require.NoError(t, err)
	return added
}

func TestParseClicks_ReadsTheButtonTheMessageAndWhoClicked(t *testing.T) {
	clicks, err := ParseClicks(blockActions(t))
	require.NoError(t, err)
	assert.Equal(t, []Click{{
		At: "1790000500.000600", Channel: "C0123ABCD", MessageTS: "1790000000.000100",
		User: "U0333CCCC", ActionID: "pick_2", BlockID: "options", Value: "2",
	}}, clicks)

	none, err := ParseClicks(json.RawMessage(`{"type":"view_submission","user":{"id":"U0333CCCC"}}`))
	require.NoError(t, err)
	assert.Empty(t, none, "only block_actions carry clicks")
	_, err = ParseClicks(json.RawMessage(`{`))
	assert.Error(t, err)
}

func TestStore_KeepsClicksForThirtyDaysAndApartFromWatches(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	now := time.Unix(1790000000, 0)
	old := Click{At: fmt.Sprintf("%d.000001", now.Add(-31*24*time.Hour).Unix()), Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "a"}
	recent := Click{At: fmt.Sprintf("%d.000001", now.Add(-time.Hour).Unix()), Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "b"}
	newer := Click{At: fmt.Sprintf("%d.000002", now.Add(-time.Hour).Unix()), Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "c"}
	add(t, store, []Click{newer, old}, now)
	add(t, store, []Click{recent}, now)
	clicks, err := store.Clicks()
	require.NoError(t, err)
	assert.Equal(t, []Click{recent, newer}, clicks, "oldest first, the expired one dropped")

	watches, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, watches, "the clicks file is not a watch")
	assert.True(t, TSAfter("1790000000.000010", "1790000000.000009"))
	assert.True(t, TSAfter("10000000000.000000", "9999999999.999999"))
}

func TestTSAfter_OrdersTsValuesAsNumbers(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		after bool
	}{
		{"1790000000.5", "1790000000.000001", true},
		{"1790000000.000001", "1790000000.5", false},
		{"1790000000.5", "1790000000.500000", false},
		{"1790000000.500000", "1790000000.5", false},
		{"1790000000", "1789999999.999999", true},
		{"1790000000.000001", "1790000000", true},
		{"01790000000.000002", "1790000000.000001", true},
	} {
		assert.Equal(t, c.after, TSAfter(c.a, c.b), "%s after %s", c.a, c.b)
	}
	for ts, valid := range map[string]bool{"1790000000.000001": true, "1790000000": true, "": false, "1790000000.": false, ".5": false, "17x.1": false, "1.1.1": false, "-1.0": false} {
		assert.Equal(t, valid, ValidTS(ts), ts)
	}
}

func TestStore_KeepsAClickSlackSendsAgainOnce(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	now := time.Unix(1790000000, 0)
	click := Click{At: "1789999990.000001", Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "a", Value: "1"}
	assert.Equal(t, []Click{click}, add(t, store, []Click{click, click}, now))
	assert.Empty(t, add(t, store, []Click{click}, now), "the same click again")
	other := click
	other.User = "U2"
	assert.Equal(t, []Click{other}, add(t, store, []Click{click, other}, now), "another person's click at the same moment")
	clicks, err := store.Clicks()
	require.NoError(t, err)
	assert.Len(t, clicks, 2)
}

func TestStore_KeepsTheNewestClicksPastTheLimit(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	now := time.Unix(1790000000, 0)
	clicks := make([]Click, MaxClicks+3)
	for i := range clicks {
		clicks[i] = Click{At: fmt.Sprintf("%d.%06d", now.Unix()-10, i), Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "a"}
	}
	add(t, store, clicks, now)
	kept, err := store.Clicks()
	require.NoError(t, err)
	require.Len(t, kept, MaxClicks)
	assert.Equal(t, clicks[3].At, kept[0].At)
}

func TestOpen_RefusesAProfileThatIsNotOneDirectory(t *testing.T) {
	statedirtest.Hermetic(t)
	for _, profile := range []string{"..", ".", "a/b", ""} {
		_, err := Open(profile)
		assert.Error(t, err, profile)
	}
	dir, err := storeDir("brand")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("profiles", "brand", "watches"), dir)
}

// Every profile's state is under profiles/<segment>/watches, except that an
// earlier slck's watches/ stays the store of the profile it records, until
// that profile has a directory of its own.
func TestOpen_KeepsAnEarlierSlcksWatchesForTheirProfile(t *testing.T) {
	statedirtest.Hermetic(t)
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	legacy := filepath.Join(base, "watches")
	old, err := OpenDir(legacy)
	require.NoError(t, err)
	require.NoError(t, old.claim("default"))

	st, err := Open("default")
	require.NoError(t, err)
	assert.Equal(t, legacy, st.dir)

	other, err := Open("work")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(base, "profiles", "work", "watches"), other.dir)

	require.NoError(t, os.MkdirAll(filepath.Join(base, "profiles", "default", "watches"), 0o700))
	moved, err := Open("default")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(base, "profiles", "default", "watches"), moved.dir)
}

func TestStore_RefusesAnotherProfilesState(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, store.claim(""), "no owner to check")
	require.NoError(t, store.claim("default"), "a store without an owner takes the first")
	require.NoError(t, store.claim("default"))
	err = store.claim("ci")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `holds profile "default"'s watches and clicks, not profile "ci"'s`)
	watches, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, watches, "the owner file is not a watch")
}

func TestStore_KeepsItsOtherFilesWhereAnEarlierSlckDoesNotReadThem(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, store.claim("default"))
	add(t, store, []Click{{At: "1789999990.000001", Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "a"}}, time.Unix(1790000000, 0))
	require.NoError(t, store.SaveListener(Listener{PID: 1}))
	// An earlier slck lists every .json file but listener.json, and skips
	// directories.
	entries, err := os.ReadDir(store.dir)
	require.NoError(t, err)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			assert.Equal(t, listenerFile, e.Name(), "only watches and listener.json beside the watches")
		}
	}
	assert.FileExists(t, store.meta(clicksFile))
	assert.FileExists(t, store.meta(ownerFile))

	require.NoError(t, os.WriteFile(filepath.Join(store.dir, "notes.json"), []byte("[]"), 0o600))
	watches, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, watches, "a .json file not named <channel>_<ts>.json is not a watch")
	for name, watch := range map[string]bool{"C0123ABCD_1790000000.000100.json": true, "listener.json": false, "clicks.json": false, "C1_x.json": false, "_1.1.json": false, ".tmp-1_1.1.json": false, "C1_1.1": false} {
		assert.Equal(t, watch, isWatchFile(name), name)
	}
}

func TestRenderClicks_KeepsWhatTheAppSetToOneCleanLine(t *testing.T) {
	out := renderClicks([]Click{{At: "1790000000.000001", User: "U1", ActionID: "pick\x1b[2J", Value: "\x1b]0;title\x07two\nlines"}})
	assert.NotContains(t, out, "\x1b")
	assert.NotContains(t, out, "\x07")
	assert.Contains(t, out, "U1 clicked pick[2J (]0;titletwo lines)")
}

func TestSyncer_KeepsClicksAndListsThemUnderAWatchedMessage(t *testing.T) {
	f := &threads{byTS: map[string][]client.Message{parentTS: parentThread()}}
	s, store, _ := newSyncer(t, f)
	_, err := s.Add(parentRef, 1)
	require.NoError(t, err)
	before := activity(t, store)

	s.Interaction(blockActions(t))
	after := activity(t, store)
	assert.NotEqual(t, before, after, "a click changes the watched message's status")
	assert.Contains(t, after, "U0333CCCC clicked pick_2 (2)")
	clicks, err := store.Clicks()
	require.NoError(t, err)
	require.Len(t, clicks, 1)

	other := []byte(`{"type":"block_actions","user":{"id":"U1"},"container":{"channel_id":"C9","message_ts":"1790000001.000001"},"actions":[{"action_id":"done","action_ts":"1790000600.000001"}]}`)
	s.Interaction(other)
	clicks, err = store.Clicks()
	require.NoError(t, err)
	assert.Len(t, clicks, 2, "a click on a message nobody watches is kept too")
	assert.Equal(t, after, activity(t, store))

	// A catch-up rereads the thread and keeps the clicks.
	s.Connected()
	s.wg.Wait()
	assert.Contains(t, activity(t, store), "U0333CCCC clicked pick_2 (2)")

	// Slack sends the payload again when its acknowledgement was lost.
	s.Interaction(blockActions(t))
	assert.Equal(t, 1, strings.Count(activity(t, store), "clicked pick_2"))
	clicks, err = store.Clicks()
	require.NoError(t, err)
	assert.Len(t, clicks, 2)
}

func TestSyncer_ListsTheNewestClicksUnderABusyMessage(t *testing.T) {
	f := &threads{byTS: map[string][]client.Message{parentTS: parentThread()}}
	s, store, _ := newSyncer(t, f)
	_, err := s.Add(parentRef, 1)
	require.NoError(t, err)
	for i := 0; i < MaxWatchClicks+5; i++ {
		s.Interaction([]byte(fmt.Sprintf(`{"type":"block_actions","user":{"id":"U1"},"container":{"channel_id":%q,"message_ts":%q},"actions":[{"action_id":"press_%d","action_ts":"1789999000.%06d"}]}`, parentRef.ChannelID, parentTS, i, i)))
	}
	w, err := store.Load(parentRef)
	require.NoError(t, err)
	require.Len(t, w.Clicks, MaxWatchClicks)
	assert.Equal(t, "press_5", w.Clicks[0].ActionID, "the oldest are dropped")
	assert.NotContains(t, w.Activity, "clicked press_4\n")
	assert.Contains(t, w.Activity, fmt.Sprintf("clicked press_%d", MaxWatchClicks+4))
}

func TestSyncer_RecordsAClickItCouldNotKeep(t *testing.T) {
	f := &threads{byTS: map[string][]client.Message{parentTS: parentThread()}}
	s, store, c := newSyncer(t, f)
	_, err := s.Add(parentRef, 1)
	require.NoError(t, err)
	s.Connected()
	s.wg.Wait()
	// A directory where the clicks file goes: saving clicks fails.
	require.NoError(t, os.Mkdir(store.meta(clicksFile), 0o700))
	s.Interaction(blockActions(t))
	l, err := store.Listener()
	require.NoError(t, err)
	assert.NotEmpty(t, l.ClicksLost)
	assert.True(t, c.now().Equal(l.ClicksLostAt), "lost at %s", l.ClicksLostAt)
	assert.Contains(t, activity(t, store), "U0333CCCC clicked pick_2 (2)", "the watched message still shows it")

	// A listener started later keeps the record.
	next := NewSyncer(context.Background(), store, f, Renderers{Render: renderTexts, Cached: renderTexts}, c.now, 43, func(string, ...any) {})
	next.Connected()
	next.wg.Wait()
	l, err = store.Listener()
	require.NoError(t, err)
	assert.Equal(t, 43, l.PID)
	assert.NotEmpty(t, l.ClicksLost)
}

// RemoveState deletes a profile's store (and the legacy store it owns),
// leaves other profiles' alone, is idempotent, and refuses while the
// profile's listener is connected.
func TestRemoveState(t *testing.T) {
	statedirtest.Hermetic(t)
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	now := time.Unix(1790000000, 0)

	work, err := Open("work")
	require.NoError(t, err)
	_, err = Open("home")
	require.NoError(t, err)
	require.NoError(t, writeJSON(filepath.Join(work.dir, listenerFile), Listener{PID: 42, LastOK: now}))

	err = RemoveState("work", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pid 42")
	_, err = os.Stat(work.dir)
	require.NoError(t, err, "a refused remove deleted the store")

	require.NoError(t, RemoveState("work", now.Add(LiveWithin+time.Second)))
	_, err = os.Stat(filepath.Join(base, "profiles", "work"))
	assert.True(t, os.IsNotExist(err), "store kept: %v", err)
	_, err = os.Stat(filepath.Join(base, "profiles", "home", "watches"))
	assert.NoError(t, err, "another profile's store was removed")
	require.NoError(t, RemoveState("work", now), "removing again")

	legacy, err := OpenDir(filepath.Join(base, legacyDir))
	require.NoError(t, err)
	require.NoError(t, legacy.claim("default"))
	require.NoError(t, RemoveState("home", now))
	_, err = os.Stat(legacy.dir)
	assert.NoError(t, err, "the legacy store of another profile was removed")
	require.NoError(t, RemoveState("default", now))
	_, err = os.Stat(legacy.dir)
	assert.True(t, os.IsNotExist(err), "the profile's legacy store was kept: %v", err)
}

// A listener that is running but reconnecting (its heartbeat stale) still
// holds its lock, so RemoveState refuses; a second listener is refused too.
func TestRemoveState_RefusesARunningListenerWithAStaleHeartbeat(t *testing.T) {
	statedirtest.Hermetic(t)
	now := time.Unix(1790000000, 0)
	work, err := Open("work")
	require.NoError(t, err)
	require.NoError(t, writeJSON(filepath.Join(work.dir, listenerFile),
		Listener{PID: os.Getpid(), LastOK: now.Add(-10 * LiveWithin)}))
	release, err := work.HoldListener()
	require.NoError(t, err)

	_, err = work.HoldListener()
	require.Error(t, err, "a second listener on the store")

	err = CheckRemovable("work", now)
	require.Error(t, err, "CheckRemovable with the listener running")
	_, err = os.Stat(work.dir)
	require.NoError(t, err, "CheckRemovable changed something")

	err = RemoveState("work", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), fmt.Sprintf("pid %d", os.Getpid()))
	_, err = os.Stat(work.dir)
	require.NoError(t, err, "a refused remove deleted the store")

	release()
	require.NoError(t, CheckRemovable("work", now))
	_, err = os.Stat(work.dir)
	require.NoError(t, err, "CheckRemovable deleted the store")
	require.NoError(t, RemoveState("work", now))
	_, err = os.Stat(work.dir)
	assert.True(t, os.IsNotExist(err), "store kept after the listener stopped: %v", err)
}

// An unreadable legacy owner file is an error, not a fresh start that would
// abandon the old store.
func TestOpen_UnreadableLegacyOwnerIsAnError(t *testing.T) {
	statedirtest.Hermetic(t)
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(base, legacyDir, metaDir), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(base, legacyDir, metaDir, ownerFile), []byte("{not json"), 0o600))
	_, err = Open("default")
	require.Error(t, err)
	assert.Contains(t, err.Error(), ownerFile)
	_, err = os.Stat(filepath.Join(base, "profiles", "default"))
	assert.True(t, os.IsNotExist(err), "a fresh store was made: %v", err)
}

// legacyStore writes what slck before 4.0 left in watches/: watch files,
// and a listener record, with no owner record unless owner is set.
func legacyStore(t *testing.T, owner string, watches int, l Listener) string {
	t.Helper()
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	dir := filepath.Join(base, legacyDir)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	for i := range watches {
		require.NoError(t, writeJSON(filepath.Join(dir, fmt.Sprintf("C0123ABCD_179000000%d.000100.json", i)), Watch{Channel: "C0123ABCD"}))
	}
	require.NoError(t, writeJSON(filepath.Join(dir, listenerFile), l))
	if owner != "" {
		old, err := OpenDir(dir)
		require.NoError(t, err)
		require.NoError(t, old.claim(owner))
	}
	return dir
}

// A watches/ directory slck before 4.0 left without an owner record is no
// profile's store, so its watches and its still-running listener are
// reported to the profile, never silently dropped.
func TestEarlier_ReportsWatchesAndAListenerNoProfileReads(t *testing.T) {
	statedirtest.Hermetic(t)
	now := time.Unix(1790000000, 0)
	legacy := legacyStore(t, "", 2, Listener{PID: 4058, LastOK: now})

	st, err := Open("default")
	require.NoError(t, err)
	assert.NotEqual(t, legacy, st.dir, "an unowned legacy store is not adopted")
	e, err := st.Earlier(now)
	require.NoError(t, err)
	require.NotNil(t, e)
	assert.Equal(t, 2, e.Watches)
	assert.True(t, e.Before4, "a live listener holding no lock is from slck before 4.0")
	msg := e.Describe(now)
	for _, want := range []string{legacy, st.dir, "pid 4058", "2 watches", "before 4.0", "stop that listener", "--profile <name> watch listen"} {
		assert.Contains(t, msg, want)
	}
	assert.True(t, e.Has(messageref.Ref{ChannelID: "C0123ABCD", TS: "1790000001.000100"}))
	assert.False(t, e.Has(messageref.Ref{ChannelID: "C0123ABCD", TS: "1790000009.000100"}))

	e, err = st.Earlier(now.Add(LiveWithin + time.Second))
	require.NoError(t, err)
	require.NotNil(t, e, "watches no listener follows are still reported")
	assert.False(t, e.Before4)
	assert.Contains(t, e.Describe(now.Add(LiveWithin+time.Second)), "no listener follows")
}

func TestEarlier_IsNilWhenNothingIsLeftOrItIsAnotherProfiles(t *testing.T) {
	now := time.Unix(1790000000, 0)

	statedirtest.Hermetic(t)
	legacyStore(t, "", 0, Listener{PID: 1, LastOK: now.Add(-time.Hour)})
	st, err := Open("default")
	require.NoError(t, err)
	e, err := st.Earlier(now)
	require.NoError(t, err)
	assert.Nil(t, e, "no watches and no live listener")

	statedirtest.Hermetic(t)
	legacyStore(t, "work", 3, Listener{PID: 1, LastOK: now})
	st, err = Open("default")
	require.NoError(t, err)
	e, err = st.Earlier(now)
	require.NoError(t, err)
	assert.Nil(t, e, "another profile's store")

	statedirtest.Hermetic(t)
	legacy := legacyStore(t, "default", 3, Listener{PID: 1, LastOK: now})
	st, err = Open("default")
	require.NoError(t, err)
	assert.Equal(t, legacy, st.dir)
	e, err = st.Earlier(now)
	require.NoError(t, err)
	assert.Nil(t, e, "the profile's own store")

	dir, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	e, err = dir.Earlier(now)
	require.NoError(t, err)
	assert.Nil(t, e, "a store opened by directory has no legacy directory")
}

// The profile's own legacy store, left behind once profiles/<segment>/watches
// exists, is reported; a listener on it that holds the lock is from slck 4.
func TestEarlier_ReportsTheProfilesOwnStoreLeftBehind(t *testing.T) {
	statedirtest.Hermetic(t)
	now := time.Unix(1790000000, 0)
	legacy := legacyStore(t, "default", 1, Listener{PID: 7, LastOK: now})
	old, err := OpenDir(legacy)
	require.NoError(t, err)
	release, err := old.HoldListener()
	require.NoError(t, err)
	defer release()
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(base, "profiles", "default", "watches"), 0o700))

	st, err := Open("default")
	require.NoError(t, err)
	e, err := st.Earlier(now)
	require.NoError(t, err)
	require.NotNil(t, e)
	assert.Equal(t, 1, e.Watches)
	assert.False(t, e.Before4, "the listener holds its lock")
	assert.NotContains(t, e.Describe(now), "before 4.0")
}

func TestListenerBefore4_OnlyALiveListenerWithoutTheLock(t *testing.T) {
	now := time.Unix(1790000000, 0)
	st, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	before4, err := st.ListenerBefore4(now)
	require.NoError(t, err)
	assert.False(t, before4, "no listener")

	require.NoError(t, st.SaveListener(Listener{PID: 9, LastOK: now}))
	before4, err = st.ListenerBefore4(now)
	require.NoError(t, err)
	assert.True(t, before4)

	release, err := st.HoldListener()
	require.NoError(t, err)
	before4, err = st.ListenerBefore4(now)
	require.NoError(t, err)
	assert.False(t, before4, "a slck 4 listener holds the lock")
	release()

	before4, err = st.ListenerBefore4(now.Add(LiveWithin + time.Second))
	require.NoError(t, err)
	assert.False(t, before4, "a stopped listener")
}

// An owner record that cannot be read is an error, as Open treats it, not a
// reason to report another profile's watches as this one's.
func TestEarlier_UnreadableOwnerIsAnError(t *testing.T) {
	statedirtest.Hermetic(t)
	now := time.Unix(1790000000, 0)
	legacy := legacyStore(t, "", 1, Listener{PID: 1, LastOK: now})
	require.NoError(t, os.MkdirAll(filepath.Join(legacy, metaDir), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(legacy, metaDir, ownerFile), []byte("{not json"), 0o600))
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(base, "profiles", "default", "watches"), 0o700))
	st, err := Open("default")
	require.NoError(t, err)
	_, err = st.Earlier(now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), ownerFile)
}
