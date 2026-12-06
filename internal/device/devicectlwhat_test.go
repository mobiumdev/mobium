package device

import (
	"strings"
	"testing"
)

// An error names the call and not the phone (CHALLENGES 474).
func TestADevicectlErrorLeavesOutTheUDID(t *testing.T) {
	udid := "00008120-0001234567890ABC"
	got := devicectlWhat([]string{"device", "process", "launch", "--device", udid, "dev.mobium.mobiumapp"})
	if strings.Contains(got, udid) {
		t.Errorf("the UDID is in %q", got)
	}
	if want := "devicectl device process launch --device <the iPhone> dev.mobium.mobiumapp"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
