package mobiumdriver

import (
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

type cgPoint struct{ X, Y float64 }
type cgSize struct{ W, H float64 }

// darwinMac binds Accessibility, Quartz and CoreFoundation with purego, so
// the binary keeps CGO_ENABLED=0.
type darwinMac struct {
	mu   sync.Mutex
	strs map[string]uintptr
	err  error

	cfStringCreateWithCString func(alloc uintptr, s string, enc uint32) uintptr
	cfStringGetLength         func(s uintptr) int64
	cfStringGetMaxSize        func(n int64, enc uint32) int64
	cfStringGetCString        func(s uintptr, buf *byte, size int64, enc uint32) bool
	cfGetTypeID               func(v uintptr) uint64
	cfStringGetTypeID         func() uint64
	cfArrayGetTypeID          func() uint64
	cfBooleanGetTypeID        func() uint64
	cfNumberGetTypeID         func() uint64
	cfArrayGetCount           func(a uintptr) int64
	cfArrayGetValueAtIndex    func(a uintptr, i int64) uintptr
	cfBooleanGetValue         func(b uintptr) bool
	cfNumberGetValue          func(n uintptr, typ int64, out unsafe.Pointer) bool
	cfDictionaryGetValue      func(d, key uintptr) uintptr
	cfRelease                 func(v uintptr)
	cfRetain                  func(v uintptr) uintptr
	cfBooleanTrue             uintptr

	axIsProcessTrusted               func() bool
	axUIElementCreateApplication     func(pid int32) uintptr
	axUIElementCreateSystemWide      func() uintptr
	axUIElementCopyAttributeValue    func(e, name uintptr, out *uintptr) int32
	axUIElementSetAttributeValue     func(e, name, value uintptr) int32
	axUIElementCopyElementAtPosition func(e uintptr, x, y float32, out *uintptr) int32
	axUIElementGetPid                func(e uintptr, pid *int32) int32
	axValueGetValue                  func(v uintptr, typ uint32, out unsafe.Pointer) bool

	cgGetActiveDisplayList          func(max uint32, ids, n *uint32) int32
	cgDisplayBounds                 func(id uint32) macRect
	cgDisplayCopyDisplayMode        func(id uint32) uintptr
	cgDisplayModeGetWidth           func(mode uintptr) uint64
	cgDisplayModeGetPixelWidth      func(mode uintptr) uint64
	cgDisplayModeRelease            func(mode uintptr)
	cgSessionCopyCurrentDictionary  func() uintptr
	cgWindowListCopyWindowInfo      func(opt, rel uint32) uintptr
	cgEventCreate                   func(src uintptr) uintptr
	cgEventGetLocation              func(ev uintptr) cgPoint
	cgEventCreateMouseEvent         func(src uintptr, typ uint32, p cgPoint, button uint32) uintptr
	cgEventCreateKeyboardEvent      func(src uintptr, key uint16, down bool) uintptr
	cgEventKeyboardSetUnicodeString func(ev uintptr, n uint64, s *uint16)
	cgEventSetIntegerValueField     func(ev uintptr, field uint32, v int64)
	cgEventSetFlags                 func(ev uintptr, flags uint64)
	cgEventPost                     func(tap uint32, ev uintptr)
	cgEventCreateScrollWheelEvent2  func(src uintptr, units uint32, count uint32, w1, w2, w3 int32) uintptr
	cgPreflightScreenCaptureAccess  func() bool
}

const (
	cfUTF8       = 0x08000100
	cfNumberF64  = 13
	cfNumberI32  = 3
	axValuePoint = 1
	axValueSize  = 2
	axValueRange = 4
	maxAXDepth   = 60
)

func newMacSystem() macSystem {
	d := &darwinMac{strs: map[string]uintptr{}}
	d.err = d.load()
	return d
}

func (d *darwinMac) load() error {
	open := func(path string) (uintptr, error) { return purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW) }
	cf, err := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "load CoreFoundation: %v", err)
	}
	as, err := open("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices")
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "load ApplicationServices: %v", err)
	}
	if _, err := open("/System/Library/Frameworks/AppKit.framework/AppKit"); err != nil {
		return mobiumerr.New(mobiumerr.Internal, "load AppKit: %v", err)
	}
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &d.cfStringCreateWithCString, "CFStringCreateWithCString"},
		{cf, &d.cfStringGetLength, "CFStringGetLength"},
		{cf, &d.cfStringGetMaxSize, "CFStringGetMaximumSizeForEncoding"},
		{cf, &d.cfStringGetCString, "CFStringGetCString"},
		{cf, &d.cfGetTypeID, "CFGetTypeID"},
		{cf, &d.cfStringGetTypeID, "CFStringGetTypeID"},
		{cf, &d.cfArrayGetTypeID, "CFArrayGetTypeID"},
		{cf, &d.cfBooleanGetTypeID, "CFBooleanGetTypeID"},
		{cf, &d.cfNumberGetTypeID, "CFNumberGetTypeID"},
		{cf, &d.cfArrayGetCount, "CFArrayGetCount"},
		{cf, &d.cfArrayGetValueAtIndex, "CFArrayGetValueAtIndex"},
		{cf, &d.cfBooleanGetValue, "CFBooleanGetValue"},
		{cf, &d.cfNumberGetValue, "CFNumberGetValue"},
		{cf, &d.cfDictionaryGetValue, "CFDictionaryGetValue"},
		{cf, &d.cfRelease, "CFRelease"},
		{cf, &d.cfRetain, "CFRetain"},
		{as, &d.axIsProcessTrusted, "AXIsProcessTrusted"},
		{as, &d.axUIElementCreateApplication, "AXUIElementCreateApplication"},
		{as, &d.axUIElementCreateSystemWide, "AXUIElementCreateSystemWide"},
		{as, &d.axUIElementCopyAttributeValue, "AXUIElementCopyAttributeValue"},
		{as, &d.axUIElementSetAttributeValue, "AXUIElementSetAttributeValue"},
		{as, &d.axUIElementCopyElementAtPosition, "AXUIElementCopyElementAtPosition"},
		{as, &d.axUIElementGetPid, "AXUIElementGetPid"},
		{as, &d.axValueGetValue, "AXValueGetValue"},
		{as, &d.cgGetActiveDisplayList, "CGGetActiveDisplayList"},
		{as, &d.cgDisplayBounds, "CGDisplayBounds"},
		{as, &d.cgDisplayCopyDisplayMode, "CGDisplayCopyDisplayMode"},
		{as, &d.cgDisplayModeGetWidth, "CGDisplayModeGetWidth"},
		{as, &d.cgDisplayModeGetPixelWidth, "CGDisplayModeGetPixelWidth"},
		{as, &d.cgDisplayModeRelease, "CGDisplayModeRelease"},
		{as, &d.cgSessionCopyCurrentDictionary, "CGSessionCopyCurrentDictionary"},
		{as, &d.cgWindowListCopyWindowInfo, "CGWindowListCopyWindowInfo"},
		{as, &d.cgEventCreate, "CGEventCreate"},
		{as, &d.cgEventGetLocation, "CGEventGetLocation"},
		{as, &d.cgEventCreateMouseEvent, "CGEventCreateMouseEvent"},
		{as, &d.cgEventCreateKeyboardEvent, "CGEventCreateKeyboardEvent"},
		{as, &d.cgEventKeyboardSetUnicodeString, "CGEventKeyboardSetUnicodeString"},
		{as, &d.cgEventSetIntegerValueField, "CGEventSetIntegerValueField"},
		{as, &d.cgEventSetFlags, "CGEventSetFlags"},
		{as, &d.cgEventPost, "CGEventPost"},
		{as, &d.cgEventCreateScrollWheelEvent2, "CGEventCreateScrollWheelEvent2"},
		{as, &d.cgPreflightScreenCaptureAccess, "CGPreflightScreenCaptureAccess"},
	} {
		purego.RegisterLibFunc(f.fn, f.lib, f.name)
	}
	sym, err := purego.Dlsym(cf, "kCFBooleanTrue")
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "load kCFBooleanTrue: %v", err)
	}
	d.cfBooleanTrue = **(**uintptr)(unsafe.Pointer(&sym))
	return nil
}

func (d *darwinMac) cfstr(s string) uintptr {
	if r, ok := d.strs[s]; ok {
		return r
	}
	r := d.cfStringCreateWithCString(0, s, cfUTF8)
	d.strs[s] = r
	return r
}

func (d *darwinMac) gostr(s uintptr) string {
	n := d.cfStringGetMaxSize(d.cfStringGetLength(s), cfUTF8) + 1
	buf := make([]byte, n)
	if !d.cfStringGetCString(s, &buf[0], n, cfUTF8) {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// copyAttr returns a reference the caller releases, or 0.
func (d *darwinMac) copyAttr(e uintptr, name string) uintptr {
	var v uintptr
	if d.axUIElementCopyAttributeValue(e, d.cfstr(name), &v) != 0 {
		return 0
	}
	return v
}

func (d *darwinMac) strAttr(e uintptr, name string) string {
	v := d.copyAttr(e, name)
	if v == 0 {
		return ""
	}
	defer d.cfRelease(v)
	switch d.cfGetTypeID(v) {
	case d.cfStringGetTypeID():
		return d.gostr(v)
	case d.cfNumberGetTypeID():
		var f float64
		d.cfNumberGetValue(v, cfNumberF64, unsafe.Pointer(&f))
		return strconv.FormatFloat(f, 'f', -1, 64)
	case d.cfBooleanGetTypeID():
		if d.cfBooleanGetValue(v) {
			return "1"
		}
		return "0"
	}
	return ""
}

func (d *darwinMac) boolAttr(e uintptr, name string, absent bool) bool {
	v := d.copyAttr(e, name)
	if v == 0 {
		return absent
	}
	defer d.cfRelease(v)
	if d.cfGetTypeID(v) != d.cfBooleanGetTypeID() {
		return absent
	}
	return d.cfBooleanGetValue(v)
}

func (d *darwinMac) frame(e uintptr) []float64 {
	p, s := d.copyAttr(e, "AXPosition"), d.copyAttr(e, "AXSize")
	if p != 0 {
		defer d.cfRelease(p)
	}
	if s != 0 {
		defer d.cfRelease(s)
	}
	if p == 0 || s == 0 {
		return nil
	}
	var pt cgPoint
	var sz cgSize
	if !d.axValueGetValue(p, axValuePoint, unsafe.Pointer(&pt)) || !d.axValueGetValue(s, axValueSize, unsafe.Pointer(&sz)) {
		return nil
	}
	return []float64{pt.X, pt.Y, sz.W, sz.H}
}

func (d *darwinMac) element(e uintptr, depth int) *uitree.AXElement {
	n := &uitree.AXElement{
		Role:        d.strAttr(e, "AXRole"),
		Subrole:     d.strAttr(e, "AXSubrole"),
		Title:       d.strAttr(e, "AXTitle"),
		Description: d.strAttr(e, "AXDescription"),
		Value:       d.strAttr(e, "AXValue"),
		Identifier:  d.strAttr(e, "AXIdentifier"),
		Placeholder: d.strAttr(e, "AXPlaceholderValue"),
		Frame:       d.frame(e),
		Enabled:     d.boolAttr(e, "AXEnabled", true),
		Selected:    d.boolAttr(e, "AXSelected", false),
	}
	if macInputRole(n.Role) {
		n.Focused = d.boolAttr(e, "AXFocused", false)
	}
	if depth >= maxAXDepth {
		return n
	}
	kids := d.copyAttr(e, "AXChildren")
	if kids == 0 {
		return n
	}
	defer d.cfRelease(kids)
	if d.cfGetTypeID(kids) != d.cfArrayGetTypeID() {
		return n
	}
	for i := int64(0); i < d.cfArrayGetCount(kids); i++ {
		n.Children = append(n.Children, d.element(d.cfArrayGetValueAtIndex(kids, i), depth+1))
	}
	return n
}

func macInputRole(role string) bool {
	return role == "AXTextField" || role == "AXTextArea" || role == "AXComboBox"
}

func (d *darwinMac) lock() error {
	d.mu.Lock()
	if d.err != nil {
		d.mu.Unlock()
		return d.err
	}
	return nil
}

// pool runs f inside an autorelease pool: the daemon has no run loop to
// drain one, and every Objective-C call below autoreleases. A pool belongs
// to the thread that made it, and Go may move a goroutine between threads:
// a pool drained on another thread crashed the daemon (CHALLENGES 419).
func pool(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer p.Send(objc.RegisterName("drain"))
	f()
}

func (d *darwinMac) Trusted() bool {
	if d.lock() != nil {
		return false
	}
	defer d.mu.Unlock()
	return d.axIsProcessTrusted()
}

// Locked reads the flag the window server sets while the lock screen is up. It
// is absent when it is not. Apple documents the dictionary and not this key.
func (d *darwinMac) Locked() bool {
	if d.lock() != nil {
		return false
	}
	defer d.mu.Unlock()
	s := d.cgSessionCopyCurrentDictionary()
	if s == 0 {
		return false
	}
	defer d.cfRelease(s)
	v := d.cfDictionaryGetValue(s, d.cfstr("CGSSessionScreenIsLocked"))
	return v != 0 && d.cfGetTypeID(v) == d.cfBooleanGetTypeID() && d.cfBooleanGetValue(v)
}

// Front is the owner of the frontmost window below the Dock's level, so a
// system alert (level 8) is in front of the app it covers. AXFocusedApplication
// fails with kAXErrorCannotComplete in a macOS 26.6 guest, and NSWorkspace
// is updated only by a run loop, which the daemon has none of.
func (d *darwinMac) Front() (int32, string, error) {
	if err := d.lock(); err != nil {
		return 0, "", err
	}
	defer d.mu.Unlock()
	pid, ok, read := d.frontPID()
	if !read {
		return 0, "", mobiumerr.New(mobiumerr.DeviceNotReady, "macOS gave no list of the windows on screen")
	}
	if !ok {
		return 0, "", ErrNoWindow
	}
	return pid, d.bundleOf(pid), nil
}

func (d *darwinMac) bundleOf(pid int32) string {
	var out string
	pool(func() {
		app := objc.ID(objc.GetClass("NSRunningApplication")).Send(
			objc.RegisterName("runningApplicationWithProcessIdentifier:"), pid)
		if app == 0 {
			return
		}
		s := app.Send(objc.RegisterName("bundleIdentifier"))
		if s == 0 {
			return
		}
		out = goCString(objc.Send[*byte](s, objc.RegisterName("UTF8String")))
	})
	return out
}

func goCString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func (d *darwinMac) Tree(pid int32) (*uitree.AXElement, error) {
	if err := d.lock(); err != nil {
		return nil, err
	}
	defer d.mu.Unlock()
	app := d.axUIElementCreateApplication(pid)
	defer d.cfRelease(app)
	// An app that does not answer would read as an empty screen. One
	// MobiumDesk launch answered kAXErrorAPIDisabled to every attribute
	// while its window was up; the next launch answered.
	var role uintptr
	if r := d.axUIElementCopyAttributeValue(app, d.cfstr("AXRole"), &role); r != 0 {
		return nil, mobiumerr.New(mobiumerr.DeviceNotReady, "%s does not answer accessibility (AXError %d)",
			d.bundleOf(pid), r).
			WithRemedy("app_terminate it and app_launch it again").
			WithDetail("axerror", r)
	}
	d.cfRelease(role)
	return d.element(app, 0), nil
}

func (d *darwinMac) ElementAt(x, y float64) (int32, string, error) {
	if err := d.lock(); err != nil {
		return 0, "", err
	}
	defer d.mu.Unlock()
	sys := d.axUIElementCreateSystemWide()
	defer d.cfRelease(sys)
	var e uintptr
	if r := d.axUIElementCopyElementAtPosition(sys, float32(x), float32(y), &e); r != 0 || e == 0 {
		return 0, "", mobiumerr.New(mobiumerr.ElementNotReachable, "nothing at (%.0f, %.0f) points answers "+
			"accessibility (AXError %d)", x, y, r)
	}
	defer d.cfRelease(e)
	var pid int32
	d.axUIElementGetPid(e, &pid)
	return pid, d.strAttr(e, "AXRole"), nil
}

func (d *darwinMac) post(ev uintptr) {
	d.cgEventPost(0, ev) // kCGHIDEventTap
	d.cfRelease(ev)
}

// left sends one left-button event: 1 is down, 2 is up, 6 is dragged.
func (d *darwinMac) left(typ uint32, p cgPoint, click int) {
	ev := d.cgEventCreateMouseEvent(0, typ, p, 0)
	d.cgEventSetIntegerValueField(ev, 1, int64(click)) // kCGMouseEventClickState
	d.post(ev)
}

func (d *darwinMac) Click(x, y float64, count int) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	p := cgPoint{x, y}
	d.post(d.cgEventCreateMouseEvent(0, 5, p, 0)) // mouseMoved
	time.Sleep(30 * time.Millisecond)
	for n := 1; n <= count; n++ {
		for _, t := range []uint32{1, 2} {
			d.left(t, p, n)
			time.Sleep(50 * time.Millisecond)
		}
	}
	return nil
}

// pointerNear reports whether the pointer is at one of the points, within
// three points. A pointer that cannot be read counts as there.
func (d *darwinMac) pointerNear(points ...cgPoint) bool {
	ev := d.cgEventCreate(0)
	if ev == 0 {
		return true
	}
	at := d.cgEventGetLocation(ev)
	d.cfRelease(ev)
	for _, p := range points {
		if math.Abs(at.X-p.X) <= 3 && math.Abs(at.Y-p.Y) <= 3 {
			return true
		}
	}
	return false
}

// Move takes the pointer to a point in a few steps, since a view that
// watches the pointer is told of it entering and then of it moving, and rests
// there long enough to be noticed.
func (d *darwinMac) Move(x, y float64) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	for _, off := range []float64{4, 2, 0} {
		d.post(d.cgEventCreateMouseEvent(0, 5, cgPoint{x - off, y}, 0)) // mouseMoved
		time.Sleep(30 * time.Millisecond)
	}
	time.Sleep(120 * time.Millisecond)
	if !d.pointerNear(cgPoint{x, y}) {
		return pointerMoved("the hover, so it is not resting where it was put")
	}
	return nil
}

// Drag presses, holds, travels in small steps, holds and releases. A pointer
// a hand took is carried back and let go where the drag began: released
// where the hand left it, it could drop something there.
func (d *darwinMac) Drag(x1, y1, x2, y2 float64, hold, move time.Duration) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	from, to := cgPoint{x1, y1}, cgPoint{x2, y2}
	d.post(d.cgEventCreateMouseEvent(0, 5, from, 0)) // mouseMoved
	time.Sleep(30 * time.Millisecond)
	d.left(1, from, 1)
	time.Sleep(hold)
	const step = 16 * time.Millisecond
	steps := max(int(move/step), 10)
	// The pointer is read a step or two behind the events that move it.
	last := [3]cgPoint{from, from, from}
	giveBack := func() error {
		d.left(6, from, 1)
		time.Sleep(50 * time.Millisecond)
		d.left(2, from, 1)
		return pointerMoved("the drag, so it was let go where it began")
	}
	for i := 1; i <= steps; i++ {
		if !d.pointerNear(last[:]...) {
			return giveBack()
		}
		f := float64(i) / float64(steps)
		p := cgPoint{x1 + (x2-x1)*f, y1 + (y2-y1)*f}
		d.left(6, p, 1)
		last = [3]cgPoint{last[1], last[2], p}
		time.Sleep(move / time.Duration(steps))
	}
	time.Sleep(hold)
	if !d.pointerNear(to) {
		return giveBack()
	}
	d.left(2, to, 1)
	return nil
}

// macModifiers are the modifier keys and their flags, in the order they are
// pressed.
var macModifiers = []struct {
	code uint16
	flag uint64
}{
	{0x3B, 0x40000},  // control
	{0x3A, 0x80000},  // option
	{0x38, 0x20000},  // shift
	{0x37, 0x100000}, // command
}

// Key presses each modifier in flags as a key of its own, then the key, then
// releases the modifiers. A key event that only carries a modifier's flag
// leaves the system holding that modifier: Command stayed down after ⌘A,
// and every letter typed after it arrived as a shortcut.
// RightClick sends a secondary click at a point.
func (d *darwinMac) RightClick(x, y float64) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	p := cgPoint{x, y}
	d.post(d.cgEventCreateMouseEvent(0, 5, p, 0)) // mouseMoved
	time.Sleep(30 * time.Millisecond)
	for _, t := range []uint32{3, 4} { // rightMouseDown, rightMouseUp
		ev := d.cgEventCreateMouseEvent(0, t, p, 1) // kCGMouseButtonRight
		d.cgEventSetIntegerValueField(ev, 1, 1)
		d.post(ev)
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// Wheel moves the pointer to the point, then scrolls by pixels in steps.
func (d *darwinMac) Wheel(x, y, dx, dy float64, dur time.Duration) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	d.post(d.cgEventCreateMouseEvent(0, 5, cgPoint{x, y}, 0)) // mouseMoved
	time.Sleep(30 * time.Millisecond)
	const steps = 10
	var sentX, sentY int32
	for i := 1; i <= steps; i++ {
		wantX, wantY := int32(dx*float64(i)/steps), int32(dy*float64(i)/steps)
		d.post(d.cgEventCreateScrollWheelEvent2(0, 0, 2, wantY-sentY, wantX-sentX, 0)) // kCGScrollEventUnitPixel
		sentX, sentY = wantX, wantY
		time.Sleep(dur / steps)
	}
	// The wheel turns what is under the pointer. Moved by a hand, it scrolled
	// another place, and scroll-to took the still list for its end
	// (CHALLENGES 504).
	if !d.pointerNear(cgPoint{x, y}) {
		return pointerMoved("the scroll, so the wheel may have turned something else")
	}
	return nil
}

// Press holds the left button at a point.
func (d *darwinMac) Press(x, y float64, dur time.Duration) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	p := cgPoint{x, y}
	d.post(d.cgEventCreateMouseEvent(0, 5, p, 0))
	time.Sleep(30 * time.Millisecond)
	d.left(1, p, 1)
	time.Sleep(dur)
	d.left(2, p, 1)
	return nil
}

func (d *darwinMac) Key(code uint16, flags uint64) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	key := func(c uint16, down bool, f uint64) {
		ev := d.cgEventCreateKeyboardEvent(0, c, down)
		d.cgEventSetFlags(ev, f)
		d.post(ev)
	}
	var held uint64
	var pressed []uint16
	for _, m := range macModifiers {
		if flags&m.flag != 0 {
			held |= m.flag
			key(m.code, true, held)
			pressed = append(pressed, m.code)
		}
	}
	key(code, true, held)
	key(code, false, held)
	for i := len(pressed) - 1; i >= 0; i-- {
		for _, m := range macModifiers {
			if m.code == pressed[i] {
				held &^= m.flag
			}
		}
		key(pressed[i], false, held)
	}
	time.Sleep(30 * time.Millisecond)
	return nil
}

func (d *darwinMac) Text(s string) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	for _, r := range s {
		u := utf16.Encode([]rune{r})
		for _, down := range []bool{true, false} {
			ev := d.cgEventCreateKeyboardEvent(0, 0, down)
			d.cgEventKeyboardSetUnicodeString(ev, uint64(len(u)), &u[0])
			// Text, never a shortcut, whatever modifier the system holds.
			d.cgEventSetFlags(ev, 0)
			d.post(ev)
		}
		time.Sleep(15 * time.Millisecond)
	}
	return nil
}

// find is the first element in pid's tree with t's role and identifier
// whose frame holds t's point. The caller releases it.
func (d *darwinMac) find(pid int32, t axTarget) (uintptr, error) {
	app := d.axUIElementCreateApplication(pid)
	defer d.cfRelease(app)
	if e := d.search(app, t, 0); e != 0 {
		return e, nil
	}
	return 0, mobiumerr.New(mobiumerr.NoSuchElement, "the element is gone: the screen changed since it was read").
		WithDetail("role", t.Role).WithDetail("testid", t.ID)
}

func (d *darwinMac) search(e uintptr, t axTarget, depth int) uintptr {
	if d.strAttr(e, "AXRole") == t.Role && d.strAttr(e, "AXIdentifier") == t.ID {
		if f := d.frame(e); f != nil && t.X >= f[0] && t.X < f[0]+f[2] && t.Y >= f[1] && t.Y < f[1]+f[3] {
			return d.cfRetain(e)
		}
	}
	if depth >= maxAXDepth {
		return 0
	}
	kids := d.copyAttr(e, "AXChildren")
	if kids == 0 {
		return 0
	}
	defer d.cfRelease(kids)
	if d.cfGetTypeID(kids) != d.cfArrayGetTypeID() {
		return 0
	}
	for i := int64(0); i < d.cfArrayGetCount(kids); i++ {
		if f := d.search(d.cfArrayGetValueAtIndex(kids, i), t, depth+1); f != 0 {
			return f
		}
	}
	return 0
}

func (d *darwinMac) Focus(pid int32, t axTarget) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	e, err := d.find(pid, t)
	if err != nil {
		return err
	}
	defer d.cfRelease(e)
	if r := d.axUIElementSetAttributeValue(e, d.cfstr("AXFocused"), d.cfBooleanTrue); r != 0 {
		return mobiumerr.New(mobiumerr.ElementNotReachable, "the field refused focus (AXError %d)", r)
	}
	deadline := time.Now().Add(time.Second)
	for !d.boolAttr(e, "AXFocused", false) {
		if time.Now().After(deadline) {
			return mobiumerr.New(mobiumerr.NotConfirmed, "the field did not take focus within 1s")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

func (d *darwinMac) Value(pid int32, t axTarget) (string, error) {
	if err := d.lock(); err != nil {
		return "", err
	}
	defer d.mu.Unlock()
	e, err := d.find(pid, t)
	if err != nil {
		return "", err
	}
	defer d.cfRelease(e)
	return d.strAttr(e, "AXValue"), nil
}

func (d *darwinMac) Caret(pid int32, t axTarget) (int, error) {
	if err := d.lock(); err != nil {
		return 0, err
	}
	defer d.mu.Unlock()
	e, err := d.find(pid, t)
	if err != nil {
		return 0, err
	}
	defer d.cfRelease(e)
	v := d.copyAttr(e, "AXSelectedTextRange")
	if v == 0 {
		return -1, nil
	}
	defer d.cfRelease(v)
	var r struct{ Loc, Len int64 }
	if !d.axValueGetValue(v, axValueRange, unsafe.Pointer(&r)) {
		return -1, nil
	}
	return int(r.Loc + r.Len), nil
}

// Displays asks Quartz, not NSScreen: NSScreen's answer does not change in a
// process that runs no event loop, which a daemon is (CHALLENGES 543).
func (d *darwinMac) Displays() []macDisplay {
	if d.lock() != nil {
		return nil
	}
	defer d.mu.Unlock()
	ids := make([]uint32, 16)
	var n uint32
	if d.cgGetActiveDisplayList(uint32(len(ids)), &ids[0], &n) != 0 {
		return nil
	}
	var out []macDisplay
	for _, id := range ids[:n] {
		s := 1.0
		if mode := d.cgDisplayCopyDisplayMode(id); mode != 0 {
			if w := d.cgDisplayModeGetWidth(mode); w > 0 {
				s = float64(d.cgDisplayModeGetPixelWidth(mode)) / float64(w)
			}
			d.cgDisplayModeRelease(mode)
		}
		out = append(out, macDisplay{macRect: d.cgDisplayBounds(id), Scale: s})
	}
	return out
}

func (d *darwinMac) Window(pid int32) (macRect, bool) {
	if d.lock() != nil {
		return macRect{}, false
	}
	defer d.mu.Unlock()
	_, at, ok := d.windowOf(pid)
	if !ok || at == nil {
		return macRect{}, false
	}
	return *at, true
}

// windows calls f for each on-screen window below the Dock's level (20),
// front to back, until f returns false. The Dock, Notification Center, the
// menu bar and its status items are above it. at is the window's frame in
// points, nil when the window server does not say. read is false when it gave
// no list, which is not a list with nothing in it.
func (d *darwinMac) windows(f func(owner int32, id int64, at *macRect) bool) (read bool) {
	list := d.cgWindowListCopyWindowInfo(1|16, 0) // on screen only, excluding the desktop
	if list == 0 {
		return false
	}
	defer d.cfRelease(list)
	num := func(dict uintptr, key string) (int64, bool) {
		v := d.cfDictionaryGetValue(dict, d.cfstr(key))
		if v == 0 {
			return 0, false
		}
		var i int32
		if !d.cfNumberGetValue(v, cfNumberI32, unsafe.Pointer(&i)) {
			return 0, false
		}
		return int64(i), true
	}
	frame := func(w uintptr) *macRect {
		bounds := d.cfDictionaryGetValue(w, d.cfstr("kCGWindowBounds"))
		if bounds == 0 {
			return nil
		}
		at := &macRect{}
		for _, side := range []struct {
			key string
			to  *float64
		}{{"X", &at.X}, {"Y", &at.Y}, {"Width", &at.W}, {"Height", &at.H}} {
			v := d.cfDictionaryGetValue(bounds, d.cfstr(side.key))
			if v == 0 || !d.cfNumberGetValue(v, cfNumberF64, unsafe.Pointer(side.to)) {
				return nil
			}
		}
		return at
	}
	for i := int64(0); i < d.cfArrayGetCount(list); i++ {
		w := d.cfArrayGetValueAtIndex(list, i)
		layer, _ := num(w, "kCGWindowLayer")
		owner, ok1 := num(w, "kCGWindowOwnerPID")
		id, ok2 := num(w, "kCGWindowNumber")
		if layer >= 0 && layer < 20 && ok1 && ok2 && !f(int32(owner), id, frame(w)) {
			return true
		}
	}
	return true
}

func (d *darwinMac) frontPID() (pid int32, ok, read bool) {
	read = d.windows(func(owner int32, _ int64, _ *macRect) bool {
		pid, ok = owner, true
		return false
	})
	return pid, ok, read
}

func (d *darwinMac) windowOf(pid int32) (id int64, at *macRect, ok bool) {
	d.windows(func(owner int32, w int64, frame *macRect) bool {
		if owner == pid {
			id, at, ok = w, frame, true
			return false
		}
		return true
	})
	return id, at, ok
}

func (d *darwinMac) Screenshot(pid int32) (png []byte, x, y float64, err error) {
	if err := d.lock(); err != nil {
		return nil, 0, 0, err
	}
	allowed := d.cgPreflightScreenCaptureAccess()
	id, at, ok := d.windowOf(pid)
	d.mu.Unlock()
	// Capturing without the grant raises a prompt that takes the front of
	// the screen and stops every later action until someone answers it.
	if !allowed {
		return nil, 0, 0, mobiumerr.New(mobiumerr.NotPermitted, "the process that runs mobium has no Screen Recording "+
			"permission, and asking for it would put a prompt in front of the app").
			WithRemedy("System Settings > Privacy & Security > Screen & System Audio Recording: allow it, then " +
				"start mobium again")
	}
	if !ok {
		return nil, 0, 0, mobiumerr.New(mobiumerr.NoSuchElement, "the app in front has no window on screen")
	}
	if at == nil {
		return nil, 0, 0, mobiumerr.New(mobiumerr.DeviceServer, "macOS does not say where the front window is")
	}
	dir, err := os.MkdirTemp("", "mobium-shot")
	if err != nil {
		return nil, 0, 0, mobiumerr.New(mobiumerr.Internal, "screenshot: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	file := filepath.Join(dir, "w.png")
	out, err := exec.Command("screencapture", "-x", "-o", "-t", "png", "-l", strconv.FormatInt(id, 10), file).CombinedOutput()
	if err != nil {
		return nil, 0, 0, mobiumerr.New(mobiumerr.DeviceServer, "screencapture: %v: %s", err, out)
	}
	b, err := os.ReadFile(file)
	if err != nil || len(b) == 0 {
		return nil, 0, 0, mobiumerr.New(mobiumerr.NotPermitted, "screencapture wrote no image: the process that runs "+
			"mobium needs Screen Recording permission").
			WithRemedy("System Settings > Privacy & Security > Screen & System Audio Recording: allow it")
	}
	return b, at.X, at.Y, nil
}

func (d *darwinMac) Open(args ...string) error {
	out, err := exec.Command("open", args...).CombinedOutput()
	if err != nil {
		return mobiumerr.New(mobiumerr.InvalidArgument, "open %v: %s", args, out)
	}
	return nil
}

// Quit asks an app to quit. One that is not running is left as it is, as on
// the other platforms: a session that opens an app stops it first.
func (d *darwinMac) Quit(bundle string) error {
	if err := d.lock(); err != nil {
		return err
	}
	defer d.mu.Unlock()
	pool(func() {
		id := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), bundle)
		apps := objc.ID(objc.GetClass("NSRunningApplication")).Send(
			objc.RegisterName("runningApplicationsWithBundleIdentifier:"), id)
		n := objc.Send[uint64](apps, objc.RegisterName("count"))
		for i := uint64(0); i < n; i++ {
			apps.Send(objc.RegisterName("objectAtIndex:"), i).Send(objc.RegisterName("terminate"))
		}
	})
	return nil
}
