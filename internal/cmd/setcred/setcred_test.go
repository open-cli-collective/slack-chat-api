package setcred

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/cli-common/credstore"
	"github.com/open-cli-collective/cli-common/profile"

	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil/testprofile"
)

func capture(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	orig := output.Writer
	output.Writer = &buf
	t.Cleanup(func() { output.Writer = orig })
	return buf.String(), fn()
}

func TestSetCredential_Stdin(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	const secret = "xoxb-SETCRED-stdin-canary-12345"
	out, err := capture(t, func() error {
		return run(&options{key: keychain.KeyBotToken, stdin: true,
			in: strings.NewReader(secret + "\n")})
	})
	require.NoError(t, err)
	if leak := credstore.NoLeakAssertion([]byte(out), secret); leak != nil {
		t.Fatalf("set-credential echoed the value: %v", leak)
	}
	st, err := keychain.Open()
	require.NoError(t, err)
	defer func() { _ = st.Close() }()
	got, err := st.BotToken()
	require.NoError(t, err)
	require.Equal(t, secret, got)
}

func TestSetCredential_FromEnv(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	t.Setenv("MY_SLACK_SECRET", "xoxp-fromenv-value")
	_, err := capture(t, func() error {
		return run(&options{key: keychain.KeyUserToken, fromEnv: "MY_SLACK_SECRET"})
	})
	require.NoError(t, err)
	st, _ := keychain.Open()
	defer func() { _ = st.Close() }()
	v, err := st.UserToken()
	require.NoError(t, err)
	require.Equal(t, "xoxp-fromenv-value", v)
}

func TestSetCredential_RejectsDisallowedKey(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	_, err := capture(t, func() error {
		return run(&options{key: "totally_bogus", stdin: true, in: strings.NewReader("x")})
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not allowed")
}

func TestSetCredential_RequiresExactlyOneSource(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	// neither
	_, err := capture(t, func() error { return run(&options{key: keychain.KeyBotToken}) })
	require.Error(t, err)
	// both
	_, err = capture(t, func() error {
		return run(&options{key: keychain.KeyBotToken, stdin: true, fromEnv: "X"})
	})
	require.Error(t, err)
}

func TestSetCredential_EmptyRejected(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	_, err := capture(t, func() error {
		return run(&options{key: keychain.KeyBotToken, stdin: true, in: strings.NewReader("\n")})
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "empty")
}

func TestSetCredential_AppConfigToken(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	const access = "xoxe.xoxp-1-SETCRED-access-canary"
	const refresh = "xoxe-1-SETCRED-refresh-canary"
	pair := `{"token": "` + access + `", "refresh_token": "` + refresh + `", "exp": 1790043200}`
	out, err := capture(t, func() error {
		return run(&options{key: keychain.KeyAppConfigToken, stdin: true, in: strings.NewReader(pair + "\n")})
	})
	require.NoError(t, err)
	if leak := credstore.NoLeakAssertion([]byte(out), access, refresh); leak != nil {
		t.Fatalf("set-credential echoed the value: %v", leak)
	}
	st, err := keychain.Open()
	require.NoError(t, err)
	defer func() { _ = st.Close() }()
	got, err := st.AppConfigToken()
	require.NoError(t, err)
	require.Contains(t, got, refresh)
}

func TestSetCredential_RejectsAMalformedAppConfigToken(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "default")
	_, err := capture(t, func() error {
		return run(&options{key: keychain.KeyAppConfigToken, stdin: true, in: strings.NewReader("xoxe.xoxp-1-bare-canary\n")})
	})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "canary")
	st, err := keychain.Open()
	require.NoError(t, err)
	defer func() { _ = st.Close() }()
	require.False(t, st.HasAppConfigToken())
}

func TestSetCredential_StoresUnderTheProfile(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "ci")
	const secret = "xoxb-SETCRED-profile-canary-12345"

	_, err := capture(t, func() error {
		return run(&options{key: keychain.KeyBotToken, stdin: true, in: strings.NewReader(secret + "\n")})
	})
	require.NoError(t, err)

	st, err := testprofile.Open(t, "ci")
	require.NoError(t, err)
	got, err := st.BotToken()
	_ = st.Close()
	require.NoError(t, err)
	require.Equal(t, secret, got)

	def, err := testprofile.Open(t, "default")
	require.NoError(t, err)
	defer func() { _ = def.Close() }()
	require.False(t, def.HasBotToken(), "another profile's bundle got the token")
}

func TestSetCredential_RefusesTheRetiredRef(t *testing.T) {
	testutil.Setup(t)
	testprofile.Use(t, "ci")

	_, err := capture(t, func() error {
		return run(&options{key: keychain.KeyBotToken, ref: "slack-chat-api/other", stdin: true, in: strings.NewReader("xoxb-x\n")})
	})
	require.ErrorContains(t, err, "--ref is retired")
	var usage *profile.UsageError
	require.ErrorAs(t, err, &usage)
	require.Equal(t, 2, usage.ExitCode())
	require.ErrorContains(t, err, "--profile <name>")
}
