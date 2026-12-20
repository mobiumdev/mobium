package main

import (
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// A password that begins with a hyphen is taken for a flag, and the refusal
// does not repeat it.
func TestTextTakenForAFlagIsNotRepeated(t *testing.T) {
	for _, cmd := range []*cobra.Command{newTypeCmd(), newFillCmd()} {
		for _, text := range []string{"-Sup3rSecret", "--Sup3rSecret"} {
			cmd.SetArgs([]string{"@e1", text})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			if err := cmd.Execute(); err == nil || strings.Contains(err.Error(), "Sup3r") || !strings.Contains(err.Error(), "--") {
				t.Errorf("%s %s: %v", cmd.Name(), text, err)
			}
		}
	}
}
