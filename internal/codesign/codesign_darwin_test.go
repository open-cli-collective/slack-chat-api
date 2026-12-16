//go:build darwin && cgo && arm64

package codesign

import "testing"

// The test binary, which the linker signs ad hoc on Apple silicon. It reads
// the binary's own signature, no keychain item.
func TestTheTestBinaryIsSignedAdHoc(t *testing.T) {
	s := RunningBinary()
	if s == nil {
		t.Fatal("macOS describes a running binary")
	}
	if s.Kind != AdHoc || s.Identity != "" || s.Identifier == "" || len(s.CDHash) != 40 {
		t.Fatalf("%+v", s)
	}
}
