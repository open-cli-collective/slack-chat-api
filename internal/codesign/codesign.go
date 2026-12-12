// Package codesign describes the running binary's code signature as macOS
// sees it: what decides whether a keychain item's lists already let this
// build read it.
package codesign

import (
	"fmt"
	"strings"
)

// Kind is how a binary is signed.
type Kind string

const (
	// Certificate: signed by a certificate.
	Certificate Kind = "certificate"
	// AdHoc: signed ad hoc, as `go build` leaves it on Apple silicon: a new
	// identity every build.
	AdHoc Kind = "ad-hoc"
	// Unsigned: not signed at all.
	Unsigned Kind = "unsigned"
)

// Signing is the running binary's signature. Its JSON shape is the family
// CLIs' (`signing` in auth-key/v1).
type Signing struct {
	Kind Kind `json:"kind"`
	// Identity is the signing certificate's name.
	Identity string `json:"identity,omitempty"`
	// Identifier is the identifier in the signature, such as the binary's
	// name.
	Identifier string `json:"identifier,omitempty"`
	TeamID     string `json:"team_id,omitempty"`
	// CDHash is the hash of this exact build, which a keychain item's
	// partition list holds (`cdhash:`) for a binary with no team ID.
	CDHash string `json:"cdhash,omitempty"`
}

// String renders the signature on one line, as `Signed:` shows it.
func (s Signing) String() string {
	var b strings.Builder
	switch {
	case s.Identity != "":
		b.WriteString(s.Identity)
	case s.Kind == AdHoc:
		b.WriteString("ad hoc")
	case s.Kind == Unsigned:
		b.WriteString("unsigned")
	default:
		b.WriteString("a certificate")
	}
	var details []string
	for _, d := range []struct{ name, value string }{
		{"identifier", s.Identifier}, {"team", s.TeamID}, {"cdhash", s.CDHash},
	} {
		if d.value != "" {
			details = append(details, fmt.Sprintf("%s %s", d.name, d.value))
		}
	}
	if len(details) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(details, ", "))
	}
	return b.String()
}
