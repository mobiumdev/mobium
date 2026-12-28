package mobiumdriver

import (
	"context"
	"errors"
	"math"
	"runtime"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// macSystem is what the macOS driver needs from the platform. The darwin build
// talks to Accessibility and Quartz; every other build refuses.
type macSystem interface {
	Trusted() bool
	// Locked is whether the lock screen is up.
	Locked() bool
	// Front is the app with keyboard focus, or ErrNoWindow.
	Front() (pid int32, bundle string, err error)
	Tree(pid int32) (*uitree.AXElement, error)
	// ElementAt is the process and role of what a click at a point would reach.
	ElementAt(x, y float64) (pid int32, role string, err error)
	// Click presses the left button count times, as one gesture.
	Click(x, y float64, count int) error
	RightClick(x, y float64) error
	// Move takes the pointer to a point and leaves it there.
	Move(x, y float64) error
	// Drag presses at the first point, holds, travels to the second over
	// move, holds and releases.
	Drag(x1, y1, x2, y2 float64, hold, move time.Duration) error
	// Wheel scrolls at a point by dx, dy points, in steps over d.
	Wheel(x, y, dx, dy float64, d time.Duration) error
	// Press holds the left button at a point for d.
	Press(x, y float64, d time.Duration) error
	// Key sends one key with modifiers; text sends characters to the focus.
	Key(code uint16, flags uint64) error
	Text(s string) error
	Focus(pid int32, t axTarget) error
	Value(pid int32, t axTarget) (string, error)
	// Caret is where the insertion point is, which a password field still
	// reports while it hides its value: after typing, the text's length.
	Caret(pid int32, t axTarget) (int, error)
	// Displays are the active displays, the main one first.
	Displays() []macDisplay
	// Window is the frame of an app's front window, in points.
	Window(pid int32) (macRect, bool)
	// Screenshot is the app's front window and its top-left corner, in points.
	Screenshot(pid int32) (png []byte, x, y float64, err error)
	Open(args ...string) error
	Quit(bundle string) error
}

// axTarget finds a mapped element again in the live tree: its role, its
// identifier if it has one, and the center of its frame in points. A path
// does not survive a window coming or going, and the AutoFill popup does
// whenever a password field gains or loses focus.
type axTarget struct {
	Role, ID string
	X, Y     float64
}

// macRect is a frame in points, as macOS counts them: from the main
// display's top-left corner, so a display left of it or above is negative.
type macRect struct{ X, Y, W, H float64 }

// macDisplay is a display's frame and its pixels per point.
type macDisplay struct {
	macRect
	Scale float64
}

// macSpace is how Mobium's pixels are counted for one front window: at the
// scale of the display that window is on, which is its picture's, from the
// top-left corner of all the displays together (CHALLENGES 542).
type macSpace struct {
	scale, x, y float64
	screen      uitree.Rect
	// displays are what screen encloses, when there is more than one; front
	// is the part of the window on its display.
	displays []uitree.Rect
	front    uitree.Rect
}

func newMacSpace(displays []macDisplay, win macRect) macSpace {
	if len(displays) == 0 {
		return macSpace{scale: 1}
	}
	on, most := displays[0], 0.0
	all := displays[0].macRect
	for _, d := range displays {
		w := min(win.X+win.W, d.X+d.W) - max(win.X, d.X)
		h := min(win.Y+win.H, d.Y+d.H) - max(win.Y, d.Y)
		if w > 0 && h > 0 && w*h > most {
			on, most = d, w*h
		}
		right, bottom := max(all.X+all.W, d.X+d.W), max(all.Y+all.H, d.Y+d.H)
		all.X, all.Y = min(all.X, d.X), min(all.Y, d.Y)
		all.W, all.H = right-all.X, bottom-all.Y
	}
	s := macSpace{scale: on.Scale, x: all.X, y: all.Y}
	s.screen = s.pixels(all)
	if most > 0 {
		w, d := s.pixels(win), s.pixels(on.macRect)
		s.front = uitree.Rect{X1: max(w.X1, d.X1), Y1: max(w.Y1, d.Y1), X2: min(w.X2, d.X2), Y2: min(w.Y2, d.Y2)}
	}
	if len(displays) > 1 {
		for _, d := range displays {
			s.displays = append(s.displays, s.pixels(d.macRect))
		}
	}
	return s
}

// pixels is a frame in points as Mobium counts it.
func (s macSpace) pixels(r macRect) uitree.Rect {
	return uitree.Rect{X1: int((r.X - s.x) * s.scale), Y1: int((r.Y - s.y) * s.scale),
		X2: int((r.X + r.W - s.x) * s.scale), Y2: int((r.Y + r.H - s.y) * s.scale)}
}

// points is where a point in Mobium's pixels is to macOS.
func (s macSpace) points(x, y int) (float64, float64) {
	return float64(x)/s.scale + s.x, float64(y)/s.scale + s.y
}

// shift moves a tree's frames to count from the space's corner.
func (s macSpace) shift(e *uitree.AXElement) {
	if e == nil {
		return
	}
	if len(e.Frame) == 4 {
		e.Frame[0] -= s.x
		e.Frame[1] -= s.y
	}
	for _, c := range e.Children {
		s.shift(c)
	}
}

// Mac drives the apps of the Mac it runs on, through Accessibility.
type Mac struct {
	sys macSystem
}

// NewMac returns the macOS driver.
func NewMac() *Mac { return &Mac{sys: newMacSystem()} }

// Name identifies the backend.
func (m *Mac) Name() string { return "macos" }

// Start refuses a process without the Accessibility grant.
func (m *Mac) Start(_ context.Context, _ func(string)) error {
	if !m.sys.Trusted() {
		return mobiumerr.New(mobiumerr.NotPermitted, "this process has no Accessibility permission, so it "+
			"cannot read or drive other apps").
			WithRemedy("System Settings > Privacy & Security > Accessibility: allow the app that runs mobium " +
				"(the terminal, or sshd-keygen-wrapper over SSH), then start mobium again")
	}
	return nil
}

// Close holds nothing.
func (m *Mac) Close() error { return nil }

// Healthy asks for the front app.
func (m *Mac) Healthy(context.Context) bool {
	_, _, err := m.sys.Front()
	return err == nil
}

// PointScale is the pixels per point of the display the front window is on.
func (m *Mac) PointScale() float64 {
	pid, _, err := m.sys.Front()
	if err != nil {
		return newMacSpace(m.sys.Displays(), macRect{}).scale
	}
	return m.space(pid).scale
}

// space is read for every call: a window moves between displays, and a
// display comes and goes while a daemon runs (CHALLENGES 543).
func (m *Mac) space(pid int32) macSpace {
	win, _ := m.sys.Window(pid)
	return newMacSpace(m.sys.Displays(), win)
}

// ErrNoWindow means the desktop was read, and no app has a window on it: what
// is not there is not on screen. A screen that could not be read is another
// error, since nothing is known of it.
var ErrNoWindow = mobiumerr.New(mobiumerr.DeviceNotReady, "no app has a window on screen")

// Snapshot reads the app in front, and refuses on a locked Mac: an app behind
// the lock screen keeps its window and reads as empty (CHALLENGES 549).
func (m *Mac) Snapshot(context.Context) (*uitree.Tree, error) {
	if m.sys.Locked() {
		return nil, errMacLocked()
	}
	tree, err := m.read()
	// Asked again, since the Mac can lock during the read.
	if m.sys.Locked() {
		return nil, errMacLocked()
	}
	return tree, err
}

func errMacLocked() error {
	return mobiumerr.New(mobiumerr.DeviceNotReady, "the screen could not be read because this Mac is locked").
		WithRemedy("unlock it by hand")
}

func (m *Mac) read() (*uitree.Tree, error) {
	pid, bundle, err := m.sys.Front()
	if err != nil {
		return nil, err
	}
	root, err := m.sys.Tree(pid)
	if err != nil {
		return nil, err
	}
	s := m.space(pid)
	s.shift(root)
	tree := uitree.ParseMac(root, bundle, s.scale, s.screen, s.displays...)
	tree.FrontWindow = s.front
	return tree, nil
}

// Screenshot captures the front app's front window, never the whole desktop.
func (m *Mac) Screenshot(ctx context.Context) ([]byte, error) {
	png, _, _, err := m.WindowShot(ctx)
	return png, err
}

// WindowShot is Screenshot and where on the screen its top-left corner is, in
// pixels, which every other coordinate counts from the screen's.
func (m *Mac) WindowShot(context.Context) (png []byte, x, y int, err error) {
	pid, _, err := m.sys.Front()
	if err != nil {
		return nil, 0, 0, err
	}
	png, px, py, err := m.sys.Screenshot(pid)
	s := m.space(pid)
	return png, int(math.Round((px - s.x) * s.scale)), int(math.Round((py - s.y) * s.scale)), err
}

// Tap clicks at a point in pixels. A click reaches the window on top, so it
// is refused when another app's window is there.
func (m *Mac) Tap(_ context.Context, x, y int) error {
	px, py, err := m.reach(x, y)
	if err != nil {
		return err
	}
	return m.sys.Click(px, py, 1)
}

// DoubleTap is a double click: the second press says it is the second, which
// is what an app reads, and not how soon it came.
func (m *Mac) DoubleTap(_ context.Context, x, y int) error {
	px, py, err := m.reach(x, y)
	if err != nil {
		return err
	}
	return m.sys.Click(px, py, 2)
}

// Hover rests the pointer on a point. What it brings up stays until the
// pointer moves again.
func (m *Mac) Hover(_ context.Context, x, y int) error {
	px, py, err := m.reach(x, y)
	if err != nil {
		return err
	}
	return m.sys.Move(px, py)
}

// Drag carries what is at the first point to the second. Both ends must be
// the front app's: a drop on another app's window is that app's to take.
func (m *Mac) Drag(_ context.Context, x1, y1, x2, y2 int, hold, move time.Duration) error {
	ax, ay, err := m.reach(x1, y1)
	if err != nil {
		return err
	}
	bx, by, err := m.reach(x2, y2)
	if err != nil {
		return err
	}
	return m.sys.Drag(ax, ay, bx, by, hold, move)
}

// RightTap is a secondary click, which opens a context menu.
func (m *Mac) RightTap(_ context.Context, x, y int) error {
	px, py, err := m.reach(x, y)
	if err != nil {
		return err
	}
	return m.sys.RightClick(px, py)
}

// reach converts a point to points and refuses it when a click there would
// reach another app's window.
func (m *Mac) reach(x, y int) (float64, float64, error) {
	front, bundle, err := m.sys.Front()
	if err != nil {
		return 0, 0, err
	}
	px, py := m.space(front).points(x, y)
	pid, role, err := m.sys.ElementAt(px, py)
	if err != nil {
		return 0, 0, err
	}
	if pid != front {
		return 0, 0, mobiumerr.New(mobiumerr.ElementNotReachable, "a click at (%d, %d) would reach another app's %s, "+
			"not %s", x, y, role, bundle).
			WithRemedy("app_launch the app to bring its window to the front, then try again").
			WithDetail("role", role)
	}
	return px, py, nil
}

const (
	keyA         = 0x00
	keyDelete    = 0x33
	flagCommand  = 0x100000
	readBackWait = 2 * time.Second
)

// SetText replaces a field's text with real keystrokes: focus, select all,
// type. The text is read back; a password, whose value macOS hides, by its
// caret.
func (m *Mac) SetText(ctx context.Context, n *uitree.Node, text string) error {
	pid, t, err := m.target(n)
	if err != nil {
		return err
	}
	if err := m.sys.Focus(pid, t); err != nil {
		return err
	}
	if err := m.sys.Key(keyA, flagCommand); err != nil {
		return err
	}
	if err := m.sys.Text(text); err != nil {
		return err
	}
	if n.Password {
		return m.caretBack(ctx, pid, t, len([]rune(text)))
	}
	return m.readBack(ctx, pid, t, text)
}

// caretBack confirms a password by where its caret is after typing, the one
// thing macOS tells about it: AXValue is empty and AXNumberOfCharacters is
// absent on a SwiftUI SecureField.
func (m *Mac) caretBack(ctx context.Context, pid int32, t axTarget, want int) error {
	deadline := time.Now().Add(readBackWait)
	got := -1
	for {
		n, err := m.sys.Caret(pid, t)
		if err != nil {
			return err
		}
		if got = n; got == want {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got < 0 {
		return mobiumerr.New(mobiumerr.NotConfirmed, "the password field reports no caret, so typing %d "+
			"characters cannot be confirmed", want)
	}
	return mobiumerr.New(mobiumerr.NotConfirmed, "the password field's caret is at %d after typing %d characters",
		got, want)
}

// Clear empties a field: focus, select all, delete.
func (m *Mac) Clear(ctx context.Context, n *uitree.Node) error {
	pid, t, err := m.target(n)
	if err != nil {
		return err
	}
	if err := m.sys.Focus(pid, t); err != nil {
		return err
	}
	if err := m.sys.Key(keyA, flagCommand); err != nil {
		return err
	}
	if err := m.sys.Key(keyDelete, 0); err != nil {
		return err
	}
	if n.Password {
		return m.caretBack(ctx, pid, t, 0)
	}
	return m.readBack(ctx, pid, t, "")
}

func (m *Mac) readBack(ctx context.Context, pid int32, t axTarget, want string) error {
	deadline := time.Now().Add(readBackWait)
	var got string
	for {
		v, err := m.sys.Value(pid, t)
		if err != nil {
			return err
		}
		if got = v; got == want {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return mobiumerr.New(mobiumerr.NotConfirmed, "the field holds %q after typing %q", got, want)
}

// target is the node's process and how to find it again.
func (m *Mac) target(n *uitree.Node) (int32, axTarget, error) {
	pid, bundle, err := m.sys.Front()
	if err != nil {
		return 0, axTarget{}, err
	}
	if n.Package != "" && n.Package != bundle {
		return 0, axTarget{}, mobiumerr.New(mobiumerr.ElementNotReachable, "%s is no longer the app in front (%s is)",
			n.Package, bundle).WithRemedy("app_launch " + n.Package)
	}
	x, y := m.space(pid).points(n.Bounds.Center())
	return pid, axTarget{Role: n.Class, ID: n.TestID, X: x, Y: y}, nil
}

// Launch opens an app by bundle id and waits for it to be in front.
func (m *Mac) Launch(ctx context.Context, appID string) error {
	if err := m.sys.Open("-b", appID); err != nil {
		return err
	}
	return m.waitFront(ctx, appID, true)
}

// Terminate quits an app and waits for it to leave the front.
func (m *Mac) Terminate(ctx context.Context, appID string) error {
	if err := m.sys.Quit(appID); err != nil {
		return err
	}
	return m.waitFront(ctx, appID, false)
}

func (m *Mac) waitFront(ctx context.Context, appID string, want bool) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, bundle, err := m.sys.Front()
		if err == nil && (bundle == appID) == want {
			return nil
		}
		// No window on screen: whatever was in front has left it.
		if !want && errors.Is(err, ErrNoWindow) {
			return nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			verb := "come to the front"
			if !want {
				verb = "quit"
			}
			return mobiumerr.New(mobiumerr.Timeout, "%s did not %s within 10s", appID, verb)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Install refuses: a Mac app is installed by copying its bundle, which
// mobium leaves to the caller.
func (m *Mac) Install(context.Context, string) error {
	return mobiumerr.New(mobiumerr.Unsupported, "the macOS driver does not install apps").
		WithRemedy("copy the .app into /Applications or ~/Applications, then app_launch its bundle id")
}

// OpenURL opens a URL with its default app.
func (m *Mac) OpenURL(_ context.Context, url string) error { return m.sys.Open(url) }

// MacState says how the device list shows this Mac: "ready" or "no
// accessibility". listed is false off macOS.
func MacState() (state string, listed bool) {
	if runtime.GOOS != "darwin" {
		return "", false
	}
	if !newMacSystem().Trusted() {
		return "no accessibility", true
	}
	return "ready", true
}

// AlertText has no platform alert to read: a Mac's dialogs are sheets and
// windows in the tree, which app_alert reads and presses by caption.
func (m *Mac) AlertText(context.Context) (string, error) { return "", ErrNoAlert }

// AnswerAlert refuses: AppKit marks no button as accept or dismiss that
// Mobium reads, and a position is not an answer (CHALLENGES 106).
func (m *Mac) AnswerAlert(context.Context, bool) error {
	return mobiumerr.New(mobiumerr.Unsupported, "a Mac dialog is answered by pressing one of its buttons").
		WithRemedy("app_alert with button and the button's caption")
}

// SendAlertText refuses: a Mac dialog's field is an ordinary field.
func (m *Mac) SendAlertText(context.Context, string) error {
	return mobiumerr.New(mobiumerr.Unsupported, "a Mac dialog's field is an ordinary text field").
		WithRemedy("app_type into the field, by its ref from app_map")
}

// wheelSign turns a finger's travel into a wheel delta that moves the content
// the same way, as a swipe on a phone does.
const wheelSign = 1

// Swipe scrolls with the wheel at the start point: a drag on a Mac selects,
// it does not scroll. Coordinates are pixels. The wheel turns what is under
// the pointer, so a start over another app's window is refused, as a tap is.
func (m *Mac) Swipe(_ context.Context, x1, y1, x2, y2 int, d time.Duration) error {
	px, py, err := m.reach(x1, y1)
	if err != nil {
		return err
	}
	s := m.PointScale()
	dx, dy := float64(x2-x1)/s, float64(y2-y1)/s
	return m.sys.Wheel(px, py, wheelSign*dx, wheelSign*dy, d)
}

// pointerMoved is the refusal of an action the pointer did not stay for:
// which one, and what came of it.
func pointerMoved(during string) error {
	return mobiumerr.New(mobiumerr.ElementNotReachable, "the pointer moved away during %s: "+
		"somebody is using this computer", during).
		WithRemedy("leave the mouse and keyboard alone while mobium drives an app here, then try again")
}

// LongPress holds the left button.
func (m *Mac) LongPress(_ context.Context, x, y int, d time.Duration) error {
	px, py, err := m.reach(x, y)
	if err != nil {
		return err
	}
	return m.sys.Press(px, py, d)
}

// PressKeys presses a key, with its modifiers held as keys of their own.
func (m *Mac) PressKeys(_ context.Context, k KeyCombo) error {
	code, flags, err := macKey(k)
	if err != nil {
		return err
	}
	return m.sys.Key(code, flags)
}
