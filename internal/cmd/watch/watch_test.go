package watch

import (
	"bytes"
	"context"
	"errors"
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
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
	"github.com/open-cli-collective/slack-chat-api/internal/watch"
)

func capture(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	orig := output.Writer
	output.Writer = &buf
	t.Cleanup(func() { output.Writer = orig })
	fn()
	return buf.String()
}

const ref = "C0123ABCD/1790000000.000100"

func storeWith(t *testing.T, live bool) (*watch.Store, *watch.Watch) {
	t.Helper()
	s, err := watch.OpenDir(t.TempDir())
	require.NoError(t, err)
	w := &watch.Watch{Channel: "C0123ABCD", TS: "1790000000.000100", ThreadTS: "1790000000.000100",
		ExpiresAt: time.Now().Add(time.Hour), Activity: "before\n"}
	require.NoError(t, s.Save(w))
	l := watch.Listener{PID: 1}
	if live {
		l.LastOK = time.Now()
	}
	require.NoError(t, s.SaveListener(l))
	return s, w
}

func TestWait_ReturnsWhenTheThreadChanges(t *testing.T) {
	s, w := storeWith(t, true)
	go func() {
		time.Sleep(50 * time.Millisecond)
		w.Activity = "before\nafter\n"
		_ = s.Save(w)
	}()
	require.NoError(t, runWait(context.Background(), ref, 5*time.Second, 10*time.Millisecond, s, time.Now))
}

func TestWait_FailsInsteadOfWaitingOnAListenerThatIsGone(t *testing.T) {
	s, _ := storeWith(t, false)
	err := runWait(context.Background(), ref, 0, 10*time.Millisecond, s, time.Now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slck --profile <name> watch listen")

	s, _ = storeWith(t, true)
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = s.SaveListener(watch.Listener{PID: 1})
	}()
	err = runWait(context.Background(), ref, 0, 10*time.Millisecond, s, time.Now)
	require.Error(t, err, "the listener stopping ends the wait")
}

func TestWait_GivesUpAtTheTimeoutOrWhenTheWatchIsRemoved(t *testing.T) {
	s, _ := storeWith(t, true)
	err := runWait(context.Background(), ref, 50*time.Millisecond, 10*time.Millisecond, s, time.Now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no new activity")

	s, w := storeWith(t, true)
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = s.Remove(w.Ref())
	}()
	err = runWait(context.Background(), ref, 0, 10*time.Millisecond, s, time.Now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not watched")
}

func TestClicks_ListsTheListenersClicksAfterSinceAndFailsWhenItIsGone(t *testing.T) {
	s, _ := storeWith(t, true)
	now := time.Now()
	at := func(offset int) string { return fmt.Sprintf("%d.000001", now.Unix()-int64(offset)) }
	_, err := s.AddClicks([]watch.Click{
		{At: at(30), Channel: "C0123ABCD", MessageTS: "1790000000.000100", User: "U0333CCCC", ActionID: "pick_1", Value: "1"},
		{At: at(20), Channel: "C0999ZZZZ", MessageTS: "1790000000.000200", User: "U0333CCCC", ActionID: "done"},
		{At: at(10), Channel: "C0123ABCD", MessageTS: "1790000000.000100", User: "U0444DDDD", ActionID: "pick_2", Value: "two | 2"},
	}, now)
	require.NoError(t, err)

	out := capture(t, func() {
		output.OutputFormat = output.FormatTable
		t.Cleanup(func() { output.OutputFormat = output.FormatText })
		require.NoError(t, runClicks(s, at(25), "C0123ABCD", now))
	})
	assert.Equal(t, []string{
		"ACTION_TS | CHANNEL | MESSAGE_TS | USER_ID | ACTION_ID | VALUE",
		at(10) + " | C0123ABCD | 1790000000.000100 | U0444DDDD | pick_2 | two ¦ 2",
	}, strings.Split(strings.TrimSpace(out), "\n"))

	gone, _ := storeWith(t, false)
	err = runClicks(gone, "", "", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the listener is")

	err = runClicks(s, "yesterday", "", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not a Slack ts")
}

func TestClicks_KeepsTextTheAppSetToOneCleanLine(t *testing.T) {
	s, _ := storeWith(t, true)
	now := time.Now()
	_, err := s.AddClicks([]watch.Click{{At: fmt.Sprintf("%d.000001", now.Unix()-5), Channel: "C0123ABCD", MessageTS: "1790000000.000100", User: "U0444DDDD", ActionID: "pick\x1b[2J", Value: "\x1b]0;title\x07two\nlines"}}, now)
	require.NoError(t, err)
	out := capture(t, func() { require.NoError(t, runClicks(s, "", "", now)) })
	assert.NotContains(t, out, "\x1b")
	assert.Contains(t, out, "U0444DDDD clicked pick[2J (]0;titletwo lines)")
}

func TestClicks_FailsWhenTheListenerLostAClickAfterSince(t *testing.T) {
	s, _ := storeWith(t, true)
	now := time.Now()
	at := func(offset int) string { return fmt.Sprintf("%d.000001", now.Unix()-int64(offset)) }
	l, err := s.Listener()
	require.NoError(t, err)
	l.ClicksLost = "disk full"
	l.ClicksLostAt = now.Add(-15 * time.Second)
	require.NoError(t, s.SaveListener(l))

	err = runClicks(s, at(30), "", now)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "could not keep a click")
	assert.Contains(t, err.Error(), "disk full")
	require.NoError(t, runClicks(s, at(5), "", now), "the loss came before --since")

	var stderr bytes.Buffer
	orig := output.ErrWriter
	output.ErrWriter = &stderr
	t.Cleanup(func() { output.ErrWriter = orig })
	capture(t, func() { require.NoError(t, runClicks(s, "", "", now)) })
	assert.Contains(t, stderr.String(), "warning: the listener could not keep a click")
}

func TestThreadClient_FallsBackToTheBotOnlyWithoutAUserToken(t *testing.T) {
	user := client.NewWithConfig("http://user.invalid", "xoxp-user", nil)
	bot := client.NewWithConfig("http://bot.invalid", "xoxb-bot", nil)
	missing := fmt.Errorf("user token required: %w", keychain.ErrMissingUserToken)
	locked := errors.New("read user_token from slack-chat-api/default: keyring locked")
	for _, c := range []struct {
		name    string
		user    func() (*client.Client, error)
		bot     func() (*client.Client, error)
		want    *client.Client
		wantErr string
	}{
		{"the user token", func() (*client.Client, error) { return user, nil }, nil, user, ""},
		{"no user token, a bot token", func() (*client.Client, error) { return nil, missing }, func() (*client.Client, error) { return bot, nil }, bot, ""},
		{"no token at all", func() (*client.Client, error) { return nil, missing }, func() (*client.Client, error) { return nil, keychain.ErrMissingBotToken }, nil, "and no bot token either"},
		{"a keyring that fails", func() (*client.Client, error) { return nil, locked }, nil, nil, "keyring locked"},
	} {
		t.Run(c.name, func(t *testing.T) {
			bot := c.bot
			if bot == nil {
				bot = func() (*client.Client, error) { t.Fatal("the bot token is not read"); return nil, nil }
			}
			got, err := threadClientFrom(c.user, bot)
			if c.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), c.wantErr)
				if c.name == "no token at all" {
					assert.ErrorIs(t, err, keychain.ErrMissingUserToken)
					assert.ErrorIs(t, err, keychain.ErrMissingBotToken)
				}
				return
			}
			require.NoError(t, err)
			assert.Same(t, c.want, got)
		})
	}
}

func TestThreadClient_ReadsWithTheBotWhenTheBundleHasNoUserToken(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	st, err := keychain.Open()
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken("xoxb-test-only"))
	require.NoError(t, st.Close())
	_, err = client.NewUserClient()
	require.ErrorIs(t, err, keychain.ErrMissingUserToken)
	c, err := threadClient()
	require.NoError(t, err)
	assert.NotNil(t, c)
}

// A second listener on a store whose listener is reconnecting (heartbeat
// stale, lock held) is refused before it connects.
func TestListen_RefusesASecondListener(t *testing.T) {
	s, _ := storeWith(t, false)
	release, err := s.HoldListener()
	require.NoError(t, err)
	defer release()
	err = runListen(context.Background(), s, nil, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "another `watch listen` is running")
}

// earlierState leaves what slck before 4.0 left in watches/ (a watch of
// ref and a live listener holding no lock, no owner record) and opens the
// default profile's store.
func earlierState(t *testing.T, listenerLive bool) (*watch.Store, string) {
	t.Helper()
	statedirtest.Hermetic(t)
	base, err := statedir.Data{Tool: "slck"}.DataDirEnsured()
	require.NoError(t, err)
	legacy := filepath.Join(base, "watches")
	old, err := watch.OpenDir(legacy)
	require.NoError(t, err)
	require.NoError(t, old.Save(&watch.Watch{Channel: "C0123ABCD", TS: "1790000000.000100", ThreadTS: "1790000000.000100", ExpiresAt: time.Now().Add(time.Hour)}))
	l := watch.Listener{PID: 4058}
	if listenerLive {
		l.LastOK = time.Now()
	}
	require.NoError(t, old.SaveListener(l))
	require.NoError(t, os.RemoveAll(filepath.Join(legacy, "meta")))
	s, err := watch.Open("default")
	require.NoError(t, err)
	return s, legacy
}

func captureErr(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	orig := output.ErrWriter
	output.ErrWriter = &buf
	t.Cleanup(func() { output.ErrWriter = orig })
	return &buf
}

// After an upgrade, list says where the earlier watches are and that their
// listener fails on its next start, instead of only "not running".
func TestList_WarnsAboutAnEarlierSlcksWatchesAndListener(t *testing.T) {
	s, legacy := earlierState(t, true)
	stderr := captureErr(t)
	out := capture(t, func() { require.NoError(t, runList(s, time.Now())) })
	assert.Contains(t, out, "Listener: not running")
	assert.Contains(t, stderr.String(), "warning: "+legacy+" holds 1 watches")
	assert.Contains(t, stderr.String(), "pid 4058")
	assert.Contains(t, stderr.String(), "before 4.0")
}

func TestList_WarnsAboutItsOwnListenerFromBefore4(t *testing.T) {
	s, _ := storeWith(t, true)
	stderr := captureErr(t)
	capture(t, func() { require.NoError(t, runList(s, time.Now())) })
	assert.Contains(t, stderr.String(), "the listener (pid 1) is from slck before 4.0")

	release, err := s.HoldListener()
	require.NoError(t, err)
	defer release()
	stderr.Reset()
	capture(t, func() { require.NoError(t, runList(s, time.Now())) })
	assert.Empty(t, stderr.String(), "a slck 4 listener")
}

func TestStatus_SaysWhereAWatchAnEarlierSlckKeptIs(t *testing.T) {
	s, legacy := earlierState(t, true)
	_, err := current(s, ref, time.Now())
	require.Error(t, err)
	assert.Contains(t, err.Error(), ref+" is not watched by this profile: "+legacy)

	s, legacy = earlierState(t, false)
	require.NoError(t, s.Save(&watch.Watch{Channel: "C0123ABCD", TS: "1790000000.000200", ExpiresAt: time.Now().Add(time.Hour)}))
	_, err = current(s, "C0123ABCD/1790000000.000200", time.Now())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the listener is not running")
	assert.Contains(t, err.Error(), legacy+" holds 1 watches this profile does not read and no listener follows")
}

func TestListen_RefusesToStartBesideAnEarlierSlcksListener(t *testing.T) {
	s, legacy := earlierState(t, true)
	err := runListen(context.Background(), s, nil, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not starting a second listener beside it: "+legacy)
}

// Watches an earlier slck left with no listener running do not stop the
// profile's listener; it starts and warns.
func TestCanListen_StartsBesideLeftoverWatchesWithNoListener(t *testing.T) {
	s, legacy := earlierState(t, false)
	e, err := canListen(s, time.Now())
	require.NoError(t, err)
	require.NotNil(t, e)
	assert.Equal(t, legacy, e.Dir)
	assert.Equal(t, 1, e.Watches)
}

// The checks behind the warnings never fail the command they run in: add
// has saved its watch and list has its watches to print.
func TestWarnListeners_WarnsAndReportsAnUnreadableCheckAsAWarning(t *testing.T) {
	s, legacy := earlierState(t, true)
	stderr := captureErr(t)
	warnListeners(s, time.Now())
	assert.Contains(t, stderr.String(), "warning: "+legacy+" holds 1 watches")

	require.NoError(t, os.WriteFile(filepath.Join(legacy, "listener.json"), []byte("{not json"), 0o600))
	stderr.Reset()
	out := capture(t, func() { require.NoError(t, runList(s, time.Now())) })
	assert.Contains(t, out, "Listener: not running")
	assert.Contains(t, stderr.String(), "warning: checking for watches an earlier slck kept")
}
