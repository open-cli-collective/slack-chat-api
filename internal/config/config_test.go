package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/open-cli-collective/cli-common/profile"
	"github.com/open-cli-collective/cli-common/statedirtest"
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
			if strings.Contains(string(data), "credential_ref") || strings.HasPrefix(string(data), "workspace") {
				t.Fatalf("retired keys written back:\n%s", data)
			}
		})
	}
}

// A retired ref is not adopted over a profile that already holds its
// segment (a rename), nor when it names another keyring service.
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

	writeConfig(t, "credential_ref: other-service/work\n")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ProfileNames(); len(got) != 0 {
		t.Fatalf("profiles = %v, want none", got)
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
