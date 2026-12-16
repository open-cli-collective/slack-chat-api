package messages

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/cmdutil"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/validate"
)

const reactionsReadScope = "reactions:read"

func newReactionsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reactions <channel> <timestamp>",
		Short: "List who reacted to a message",
		Long: `List the reactions on a message, one row per reaction and user, with
the user's id and name. COUNT is how many people added the reaction.

Slack may leave some people out of a reaction's list, which shows as a
"+N more" row with no user id, but it always lists the person whose token
runs the command when they reacted. Run with --as-user to check one
person's own reaction.

The timestamp is the message's ts (1234567890.123456), its p-prefixed form,
or the message's Slack URL. Requires the reactions:read scope.`,
		Example: `  slck --profile work messages reactions C1234567890 1234567890.123456
  slck --profile work messages reactions general 1234567890.123456 --as-user`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmdutil.Quiet(cmd)
			return runReactions(args[0], args[1], nil)
		},
	}
}

func runReactions(channel, timestamp string, c *client.Client) error {
	if err := validate.Timestamp(timestamp); err != nil {
		return err
	}
	timestamp = validate.NormalizeTimestamp(timestamp)

	if c == nil {
		var err error
		c, err = client.New()
		if err != nil {
			return err
		}
	}

	channelID, err := c.ResolveMessageDestination(channel)
	if err != nil {
		return err
	}

	reactions, err := c.GetReactions(channelID, timestamp)
	if err != nil {
		return client.WrapScopeError("get reactions", reactionsReadScope, err)
	}
	if len(reactions) == 0 {
		output.Printf("No reactions on message %s in %s\n", timestamp, channel)
		return nil
	}

	resolver := client.NewUserResolver(c)
	headers := []string{"REACTION", "COUNT", "USER_ID", "USER"}
	var rows [][]string
	for _, r := range reactions {
		count := strconv.Itoa(r.Count)
		for _, u := range r.Users {
			rows = append(rows, []string{r.Name, count, u, resolver.Resolve(u)})
		}
		if more := r.Count - len(r.Users); more > 0 {
			rows = append(rows, []string{r.Name, count, "-", "+" + strconv.Itoa(more) + " more"})
		}
	}
	output.SearchTable(headers, rows, 0)
	return nil
}
