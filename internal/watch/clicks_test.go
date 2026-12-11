package watch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
)

func blockActions(t *testing.T) json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "block-actions.json"))
	require.NoError(t, err)
	return data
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
	require.NoError(t, store.AddClicks([]Click{newer, old}, now))
	require.NoError(t, store.AddClicks([]Click{recent}, now))
	clicks, err := store.Clicks()
	require.NoError(t, err)
	assert.Equal(t, []Click{recent, newer}, clicks, "oldest first, the expired one dropped")

	watches, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, watches, "the clicks file is not a watch")
	assert.True(t, TSAfter("1790000000.000010", "1790000000.000009"))
	assert.True(t, TSAfter("10000000000.000000", "9999999999.999999"))
}

func TestStore_KeepsTheNewestClicksPastTheLimit(t *testing.T) {
	store, err := OpenDir(t.TempDir())
	require.NoError(t, err)
	now := time.Unix(1790000000, 0)
	clicks := make([]Click, MaxClicks+3)
	for i := range clicks {
		clicks[i] = Click{At: fmt.Sprintf("%d.%06d", now.Unix()-10, i), Channel: "C1", MessageTS: "1.1", User: "U1", ActionID: "a"}
	}
	require.NoError(t, store.AddClicks(clicks, now))
	kept, err := store.Clicks()
	require.NoError(t, err)
	require.Len(t, kept, MaxClicks)
	assert.Equal(t, clicks[3].At, kept[0].At)
}

func TestOpen_RefusesAProfileThatIsNotOneDirectory(t *testing.T) {
	for _, profile := range []string{"..", ".", "a/b"} {
		_, err := Open(profile)
		assert.Error(t, err, profile)
	}
	dir, err := storeDir("brand")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join("profiles", "brand", "watches"), dir)
	dir, err = storeDir("")
	require.NoError(t, err)
	assert.Equal(t, "watches", dir)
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
}
