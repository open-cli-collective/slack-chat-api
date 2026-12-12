package keychain

import (
	"runtime/debug"
	"testing"
)

// The cli-common version whose Keychain read the native ItemReader matches:
// an in-process SecItemCopyMatching through byteness/keyring.
const itemReaderMatchesCredstore = "v0.4.1"

// TestItemReaderMatchesCredstoresReadPath fails when cli-common changes, so
// `auth key` cannot silently answer for a read slck no longer makes. Later
// credstore versions read through /usr/bin/security
// (keychainStableReadBackend), whose grant differs from this binary's own.
// On a bump: read credstore's Keychain get path, make itemread_darwin.go read
// the same way (or delegate to a quiet read in credstore), then update the
// constant. See docs/development.md, "Keychain reads that never ask".
func TestItemReaderMatchesCredstoresReadPath(t *testing.T) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Skip("no build info")
	}
	for _, dep := range info.Deps {
		if dep.Path != "github.com/open-cli-collective/cli-common" {
			continue
		}
		version := dep.Version
		if dep.Replace != nil {
			version = dep.Replace.Version
		}
		if version != itemReaderMatchesCredstore {
			t.Fatalf("cli-common is %s; ItemReader was checked against credstore %s's Keychain read. "+
				"Check that itemread_darwin.go still reads as credstore does, then update itemReaderMatchesCredstore.",
				version, itemReaderMatchesCredstore)
		}
		return
	}
	t.Fatal("cli-common is not a dependency of this test binary")
}
