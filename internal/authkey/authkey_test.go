package authkey

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-cli-collective/slack-chat-api/internal/codesign"
	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

const token = "FIXTURE-SENTINEL-bot-value"

// person is what the person at the screen does with the dialog.
type person int

const (
	alwaysAllows person = iota
	allowsOnce
	denies
	away // nobody is there
)

// askingKeys is a keychain that asks, as macOS does of a newly built binary.
// It counts its dialogs and the reads that raised none.
type askingKeys struct {
	mu      sync.Mutex
	item    string
	stored  bool
	granted bool
	locked  bool
	person  person
	dialogs int
	quiet   int
	block   chan struct{}
}

func newKeys(stored bool, p person) *askingKeys {
	return &askingKeys{item: token, stored: stored, person: p, block: make(chan struct{})}
}

func (k *askingKeys) counts() (int, int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.dialogs, k.quiet
}

func (k *askingKeys) GetQuiet() (keychain.QuietRead, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.quiet++
	switch {
	case !k.stored && k.locked:
		return keychain.QuietRead{Outcome: keychain.QuietAbsentLocked}, nil
	case !k.stored:
		return keychain.QuietRead{Outcome: keychain.QuietAbsent}, nil
	case k.granted:
		return keychain.QuietRead{Outcome: keychain.QuietFound, Secret: k.item}, nil
	}
	return keychain.QuietRead{Outcome: keychain.QuietNeedsPerson}, nil
}

func (k *askingKeys) GetAsking() (keychain.AskedRead, error) {
	k.mu.Lock()
	if !k.stored {
		k.mu.Unlock()
		return keychain.AskedRead{Outcome: keychain.AskedAbsent}, nil
	}
	if !k.granted {
		k.dialogs++
		switch k.person {
		case alwaysAllows:
			k.granted = true
		case denies:
			k.mu.Unlock()
			return keychain.AskedRead{Outcome: keychain.AskedRefused, Status: -128}, nil
		case away:
			k.mu.Unlock()
			<-k.block // a dialog nobody answers
			return keychain.AskedRead{}, errors.New("unreachable")
		}
	}
	item := k.item
	k.mu.Unlock()
	return keychain.AskedRead{Outcome: keychain.AskedFound, Secret: item}, nil
}

func (k *askingKeys) Service() string { return "slack-chat-api" }
func (k *askingKeys) Account() string { return "default/bot_token" }

var signed = &codesign.Signing{Kind: codesign.Certificate, Identity: "Apple Development: x", Identifier: "slck", TeamID: "TEAM", CDHash: "ab"}

func check(t *testing.T, k keychain.ItemReader, args Args) *Check {
	t.Helper()
	c, err := CheckItem(k, args, signed)
	if err != nil {
		t.Fatalf("CheckItem: %v", err)
	}
	return c
}

func TestAlwaysAllowReadsAfterOneDialogAndIsToldFromAllow(t *testing.T) {
	keys := newKeys(true, alwaysAllows)
	first := check(t, keys, Args{})
	if !first.Read || first.Failure() != nil || first.Outcome != OutcomeRead {
		t.Fatalf("first: %+v", first)
	}
	if first.DialogNeeded == nil || !*first.DialogNeeded || first.Grant != GrantAlways {
		t.Fatalf("first: dialog=%v grant=%q", first.DialogNeeded, first.Grant)
	}
	if d, q := keys.counts(); d != 1 || q != 2 {
		t.Fatalf("one dialog between two quiet reads: dialogs=%d quiet=%d", d, q)
	}
	second := check(t, keys, Args{})
	if !second.Read || *second.DialogNeeded || second.Grant != GrantAlways {
		t.Fatalf("second: %+v", second)
	}
	if d, q := keys.counts(); d != 1 || q != 3 {
		t.Fatalf("second run is one quiet read: dialogs=%d quiet=%d", d, q)
	}

	keys = newKeys(true, allowsOnce)
	once := check(t, keys, Args{})
	if !once.Read || once.Failure() != nil || once.Grant != GrantOnce {
		t.Fatalf("once: %+v", once)
	}
	if !strings.Contains(once.Text(), "once (the next read asks again") {
		t.Fatalf("text: %s", once.Text())
	}
	if again := check(t, keys, Args{}); !*again.DialogNeeded {
		t.Fatal("Allow covers one read: the next asks again")
	}
}

func TestARefusalIsExit3AndIsNotTriedAgain(t *testing.T) {
	keys := newKeys(true, denies)
	refused := check(t, keys, Args{})
	if refused.Read || refused.Outcome != OutcomeRefused || refused.Source != SourceNone {
		t.Fatalf("refused: %+v", refused)
	}
	if !*refused.DialogNeeded || refused.Grant != "" {
		t.Fatalf("refused: dialog=%v grant=%q", *refused.DialogNeeded, refused.Grant)
	}
	if d, q := keys.counts(); d != 1 || q != 1 {
		t.Fatalf("dialogs=%d quiet=%d", d, q)
	}
	f := refused.Failure()
	if refused.ExitCode() != 3 || f.Reason != "credential_unreadable" ||
		!strings.Contains(f.Error(), "-128") || !strings.Contains(f.Remedy, "Always Allow") {
		t.Fatalf("failure: %+v", f)
	}
}

func TestNoDialogRaisesNoneAndSaysOneIsNeeded(t *testing.T) {
	keys := newKeys(true, alwaysAllows)
	blocked := check(t, keys, Args{NoDialog: true})
	if blocked.Read || blocked.Outcome != OutcomeNeedsDialog || !*blocked.DialogNeeded {
		t.Fatalf("blocked: %+v", blocked)
	}
	if blocked.ExitCode() != 3 {
		t.Fatalf("exit %d", blocked.ExitCode())
	}
	if d, q := keys.counts(); d != 0 || q != 1 {
		t.Fatalf("dialogs=%d quiet=%d", d, q)
	}
	// Once a person has answered, it reads.
	if !check(t, keys, Args{}).Read {
		t.Fatal("read at the screen")
	}
	afterGrant := check(t, keys, Args{NoDialog: true})
	if !afterGrant.Read || afterGrant.Grant != GrantAlways || afterGrant.ExitCode() != 0 {
		t.Fatalf("after grant: %+v", afterGrant)
	}
	if d, _ := keys.counts(); d != 1 {
		t.Fatalf("dialogs=%d", d)
	}
}

func TestADialogNobodyAnswersEndsAtTheWait(t *testing.T) {
	keys := newKeys(true, away)
	defer close(keys.block)
	unanswered := check(t, keys, Args{Wait: time.Second})
	if unanswered.Read || unanswered.Outcome != OutcomeNoAnswer {
		t.Fatalf("unanswered: %+v", unanswered)
	}
	if unanswered.ElapsedMS < 1000 {
		t.Fatalf("elapsed %d ms", unanswered.ElapsedMS)
	}
	if unanswered.ExitCode() != 3 || !strings.Contains(unanswered.Failure().Error(), "within 1 s") {
		t.Fatalf("failure: %v", unanswered.Failure())
	}
}

func TestNothingStoredIsNoFailure(t *testing.T) {
	for _, locked := range []bool{false, true} {
		keys := newKeys(false, away)
		keys.locked = locked
		for _, args := range []Args{{}, {NoDialog: true}} {
			absent := check(t, keys, args)
			if absent.Read || absent.Outcome != OutcomeAbsent || absent.Source != SourceNone ||
				*absent.DialogNeeded || absent.Failure() != nil || absent.ExitCode() != 0 {
				t.Fatalf("locked=%v %+v: %+v", locked, args, absent)
			}
			if !strings.Contains(absent.Text(), "Nothing stored") {
				t.Fatalf("text: %s", absent.Text())
			}
		}
		if d, _ := keys.counts(); d != 0 {
			t.Fatalf("dialogs=%d", d)
		}
	}
}

// plainKeys cannot say whether it asks: one read, and no claim.
type plainKeys struct {
	reads int
	item  string
}

func (p *plainKeys) GetQuiet() (keychain.QuietRead, error) {
	return keychain.QuietRead{Outcome: keychain.QuietUnsupported}, nil
}

func (p *plainKeys) GetAsking() (keychain.AskedRead, error) {
	p.reads++
	return keychain.AskedRead{Outcome: keychain.AskedFound, Secret: p.item}, nil
}
func (p *plainKeys) Service() string { return "" }
func (p *plainKeys) Account() string { return "default/bot_token" }

func TestAStoreThatCannotSayIsReadOnceAndClaimsNothing(t *testing.T) {
	keys := &plainKeys{item: token}
	read := check(t, keys, Args{})
	if !read.Read || read.DialogNeeded != nil || read.Grant != "" || read.Service != "" || keys.reads != 1 {
		t.Fatalf("read: %+v reads=%d", read, keys.reads)
	}
	_, err := CheckItem(keys, Args{NoDialog: true}, nil)
	var f *Failure
	if !errors.As(err, &f) || f.ExitCode() != 2 {
		t.Fatalf("--no-dialog on a plain store: %v", err)
	}
	if keys.reads != 1 {
		t.Fatal("refused before any read")
	}
}

type brokenKeys struct{ plainKeys }

func (brokenKeys) GetQuiet() (keychain.QuietRead, error) {
	return keychain.QuietRead{}, errors.New("no default keychain")
}

func TestAFailingKeychainIsReportedWithItsOwnExitCode(t *testing.T) {
	failed := check(t, &brokenKeys{}, Args{})
	if failed.Outcome != OutcomeFailed || failed.ExitCode() != 1 || failed.DialogNeeded != nil {
		t.Fatalf("failed: %+v", failed)
	}
	if failed.Failure().Code != "keychain" || !strings.Contains(failed.Failure().Error(), "no default keychain") {
		t.Fatalf("failure: %+v", failed.Failure())
	}
}

// One document with the error object on a failure, and never the token.
func TestTheJSONIsOneDocumentWithNoTokenInIt(t *testing.T) {
	doc := func(c *Check) map[string]any {
		t.Helper()
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), token) {
			t.Fatalf("token in JSON: %s", raw)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	ok := doc(check(t, newKeys(true, alwaysAllows), Args{}))
	want := map[string]any{
		"schema": "auth-key/v1", "read": true, "source": "keychain", "outcome": "read",
		"service": "slack-chat-api", "account": "default/bot_token",
		"dialog_needed": true, "grant": "always",
	}
	for k, v := range want {
		if ok[k] != v {
			t.Errorf("%s=%v want %v", k, ok[k], v)
		}
	}
	if _, has := ok["elapsed_ms"].(float64); !has {
		t.Error("elapsed_ms is a number")
	}
	if _, has := ok["error"]; has {
		t.Error("no error on a read")
	}
	if s, _ := ok["signing"].(map[string]any); s["kind"] != "certificate" || s["team_id"] != "TEAM" {
		t.Errorf("signing: %v", ok["signing"])
	}

	refused := doc(check(t, newKeys(true, denies), Args{}))
	if refused["read"] != false || refused["source"] != "none" || refused["outcome"] != "refused" {
		t.Fatalf("refused: %v", refused)
	}
	e, _ := refused["error"].(map[string]any)
	if e["code"] != "auth" || e["reason"] != "credential_unreadable" || e["remedy"] == nil || e["message"] == nil {
		t.Fatalf("error: %v", e)
	}
	if _, has := refused["grant"]; has {
		t.Fatal("no grant on a refusal")
	}
}

func TestTheTextNamesTheItemAndNeverTheToken(t *testing.T) {
	text := check(t, newKeys(true, alwaysAllows), Args{}).Text()
	for _, line := range []string{
		"Read:          yes\n",
		"Source:        keychain (slack-chat-api, default/bot_token)\n",
		"Dialog needed: yes\n",
		"Grant:         always\n",
		"Elapsed:       ",
		"Signed:        Apple Development: x (identifier slck, team TEAM, cdhash ab)\n",
	} {
		if !strings.Contains(text, line) {
			t.Errorf("missing %q in:\n%s", line, text)
		}
	}
	if strings.Contains(text, token) {
		t.Fatal("token in text")
	}
}

// unreadableAccess is a Keychain item whose access control could not be read.
type unreadableAccess struct{ plainKeys }

func (unreadableAccess) GetQuiet() (keychain.QuietRead, error) {
	return keychain.QuietRead{Outcome: keychain.QuietNeedsPerson, Status: -25243}, nil
}

// An access control the quiet read could not read is needs_dialog (exit 3),
// with the status in the message, and nothing is read.
func TestUnreadableAccessIsNeedsDialog(t *testing.T) {
	keys := &unreadableAccess{}
	got := check(t, keys, Args{NoDialog: true})
	if got.Outcome != OutcomeNeedsDialog || got.ExitCode() != 3 || keys.reads != 0 {
		t.Fatalf("got %+v reads=%d", got, keys.reads)
	}
	if !strings.Contains(got.Failure().Error(), "status -25243") {
		t.Fatalf("failure: %v", got.Failure())
	}
}
