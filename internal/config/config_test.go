package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/open-cli-collective/cli-common/credstore"
	"github.com/open-cli-collective/cli-common/profile"
	"github.com/open-cli-collective/cli-common/statedirtest"
	"gopkg.in/yaml.v3"

	"github.com/open-cli-collective/slack-chat-api/internal/filelock"
)

func hermeticConfig(t *testing.T) string {
	t.Helper()
	return statedirtest.Hermetic(t)
}

func TestDir_ResolvedUnderUserConfigDir(t *testing.T) {
	hermeticConfig(t)
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("UserConfigDir: %v", err)
	}
	want := filepath.Join(base, AppDirName)
	got, err := Dir()
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if got != want {
		t.Errorf("Dir = %q, want %q", got, want)
	}
}

func TestPath_PointsAtConfigYAML(t *testing.T) {
	hermeticConfig(t)
	dir, _ := Dir()
	p, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if want := filepath.Join(dir, configFileName); p != want {
		t.Errorf("Path = %q, want %q", p, want)
	}
}

// No config.yml: no profile, and none is made up.
func TestLoad_AbsentHasNoProfile(t *testing.T) {
	hermeticConfig(t)
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.ProfileNames()) != 0 {
		t.Errorf("profiles = %v, want none", c.ProfileNames())
	}
}

func writeConfig(t *testing.T, body string) {
	t.Helper()
	dir, err := dirEnsured()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(body), FilePerm); err != nil {
		t.Fatal(err)
	}
}

// A retired credential_ref becomes the profile it named, holding the
// workspace; Save writes profiles only. It selects nothing.
func TestLoad_RetiredCredentialRefBecomesAProfile(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"explicit default", "credential_ref: slack-chat-api/default\nworkspace: T_A\n", "default"},
		{"another profile", "credential_ref: slack-chat-api/work\nworkspace: T_A\n", "work"},
		{"workspace without a ref meant default", "workspace: T_A\n", "default"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hermeticConfig(t)
			writeConfig(t, c.body)
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.ProfileNames(); len(got) != 1 || got[0] != c.want {
				t.Fatalf("profiles = %v, want [%s]", got, c.want)
			}
			if cfg.Profiles[c.want].Workspace != "T_A" {
				t.Fatalf("workspace not carried over: %+v", cfg.Profiles[c.want])
			}
			if ref, _ := cfg.Ref(c.want); ref != "slack-chat-api/"+c.want {
				t.Fatalf("ref = %q", ref)
			}
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			path, _ := Path()
			data, _ := os.ReadFile(path)
			if !strings.HasPrefix(string(data), "credential_ref: '"+RetiredRefMarker+"'\n") || strings.Contains(string(data), "\nworkspace:") {
				t.Fatalf("want the marker in place of the retired keys:\n%s", data)
			}
			again, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(again.Profiles, cfg.Profiles) || again.Unadopted() != "" {
				t.Fatalf("reloading the saved file changed it: %v", again.ProfileNames())
			}
		})
	}
}

// Save always writes the marker as credential_ref: a release before 4.0
// cannot parse it, so a downgraded slck fails ("invalid credential_ref")
// instead of acting on its default bundle. Its value is not a profile.
func TestSave_WritesTheMarkerAnOlderReleaseRefuses(t *testing.T) {
	hermeticConfig(t)
	if err := (&Config{Profiles: Profiles{"work": {}}}).Save(); err != nil {
		t.Fatal(err)
	}
	var onFile struct {
		CredentialRef string `yaml:"credential_ref"`
	}
	path, _ := Path()
	data, _ := os.ReadFile(path)
	if err := yaml.Unmarshal(data, &onFile); err != nil {
		t.Fatal(err)
	}
	if onFile.CredentialRef != RetiredRefMarker {
		t.Fatalf("credential_ref = %q", onFile.CredentialRef)
	}
	if _, _, err := credstore.ParseRef(onFile.CredentialRef); err == nil {
		t.Fatal("the marker parses as a ref; an older slck would act on it")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ProfileNames(); len(got) != 1 || got[0] != "work" || cfg.Unadopted() != "" {
		t.Fatalf("profiles = %v, unadopted %q", got, cfg.Unadopted())
	}
}

// A retired ref that cannot become a profile is kept as it was, with its
// workspace, and named in a warning: nothing the person set is lost.
func TestLoad_UnadoptableRetiredRefIsKept(t *testing.T) {
	long := strings.Repeat("a", profile.MaxNameLen+1)
	for name, ref := range map[string]string{
		"another service": "other-service/work",
		"not a ref":       "no-slash",
		"invalid profile": "slack-chat-api/" + long,
	} {
		t.Run(name, func(t *testing.T) {
			hermeticConfig(t)
			writeConfig(t, "credential_ref: "+ref+"\nworkspace: T_KEEP\n")
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.ProfileNames(); len(got) != 0 {
				t.Fatalf("profiles = %v, want none", got)
			}
			if !strings.Contains(cfg.Unadopted(), ref) || !strings.Contains(cfg.Unadopted(), "profiles add") {
				t.Fatalf("warning = %q", cfg.Unadopted())
			}
			cfg.Profiles = Profiles{"home": {}}
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			path, _ := Path()
			data, _ := os.ReadFile(path)
			if !strings.Contains(string(data), ref) || !strings.Contains(string(data), "workspace: T_KEEP") {
				t.Fatalf("the retired ref was not kept:\n%s", data)
			}
		})
	}
}

// Edit serializes writers: profiles added at once by several writers all
// land.
func TestEdit_ConcurrentWritersKeepEveryChange(t *testing.T) {
	hermeticConfig(t)
	const n = 12
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			errs <- Edit(func(c *Config) error { return c.Profiles.Add(fmt.Sprintf("p%02d", i)) })
		}(i)
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ProfileNames(); len(got) != n {
		t.Fatalf("%d profiles kept of %d: %v", len(got), n, got)
	}
}

// An edit that cannot get the lock in time fails, naming the holder,
// instead of waiting for a stopped or stuck slck forever.
func TestEdit_GivesUpOnAHeldLock(t *testing.T) {
	hermeticConfig(t)
	dir, err := dirEnsured()
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := filelock.Lock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	prior := editLockWait
	editLockWait = 50 * time.Millisecond
	t.Cleanup(func() { editLockWait = prior })

	err = Edit(func(c *Config) error { return c.Profiles.Add("work") })
	if err == nil || !strings.Contains(err.Error(), "another slck process") {
		t.Fatalf("Edit under a held lock: %v, want the busy error", err)
	}
	if path, _ := Path(); fileExists(path) {
		t.Fatal("config.yml written without the lock")
	}
}

// A failed edit saves nothing.
func TestEdit_FailedEditSavesNothing(t *testing.T) {
	hermeticConfig(t)
	err := Edit(func(c *Config) error {
		_ = c.Profiles.Add("work")
		return errors.New("refused")
	})
	if err == nil {
		t.Fatal("want the edit's error")
	}
	if path, _ := Path(); fileExists(path) {
		t.Fatal("config.yml written by a failed edit")
	}
}

// A retired ref is not adopted over a profile that already holds its
// segment (a rename).
func TestLoad_RetiredCredentialRefNotAdopted(t *testing.T) {
	hermeticConfig(t)
	writeConfig(t, "credential_ref: slack-chat-api/default\nprofiles:\n  work:\n    credential_profile: default\n")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ProfileNames(); len(got) != 1 || got[0] != "work" {
		t.Fatalf("profiles = %v, want [work]", got)
	}

}

func TestSave_AtomicNoStaleTmp(t *testing.T) {
	hermeticConfig(t)
	cfg := &Config{Profiles: Profiles{"test": {Workspace: "T_X"}}}
	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	final, _ := Path()
	info, err := os.Stat(final)
	if err != nil {
		t.Fatalf("stat final: %v", err)
	}
	if info.Mode().Perm() != FilePerm {
		t.Errorf("file mode = %v, want %v", info.Mode().Perm(), FilePerm)
	}
	dir, _ := Dir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("stale temp file left in %s: %s", dir, e.Name())
		}
	}
}

func TestSave_RoundTrip(t *testing.T) {
	hermeticConfig(t)
	in := &Config{Profiles: Profiles{"rt": {Workspace: "T_Y"}}, Keyring: KeyringConfig{Backend: "file"}}
	in.Profiles["moved"] = Profile{Record: profile.Record{CredentialProfile: "old"}}
	if err := in.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	out, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("round-trip mismatch: in=%+v out=%+v", in, out)
	}
}

// RemoveIfSegment reconciles `profiles remove` with a writer that changed
// the profiles between its unlocked load and its locked edit, each case
// driven through Edit as the command runs it.
func TestRemoveIfSegment(t *testing.T) {
	setup := func(t *testing.T, between func(*Config) error) error {
		t.Helper()
		hermeticConfig(t)
		if err := Edit(func(c *Config) error {
			if err := c.Profiles.Add("work"); err != nil {
				return err
			}
			return c.Profiles.Add("home")
		}); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadForRuntime()
		if err != nil {
			t.Fatal(err)
		}
		seg, err := loaded.Profiles.Segment("work", Bin)
		if err != nil {
			t.Fatal(err)
		}
		if between != nil {
			if err := Edit(between); err != nil {
				t.Fatal(err)
			}
		}
		return Edit(func(c *Config) error { return c.RemoveIfSegment("work", seg) })
	}
	names := func(t *testing.T) []string {
		t.Helper()
		cfg, err := LoadForRuntime()
		if err != nil {
			t.Fatal(err)
		}
		return cfg.ProfileNames()
	}

	t.Run("normal", func(t *testing.T) {
		if err := setup(t, nil); err != nil {
			t.Fatal(err)
		}
		if got := names(t); !reflect.DeepEqual(got, []string{"home"}) {
			t.Fatalf("profiles = %v", got)
		}
	})
	t.Run("removed meanwhile", func(t *testing.T) {
		err := setup(t, func(c *Config) error { _, err := c.Profiles.Remove("work", Bin); return err })
		if err != nil {
			t.Fatalf("a profile already removed: %v", err)
		}
		if got := names(t); !reflect.DeepEqual(got, []string{"home"}) {
			t.Fatalf("profiles = %v", got)
		}
	})
	t.Run("renamed meanwhile", func(t *testing.T) {
		err := setup(t, func(c *Config) error { return c.Profiles.Rename("work", "office", Bin) })
		if err == nil || !strings.Contains(err.Error(), "changed while it was being removed") {
			t.Fatalf("err = %v", err)
		}
		if got := names(t); !reflect.DeepEqual(got, []string{"home", "office"}) {
			t.Fatalf("the renamed profile was dropped: %v", got)
		}
	})
	t.Run("segment changed", func(t *testing.T) {
		// work's entry now keeps its credentials under another segment
		// (renamed away, and a new work recorded under "elsewhere").
		err := setup(t, func(c *Config) error {
			if err := c.Profiles.Rename("work", "office", Bin); err != nil {
				return err
			}
			p := c.Profiles["office"]
			p.CredentialProfile = ""
			c.Profiles["office"] = p
			w := Profile{}
			w.CredentialProfile = "elsewhere"
			c.Profiles["work"] = w
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "changed while it was being removed") {
			t.Fatalf("err = %v", err)
		}
		if got := names(t); !reflect.DeepEqual(got, []string{"home", "office", "work"}) {
			t.Fatalf("a profile was dropped: %v", got)
		}
	})
}
