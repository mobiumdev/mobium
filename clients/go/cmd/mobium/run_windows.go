package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
)

// run starts the binary as a child with this process's stdio and returns
// its exit status. Windows has no exec; the console sends Ctrl-C to both,
// so this process ignores it and waits for the child.
func run(bin string, args []string) int {
	signal.Ignore(os.Interrupt)
	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "mobium: could not run %s: %v\n", bin, err)
		return 1
	}
	return 0
}
