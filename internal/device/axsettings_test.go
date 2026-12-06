package device

import (
	"errors"
	"testing"
)

// The messages are defaults' own, on an iOS 26.5 and an iOS 27.0 simulator,
// for a key never written (CHALLENGES 458).
func TestDefaultsKeyMissing(t *testing.T) {
	for msg, want := range map[string]bool{
		"exit status 1: 2026-12-05 20:45:05.469 defaults[3124:6592050] \nThe domain/default pair of (com.apple.Accessibility, EnhancedTextLegibilityEnabled) does not exist": true,
		"exit status 1: Error: Could not find key 'EnhancedTextLegibilityEnabled' in domain 'com.apple.Accessibility'.":                                                      true,
		"exit status 1: Error: Domain 'com.apple.Accessibility' not found.":                                                                                                  false,
		"exit status 165: Unable to boot device in current state: Shutdown":                                                                                                  false,
	} {
		if got := defaultsKeyMissing(errors.New(msg)); got != want {
			t.Errorf("%q: got %v, want %v", msg, got, want)
		}
	}
}
