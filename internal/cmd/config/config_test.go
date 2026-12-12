package config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/cli-common/credstore"

	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

const distinctiveTok = "xoxb-DISTINCTIVE-secret-value-9999"

func captureOutput(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	orig := output.Writer
	output.Writer = &buf
	t.Cleanup(func() { output.Writer = orig })
	err := fn()
	return buf.String(), err
}

// set-token is hard-deprecated (§2.4): every invocation fails and points at
// set-credential, accepting the value via no path.
func TestSetTokenHardDeprecated(t *testing.T) {
	cmd := newSetTokenCmd()
	for _, args := range [][]string{{}, {"xoxb-leak-attempt"}} {
		cmd.SetArgs(args)
		err := cmd.Execute()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set-credential")
		assert.Contains(t, err.Error(), "removed")
	}
}

func TestRunShow_NoToken(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	out, err := captureOutput(t, func() error { return runShow(&showOptions{}) })
	require.NoError(t, err)
	assert.Contains(t, out, "not configured")
}

func TestRunShow_WithToken_NeverPrintsValue(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	st, err := keychain.Open()
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken(distinctiveTok))
	_ = st.Close()

	out, err := captureOutput(t, func() error { return runShow(&showOptions{}) })
	require.NoError(t, err)
	assert.Contains(t, out, "present")
	// §1.11 item 3 / §1.12: not even a masked prefix of the value.
	if leak := credstore.NoLeakAssertion([]byte(out), distinctiveTok); leak != nil {
		t.Fatalf("config show leaked: %v", leak)
	}
}

func TestRunDeleteToken_Confirmation(t *testing.T) {
	cases := []struct {
		name         string
		input        string
		force        bool
		expectDelete bool
	}{
		{"force skips prompt", "", true, true},
		{"y confirms", "y\n", false, true},
		{"YES confirms", "YES\n", false, true},
		{"n cancels", "n\n", false, false},
		{"empty cancels", "\n", false, false},
		{"whitespace y", "  y  \n", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Setup(t)
			testprofile.Use(t, "default")
			seed, err := keychain.Open()
			require.NoError(t, err)
			require.NoError(t, seed.SetBotToken("xoxb-test-token-12345678"))
			_ = seed.Close()

			_, err = captureOutput(t, func() error {
				return runDeleteToken(&deleteTokenOptions{
					force: tc.force, stdin: strings.NewReader(tc.input), tokenType: "all",
				})
			})
			require.NoError(t, err)

			chk, err := keychain.Open()
			require.NoError(t, err)
			defer func() { _ = chk.Close() }()
			assert.Equal(t, !tc.expectDelete, chk.HasBotToken())
		})
	}
}

func TestRunDeleteToken_WhenNoToken(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	_, err := captureOutput(t, func() error {
		return runDeleteToken(&deleteTokenOptions{tokenType: "all"})
	})
	require.NoError(t, err)
}

func TestRunClear_Idempotent(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	seed, err := keychain.Open()
	require.NoError(t, err)
	require.NoError(t, seed.SetBotToken("xoxb-test-token-12345678"))
	_ = seed.Close()

	_, err = captureOutput(t, func() error { return runClear(&clearOptions{}) })
	require.NoError(t, err)
	// Second clear is a no-op, still succeeds (§1.7 idempotent).
	_, err = captureOutput(t, func() error { return runClear(&clearOptions{}) })
	require.NoError(t, err)
}

// TestRunClearAll_RemovesBothNewAndOldConfigPaths pins the MON-5372 contract:
// --all must scrub BOTH the new canonical config.yml AND the pre-MON-5372
// hand-rolled path. Otherwise a stale old file would silently resurrect the
// config via runtime old-only fallback. Linux: paths dedupe to one.
func TestRunClearAll_RemovesBothNewAndOldConfigPaths(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")

	// Plant a config.yml at the NEW canonical path.
	newPath, err := appconfig.Path()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(newPath), 0o700))
	require.NoError(t, os.WriteFile(newPath, []byte("credential_ref: slack-chat-api/default\n"), 0o600))

	// Plant another config.yml at the OLD hand-rolled path (distinct on
	// macOS/Windows; identical to new on Linux — which the dedupe handles).
	oldPath, err := appconfig.OldConfigPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(oldPath), 0o700))
	// On Linux this overwrites the new file, so it records the selected
	// profile too: `clear` opens that profile's store first.
	require.NoError(t, os.WriteFile(oldPath, []byte("credential_ref: slack-chat-api/stale\nprofiles:\n  default: {}\n"), 0o600))

	_, err = captureOutput(t, func() error { return runClear(&clearOptions{all: true}) })
	require.NoError(t, err)

	if _, e := os.Stat(newPath); !os.IsNotExist(e) {
		t.Errorf("new path must be removed by --all: stat err=%v", e)
	}
	if _, e := os.Stat(oldPath); !os.IsNotExist(e) {
		t.Errorf("old path must be removed by --all: stat err=%v", e)
	}
}

func TestRunClear_Profile(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "ci")
	seed, err := testprofile.Open(t, "ci")
	require.NoError(t, err)
	require.NoError(t, seed.SetBotToken("xoxb-test-token-12345678"))
	_ = seed.Close()
	def, err := testprofile.Open(t, "default")
	require.NoError(t, err)
	require.NoError(t, def.SetBotToken("xoxb-test-token-87654321"))
	_ = def.Close()

	out, err := captureOutput(t, func() error { return runClear(&clearOptions{}) })
	require.NoError(t, err)
	assert.Contains(t, out, "Removed bot_token from slack-chat-api/ci")
	def, err = testprofile.Open(t, "default")
	require.NoError(t, err)
	defer func() { _ = def.Close() }()
	assert.True(t, def.HasBotToken(), "clearing the profile removed the default bundle's token")
}
