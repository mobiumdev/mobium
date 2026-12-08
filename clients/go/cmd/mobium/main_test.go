//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func build(t *testing.T) string {
	t.Helper()
	launcher := filepath.Join(t.TempDir(), "mobium")
	if out, err := exec.Command("go", "build", "-o", launcher, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return launcher
}

// The launcher hands over its arguments, stdin, stdout, stderr and exit
// status unchanged.
func TestLauncherRunsTheBinaryAsItself(t *testing.T) {
	launcher := build(t)
	fake := filepath.Join(t.TempDir(), "fake-mobium")
	script := "#!/bin/sh\nprintf '%s|' \"$@\"\ncat\necho err >&2\nexit 3\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(launcher, "mcp", "--apps", "a b")
	cmd.Env = append(os.Environ(), "MOBIUM_BIN_PATH="+fake)
	cmd.Stdin = strings.NewReader("from stdin")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("exit: %v, want status 3", err)
	}
	if got := stdout.String(); got != "mcp|--apps|a b|from stdin" {
		t.Errorf("stdout %q", got)
	}
	if got := stderr.String(); got != "err\n" {
		t.Errorf("stderr %q", got)
	}
}

func TestLauncherRefusesToRunItself(t *testing.T) {
	launcher := build(t)
	cmd := exec.Command(launcher, "--version")
	cmd.Env = append(os.Environ(), "MOBIUM_BIN_PATH="+launcher)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "names this launcher") {
		t.Fatalf("got %v: %s", err, out)
	}
}

// Built from a checkout, the launcher has no release to match, and says
// what to do instead of downloading anything.
func TestLauncherFromACheckoutNamesTheWayOut(t *testing.T) {
	launcher := build(t)
	cmd := exec.Command(launcher, "--version")
	cmd.Env = append(os.Environ(), "MOBIUM_BIN_PATH=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "MOBIUM_BIN_PATH") {
		t.Fatalf("got %v: %s", err, out)
	}
}
