package device

import (
	"slices"
	"testing"
)

// Every boot has no host audio, headed or not: the host's output breaks up
// what a capture hears (CHALLENGES 390).
func TestEmulatorArgsAlwaysNoAudio(t *testing.T) {
	for _, window := range []bool{false, true} {
		args := emulatorArgs("mobium-test", window)
		if !slices.Contains(args, "-no-audio") {
			t.Errorf("window=%v: %v has no -no-audio", window, args)
		}
		if slices.Contains(args, "-no-window") == window {
			t.Errorf("window=%v: %v", window, args)
		}
		if !slices.Contains(args, "-no-snapshot-load") {
			t.Errorf("window=%v: %v does not cold-boot", window, args)
		}
	}
}
