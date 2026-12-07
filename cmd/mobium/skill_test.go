package main

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"testing"
)

// The agent skill is read by agents that run what it names. It fell behind
// the CLI once without anything noticing, so every command and flag it
// names is checked against the generated flag surface.

var (
	skillCommand = regexp.MustCompile(`\bmobium ([a-z][a-z-]*)`)
	skillFlag    = regexp.MustCompile(`(?:^|[^\w-])(--[a-z][a-z-]*)`)
)

// globalFlags are the root's persistent flags, which flags.json leaves out.
var globalFlags = []string{"--device", "--driver", "--json", "--verbose", "--remote", "--help", "--version"}

func cliSurface(t *testing.T) (map[string]bool, map[string]bool) {
	t.Helper()
	data, err := os.ReadFile("../../docs/api/flags.json")
	if err != nil {
		t.Fatal(err)
	}
	var surface struct {
		Commands []struct {
			Command string   `json:"command"`
			Flags   []string `json:"flags"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(data, &surface); err != nil {
		t.Fatal(err)
	}
	commands, flags := map[string]bool{}, map[string]bool{}
	for _, c := range surface.Commands {
		commands[c.Command] = true
		for _, f := range c.Flags {
			flags[f] = true
		}
	}
	for _, f := range globalFlags {
		flags[f] = true
	}
	if len(commands) < 50 {
		t.Fatalf("flags.json lists only %d commands; its shape has changed", len(commands))
	}
	return commands, flags
}

func skillUnknowns(text string, commands, flags map[string]bool) []string {
	seen := map[string]bool{}
	for _, m := range skillCommand.FindAllStringSubmatch(text, -1) {
		if !commands[m[1]] {
			seen["mobium "+m[1]] = true
		}
	}
	for _, m := range skillFlag.FindAllStringSubmatch(text, -1) {
		if !flags[m[1]] {
			seen[m[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestSkillNamesOnlyRealCommandsAndFlags(t *testing.T) {
	commands, flags := cliSurface(t)
	data, err := os.ReadFile("../../skills/mobile-check/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(skillCommand.FindAllString(string(data), -1)); n < 100 {
		t.Fatalf("found only %d commands in the skill; the pattern no longer finds them", n)
	}
	if bad := skillUnknowns(string(data), commands, flags); len(bad) > 0 {
		t.Errorf("skills/mobile-check/SKILL.md names what the CLI does not have: %v", bad)
	}
}

func TestSkillCheckCatchesAnUnknownCommandAndFlag(t *testing.T) {
	commands, flags := cliSurface(t)
	got := skillUnknowns("run `mobium teleport --far` then `mobium map --json`", commands, flags)
	want := []string{"--far", "mobium teleport"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %v, want %v", got, want)
	}
}
