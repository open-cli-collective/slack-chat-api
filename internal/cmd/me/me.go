package me

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

type meOptions struct{}

// MeResult represents the authenticated identity info
type MeResult struct {
	Bot       *BotInfo       `json:"bot,omitempty"`
	User      *UserInfo      `json:"user,omitempty"`
	Workspace *WorkspaceInfo `json:"workspace"`
}

// BotInfo represents bot token identity
type BotInfo struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	// UserID is the bot's user id, the id Slack records for its messages
	// and reactions.
	UserID string `json:"user_id"`
}

// UserInfo represents user token identity
type UserInfo struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

// WorkspaceInfo represents workspace identity
type WorkspaceInfo struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

func NewCmd() *cobra.Command {
	opts := &meOptions{}

	return &cobra.Command{
		Use:   "me",
		Short: "Show the authenticated identity",
		Long: `Show the identity associated with the configured API tokens.

This is a quick way to verify which bot or user account will be used
for operations, and which workspace the tokens are associated with.
Each token is shown as its own identity whether or not --as-user or
--as-bot is set. The user line carries the user's id, and the bot's
user id is the id Slack records on the bot's messages and reactions.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMe(opts, tokenClients)
		},
	}
}

// clients builds a client for each token. A builder that fails, such as for
// a token that is not stored, leaves that identity out.
type clients struct {
	bot  func() (*client.Client, error)
	user func() (*client.Client, error)
}

// tokenClients builds each client from its own token, so --as-user and
// --as-bot, which choose the token other commands use, do not change what
// me reports.
var tokenClients = clients{bot: client.NewBotClient, user: client.NewUserClient}

func runMe(opts *meOptions, c clients) error {
	result := &MeResult{}
	var workspace *WorkspaceInfo

	if botClient, err := c.bot(); err == nil {
		info, err := botClient.AuthTest()
		if err == nil {
			result.Bot = &BotInfo{
				Name:   info.User,
				ID:     info.BotID,
				UserID: info.UserID,
			}
			if workspace == nil {
				workspace = &WorkspaceInfo{
					Name: info.Team,
					ID:   info.TeamID,
				}
			}
		}
	}

	if userClient, err := c.user(); err == nil {
		info, err := userClient.AuthTest()
		if err == nil {
			result.User = &UserInfo{
				Name: info.User,
				ID:   info.UserID,
			}
			if workspace == nil {
				workspace = &WorkspaceInfo{
					Name: info.Team,
					ID:   info.TeamID,
				}
			}
		}
	}

	result.Workspace = workspace

	if result.Bot == nil && result.User == nil {
		if p := keychain.Profile(); p != "" {
			return fmt.Errorf("no bot or user token authenticated under profile %s; run 'slck --profile %s init' to configure it", p, p)
		}
		return errors.New("no bot or user token authenticated; run 'slck init' to configure authentication")
	}

	if result.Bot != nil {
		if result.Bot.ID != "" {
			output.Printf("Bot: %s (%s)\n", result.Bot.Name, result.Bot.ID)
		} else {
			output.Printf("Bot: %s\n", result.Bot.Name)
		}
		if result.Bot.UserID != "" {
			output.Printf("Bot user: %s\n", result.Bot.UserID)
		}
	}
	if result.User != nil {
		if result.User.ID != "" {
			output.Printf("User: %s (%s)\n", result.User.Name, result.User.ID)
		} else {
			output.Printf("User: %s\n", result.User.Name)
		}
	}
	if result.Workspace != nil {
		output.Printf("Workspace: %s\n", result.Workspace.Name)
	}

	return nil
}
