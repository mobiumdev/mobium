package mobiumdriver

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// winSystem is what the Windows driver needs from the platform. The windows
// build talks to UI Automation and Win32; every other build refuses. Points
// are screen pixels.
type winSystem interface {
	InVM() (bool, error)
	// Desktop says why this process cannot reach a signed-in user's desktop,
	// or returns nil.
	Desktop() error
	// Front is the process that owns the window with the keyboard, and its
	// program's file name.
	Front() (pid uint32, app string, err error)
	Windows(pid uint32) ([]*uitree.UIAElement, error)
	// WindowAt is the process a click at a point would reach.
	WindowAt(x, y int) (pid uint32, app string, err error)
	// MayDrive refuses a process whose input Windows would drop.
	MayDrive(pid uint32) error
	Click(x, y int) error
	RightClick(x, y int) error
	Press(x, y int, d time.Duration) error
	Wheel(x, y, dx, dy int, d time.Duration) error
	Key(code uint16, mods []uint16) error
	Text(s string) error
	Focus(pid uint32, t uiaTarget) error
	Focused(pid uint32, t uiaTarget) (bool, error)
	Value(pid uint32, t uiaTarget) (string, error)
	Scale() float64
	Screen() uitree.Rect
	Screenshot(pid uint32) ([]byte, error)
	Launch(app string) error
	Activate(app string) error
	Quit(app string) error
	Running(app string) bool
	OpenURL(url string) error
}

// uiaTarget finds a mapped element again in the live tree.
type uiaTarget struct {
	Type, ID string
	X, Y     int
}

// Windows drives the apps of the Windows computer it runs on, through UI
// Automation.
type Windows struct {
	sys winSystem
}

// NewWindows returns the Windows driver.
func NewWindows() *Windows { return &Windows{sys: newWinSystem()} }

// Name identifies the backend.
func (w *Windows) Name() string { return "windows" }

// Start refuses a computer that is not a virtual machine unless HostOptIn is
// set, and a process that no signed-in user's desktop can be reached from.
func (w *Windows) Start(context.Context, func(string)) error {
	vm, err := w.sys.InVM()
	if err != nil {
		return err
	}
	if !vm && os.Getenv(HostOptIn) != "1" {
		return mobiumerr.New(mobiumerr.NotPermitted, "this computer is not a virtual machine, and the Windows "+
			"driver moves its real pointer and keyboard").
			WithRemedy("run mobium inside a Windows virtual machine, or set " + HostOptIn + "=1 to drive this computer")
	}
	return w.sys.Desktop()
}

// Close holds nothing.
func (w *Windows) Close() error { return nil }

// Healthy asks whether the desktop can still be reached.
func (w *Windows) Healthy(context.Context) bool { return w.sys.Desktop() == nil }

// PointScale is the display's pixels per 1/96 inch.
func (w *Windows) PointScale() float64 { return w.sys.Scale() }

// Snapshot reads the app in front.
func (w *Windows) Snapshot(context.Context) (*uitree.Tree, error) {
	pid, app, err := w.sys.Front()
	if err != nil {
		return nil, err
	}
	windows, err := w.sys.Windows(pid)
	if err != nil {
		return nil, err
	}
	return uitree.ParseUIA(windows, app, w.sys.Screen()), nil
}

// Screenshot captures the front app's front window, never the whole desktop.
func (w *Windows) Screenshot(context.Context) ([]byte, error) {
	pid, _, err := w.sys.Front()
	if err != nil {
		return nil, err
	}
	return w.sys.Screenshot(pid)
}

// Tap clicks at a point. A click reaches the window on top, so it is refused
// when another app's window is there.
func (w *Windows) Tap(_ context.Context, x, y int) error {
	if err := w.reach(x, y); err != nil {
		return err
	}
	return w.sys.Click(x, y)
}

// RightTap is a secondary click, which opens a context menu.
func (w *Windows) RightTap(_ context.Context, x, y int) error {
	if err := w.reach(x, y); err != nil {
		return err
	}
	return w.sys.RightClick(x, y)
}

func (w *Windows) reach(x, y int) error {
	front, app, err := w.sys.Front()
	if err != nil {
		return err
	}
	pid, other, err := w.sys.WindowAt(x, y)
	if err != nil {
		return err
	}
	if pid != front {
		return mobiumerr.New(mobiumerr.ElementNotReachable, "a click at (%d, %d) would reach %s, not %s",
			x, y, other, app).
			WithRemedy("app_launch the app to bring its window to the front, then try again")
	}
	return w.sys.MayDrive(front)
}

const (
	vkControl = 0x11
	vkA       = 0x41
	vkDelete  = 0x2E
)

// SetText replaces a field's text with real keystrokes: focus, select all,
// type, and read it back.
func (w *Windows) SetText(ctx context.Context, n *uitree.Node, text string) error {
	return w.enter(ctx, n, text)
}

// Clear empties a field: focus, select all, delete.
func (w *Windows) Clear(ctx context.Context, n *uitree.Node) error {
	return w.enter(ctx, n, "")
}

func (w *Windows) enter(ctx context.Context, n *uitree.Node, text string) error {
	pid, t, err := w.target(n)
	if err != nil {
		return err
	}
	if err := w.sys.Focus(pid, t); err != nil {
		return err
	}
	if err := w.sys.Key(vkA, []uint16{vkControl}); err != nil {
		return err
	}
	if text == "" {
		err = w.sys.Key(vkDelete, nil)
	} else {
		err = w.sys.Text(text)
	}
	if err != nil {
		return err
	}
	if n.Password {
		// Windows gives neither a password's text nor its caret. What can be
		// said is that the field held the keyboard from first key to last.
		on, err := w.sys.Focused(pid, t)
		if err == nil && !on {
			err = mobiumerr.New(mobiumerr.NotConfirmed, "the password field lost the keyboard while it was typed into")
		}
		return err
	}
	return w.readBack(ctx, pid, t, text)
}

func (w *Windows) readBack(ctx context.Context, pid uint32, t uiaTarget, want string) error {
	deadline := time.Now().Add(readBackWait)
	for {
		got, err := w.sys.Value(pid, t)
		if err != nil {
			return err
		}
		if got == want {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return mobiumerr.New(mobiumerr.NotConfirmed, "the field holds %q after typing %q", got, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (w *Windows) target(n *uitree.Node) (uint32, uiaTarget, error) {
	pid, app, err := w.sys.Front()
	if err != nil {
		return 0, uiaTarget{}, err
	}
	if n.Package != "" && !strings.EqualFold(n.Package, app) {
		return 0, uiaTarget{}, mobiumerr.New(mobiumerr.ElementNotReachable, "%s is no longer the app in front (%s is)",
			n.Package, app).WithRemedy("app_launch " + n.Package)
	}
	x, y := n.Bounds.Center()
	return pid, uiaTarget{Type: strings.TrimPrefix(n.Class, "UIA"), ID: n.TestID, X: x, Y: y}, w.sys.MayDrive(pid)
}

// Launch opens an app, or brings a running one to the front. appID is its
// program's file name, "notepad.exe", or a path to it.
func (w *Windows) Launch(ctx context.Context, appID string) error {
	name := winAppName(appID)
	if !w.sys.Running(name) {
		if err := w.sys.Launch(appID); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, app, err := w.sys.Front(); err == nil && strings.EqualFold(app, name) {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return mobiumerr.New(mobiumerr.Timeout, "%s did not come to the front within 20s", name)
		}
		if w.sys.Running(name) {
			_ = w.sys.Activate(name)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// Terminate closes an app, and waits for it to be gone.
func (w *Windows) Terminate(ctx context.Context, appID string) error {
	name := winAppName(appID)
	if err := w.sys.Quit(name); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for w.sys.Running(name) {
		if time.Now().After(deadline) || ctx.Err() != nil {
			return mobiumerr.New(mobiumerr.Timeout, "%s did not quit within 10s", name)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// AppNamer is implemented by backends that launch an app by more than its id:
// on Windows, by a path to its program, whose file name is the id.
type AppNamer interface {
	AppName(appID string) string
}

// AppName is the id an app launched by appID reads as.
func (w *Windows) AppName(appID string) string { return winAppName(appID) }

// winAppName is the program's file name in a path to it, with ".exe".
func winAppName(appID string) string {
	if i := strings.LastIndexAny(appID, `\/`); i >= 0 {
		appID = appID[i+1:]
	}
	if !strings.HasSuffix(strings.ToLower(appID), ".exe") {
		appID += ".exe"
	}
	return appID
}

// Install refuses: Windows has no one way to install a program.
func (w *Windows) Install(context.Context, string) error {
	return mobiumerr.New(mobiumerr.Unsupported, "the Windows driver does not install apps").
		WithRemedy("install the program yourself, then app_launch it by its file name or path")
}

// OpenURL opens a URL with its default app.
func (w *Windows) OpenURL(_ context.Context, url string) error { return w.sys.OpenURL(url) }

// WindowsState says how the device list shows this computer: "ready",
// "refused" (not a virtual machine and no opt-in) or "no desktop". listed is
// false off Windows.
func WindowsState() (state string, listed bool) {
	sys := newWinSystem()
	vm, err := sys.InVM()
	if err != nil {
		return "", false
	}
	switch {
	case !vm && os.Getenv(HostOptIn) != "1":
		return "refused", true
	case sys.Desktop() != nil:
		return "no desktop", true
	}
	return "ready", true
}

// AlertText has no platform alert to read: a dialog is a window in the tree.
func (w *Windows) AlertText(context.Context) (string, error) { return "", ErrNoAlert }

// AnswerAlert refuses, as a Mac does: a button is pressed by its caption.
func (w *Windows) AnswerAlert(context.Context, bool) error {
	return mobiumerr.New(mobiumerr.Unsupported, "a Windows dialog is answered by pressing one of its buttons").
		WithRemedy("app_alert with button and the button's caption")
}

// SendAlertText refuses: a dialog's field is an ordinary field.
func (w *Windows) SendAlertText(context.Context, string) error {
	return mobiumerr.New(mobiumerr.Unsupported, "a Windows dialog's field is an ordinary text field").
		WithRemedy("app_type into the field, by its ref from app_map")
}

// Swipe turns the wheel at the start point: a drag selects, it does not
// scroll.
func (w *Windows) Swipe(_ context.Context, x1, y1, x2, y2 int, d time.Duration) error {
	if err := w.reach(x1, y1); err != nil {
		return err
	}
	return w.sys.Wheel(x1, y1, x2-x1, y2-y1, d)
}

// LongPress holds the left button.
func (w *Windows) LongPress(_ context.Context, x, y int, d time.Duration) error {
	if err := w.reach(x, y); err != nil {
		return err
	}
	return w.sys.Press(x, y, d)
}

// PressKeys presses a key with its modifiers held.
func (w *Windows) PressKeys(_ context.Context, k KeyCombo) error {
	code, mods, err := winKey(k)
	if err != nil {
		return err
	}
	pid, _, err := w.sys.Front()
	if err != nil {
		return err
	}
	if err := w.sys.MayDrive(pid); err != nil {
		return err
	}
	return w.sys.Key(code, mods)
}

// winKeyCodes are the virtual key codes of the named keys and of a US
// keyboard's punctuation. Letters and digits are their own codes.
var winKeyCodes = map[string]uint16{
	"escape": 0x1B, "return": 0x0D, "tab": 0x09, "space": 0x20, "delete": 0x08, "forward-delete": vkDelete,
	"up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27,
	"page-up": 0x21, "page-down": 0x22, "home": 0x24, "end": 0x23,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
	";": 0xBA, "=": 0xBB, ",": 0xBC, "-": 0xBD, ".": 0xBE, "/": 0xBF, "`": 0xC0,
	"[": 0xDB, "\\": 0xDC, "]": 0xDD, "'": 0xDE,
}

// winMods are the modifiers' key codes. "cmd" is the Windows key.
var winMods = map[string]uint16{"cmd": 0x5B, "shift": 0x10, "option": 0x12, "ctrl": vkControl}

func winKey(k KeyCombo) (uint16, []uint16, error) {
	var mods []uint16
	for _, m := range k.Mods {
		mods = append(mods, winMods[m])
	}
	key := k.Key
	if base, ok := macShifted[key]; ok {
		key = base
		mods = append(mods, winMods["shift"])
	}
	if len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= '0' && key[0] <= '9') {
		return uint16(strings.ToUpper(key)[0]), mods, nil
	}
	code, ok := winKeyCodes[key]
	if !ok {
		return 0, nil, mobiumerr.New(mobiumerr.InvalidArgument, "%q has no key on a US keyboard; type it with "+
			"app_type, or press a named key: %s", k.Key, KeyNames())
	}
	return code, mods, nil
}
