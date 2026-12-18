package root

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

// A runtime error from a shipped subcommand prints once, without usage. Cobra
// writes usage to the command's out writer, so both streams are checked.
func TestRuntimeErrorPrintsNoUsage(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")

	stdout, stderr, code := run(t, "--profile", "work", "pins", "add", "C1234567890", "not-a-timestamp")
	assert.Equal(t, 1, code, stderr)
	assert.Equal(t, 1, strings.Count(stderr, "invalid timestamp"), stderr)
	assert.NotContains(t, stdout+stderr, "Usage:")
}

// Flag, argument and root flag-value errors still print usage.
func TestUsageErrorsPrintUsage(t *testing.T) {
	testutil.Setup(t)
	testprofile.Add(t, "work")

	for _, args := range [][]string{
		{"--profile", "work", "pins", "add", "C1234567890"},
		{"--profile", "work", "pins", "add", "C1234567890", "1.1", "--bogus"},
		{"--profile", "work", "--output", "bogus", "pins", "add", "C1234567890", "1.1"},
	} {
		stdout, stderr, code := run(t, args...)
		assert.Equal(t, 1, code, "%v: %s", args, stderr)
		assert.Contains(t, stdout+stderr, "Usage:", args)
	}
}
