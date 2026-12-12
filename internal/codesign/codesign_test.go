package codesign

import "testing"

func TestStringNamesTheSignerAndItsDetails(t *testing.T) {
	cases := []struct {
		s    Signing
		want string
	}{
		{Signing{Kind: Certificate, Identity: "Apple Development: x", Identifier: "slck", TeamID: "T", CDHash: "ab"},
			"Apple Development: x (identifier slck, team T, cdhash ab)"},
		{Signing{Kind: AdHoc, Identifier: "a.out", CDHash: "ab"}, "ad hoc (identifier a.out, cdhash ab)"},
		{Signing{Kind: Unsigned}, "unsigned"},
		{Signing{Kind: Certificate}, "a certificate"},
	}
	for _, c := range cases {
		if got := c.s.String(); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}
