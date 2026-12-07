package me

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
)

// authTest answers auth.test with the given body.
func authTest(t *testing.T, body map[string]interface{}) func() (*client.Client, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/auth.test", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)
	c := client.NewWithConfig(server.URL, "test-token", nil)
	return func() (*client.Client, error) { return c, nil }
}

// noToken is a client builder for a token that is not stored.
func noToken() (*client.Client, error) { return nil, errors.New("no token") }

var (
	bot = map[string]interface{}{
		"ok": true, "team": "Test Workspace", "team_id": "T123456",
		"user": "test-bot", "bot_id": "B123456", "user_id": "U123456",
	}
	human = map[string]interface{}{
		"ok": true, "team": "Test Workspace", "team_id": "T123456",
		"user": "human-user", "user_id": "U789012",
	}
	invalidAuth = map[string]interface{}{"ok": false, "error": "invalid_auth"}
)

func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	var buf strings.Builder
	orig := output.Writer
	output.Writer = &buf
	t.Cleanup(func() { output.Writer = orig })
	fn()
	return buf.String()
}

func TestRunMe_PrintsEachIdentity(t *testing.T) {
	for name, tc := range map[string]struct {
		bot  func(t *testing.T) func() (*client.Client, error)
		user func(t *testing.T) func() (*client.Client, error)
		want string
	}{
		"both tokens": {
			bot:  func(t *testing.T) func() (*client.Client, error) { return authTest(t, bot) },
			user: func(t *testing.T) func() (*client.Client, error) { return authTest(t, human) },
			want: "Bot: test-bot (B123456)\nBot user: U123456\nUser: human-user (U789012)\nWorkspace: Test Workspace\n",
		},
		"bot token only": {
			bot:  func(t *testing.T) func() (*client.Client, error) { return authTest(t, bot) },
			user: func(*testing.T) func() (*client.Client, error) { return noToken },
			want: "Bot: test-bot (B123456)\nBot user: U123456\nWorkspace: Test Workspace\n",
		},
		"user token only": {
			bot:  func(*testing.T) func() (*client.Client, error) { return noToken },
			user: func(t *testing.T) func() (*client.Client, error) { return authTest(t, human) },
			want: "User: human-user (U789012)\nWorkspace: Test Workspace\n",
		},
		"bot without a bot id": {
			bot: func(t *testing.T) func() (*client.Client, error) {
				return authTest(t, map[string]interface{}{
					"ok": true, "team": "Test Workspace", "team_id": "T123456",
					"user": "legacy-bot", "user_id": "U123456",
				})
			},
			user: func(*testing.T) func() (*client.Client, error) { return noToken },
			want: "Bot: legacy-bot\nBot user: U123456\nWorkspace: Test Workspace\n",
		},
		"user without a user id": {
			bot: func(*testing.T) func() (*client.Client, error) { return noToken },
			user: func(t *testing.T) func() (*client.Client, error) {
				return authTest(t, map[string]interface{}{
					"ok": true, "team": "Test Workspace", "team_id": "T123456", "user": "human-user",
				})
			},
			want: "User: human-user\nWorkspace: Test Workspace\n",
		},
		"bot token fails, user token works": {
			bot:  func(t *testing.T) func() (*client.Client, error) { return authTest(t, invalidAuth) },
			user: func(t *testing.T) func() (*client.Client, error) { return authTest(t, human) },
			want: "User: human-user (U789012)\nWorkspace: Test Workspace\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := clients{bot: tc.bot(t), user: tc.user(t)}

			out := captureOutput(t, func() {
				require.NoError(t, runMe(&meOptions{}, c))
			})

			assert.Equal(t, tc.want, out)
		})
	}
}

func TestRunMe_NoIdentity(t *testing.T) {
	for name, c := range map[string]func(t *testing.T) clients{
		"no tokens": func(*testing.T) clients { return clients{bot: noToken, user: noToken} },
		"bot token fails": func(t *testing.T) clients {
			return clients{bot: authTest(t, invalidAuth), user: noToken}
		},
		"user token fails": func(t *testing.T) clients {
			return clients{bot: noToken, user: authTest(t, invalidAuth)}
		},
		"both tokens fail": func(t *testing.T) clients {
			return clients{bot: authTest(t, invalidAuth), user: authTest(t, invalidAuth)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := runMe(&meOptions{}, c(t))

			require.Error(t, err)
			assert.Contains(t, err.Error(), "no bot or user token authenticated")
		})
	}
}

// TestTokenClients_IgnoreTheTokenChoice pins me to the per-token builders:
// client.New follows --as-user, which made the bot line show the user token.
func TestTokenClients_IgnoreTheTokenChoice(t *testing.T) {
	assert.Equal(t, reflect.ValueOf(client.NewBotClient).Pointer(), reflect.ValueOf(tokenClients.bot).Pointer())
	assert.Equal(t, reflect.ValueOf(client.NewUserClient).Pointer(), reflect.ValueOf(tokenClients.user).Pointer())
}

func TestNewCmd_NoTokens_ReturnsError(t *testing.T) {
	// Hermetic empty keyring (file backend, temp HOME), so no real token is read.
	testutil.Setup(t)

	cmd := NewCmd()
	cmd.SetArgs([]string{})
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true

	err := cmd.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no bot or user token authenticated")
}

func TestRunMe_NoIdentityNamesTheProfile(t *testing.T) {
	// Hermetic empty keyring, so the profile's bundle holds no token.
	testutil.Setup(t)
	require.NoError(t, keychain.SetProfile("ci"))
	t.Cleanup(func() { _ = keychain.SetProfile("") })

	err := runMe(&meOptions{}, clients{bot: noToken, user: noToken})

	require.EqualError(t, err, "no bot or user token authenticated under profile ci; run 'slck --profile ci init' to configure it")
}
