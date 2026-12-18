package root

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func quietTestTree() (*cobra.Command, *bytes.Buffer) {
	parent := &cobra.Command{Use: "slck"}
	child := &cobra.Command{
		Use:  "get <id>",
		Args: cobra.ExactArgs(1),
		RunE: func(*cobra.Command, []string) error { return errors.New("slack API error: user_not_found") },
	}
	parent.AddCommand(child)
	quietRunErrors(parent)
	var out bytes.Buffer
	parent.SetOut(&out)
	parent.SetErr(&out)
	return parent, &out
}

func TestQuietRunErrors_RuntimeErrorPrintsNoUsage(t *testing.T) {
	cmd, out := quietTestTree()
	cmd.SetArgs([]string{"get", "U1"})

	if err := cmd.Execute(); err == nil || err.Error() != "slack API error: user_not_found" {
		t.Fatalf("err = %v, want the RunE error", err)
	}
	if out.Len() != 0 {
		t.Errorf("cobra printed %q; want nothing, so exitCode prints the error alone", out.String())
	}
}

func TestQuietRunErrors_ArgumentErrorPrintsUsage(t *testing.T) {
	cmd, out := quietTestTree()
	cmd.SetArgs([]string{"get"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("want an argument error")
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Errorf("output %q lacks the usage text", out.String())
	}
}

func TestQuietRunErrors_FlagErrorPrintsUsage(t *testing.T) {
	cmd, out := quietTestTree()
	cmd.SetArgs([]string{"get", "U1", "--bogus"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("want a flag error")
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Errorf("output %q lacks the usage text", out.String())
	}
}
