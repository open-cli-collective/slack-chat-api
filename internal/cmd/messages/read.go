package messages

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/messageref"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

type readOptions struct {
	limit int
}

func newReadCmd() *cobra.Command {
	opts := &readOptions{}

	cmd := &cobra.Command{
		Use:   "read <message-ref>",
		Short: "Read a message thread by ref",
		Long: `Read the conversation thread for a message ref.

A message ref is the composite identity for a message in a channel:
  <channel_id>/<ts>           e.g. C0123ABCD45/1790000000.123456
  Slack permalink             e.g. https://workspace.slack.com/archives/C0123ABCD45/p1777469221721439

Refs are emitted as the REF column by 'slck search messages' and 'slck search all'.

Returns whatever Slack's conversations.replies returns for the ref. When the ref
points at a thread parent, that's the parent plus all replies. Some channels
require user-token semantics; pair with --as-user when search returned the ref.

With --output table, each message is one row of a pipe-delimited table
(TS | USER_ID | USER | TEXT), as 'slck messages thread' prints it.

Examples:
  slck --profile work messages read C0123ABCD45/1790000000.123456
  slck --profile work --as-user messages read C0123ABCD45/1790000000.123456`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRead(args[0], opts, nil)
		},
	}

	cmd.Flags().IntVar(&opts.limit, "limit", 100, "Maximum messages to return")

	return cmd
}

func runRead(input string, opts *readOptions, c *client.Client) error {
	ref, err := messageref.Parse(input)
	if err != nil {
		return err
	}

	if c == nil {
		c, err = client.New()
		if err != nil {
			return err
		}
	}

	messages, err := c.GetThreadReplies(ref.ChannelID, ref.TS, opts.limit, "")
	if err != nil {
		if client.IsSlackError(err, "not_in_channel") {
			return fmt.Errorf("%w; try `slck --as-user messages read %s` — search-derived refs typically require user-token access", err, ref)
		}
		return err
	}

	if len(messages) == 0 && output.OutputFormat != output.FormatTable {
		output.Println("No messages found for ref")
		return nil
	}

	renderMessageList(messages, client.NewUserResolver(c))
	return nil
}
