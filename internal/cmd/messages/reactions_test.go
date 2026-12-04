package messages

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/cmdtest"
)

// reactionsSlack answers reactions.get with the named fixture.
func reactionsSlack(t *testing.T, fixture string) (*client.Client, *[]cmdtest.Call) {
	t.Helper()
	return cmdtest.FakeSlack(t, "testdata", map[string]string{"/reactions.get": fixture})
}

// reactionsQueries returns the query of each reactions.get call, checking
// each was a GET.
func reactionsQueries(t *testing.T, calls []cmdtest.Call) []map[string]string {
	t.Helper()
	var queries []map[string]string
	for _, call := range calls {
		if call.Path == "/reactions.get" {
			assert.Equal(t, http.MethodGet, call.Method)
			queries = append(queries, call.Query)
		}
	}
	return queries
}

func TestRunReactions_ListsEachUserByID(t *testing.T) {
	c, calls := reactionsSlack(t, "reactions-get.json")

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
	}}, reactionsQueries(t, *calls))
}

func TestRunReactions_NoReactions(t *testing.T) {
	c, _ := reactionsSlack(t, "reactions-get-none.json")

	out := captureTextOutput(t, func() {
		require.NoError(t, runReactions("C1234567890", "1234567890.123456", c))
	})

	assert.Equal(t, "No reactions on message 1234567890.123456 in C1234567890\n", out)
}

func TestRunReactions_NormalizesTimestamp(t *testing.T) {
	c, calls := reactionsSlack(t, "reactions-get-none.json")

	captureTextOutput(t, func() {
		require.NoError(t, runReactions("C1234567890", "https://example.slack.com/archives/C1234567890/p1234567890123456", c))
	})

	queries := reactionsQueries(t, *calls)
	require.Len(t, queries, 1)
	assert.Equal(t, "1234567890.123456", queries[0]["timestamp"])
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
	c, calls := reactionsSlack(t, "reactions-get.json")

	err := runReactions("C1234567890", "not-a-timestamp", c)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid timestamp")
	assert.Empty(t, *calls)
}
