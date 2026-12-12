package keychain

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The cli-common version whose Keychain read the ItemReader was checked
// against: credstore reads a secret through /usr/bin/security
// (keychainStableReadBackend), so the quiet read asks the item's access
// control whether /usr/bin/security may read it, and every read of the
// secret goes through credstore itself.
const itemReaderMatchesCredstore = "v0.7.1"

var (
	requireCLICommon = regexp.MustCompile(`(?m)^\s*(?:require\s+)?github\.com/open-cli-collective/cli-common (\S+)\s*$`)
	replaceCLICommon = regexp.MustCompile(`(?m)^\s*(?:replace\s+)?github\.com/open-cli-collective/cli-common(?: \S+)? =>`)
)

// TestItemReaderMatchesCredstoresReadPath fails when cli-common changes, so
// `auth key` cannot silently answer for a read slck no longer makes. On a
// bump: read credstore's Keychain get path; if it no longer runs
// /usr/bin/security, change what itemread_darwin.go checks (or delegate to a
// quiet read in credstore), then update the constant. See docs/development.md, "Keychain reads that never ask".
//
// It reads go.mod rather than the test binary's build info, which CI's test
// build leaves without dependencies.
func TestItemReaderMatchesCredstoresReadPath(t *testing.T) {
	mod, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatalf("reading go.mod: %v", err)
	}
	if err := checkCLICommonPin(mod); err != nil {
		t.Fatal(err)
	}
}

func checkCLICommonPin(mod []byte) error {
	m := requireCLICommon.FindSubmatch(mod)
	if m == nil {
		return fmt.Errorf("cli-common is not required in go.mod")
	}
	if version := string(m[1]); version != itemReaderMatchesCredstore {
		return fmt.Errorf("cli-common is %s; ItemReader was checked against credstore %s's Keychain read. "+
			"Check that itemread_darwin.go still reads as credstore does, then update itemReaderMatchesCredstore",
			version, itemReaderMatchesCredstore)
	}
	if replaceCLICommon.Match(mod) {
		return fmt.Errorf("cli-common is replaced in go.mod; check the replacement's Keychain read path")
	}
	return nil
}

// The guard itself: it passes the pinned version and fails a bump, a replace
// or a missing requirement.
func TestCLICommonPinGuardCatchesABump(t *testing.T) {
	pinned := "require (\n\tgithub.com/open-cli-collective/cli-common " + itemReaderMatchesCredstore + "\n)\n"
	if err := checkCLICommonPin([]byte(pinned)); err != nil {
		t.Fatalf("pinned: %v", err)
	}
	for name, mod := range map[string]string{
		"bump":    "require (\n\tgithub.com/open-cli-collective/cli-common v0.99.0\n)\n",
		"replace": pinned + "replace github.com/open-cli-collective/cli-common => ../cli-common\n",
		"missing": "require (\n\tgithub.com/spf13/cobra v1.8.0\n)\n",
	} {
		if checkCLICommonPin([]byte(mod)) == nil {
			t.Errorf("%s: the guard passed", name)
		}
	}
}
