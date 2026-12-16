// Package noleak is the §1.12 acceptance "no-leak" suite. It loads a
// known-distinctive token into a hermetic keyring, drives every
// credential-surface command class through its real cobra command, captures
// EVERY output channel (os.Stdout, os.Stderr, and output.Writer), and fails
// if the token — or any prefix of it — appears anywhere. This is the test
// obligation B2/B3 reuse verbatim.
package noleak

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/cli-common/credstore"

	authcmd "github.com/open-cli-collective/slack-chat-api/internal/cmd/auth"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/channels"
	cfgcmd "github.com/open-cli-collective/slack-chat-api/internal/cmd/config"
	initcmd "github.com/open-cli-collective/slack-chat-api/internal/cmd/initcmd"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/me"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/messages"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/setcred"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

const secret = "xoxb-NOLEAK-canary-7f3a9c2e1d8b4a6f0011"

// canaries: the full secret AND distinctive masked-prefix / suffix slices,
// so a "first 8 + last 4" style display (§1.11 item 3 — masked prefixes are
// still secret) is also caught, not just a verbatim dump.
var canaries = []string{secret, secret[:16], secret[len(secret)-8:]}

// captureAll redirects os.Stdout, os.Stderr and output.Writer, runs fn, and
// returns everything written to any of them.
func captureAll(t *testing.T, stdin string, fn func()) string {
	t.Helper()
	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()
	origOut, origErr, origW := os.Stdout, os.Stderr, output.Writer
	os.Stdout, os.Stderr = wOut, wErr
	var ob bytes.Buffer
	output.Writer = &ob

	var inR *os.File
	if stdin != "" {
		var inW *os.File
		inR, inW, _ = os.Pipe()
		origIn := os.Stdin
		os.Stdin = inR
		go func() { _, _ = inW.WriteString(stdin); _ = inW.Close() }()
		t.Cleanup(func() { os.Stdin = origIn })
	}

	done := make(chan string, 2)
	go func() { b, _ := io.ReadAll(rOut); done <- string(b) }()
	go func() { b, _ := io.ReadAll(rErr); done <- string(b) }()

	fn()

	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout, os.Stderr, output.Writer = origOut, origErr, origW
	out1, out2 := <-done, <-done
	return out1 + out2 + ob.String()
}

func seed(t *testing.T) {
	t.Helper()
	st, err := keychain.Open()
	require.NoError(t, err)
	require.NoError(t, st.SetBotToken(secret))
	require.NoError(t, st.Close())
}

func assertNoLeak(t *testing.T, name, captured string) {
	t.Helper()
	if leak := credstore.NoLeakAssertion([]byte(captured), canaries...); leak != nil {
		t.Fatalf("%s leaked the secret/prefix (%v).\n--- captured ---\n%s", name, leak, captured)
	}
}

func TestNoLeak_ConfigShowText(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	seed(t)
	c := cfgcmd.NewCmd()
	c.SetArgs([]string{"show"})
	out := captureAll(t, "", func() { _ = c.Execute() })
	require.Contains(t, out, "present")
	assertNoLeak(t, "config show", out)
}

// TestNoLeak_ConfigShowJSON exercises the §2 carve-out `slck config show
// --json`, one of slck's two JSON surfaces after #173 (the other is
// `auth key --json`, TestNoLeak_AuthKey). Drives the real
// command with the local --json flag.
func TestNoLeak_ConfigShowJSON(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	seed(t)
	c := cfgcmd.NewCmd()
	c.SetArgs([]string{"show", "--json"})
	assertNoLeak(t, "config show --json", captureAll(t, "", func() { _ = c.Execute() }))
}

func TestNoLeak_DeleteTokenAndClear(t *testing.T) {
	for _, args := range [][]string{{"delete-token", "--force"}, {"clear"}, {"clear", "--all"}} {
		testutil.Setup(t)
		testprofile.Use(t, "default")
		seed(t)
		c := cfgcmd.NewCmd()
		c.SetArgs(args)
		assertNoLeak(t, "config "+strings.Join(args, " "),
			captureAll(t, "", func() { _ = c.Execute() }))
	}
}

func TestNoLeak_SetCredentialStdin(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	c := setcred.NewCmd()
	c.SetArgs([]string{"--key", "bot_token", "--stdin"})
	out := captureAll(t, secret+"\n", func() { _ = c.Execute() })
	assertNoLeak(t, "set-credential --stdin", out)
}

func TestNoLeak_InitFromEnv(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	t.Setenv("NOLEAK_BOT", secret)
	c := initcmd.NewCmd()
	c.SetArgs([]string{"--bot-token-from-env", "NOLEAK_BOT", "--no-verify"})
	out := captureAll(t, "", func() { _ = c.Execute() })
	assertNoLeak(t, "init --bot-token-from-env", out)
}

func TestNoLeak_Me(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	seed(t)
	c := me.NewCmd()
	c.SetArgs([]string{})
	// me will fail to reach Slack (hermetic env); we only care that no
	// output channel echoes the seeded token.
	assertNoLeak(t, "me", captureAll(t, "", func() { _ = c.Execute() }))
}

func TestNoLeak_ConfigTest(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	seed(t)
	c := cfgcmd.NewCmd()
	c.SetArgs([]string{"test"})
	assertNoLeak(t, "config test", captureAll(t, "", func() { _ = c.Execute() }))
}

// TestNoLeak_AuthKey reads the canary token through `slck auth key`, the
// real store (the file backend, which reads it through credstore), in text
// and JSON: the read succeeds and the token appears nowhere.
func TestNoLeak_AuthKey(t *testing.T) {
	for _, args := range [][]string{{"key"}, {"key", "--json"}} {
		testutil.Setup(t)
		testprofile.Use(t, "default")
		seed(t)
		c := authcmd.NewCmd()
		c.SetArgs(args)
		out := captureAll(t, "", func() {
			c.SetOut(os.Stdout)
			c.SetErr(os.Stderr)
			_ = c.Execute()
		})
		require.Contains(t, out, "default/bot_token")
		require.NotContains(t, out, "error")
		assertNoLeak(t, "auth "+strings.Join(args, " "), out)
	}
}

// Representative API command classes: with the canary token in the keyring
// and no reachable Slack (hermetic), they take their error path. The token
// travels only in the Authorization header — assert it never reaches any
// output channel (incl. error/verbose output).
func TestNoLeak_APICommandClasses(t *testing.T) {
	// #173 removed slck's resource-side JSON output; the JSON surfaces are
	// config show --json and auth key --json (covered by
	// TestNoLeak_ConfigShowJSON and TestNoLeak_AuthKey). No json toggle here.
	cases := []struct {
		name string
		cmd  func() *cobra.Command
		args []string
	}{
		{"channels list", channels.NewCmd, []string{"list"}},
		{"messages history", messages.NewCmd, []string{"history", "C123"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Setup(t)
			testprofile.Use(t, "default")
			seed(t)
			c := tc.cmd()
			c.SetArgs(tc.args)
			var execErr error
			out := captureAll(t, "", func() { execErr = c.Execute() })
			// In the hermetic env these must actually run and fail at the
			// API/auth boundary — a nil error or a cobra usage/flag error
			// would mean the command never executed (vacuous pass).
			require.Error(t, execErr, "%s should fail at the API boundary, not pass vacuously", tc.name)
			require.NotContains(t, execErr.Error(), "unknown flag")
			require.NotContains(t, execErr.Error(), "unknown command")
			assertNoLeak(t, tc.name, out)
		})
	}
}

// TestNoLeak_AppConfigToken stores an app configuration token pair through
// set-credential and reads its status through config show; neither the
// access token nor the refresh token may appear in any output.
func TestNoLeak_AppConfigToken(t *testing.T) {
	const access = "xoxe.xoxp-1-NOLEAK-access-canary-4b7e2a"
	const refresh = "xoxe-1-NOLEAK-refresh-canary-9d3f61"
	pairCanaries := []string{access, access[:20], refresh, refresh[:16]}
	check := func(name, out string) {
		t.Helper()
		if leak := credstore.NoLeakAssertion([]byte(out), pairCanaries...); leak != nil {
			t.Fatalf("%s leaked the app configuration token (%v).\n--- captured ---\n%s", name, leak, out)
		}
	}

	testutil.Setup(t)
	testprofile.Use(t, "default")
	set := setcred.NewCmd()
	set.SetArgs([]string{"--key", "app_config_token", "--stdin"})
	check("set-credential app_config_token", captureAll(t,
		`{"token": "`+access+`", "refresh_token": "`+refresh+`", "exp": 1790043200}`+"\n",
		func() { _ = set.Execute() }))

	for _, args := range [][]string{{"show"}, {"show", "--json"}} {
		c := cfgcmd.NewCmd()
		c.SetArgs(args)
		out := captureAll(t, "", func() { _ = c.Execute() })
		require.Contains(t, out, "2026-")
		check("config "+strings.Join(args, " "), out)
	}
}
