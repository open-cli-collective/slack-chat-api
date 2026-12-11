package keychain

import (
	"testing"

	appconfig "github.com/open-cli-collective/slack-chat-api/internal/config"
	"github.com/open-cli-collective/slack-chat-api/internal/testutil"
)

func useProfile(t *testing.T, profile string) {
	t.Helper()
	if err := SetProfile(profile); err != nil {
		t.Fatalf("SetProfile(%q): %v", profile, err)
	}
	t.Cleanup(func() { _ = SetProfile("") })
}

// TestProfileSelectsItsOwnBundle: with a profile set, every open reads and
// writes slack-chat-api/<profile>, and the configured bundle is untouched.
func TestProfileSelectsItsOwnBundle(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "ci")

	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if st.Ref() != "slack-chat-api/ci" {
		t.Fatalf("Ref=%q want slack-chat-api/ci", st.Ref())
	}
	if err := st.SetBotToken(botTok); err != nil {
		t.Fatalf("set: %v", err)
	}
	_ = st.Close()

	for name, open := range map[string]func() (*Store, error){
		"OpenNoMigrate": OpenNoMigrate,
		"OpenRef(\"\")": func() (*Store, error) { return OpenRef("") },
	} {
		st, err := open()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st.Ref() != "slack-chat-api/ci" || !st.HasBotToken() {
			t.Errorf("%s: Ref=%q HasBotToken=%v", name, st.Ref(), st.HasBotToken())
		}
		_ = st.Close()
	}

	if err := SetProfile(""); err != nil {
		t.Fatal(err)
	}
	def, err := Open()
	if err != nil {
		t.Fatalf("Open default: %v", err)
	}
	defer func() { _ = def.Close() }()
	if def.Ref() != appconfig.DefaultCredentialRef || def.HasBotToken() {
		t.Fatalf("default bundle: Ref=%q HasBotToken=%v", def.Ref(), def.HasBotToken())
	}
}

// TestProfileKeepsTheConfiguredService: a profile replaces only the profile
// segment of config.yml's credential_ref.
func TestProfileKeepsTheConfiguredService(t *testing.T) {
	useProfile(t, "ci")
	cfg := &appconfig.Config{CredentialRef: "team-slack/work"}

	applied, err := applyProfile(cfg)

	if err != nil || !applied || cfg.CredentialRef != "team-slack/ci" {
		t.Fatalf("applyProfile: applied=%v err=%v ref=%q", applied, err, cfg.CredentialRef)
	}
}

// TestOpenRefPrefersAnExplicitRef: set-credential --ref names the bundle
// outright; the profile applies only when no ref is given.
func TestOpenRefPrefersAnExplicitRef(t *testing.T) {
	testutil.Setup(t)
	useProfile(t, "ci")

	st, err := OpenRef("slack-chat-api/other")
	if err != nil {
		t.Fatalf("OpenRef: %v", err)
	}
	defer func() { _ = st.Close() }()
	if st.Ref() != "slack-chat-api/other" {
		t.Fatalf("Ref=%q", st.Ref())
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

// TestProfileSkipsTheLegacyMigration: the one-time migration fills
// config.yml's own ref, so a legacy file is not pulled into a profile.
func TestProfileSkipsTheLegacyMigration(t *testing.T) {
	testutil.Setup(t)
	writeLegacyFile(t, map[string]string{"api_token": botTok})
	useProfile(t, "ci")

	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if st.HasBotToken() {
		t.Fatalf("legacy token migrated into the profile bundle")
	}
}

// TestProfileNamingTheConfiguredOneIsNoProfile: --profile default against
// config.yml's own slack-chat-api/default opens the same store as no flag,
// so the legacy migration still runs and the store is not Profiled.
func TestProfileNamingTheConfiguredOneIsNoProfile(t *testing.T) {
	testutil.Setup(t)
	writeLegacyFile(t, map[string]string{"api_token": botTok})
	useProfile(t, "default")

	st, err := Open()
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()
	if st.Ref() != appconfig.DefaultCredentialRef || st.Profiled() || !st.HasBotToken() {
		t.Fatalf("Ref=%q Profiled=%v HasBotToken=%v; want the configured store with the migrated token",
			st.Ref(), st.Profiled(), st.HasBotToken())
	}
}

// TestStoreProfiled: only a bundle other than config.yml's own is Profiled,
// and an explicit --ref never is.
func TestStoreProfiled(t *testing.T) {
	testutil.Setup(t)
	cases := []struct {
		name, profile string
		open          func() (*Store, error)
		want          bool
	}{
		{"no profile", "", Open, false},
		{"another profile", "ci", Open, true},
		{"another profile, OpenRef", "ci", func() (*Store, error) { return OpenRef("") }, true},
		{"explicit ref", "", func() (*Store, error) { return OpenRef("slack-chat-api/other") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useProfile(t, c.profile)
			st, err := c.open()
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer func() { _ = st.Close() }()
			if st.Profiled() != c.want {
				t.Fatalf("Profiled=%v want %v", st.Profiled(), c.want)
			}
		})
	}
}

// TestStateProfileKeepsAnotherProfilesStateApart: per-machine state is
// kept apart only for a bundle other than config.yml's own.
func TestStateProfileKeepsAnotherProfilesStateApart(t *testing.T) {
	testutil.Setup(t)
	for profile, want := range map[string][2]string{"": {"", "default"}, "default": {"", "default"}, "ci": {"ci", "ci"}} {
		useProfile(t, profile)
		key, owner, err := StateProfile()
		if err != nil {
			t.Fatalf("StateProfile with %q: %v", profile, err)
		}
		if [2]string{key, owner} != want {
			t.Errorf("StateProfile with %q = %q, %q, want %q", profile, key, owner, want)
		}
	}
}
