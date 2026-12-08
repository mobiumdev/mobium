// Command mobium is the mobium command for a Go install:
//
//	go install github.com/mobiumdev/mobium/clients/go/cmd/mobium@latest
//
// It runs the binary of the release matching the version it was installed
// at, with the same arguments, stdio and exit status, downloading it on
// first use (mobium.ReleaseBinary). `mobium mcp` is the MCP server,
// `mobium skill install` the agent skill, and the rest the CLI.
//
// It never walks PATH: `go install` puts this program on PATH as mobium,
// so a lookup there could find itself. MOBIUM_BIN_PATH still wins, as in
// the client.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	mobium "github.com/mobiumdev/mobium/clients/go"
)

func main() {
	bin := os.Getenv("MOBIUM_BIN_PATH")
	if bin == "" {
		var err error
		if bin, err = mobium.ReleaseBinary(context.Background()); err != nil {
			fmt.Fprintf(os.Stderr, "mobium: %v\n", err)
			os.Exit(1)
		}
	} else if same(bin) {
		fmt.Fprintf(os.Stderr, "mobium: MOBIUM_BIN_PATH names this launcher, %s: set it to the mobium binary\n", bin)
		os.Exit(1)
	}
	os.Exit(run(bin, os.Args[1:]))
}

func same(path string) bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, err1 := os.Stat(path)
	b, err2 := os.Stat(self)
	if err1 != nil || err2 != nil {
		return false
	}
	return os.SameFile(a, b) || filepath.Clean(path) == filepath.Clean(self)
}
