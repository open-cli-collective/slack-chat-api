package keychain

import (
	"testing"

	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
)

// The statuses a native read gets, and what each means. No keychain is read.
func TestAskedFromStatus(t *testing.T) {
	found, err := askedFromStatus(0, []byte(botTok))
	if err != nil || found.Outcome != AskedFound || found.Secret != botTok {
		t.Fatalf("status 0: %+v, %v", found, err)
	}
	absent, err := askedFromStatus(errSecItemNotFound, nil)
	if err != nil || absent.Outcome != AskedAbsent {
		t.Fatalf("not found: %+v, %v", absent, err)
	}
	for _, status := range []int{-25293, -128, -25308, -25315} {
		refused, err := askedFromStatus(status, nil)
		if err != nil || refused.Outcome != AskedRefused || refused.Status != status {
			t.Errorf("status %d: %+v, %v", status, refused, err)
		}
	}
	if _, err := askedFromStatus(-25291, nil); err == nil {
		t.Fatal("an unknown status is an error")
	}
}

// A read with interaction off: a refusal is a dialog that was not raised, and
// an absent item in a locked keychain is told apart.
func TestQuietFromAsked(t *testing.T) {
	unlocked := func() bool { return false }
	locked := func() bool { return true }
	cases := []struct {
		read   AskedRead
		locked func() bool
		want   QuietOutcome
	}{
		{AskedRead{Outcome: AskedFound, Secret: botTok}, unlocked, QuietFound},
		{AskedRead{Outcome: AskedAbsent}, unlocked, QuietAbsent},
		{AskedRead{Outcome: AskedAbsent}, locked, QuietAbsentLocked},
		{AskedRead{Outcome: AskedRefused, Status: -25308}, unlocked, QuietNeedsPerson},
	}
	for _, c := range cases {
		if got := quietFromAsked(c.read, c.locked); got.Outcome != c.want {
			t.Errorf("%+v: got %v want %v", c.read, got.Outcome, c.want)
		}
	}
	if got := quietFromAsked(AskedRead{Outcome: AskedFound, Secret: botTok}, unlocked); got.Secret != botTok {
		t.Fatalf("found item lost: %+v", got)
	}
}

// A store that is not the macOS Keychain (the file backend tests use) cannot
// be read quietly, reads through credstore when asked, and names the item by
// the profile's account.
func TestItemReaderOnAStoreThatCannotReadQuietly(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "ci")
	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	r, err := st.ItemReader(KeyBotToken)
	if err != nil {
		t.Fatalf("ItemReader: %v", err)
	}
	if r.Account() != "ci/bot_token" || r.Service() != "" {
		t.Fatalf("account=%q service=%q", r.Account(), r.Service())
	}
	if q, err := r.GetQuiet(); err != nil || q.Outcome != QuietUnsupported {
		t.Fatalf("GetQuiet: %+v, %v", q, err)
	}
	if a, err := r.GetAsking(); err != nil || a.Outcome != AskedAbsent {
		t.Fatalf("GetAsking before set: %+v, %v", a, err)
	}
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatal(err)
	}
	if a, err := r.GetAsking(); err != nil || a.Outcome != AskedFound || a.Secret != botTok {
		t.Fatalf("GetAsking after set: %+v, %v", a, err)
	}

	if _, err := st.ItemReader("api_token"); err == nil {
		t.Fatal("a key outside the allowlist is refused")
	}
}

// /usr/bin/security's exit status is the low byte of the Security status: a
// refusal is told apart from a failure.
func TestRefusalFromExit(t *testing.T) {
	for _, status := range []int{-25293, -128, -25308, -25315} {
		got, ok := refusalFromExit(status & 0xff)
		if !ok || got != status {
			t.Errorf("exit %d: %d, %v want %d", status&0xff, got, ok, status)
		}
	}
	for _, code := range []int{1, 44} {
		if _, ok := refusalFromExit(code); ok {
			t.Errorf("exit %d taken for a refusal", code)
		}
	}
}

// Whether /usr/bin/security may read an item with no dialog, from the item's
// access control. Anything unknown counts as a dialog.
func TestSecurityReadsSilently(t *testing.T) {
	ok := itemAccess{Locked: 0, DecryptSecurity: true, HasPartition: true, PartitionApple: true}
	cases := []struct {
		name string
		edit func(*itemAccess)
		want bool
	}{
		{"security trusted, apple-tool partition", func(*itemAccess) {}, true},
		{"every application trusted", func(a *itemAccess) { a.DecryptSecurity, a.DecryptAnyApp = false, true }, true},
		{"no partition list", func(a *itemAccess) { a.HasPartition, a.PartitionApple = false, false }, true},
		{"locked", func(a *itemAccess) { a.Locked = 1 }, false},
		{"lock state unknown", func(a *itemAccess) { a.Locked = -1 }, false},
		{"security not trusted (only the slck build)", func(a *itemAccess) { a.DecryptSecurity = false }, false},
		{"password asked anyway", func(a *itemAccess) { a.DecryptPassphrase = true }, false},
		{"partition without apple-tool", func(a *itemAccess) { a.PartitionApple = false }, false},
		{"partition unreadable", func(a *itemAccess) { a.PartitionUnread = true }, false},
	}
	for _, c := range cases {
		a := ok
		c.edit(&a)
		if got := a.SecurityReadsSilently(); got != c.want {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
	}
}
