package root

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/open-cli-collective/cli-common/profile"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

func TestAsUserAndAsBotMutualExclusivity(t *testing.T) {
	originalAsUser, originalAsBot := asUser, asBot
	defer func() {
		asUser, asBot = originalAsUser, originalAsBot
		client.ResetTokenMode()
	}()

	asUser, asBot = true, true
	err := rootCmd.PersistentPreRunE(rootCmd, []string{})
	if err == nil {
		t.Fatal("expected error when both --as-user and --as-bot are set")
	}
	if err.Error() != "cannot use both --as-user and --as-bot flags together" {
		t.Errorf("unexpected error message: %s", err.Error())
	}
}

// resolveErr runs PersistentPreRunE with the given flag state, then
// client.New() against a hermetic empty keyring, returning the resulting
// error text. testutil.Setup forces the file backend in a temp HOME so this
// never touches the real OS keyring (§1.12 hermeticity).
func resolveErr(t *testing.T, user, bot bool) string {
	t.Helper()
	testutil.Setup(t)
	origU, origB := asUser, asBot
	t.Cleanup(func() {
		asUser, asBot = origU, origB
		client.ResetTokenMode()
	})
	asUser, asBot = user, bot
	client.ResetTokenMode()
	if err := rootCmd.PersistentPreRunE(rootCmd, []string{}); err != nil {
		t.Fatalf("PersistentPreRunE: %v", err)
	}
	// The bare root is exempt from the profile guard; select one as the
	// guard does for an account command.
	testprofile.Use(t, "work")
	_, err := client.New()
	if err == nil {
		t.Fatal("expected a missing-credential error against an empty keyring")
	}
	return err.Error()
}

func TestAsUserFlagSelectsUserToken(t *testing.T) {
	msg := resolveErr(t, true, false)
	if !strings.Contains(msg, "user token") {
		t.Errorf("--as-user should resolve the user token; got %q", msg)
	}
}

func TestAsBotFlagSelectsBotToken(t *testing.T) {
	msg := resolveErr(t, false, true)
	if !strings.Contains(msg, "bot token") || strings.Contains(msg, "user token") {
		t.Errorf("--as-bot should resolve the bot token; got %q", msg)
	}
}

func TestNoFlagsDefaultsBotMode(t *testing.T) {
	msg := resolveErr(t, false, false)
	if !strings.Contains(msg, "bot token") || strings.Contains(msg, "user token") {
		t.Errorf("default should resolve the bot token; got %q", msg)
	}
}

// TestRootRegistersMeNotWhoami locks the issue #159 contract: the identity
// command is registered as `me` (matching sibling CLIs) and `whoami` is gone
// with no alias fallback (no backwards compatibility).
func TestRootRegistersMeNotWhoami(t *testing.T) {
	var meCount int
	for _, c := range rootCmd.Commands() {
		if c.Name() == "whoami" {
			t.Errorf("whoami command must not be registered (issue #159)")
		}
		if c.Name() == "me" {
			meCount++
		}
		for _, a := range c.Aliases {
			if a == "whoami" {
				t.Errorf("command %q must not alias whoami (no backwards compatibility)", c.Name())
			}
		}
	}
	if meCount != 1 {
		t.Errorf("expected exactly one `me` command, found %d", meCount)
	}
}

type codedError struct {
	code   int
	silent bool
}

func (e codedError) Error() string { return "differs" }
func (e codedError) ExitCode() int { return e.code }
func (e codedError) Silent() bool  { return e.silent }

func TestExitCode(t *testing.T) {
	var stderr bytes.Buffer
	assert.Equal(t, 1, exitCode(errors.New("boom"), &stderr))
	assert.Equal(t, "boom\n", stderr.String())

	stderr.Reset()
	assert.Equal(t, 1, exitCode(fmt.Errorf("wrapped: %w", codedError{code: 1, silent: true}), &stderr))
	assert.Empty(t, stderr.String())

	stderr.Reset()
	assert.Equal(t, 2, exitCode(codedError{code: 2}, &stderr))
	assert.Equal(t, "differs\n", stderr.String())

	stderr.Reset()
	assert.Equal(t, 2, exitCode(&profile.UsageError{Msg: "needs --profile"}, &stderr))
	assert.Equal(t, "needs --profile\n", stderr.String())

	// A wrapped subprocess exit status is not slck's: it exits 1.
	stderr.Reset()
	assert.Equal(t, 1, exitCode(fmt.Errorf("read bot_token: %w", subprocessExit{code: 51}), &stderr))

	// A declined profiles remove exits 1.
	stderr.Reset()
	assert.Equal(t, 1, exitCode(&profile.CancelledError{What: "removing profile"}, &stderr))
}

// subprocessExit stands for an *exec.ExitError: it has ExitCode but is not
// slck's own coded error.
type subprocessExit struct{ code int }

func (e subprocessExit) Error() string { return fmt.Sprintf("exit status %d", e.code) }
func (e subprocessExit) ExitCode() int { return e.code }
