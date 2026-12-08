//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// run replaces this process with the binary, so signals, stdio and the
// exit status are the binary's own.
func run(bin string, args []string) int {
	err := syscall.Exec(bin, append([]string{bin}, args...), os.Environ())
	fmt.Fprintf(os.Stderr, "mobium: could not run %s: %v\n", bin, err)
	return 1
}
