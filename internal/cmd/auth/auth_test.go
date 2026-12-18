package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/cmd/cmdutil"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

const secret = "FIXTURE-SENTINEL-user-value"

// fakeItem answers every read with its quiet outcome, never asking.
type fakeItem struct {
	account string
	quiet   keychain.QuietOutcome
}

func (f fakeItem) GetQuiet() (keychain.QuietRead, error) {
	r := keychain.QuietRead{Outcome: f.quiet}
	if f.quiet == keychain.QuietFound {
		r.Secret = secret
	}
	return r, nil
}

func (f fakeItem) GetAsking() (keychain.AskedRead, error) {
	return keychain.AskedRead{Outcome: keychain.AskedFound, Secret: secret}, nil
}
func (f fakeItem) Service() string { return "slack-chat-api" }
func (f fakeItem) Account() string { return f.account }

// opened records the key the command asked for.
func opened(quiet keychain.QuietOutcome, got *string) opener {
	return func(key string) (keychain.ItemReader, func(), error) {
		*got = key
		return fakeItem{account: "release/" + key, quiet: quiet}, func() {}, nil
	}
}

func run(t *testing.T, open opener, args ...string) (string, string, int) {
	t.Helper()
	cmd := newKeyCmd(open)
	cmdutil.QuietRunErrors(cmd)
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	code := 0
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		code = coded.ExitCode()
	} else if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return out.String(), errOut.String(), code
}

func TestKeyReadsTheBotTokenAndPrintsTheDocument(t *testing.T) {
	client.ResetTokenMode()
	t.Setenv("SLCK_AS_USER", "")
	var key string
	out, _, code := run(t, opened(keychain.QuietFound, &key), "--no-dialog", "--json")
	if code != 0 || key != keychain.KeyBotToken {
		t.Fatalf("code=%d key=%q", code, key)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("one JSON document: %v\n%s", err, out)
	}
	if doc["schema"] != "auth-key/v1" || doc["outcome"] != "read" || doc["grant"] != "always" ||
		doc["dialog_needed"] != false || doc["account"] != "release/bot_token" {
		t.Fatalf("doc: %v", doc)
	}
	if strings.Contains(out, secret) {
		t.Fatal("token printed")
	}
}

func TestKeyReadsTheUserTokenWithAsUser(t *testing.T) {
	client.SetAsUser(true)
	t.Cleanup(client.ResetTokenMode)
	var key string
	out, _, code := run(t, opened(keychain.QuietFound, &key))
	if code != 0 || key != keychain.KeyUserToken {
		t.Fatalf("code=%d key=%q", code, key)
	}
	if !strings.Contains(out, "Grant:         always\n") || strings.Contains(out, secret) {
		t.Fatalf("text:\n%s", out)
	}
}

func TestKeyExits3WhenADialogWouldBeNeeded(t *testing.T) {
	client.ResetTokenMode()
	var key string
	out, errOut, code := run(t, opened(keychain.QuietNeedsPerson, &key), "--no-dialog", "--json")
	if code != 3 {
		t.Fatalf("code=%d", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("one JSON document: %v\n%s", err, out)
	}
	if doc["outcome"] != "needs_dialog" || doc["dialog_needed"] != true || doc["error"] == nil {
		t.Fatalf("doc: %v", doc)
	}
	if !strings.HasPrefix(errOut, "error: ") {
		t.Fatalf("stderr: %q", errOut)
	}
}

func TestKeyUsageErrorsExit2BeforeAnyRead(t *testing.T) {
	client.ResetTokenMode()
	for _, args := range [][]string{
		{"--wait", "0"},
		{"--wait", "soon"},
		{"--no-dialog", "--wait", "30"},
	} {
		var key string
		_, errOut, code := run(t, opened(keychain.QuietFound, &key), args...)
		if code != 2 || key != "" || !strings.HasPrefix(errOut, "error: ") {
			t.Errorf("%v: code=%d key=%q stderr=%q", args, code, key, errOut)
		}
	}
}

func TestKeyNoDialogOnAStoreThatCannotSayIsAUsageError(t *testing.T) {
	client.ResetTokenMode()
	var key string
	out, _, code := run(t, opened(keychain.QuietUnsupported, &key), "--no-dialog", "--json")
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
	var doc map[string]map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["error"]["code"] != "usage" {
		t.Fatalf("doc: %s (%v)", out, err)
	}
}

func TestKeyAStrayArgumentIsAUsageError(t *testing.T) {
	client.ResetTokenMode()
	var key string
	out, errOut, code := run(t, opened(keychain.QuietFound, &key), "--json", "extra")
	if code != 2 || key != "" || !strings.HasPrefix(errOut, "error: ") {
		t.Fatalf("code=%d key=%q stderr=%q", code, key, errOut)
	}
	var doc map[string]map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["error"]["code"] != "usage" {
		t.Fatalf("doc: %s (%v)", out, err)
	}
}

func TestKeyAStoreThatCannotOpenIsCodeOther(t *testing.T) {
	client.ResetTokenMode()
	broken := func(string) (keychain.ItemReader, func(), error) {
		return nil, nil, errors.New("invalid credential_ref")
	}
	out, _, code := run(t, broken, "--json")
	var doc map[string]map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc["error"]["code"] != "other" || code != 1 {
		t.Fatalf("code=%d doc: %s (%v)", code, out, err)
	}
}
