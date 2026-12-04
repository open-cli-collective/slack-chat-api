package messages

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
)

// reactionsSlack answers reactions.get with the named testdata fixture and
// users.info with users-info-<user>.json, and records each reactions.get
// query.
func reactionsSlack(t *testing.T, fixture string) (*client.Client, *[]map[string]string) {
	t.Helper()
	var queries []map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := fixture
		switch r.URL.Path {
		case "/reactions.get":
			assert.Equal(t, http.MethodGet, r.Method)
			q := map[string]string{}
			for k := range r.URL.Query() {
				q[k] = r.URL.Query().Get(k)
			}
			queries = append(queries, q)
		case "/users.info":
			name = "users-info-" + r.URL.Query().Get("user") + ".json"
		default:
			t.Errorf("unexpected call to %s", r.URL.Path)
			http.Error(w, "unexpected call", http.StatusInternalServerError)
			return
		}
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if !assert.NoError(t, err) {
			http.Error(w, "missing fixture", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(server.Close)
	return client.NewWithConfig(server.URL, "test-token", nil), &queries
}

func TestRunReactions_ListsEachUserByID(t *testing.T) {
	c, queries := reactionsSlack(t, "reactions-get.json")

	out := captureTextOutput(t, func() {
		require.NoError(t, runReactions("C1234567890", "1234567890.123456", c))
	})

	assert.Equal(t, "REACTION | COUNT | USER_ID | USER\n"+
		"white_check_mark | 2 | U0000000001 | alice\n"+
		"white_check_mark | 2 | U0000000002 | approvals-bot\n"+
		"eyes | 4 | U0000000001 | alice\n"+
		"eyes | 4 | - | +3 more\n", out)
	assert.Equal(t, []map[string]string{{
		"channel":   "C1234567890",
		"timestamp": "1234567890.123456",
		"full":      "true",
	}}, *queries)
}

func TestRunReactions_NoReactions(t *testing.T) {
	c, _ := reactionsSlack(t, "reactions-get-none.json")

	out := captureTextOutput(t, func() {
		require.NoError(t, runReactions("C1234567890", "1234567890.123456", c))
	})

	assert.Equal(t, "No reactions on message 1234567890.123456 in C1234567890\n", out)
}

func TestRunReactions_NormalizesTimestamp(t *testing.T) {
	c, queries := reactionsSlack(t, "reactions-get-none.json")

	captureTextOutput(t, func() {
		require.NoError(t, runReactions("C1234567890", "https://example.slack.com/archives/C1234567890/p1234567890123456", c))
	})

	require.Len(t, *queries, 1)
	assert.Equal(t, "1234567890.123456", (*queries)[0]["timestamp"])
}

func TestRunReactions_Errors(t *testing.T) {
	for name, tc := range map[string]struct {
		fixture string
		want    []string
	}{
		"missing scope":     {"missing-scope.json", []string{"get reactions", "missing_scope", "reactions:read"}},
		"message not found": {"message-not-found.json", []string{"get reactions", "message_not_found"}},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := reactionsSlack(t, tc.fixture)

			err := runReactions("C1234567890", "1234567890.123456", c)

			require.Error(t, err)
			for _, w := range tc.want {
				assert.Contains(t, err.Error(), w)
			}
		})
	}
}

func TestRunReactions_InvalidTimestamp(t *testing.T) {
	c, queries := reactionsSlack(t, "reactions-get.json")

	err := runReactions("C1234567890", "not-a-timestamp", c)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid timestamp")
	assert.Empty(t, *queries)
}
