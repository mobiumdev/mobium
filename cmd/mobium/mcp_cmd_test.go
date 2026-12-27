package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/mobiumdev/mobium/internal/agent"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// mcpTools runs `mobium mcp` with args and returns the tools it lists.
func mcpTools(t *testing.T, args ...string) ([]string, error) {
	t.Helper()
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.WriteFile(in, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	stdout, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	wasIn, wasOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = stdin, stdout
	defer func() { os.Stdin, os.Stdout = wasIn, wasOut }()

	cmd := newMCPCmd()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	if err := cmd.Execute(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var resp struct{ Result agent.ToolsListResult }
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	var names []string
	for _, tl := range resp.Result.Tools {
		names = append(names, tl.Name)
	}
	return names, nil
}

func TestMCPOffersOnlyTheToolsItIsGiven(t *testing.T) {
	t.Setenv(agent.PolicyEnvReadOnly, "")
	if got, err := mcpTools(t, "--tools", "app_map,app_tap"); err != nil || len(got) != 2 {
		t.Errorf("offered %v, %v", got, err)
	}
	for _, bad := range [][]string{{"--tools", ""}, {"--tools", "app_tpa"}, {"--read-only", "--tools", "app_tap"}} {
		if got, err := mcpTools(t, bad...); mobiumerr.CodeOf(err) != mobiumerr.InvalidArgument {
			t.Errorf("%q: %v, %v", bad, got, err)
		}
	}
}
