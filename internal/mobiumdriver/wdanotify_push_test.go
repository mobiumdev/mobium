package mobiumdriver

import "testing"

// simctl push's refusal for an app never allowed to notify, as the iOS 27
// simulator printed it. CHALLENGES 439.
func TestPushNotAuthorized(t *testing.T) {
	for out, want := range map[string]bool{
		"exit status 211: An error was encountered processing the command (domain=UNErrorDomain, code=2003):\nSimulator device failed to complete the requested operation.\nUnderlying error (domain=UNErrorDomain, code=2003):\n\tRepository could not save notification. Source is not authorized.": true,
		"exit status 115: An error was encountered processing the command (domain=LSApplicationWorkspaceErrorDomain, code=115):":                                                                                                                                                                      false,
		"exit status 1: Invalid device: nonsense": false,
	} {
		if got := pushNotAuthorized(out); got != want {
			t.Errorf("%q: %v, want %v", out, got, want)
		}
	}
}
