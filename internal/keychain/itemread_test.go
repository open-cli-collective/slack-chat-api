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
	st, err := OpenNoMigrate()
	if err != nil {
		t.Fatalf("OpenNoMigrate: %v", err)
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
