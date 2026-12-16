// Package watch implements `slck watch`: follow messages for replies and
// reactions as Slack pushes them, instead of polling.
package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/messageref"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/render"
	"github.com/open-cli-collective/slack-chat-api/internal/watch"
)

// NewCmd creates the watch command with its subcommands.
func NewCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "watch",
		Short: "Follow messages for replies and reactions as they happen",
		Long: `Follow messages for replies and reactions as Slack pushes them.

'slck --profile <name> watch add <ref>' follows a message: replies in its thread (from that
message on), reactions on any of them, edits and deletions. One listener,
'slck --profile <name> watch listen', holds a Socket Mode connection and keeps each watched
thread in a local file. 'status' and 'wait' read those files and never call
Slack, so any number of them can run at once.

A message ref is <channel_id>/<ts> or a permalink, as 'slck search' and
'slck messages send --permalink' print it.

Setup, once per Slack app (the app slck's user token belongs to):
  1. In the app's manifest set settings.socket_mode_enabled: true and
     settings.event_subscriptions.user_events to message.channels,
     message.groups, message.im, message.mpim, reaction_added and
     reaction_removed, and add the user scopes channels:history,
     groups:history, im:history, mpim:history and reactions:read
     ('slck apps update'). Reinstall the app so the user token gains the
     scopes.
  2. Generate an app-level token with the connections:write scope (the
     app's Basic Information page) and store it:
       <command that prints the token> | slck --profile work set-credential --key app_token --stdin
  3. Keep 'slck --profile <name> watch listen' running, for example as a launchd agent or a
     systemd user service.

Slack sends the listener every message and reaction in the conversations
the user is in; the listener keeps the ones on watched threads and drops
the rest. Each time it connects after being away, it reads each watched
thread once to catch up on what happened meanwhile.

Buttons: with settings.interactivity.is_enabled: true in the manifest (no
request URL: clicks arrive over the same connection), the listener keeps
every button click in the app's messages for 30 days. 'slck watch clicks'
lists them, and a watched message's status lists its own.

Each profile has its own watches, clicks and listener: 'slck --profile
<name> watch ...' uses that profile's tokens and keeps its state apart, so
one listener runs per profile. A bundle without a user token reads
threads with its bot token.

Examples:
  slck --profile work watch add C0123ABCD45/1790000000.123456
  slck --profile work watch wait C0123ABCD45/1790000000.123456      # blocks until it changes
  slck --profile work watch status C0123ABCD45/1790000000.123456
  slck --profile work watch list
  slck --profile work watch clicks --since 1790000000.000000 -o table
  slck --profile work watch remove C0123ABCD45/1790000000.123456`,
	}
	cmd.AddCommand(newAddCmd(), newListCmd(), newRemoveCmd(), newStatusCmd(), newWaitCmd(), newListenCmd(), newClicksCmd())
	return cmd
}

// openStore opens the watch store of the profile --profile selects, kept
// under its credential segment.
func openStore() (*watch.Store, error) {
	segment, err := keychain.StateProfile()
	if err != nil {
		return nil, err
	}
	return watch.Open(segment)
}

// threadClient reads threads with the bundle's user token, or with its bot
// token when the bundle has no user token (an app that only posts and takes
// button clicks). A bot reads only the conversations it is in.
func threadClient() (*client.Client, error) {
	return threadClientFrom(client.NewUserClient, client.NewBotClient)
}

// threadClientFrom falls back to the bot only when the bundle has no user
// token. Any other failure (a locked keyring, a bad credential_ref) is
// returned as it is, so a read never quietly loses the user's access.
func threadClientFrom(user, bot func() (*client.Client, error)) (*client.Client, error) {
	c, err := user()
	if err == nil {
		return c, nil
	}
	if !errors.Is(err, keychain.ErrMissingUserToken) {
		return nil, err
	}
	b, botErr := bot()
	if botErr != nil {
		return nil, fmt.Errorf("%w (and no bot token either: %w)", err, botErr)
	}
	return b, nil
}

func newAddCmd() *cobra.Command {
	var days int
	cmd := &cobra.Command{
		Use:   "add <message-ref>",
		Short: "Follow a message for replies and reactions",
		Long: `Follow a message for replies in its thread and reactions, as the
listener receives them. Reads the thread once now, with the user token (the
bot token when the bundle has none), so 'status' shows it at once and 'wait'
sees only what comes after.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			c, err := threadClient()
			if err != nil {
				return err
			}
			return runAdd(args[0], days, store, c, time.Now())
		},
	}
	cmd.Flags().IntVar(&days, "days", 14, "Stop following the message after this many days")
	return cmd
}

func runAdd(input string, days int, store *watch.Store, c *client.Client, now time.Time) error {
	ref, err := messageref.Parse(input)
	if err != nil {
		return err
	}
	if days < 1 {
		return fmt.Errorf("--days must be at least 1")
	}
	syncer := watch.NewSyncer(context.Background(), store, c, renderer(c), func() time.Time { return now }, os.Getpid(), logf)
	w, err := syncer.Add(ref, days)
	if err != nil {
		return err
	}
	output.Printf("Watching %s until %s.\n", ref, w.ExpiresAt.Local().Format("2006-01-02"))
	if l, err := store.Listener(); err == nil && !l.Live(now) {
		output.Printf("The listener is %s.\n", l.Describe(now))
	}
	warnListeners(store, now)
	return nil
}

// warnListeners warns, on standard error, about a listener that slck 4
// will refuse when it restarts, and about watches an earlier slck kept
// where this profile does not read them. A check that cannot read its
// files is a warning too: the command it runs in has done its work.
func warnListeners(store *watch.Store, now time.Time) {
	before4, err := store.ListenerBefore4(now)
	if err != nil {
		warn("checking the listener: %v", err)
	} else if before4 {
		if l, err := store.Listener(); err == nil {
			warn("the listener (pid %d) is from slck before 4.0: slck 4 refuses `watch listen` without --profile, so unless its service passes `--profile <name>` it fails the next time it starts", l.PID)
		}
	}
	e, err := store.Earlier(now)
	if err != nil {
		warn("checking for watches an earlier slck kept: %v", err)
	} else if e != nil {
		warn("%s", e.Describe(now))
	}
}

func warn(format string, args ...any) {
	_, _ = fmt.Fprintf(output.ErrWriter, "warning: "+format+"\n", args...)
}

// renderer renders a watch's messages as `messages read` prints them,
// resolving names with c, or from names already resolved.
func renderer(c *client.Client) watch.Renderers {
	resolver := client.NewUserResolver(c)
	cached := resolver.CacheOnly()
	return watch.Renderers{
		Render: func(msgs []client.Message) string { return render.MessageList(msgs, resolver) },
		Cached: func(msgs []client.Message) string { return render.MessageList(msgs, cached) },
	}
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List followed messages and whether the listener is connected",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			return runList(store, time.Now())
		},
	}
}

func runList(store *watch.Store, now time.Time) error {
	l, err := store.Listener()
	if err != nil {
		return err
	}
	output.Printf("Listener: %s\n", l.Describe(now))
	warnListeners(store, now)
	watches, err := store.List()
	if err != nil {
		return err
	}
	if len(watches) == 0 {
		output.Println("No messages watched.")
		return nil
	}
	output.Println()
	output.Println("REF | UNTIL | MESSAGES")
	for _, w := range watches {
		output.Printf("%s | %s | %d\n", w.Ref(), w.ExpiresAt.Local().Format("2006-01-02"), len(w.Messages))
	}
	return nil
}

func newRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <message-ref>",
		Aliases: []string{"rm"},
		Short:   "Stop following a message",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, err := messageref.Parse(args[0])
			if err != nil {
				return err
			}
			store, err := openStore()
			if err != nil {
				return err
			}
			if err := store.Remove(ref); err != nil {
				return err
			}
			output.Printf("Stopped watching %s.\n", ref)
			return nil
		},
	}
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <message-ref>",
		Short: "Print a followed message's thread and reactions",
		Long: `Print a followed message's thread and reactions as the listener last
saw them, in the format of 'slck messages read'. Reads the local watch file
only. The output changes only when the thread does, so it suits a check
command that flags a change.

Fails when the listener is not connected, since the file may then be stale.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			w, err := current(store, args[0], time.Now())
			if err != nil {
				return err
			}
			output.Printf("%s", w.Activity)
			return nil
		},
	}
}

// current loads a watch, refusing when the listener is not keeping it up to
// date.
func current(store *watch.Store, input string, now time.Time) (*watch.Watch, error) {
	ref, err := messageref.Parse(input)
	if err != nil {
		return nil, err
	}
	w, err := store.Load(ref)
	if errors.Is(err, watch.ErrNotWatched) {
		if e, earlierErr := store.Earlier(now); earlierErr == nil && e != nil && e.Has(ref) {
			return nil, fmt.Errorf("%s is not watched by this profile: %s", ref, e.Describe(now))
		}
		return nil, fmt.Errorf("%s is not watched; run `slck --profile <name> watch add %s`", ref, ref)
	}
	if err != nil {
		return nil, err
	}
	l, err := store.Listener()
	if err != nil {
		return nil, err
	}
	if !l.Live(now) {
		if e, earlierErr := store.Earlier(now); earlierErr == nil && e != nil {
			return nil, fmt.Errorf("the listener is %s; %s", l.Describe(now), e.Describe(now))
		}
		return nil, fmt.Errorf("the listener is %s", l.Describe(now))
	}
	return w, nil
}

func newWaitCmd() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait <message-ref>",
		Short: "Block until a followed message gets a reply, reaction or edit",
		Long: `Block until a followed message's thread changes, then print it and exit 0.
Reads the local watch file once a second and never calls Slack.

Exits 1 when the listener stops being connected, the watch is removed or
expires, or --timeout passes, so a waiting process never waits on a
connection that is gone. Run it in the background and act when it exits.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runWait(ctx, args[0], timeout, time.Second, store, time.Now)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "Give up after this long (for example 8h); 0 waits as long as the watch lasts")
	return cmd
}

func runWait(ctx context.Context, input string, timeout, every time.Duration, store *watch.Store, now func() time.Time) error {
	w, err := current(store, input, now())
	if err != nil {
		return err
	}
	baseline := w.Activity
	started := now()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		w, err := current(store, input, now())
		if err != nil {
			return err
		}
		if w.Activity != baseline {
			output.Printf("New activity on %s:\n%s", w.Ref(), w.Activity)
			return nil
		}
		if now().After(w.ExpiresAt) {
			return fmt.Errorf("the watch on %s expired with no new activity", w.Ref())
		}
		if timeout > 0 && now().Sub(started) >= timeout {
			return fmt.Errorf("no new activity on %s within %s", w.Ref(), timeout)
		}
	}
}

func newListenCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "listen",
		Short: "Hold the Socket Mode connection that keeps watches up to date",
		Long: `Hold a Socket Mode connection with the app-level token and keep every
watched thread's file up to date. Runs until interrupted; reconnects when the
connection drops or Slack asks for a new one. Logs to standard error.

Only one listener runs per profile at a time. Keep it running as a service (a launchd
agent, a systemd user service). See 'slck watch --help' for the app setup.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			// Refuse before reading credentials, which can raise a keychain prompt.
			if _, err := canListen(store, time.Now()); err != nil {
				return err
			}
			app, err := client.NewAppClient()
			if err != nil {
				return err
			}
			user, err := threadClient()
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runListen(ctx, store, app, user)
		},
	}
}

// canListen refuses while a listener runs on the profile's store, or on an
// earlier slck's watches/ that the store does not read. It returns what
// that directory holds, for a warning.
func canListen(store *watch.Store, now time.Time) (*watch.Earlier, error) {
	if l, err := store.Listener(); err == nil && l.Live(now) && l.PID != os.Getpid() {
		return nil, fmt.Errorf("a listener is already %s", l.Describe(now))
	}
	e, err := store.Earlier(now)
	if err != nil {
		return nil, err
	}
	if e != nil && e.Listener.Live(now) {
		return nil, fmt.Errorf("not starting a second listener beside it: %s", e.Describe(now))
	}
	return e, nil
}

func runListen(ctx context.Context, store *watch.Store, app, user *client.Client) error {
	now := time.Now()
	e, err := canListen(store, now)
	if err != nil {
		return err
	}
	if e != nil {
		logf("warning: %s", e.Describe(now))
	}
	release, err := store.HoldListener()
	if err != nil {
		return err
	}
	defer release()
	syncer := watch.NewSyncer(ctx, store, user, renderer(user), time.Now, os.Getpid(), logf)
	defer syncer.Close()
	// apps.connections.open is one short request under the client's 30s
	// timeout; Listen checks ctx around it.
	open := func(context.Context) (string, error) { return app.OpenSocketConnection() }
	return watch.Listen(ctx, open, syncer, logf)
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

func newClicksCmd() *cobra.Command {
	var since, channel string
	cmd := &cobra.Command{
		Use:   "clicks",
		Short: "List the button clicks the listener received",
		Long: `List the button clicks in the app's messages that the listener received,
oldest first: when, the message, who clicked, and the button's action_id and
value. Reads the local file only. Clicks are kept for 30 days.

Fails when the listener is not connected, since clicks made meanwhile are
missing: Slack does not send them again. Fails too when the listener could
not keep a click after --since (a full disk, for example); without --since
it warns about that on standard error and lists what it kept.

With --output table: ACTION_TS | CHANNEL | MESSAGE_TS | USER_ID | ACTION_ID | VALUE,
one click per line.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			return runClicks(store, since, channel, time.Now())
		},
	}
	cmd.Flags().StringVar(&since, "since", "", "Only clicks after this action_ts")
	cmd.Flags().StringVar(&channel, "channel", "", "Only clicks in this channel id")
	return cmd
}

func runClicks(store *watch.Store, since, channel string, now time.Time) error {
	if since != "" && !watch.ValidTS(since) {
		return fmt.Errorf("--since %q is not a Slack ts (seconds, a dot and microseconds)", since)
	}
	l, err := store.Listener()
	if err != nil {
		return err
	}
	if !l.Live(now) {
		return fmt.Errorf("the listener is %s", l.Describe(now))
	}
	if !l.ClicksLostAt.IsZero() {
		lost := fmt.Sprintf("the listener could not keep a click at %s (%s); clicks after that may be missing", l.ClicksLostAt.Local().Format("2006-01-02 15:04"), l.ClicksLost)
		if since == "" {
			_, _ = fmt.Fprintf(output.ErrWriter, "warning: %s\n", lost)
		} else if !watch.TSAfter(since, fmt.Sprintf("%d.%06d", l.ClicksLostAt.Unix(), l.ClicksLostAt.Nanosecond()/1000)) {
			return errors.New(lost)
		}
	}
	all, err := store.Clicks()
	if err != nil {
		return err
	}
	var clicks []watch.Click
	for _, c := range all {
		if (since == "" || watch.TSAfter(c.At, since)) && (channel == "" || c.Channel == channel) {
			clicks = append(clicks, c)
		}
	}
	if output.OutputFormat == output.FormatTable {
		rows := make([][]string, 0, len(clicks))
		for _, c := range clicks {
			rows = append(rows, []string{c.At, c.Channel, c.MessageTS, c.User, c.ActionID, c.Value})
		}
		output.SearchTable([]string{"ACTION_TS", "CHANNEL", "MESSAGE_TS", "USER_ID", "ACTION_ID", "VALUE"}, rows, 0)
		return nil
	}
	if len(clicks) == 0 {
		output.Printf("No clicks.\n")
		return nil
	}
	for _, c := range clicks {
		output.Printf("%s  %s/%s  %s clicked %s", output.OneLine(c.At), output.OneLine(c.Channel), output.OneLine(c.MessageTS), output.OneLine(c.User), output.OneLine(c.ActionID))
		if c.Value != "" {
			output.Printf(" (%s)", output.OneLine(c.Value))
		}
		output.Printf("\n")
	}
	return nil
}
