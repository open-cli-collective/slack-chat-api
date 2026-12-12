package keychain

import (
	"errors"
	"strings"
	"testing"

	"github.com/open-cli-collective/cli-common/profile"

	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
)

// addProfiles records names in config.yml's profiles, as `slck profiles add`
// does.
func addProfiles(t *testing.T, names ...string) {
	t.Helper()
	err := appconfig.Edit(func(cfg *appconfig.Config) error {
		for _, n := range names {
			if _, ok := cfg.Profiles[n]; ok {
				continue
			}
			if err := cfg.Profiles.Add(n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// useProfile configures name and selects it for this run, as the root
// command's guard does.
func useProfile(t *testing.T, name string) {
	t.Helper()
	addProfiles(t, name)
	if err := SetProfile(name); err != nil {
		t.Fatalf("SetProfile(%q): %v", name, err)
	}
	t.Cleanup(func() { _ = SetProfile("") })
}

// Each profile reads and writes its own bundle, slack-chat-api/<segment>.
func TestProfileSelectsItsOwnBundle(t *testing.T) {
	testutil.Setup(t)
	addProfiles(t, "home")
	useProfile(t, "work")

	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if st.Ref() != "slack-chat-api/work" || st.Name() != "work" {
		t.Fatalf("Ref=%q Name=%q", st.Ref(), st.Name())
	}
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatalf("set: %v", err)
	}
	_ = st.Close()

	useProfile(t, "home")
	home, err := Open()
	if err != nil {
		t.Fatalf("Open home: %v", err)
	}
	defer func() { _ = home.Close() }()
	if home.Ref() != "slack-chat-api/home" || home.HasBotToken() {
		t.Fatalf("home bundle: Ref=%q HasBotToken=%v", home.Ref(), home.HasBotToken())
	}
}

// With no profile selected nothing is opened: there is no default bundle,
// and the error lists the profiles and how to pass one (exit 2).
func TestOpenWithoutAProfileRefuses(t *testing.T) {
	testutil.Setup(t)
	addProfiles(t, "work", "home")
	_ = SetProfile("")

	for name, open := range map[string]func() error{
		"Open":         func() error { _, err := Open(); return err },
		"OpenForInit":  func() error { _, err := OpenForInit(false); return err },
		"StateProfile": func() error { _, err := StateProfile(); return err },
	} {
		err := open()
		var usage *profile.UsageError
		if !errors.As(err, &usage) || usage.ExitCode() != 2 {
			t.Fatalf("%s: err=%v, want a usage error", name, err)
		}
		if !strings.Contains(err.Error(), "home, work") || !strings.Contains(err.Error(), "--profile") {
			t.Errorf("%s: %q does not list the profiles and the flag", name, err)
		}
	}
}

// A profile that is not in config.yml is not opened, even when its bundle
// exists in the keyring: the fix is `slck profiles add <name>`.
func TestOpenRefusesAnUnconfiguredProfile(t *testing.T) {
	testutil.Setup(t)
	addProfiles(t, "work")
	if err := SetProfile("other"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = SetProfile("") })
	_, err := Open()
	if err == nil || !strings.Contains(err.Error(), "slck profiles add other") {
		t.Fatalf("err=%v, want the profiles add remedy", err)
	}
}

// A renamed profile keeps reading its bundle under the old segment.
func TestRenamedProfileKeepsItsSegment(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "default")
	st, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	err = appconfig.Edit(func(cfg *appconfig.Config) error {
		return cfg.Profiles.Rename("default", "work", "slck")
	})
	if err != nil {
		t.Fatal(err)
	}
	useProfile(t, "work")
	renamed, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = renamed.Close() }()
	if renamed.Ref() != "slack-chat-api/default" || !renamed.HasBotToken() {
		t.Fatalf("Ref=%q HasBotToken=%v", renamed.Ref(), renamed.HasBotToken())
	}
	if seg, err := StateProfile(); err != nil || seg != "default" {
		t.Fatalf("StateProfile=%q,%v want default", seg, err)
	}
}

func TestSetProfileRejectsANameThatCannotBeARefSegment(t *testing.T) {
	for _, bad := range []string{"a/b", "has space", "dot.name"} {
		if err := SetProfile(bad); err == nil {
			_ = SetProfile("")
			t.Errorf("SetProfile(%q) accepted", bad)
		}
	}
	if Profile() != "" {
		t.Fatalf("a refused profile was kept: %q", Profile())
	}
}

// Only init runs the one-time legacy migration, into the profile it names.
func TestOnlyInitRunsTheLegacyMigration(t *testing.T) {
	testutil.Setup(t)
	writeLegacyFile(t, map[string]string{"api_token": botTok})
	useProfile(t, "work")

	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if st.HasBotToken() {
		t.Fatalf("Open migrated a legacy token")
	}
	_ = st.Close()

	st, err = OpenForInit(false)
	if err != nil {
		t.Fatalf("OpenForInit: %v", err)
	}
	defer func() { _ = st.Close() }()
	if v, _ := st.BotToken(); v != botTok || st.Ref() != "slack-chat-api/work" {
		t.Fatalf("init did not migrate into its profile: Ref=%q", st.Ref())
	}
}

// DeleteBundle removes a segment's credentials and is idempotent.
func TestDeleteBundle(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "work")
	st, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	removed, err := DeleteBundle(&appconfig.Config{}, "work")
	if err != nil || len(removed) != 1 {
		t.Fatalf("DeleteBundle: %v, %v", removed, err)
	}
	removed, err = DeleteBundle(&appconfig.Config{}, "work")
	if err != nil || len(removed) != 0 {
		t.Fatalf("second DeleteBundle: %v, %v", removed, err)
	}
}

// readThroughStore, auth key's asking read on macOS, reads through
// credstore as every command does: a stored item is found and a missing
// one is absent. (Its refusal mapping is refusalFromExit's test.)
func TestReadThroughStore(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "work")
	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatalf("set: %v", err)
	}
	found, err := readThroughStore(st, KeyBotToken)
	if err != nil || found.Outcome != AskedFound || found.Secret != botTok {
		t.Fatalf("stored item: %+v, %v", found.Outcome, err)
	}
	absent, err := readThroughStore(st, KeyUserToken)
	if err != nil || absent.Outcome != AskedAbsent {
		t.Fatalf("missing item: %+v, %v", absent.Outcome, err)
	}
}
