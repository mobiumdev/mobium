package device

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// consoleHome gives the test a home folder, with the console's token file
// empty when asked.
func consoleHome(t *testing.T, emptyToken bool) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir's source on Windows
	if emptyToken {
		if err := os.WriteFile(filepath.Join(home, ".emulator_console_auth_token"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A console that answered nothing leaves the outcome unknown, and with the
// token file present but empty the error names it and how to recover.
func TestConsoleSilentNamesAnEmptyToken(t *testing.T) {
	args := []string{"sensor", "get", "acceleration"}
	consoleHome(t, false)
	err := consoleSilent(mobiumerr.DeviceNotReady, args)
	if mobiumerr.CodeOf(err) != mobiumerr.DeviceNotReady || strings.Contains(err.Error(), "auth_token") {
		t.Errorf("no token file: %v", err)
	}
	consoleHome(t, true)
	err = consoleSilent(mobiumerr.NotConfirmed, args)
	if !strings.Contains(err.Error(), ".emulator_console_auth_token is empty") ||
		!strings.Contains(err.Error(), "whether it ran is not known") || !errors.Is(err, ErrConsoleSilent) {
		t.Errorf("empty token file: %v", err)
	}
}

// Another unconfirmed action is not a silent console.
func TestConsoleSilentIsNoOtherError(t *testing.T) {
	if errors.Is(mobiumerr.New(mobiumerr.NotConfirmed, "something else"), ErrConsoleSilent) {
		t.Error("every not_confirmed error counts as a silent console")
	}
}

// silentCommand expects the error of a command nothing vouched for, which must
// not invite sending it again.
func silentCommand(t *testing.T, err error) {
	t.Helper()
	var e *mobiumerr.Error
	if !errors.As(err, &e) || !errors.Is(err, ErrConsoleSilent) || e.Code != mobiumerr.NotConfirmed || e.Retryable {
		t.Errorf("got %v, want a silent console, not confirmed and not retryable", err)
	}
}

// CHALLENGES 570.
func TestATextIsLookedForWhenTheConsoleIsSilent(t *testing.T) {
	skipWithoutShell(t)
	was := smsArrives
	smsArrives = 300 * time.Millisecond
	t.Cleanup(func() { smsArrives = was })
	inbox := `case "$*" in
*"content query"*) echo "Row: 0 body=hello"; cat "$D/new" 2>/dev/null; exit 0 ;;
*"emu sms send"*) `
	send := func(script string) error {
		return fakeADB(t, "emulator-5554", inbox+script+" ;;\nesac").SendSMS(context.Background(), "5551234", "hello")
	}
	consoleHome(t, true)
	if err := send(`echo "Row: 1 body=hello" > "$D/new"`); err != nil {
		t.Errorf("arrived: %v", err)
	}
	silentCommand(t, send(`:`)) // the older "hello" is not this one
	if err := send(`echo "KO: no modem"`); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("refused: %v", err)
	}
	consoleHome(t, false)
	if err := send(`echo OK`); err != nil {
		t.Errorf("answered: %v", err)
	}
	silentCommand(t, send(`:`))
}

func TestACallIsReadFromAndroidWhenTheConsoleIsSilent(t *testing.T) {
	skipWithoutShell(t)
	consoleHome(t, true)
	ring := func(state, script string) error {
		return fakeADB(t, "emulator-5554", `case "$*" in
*telephony.registry*) echo "  mCallState=$(cat "$D/state" 2>/dev/null || echo `+state+`)" ;;
*"emu gsm call"*) `+script+` ;;
esac`).Call(context.Background(), "ring", "5551234")
	}
	if err := ring("0", `echo 1 > "$D/state"`); err != nil {
		t.Errorf("rang: %v", err)
	}
	silentCommand(t, ring("1", `:`)) // ringing already
	if err := ring("0", `echo "KO: no"`); mobiumerr.CodeOf(err) != mobiumerr.Unsupported {
		t.Errorf("refused: %v", err)
	}
	if !testing.Short() {
		silentCommand(t, ring("0", `:`))
	}
}

func TestAFingerIsLiftedWhenTheConsoleIsSilent(t *testing.T) {
	skipWithoutShell(t)
	consoleHome(t, true)
	a := fakeADB(t, "emulator-5554", `echo "$*" >> "$D/said"`)
	silentCommand(t, a.FingerTouch(context.Background(), 1))
	said, _ := os.ReadFile(filepath.Join(filepath.Dir(a.Path), "said"))
	if !strings.Contains(string(said), "finger touch 1") || !strings.Contains(string(said), "finger remove 1") {
		t.Errorf("the console was told: %s", said)
	}
}
