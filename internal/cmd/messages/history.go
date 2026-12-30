package messages

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/render"
)

type historyOptions struct {
	limit  int
	oldest string
	latest string
	full   bool
}

func newHistoryCmd() *cobra.Command {
	opts := &historyOptions{}

	cmd := &cobra.Command{
		Use:   "history <channel>",
		Short: "Get channel message history",
		Long: `Get a channel's recent messages.

By default each message is one line, its text cut to 80 characters. With
--full, each message prints with its whole text, as messages thread prints
it: rich-text messages keep their line breaks, indented under the first line.

With --output table, each message is one row of a pipe-delimited table
(TS | USER_ID | USER | TEXT), newest first, in the columns messages thread
uses: its ts, its author's user id ("-" when a bot or app posted without
one), the author's name, and the whole text on one line, with newlines as
spaces and "|" as "¦". Unlike thread's table, it leaves out Slack's notices
about the channel itself (a member joining or leaving, a new topic, purpose
or name). --limit counts them before they are left out, so a page can hold
fewer rows than --limit, or the header alone; page on with --latest set to
the oldest ts read, or to the --oldest you gave when none was printed.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHistory(args[0], opts, nil)
		},
	}

	cmd.Flags().IntVar(&opts.limit, "limit", 20, "Maximum messages to return")
	cmd.Flags().StringVar(&opts.oldest, "oldest", "", "Only messages after this timestamp")
	cmd.Flags().StringVar(&opts.latest, "latest", "", "Only messages before this timestamp")
	cmd.Flags().BoolVar(&opts.full, "full", false, "Print each message's full text instead of one line cut to 80 characters (output can be large; pair with a small --limit)")

	return cmd
}

func runHistory(channel string, opts *historyOptions, c *client.Client) error {
	if c == nil {
		var err error
		c, err = client.New()
		if err != nil {
			return err
		}
	}

	// Resolve channel name to ID if needed
	channelID, err := c.ResolveMessageDestination(channel)
	if err != nil {
		return err
	}

	messages, err := c.GetChannelHistory(channelID, opts.limit, opts.oldest, opts.latest)
	if err != nil {
		return err
	}

	resolver := client.NewUserResolver(c)
	if output.OutputFormat == output.FormatTable {
		headers, rows := render.MessageTable(withoutChannelNotices(messages), resolver)
		output.SearchTable(headers, rows, 0)
		return nil
	}

	if len(messages) == 0 {
		output.Println("No messages found")
		return nil
	}

	if opts.full {
		output.Printf("%s", render.MessageList(messages, resolver))
		return nil
	}
	for _, m := range messages {
		ts := formatTimestamp(m.TS)
		// Compact view — truncation inherently flattens, so the
		// blocks-vs-text distinction doesn't matter here.
		body, _ := messageBody(m, resolver)
		text := truncate(client.LinkLabels(body), 80)
		name := messageAuthor(m, resolver)
		edited := ""
		if m.Edited != nil {
			edited = " [edited]"
		}
		output.Printf("[%s] %s: %s%s\n", ts, name, text, edited)
		if files := renderFiles(m.Files); files != "" {
			output.Printf("%s", files)
		}
		if reactions := renderReactions(m.Reactions, resolver); reactions != "" {
			output.Printf("%s", reactions)
		}
	}

	return nil
}

// withoutChannelNotices leaves out the messages Slack writes about the
// channel itself: members joining or leaving, a new topic, purpose or name.
// Their subtype starts with "channel_" (or "group_" in an older private
// channel), and their author is the member who did it, so a reader looking
// for what someone wrote would take them for that person's message.
func withoutChannelNotices(messages []client.Message) []client.Message {
	kept := make([]client.Message, 0, len(messages))
	for _, m := range messages {
		if strings.HasPrefix(m.Subtype, "channel_") || strings.HasPrefix(m.Subtype, "group_") {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}
