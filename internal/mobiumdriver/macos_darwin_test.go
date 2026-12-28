package mobiumdriver

import "testing"

// Quitting an app that is not running succeeds, as on the other platforms: a
// session that opens an app stops it first (CHALLENGES 547).
func TestMacQuitNotRunning(t *testing.T) {
	if err := newMacSystem().Quit("dev.mobium.not-running"); err != nil {
		t.Fatal(err)
	}
}
