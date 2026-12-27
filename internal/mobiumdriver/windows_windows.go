package mobiumdriver

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	oleaut32 = windows.NewLazySystemDLL("oleaut32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procSetDpiContext    = user32.NewProc("SetThreadDpiAwarenessContext")
	procGetDpiForWindow  = user32.NewProc("GetDpiForWindow")
	procGetForeground    = user32.NewProc("GetForegroundWindow")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procWindowFromPoint  = user32.NewProc("WindowFromPoint")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procSendInput        = user32.NewProc("SendInput")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procDoubleClickTime  = user32.NewProc("GetDoubleClickTime")
	procShowWindow       = user32.NewProc("ShowWindow")
	procIsIconic         = user32.NewProc("IsIconic")
	procPostMessage      = user32.NewProc("PostMessageW")
	procGetWindow        = user32.NewProc("GetWindow")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
	procPrintWindow      = user32.NewProc("PrintWindow")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procOpenInputDesktop = user32.NewProc("OpenInputDesktop")
	procCloseDesktop     = user32.NewProc("CloseDesktop")
	procCreateDC         = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
	procCreateDIB        = gdi32.NewProc("CreateDIBSection")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procCoCreate         = ole32.NewProc("CoCreateInstance")
	procVariantClear     = oleaut32.NewProc("VariantClear")
	procDwmGetAttribute  = dwmapi.NewProc("DwmGetWindowAttribute")
)

// The vtable slots of UIAutomationClient.h that the driver calls.
const (
	slotRelease = 2

	uiaElementFromHandleCache = 10
	uiaControlViewCondition   = 18
	uiaCreateCacheRequest     = 20
	uiaPutConnectTimeout      = 61 // IUIAutomation2, Windows 8
	uiaPutAnswerTimeout       = 63

	elSetFocus        = 3
	elCurrentProperty = 10
	elCachedProperty  = 12
	elCachedChildren  = 19

	arrLength  = 3
	arrElement = 4

	crAddProperty = 3
	crPutScope    = 7
	crPutFilter   = 9
)

// UI Automation's property ids.
const (
	propRect         = 30001
	propType         = 30003
	propName         = 30005
	propFocus        = 30008
	propFocusable    = 30009
	propEnabled      = 30010
	propAutomationID = 30011
	propHelpText     = 30013
	propPassword     = 30019
	propHandle       = 30020
	propOffscreen    = 30022
	propHasToggle    = 30041
	propValue        = 30045
	propRangeValue   = 30047
	propScrollsX     = 30057
	propScrollsY     = 30058
	propExpanded     = 30070
	propModal        = 30077
	propSelected     = 30079
	propToggle       = 30086
)

var cachedProps = []uintptr{propRect, propType, propName, propFocus, propFocusable, propEnabled,
	propAutomationID, propHelpText, propPassword, propHandle, propOffscreen, propHasToggle, propValue,
	propRangeValue, propScrollsX, propScrollsY, propExpanded, propModal, propSelected, propToggle}

// uiaTypes are the control types' names, from 50000.
var uiaTypes = []string{"Button", "Calendar", "CheckBox", "ComboBox", "Edit", "Hyperlink", "Image", "ListItem",
	"List", "Menu", "MenuBar", "MenuItem", "ProgressBar", "RadioButton", "ScrollBar", "Slider", "Spinner",
	"StatusBar", "Tab", "TabItem", "Text", "ToolBar", "ToolTip", "Tree", "TreeItem", "Custom", "Group", "Thumb",
	"DataGrid", "DataItem", "Document", "SplitButton", "Window", "Pane", "Header", "HeaderItem", "Table",
	"TitleBar", "Separator", "SemanticZoom", "AppBar"}

var (
	clsidUIA = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c,
		Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidUIA = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0,
		Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
)

type comObject struct{ vtbl *[64]uintptr }

func (c *comObject) call(slot int, args ...uintptr) error {
	r, _, _ := syscall.SyscallN(c.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)...)
	if int32(r) < 0 {
		return syscall.Errno(uint32(r))
	}
	return nil
}

func (c *comObject) release() {
	if c != nil {
		_, _, _ = syscall.SyscallN(c.vtbl[slotRelease], uintptr(unsafe.Pointer(c)))
	}
}

type variant struct {
	vt      uint16
	_       [3]uint16
	val     uintptr
	padding uintptr
}

type safeArray struct {
	_, _     uint16 // dimensions, features
	_, _     uint32 // the size of an element, and the locks held
	data     unsafe.Pointer
	elements uint32
	_        int32 // the first index
}

const (
	vtI4      = 3
	vtR8      = 5
	vtBSTR    = 8
	vtBool    = 11
	vtR8Array = 0x2005
)

// prop reads one property. Elements come with theirs cached, all of a
// window's in one call to its app; slot picks the cache or a live read.
func (c *comObject) prop(slot int, id uintptr) (out any) {
	var v variant
	if c.call(slot, id, uintptr(unsafe.Pointer(&v))) != nil {
		return nil
	}
	switch v.vt {
	case vtI4:
		out = int(int32(v.val))
	case vtR8:
		out = *(*float64)(unsafe.Pointer(&v.val))
	case vtBSTR:
		out = windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&v.val)))
	case vtBool:
		out = int16(v.val) != 0
	case vtR8Array:
		if a := *(**safeArray)(unsafe.Pointer(&v.val)); a != nil && a.elements > 0 {
			out = append([]float64(nil), unsafe.Slice((*float64)(a.data), a.elements)...)
		}
	}
	_, _, _ = procVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	return out
}

func (c *comObject) str(id uintptr) string { s, _ := c.prop(elCachedProperty, id).(string); return s }
func (c *comObject) flag(id uintptr) bool  { b, _ := c.prop(elCachedProperty, id).(bool); return b }
func (c *comObject) num(id uintptr) int    { n, _ := c.prop(elCachedProperty, id).(int); return n }

// realWin talks to UI Automation from one thread: COM is set up per thread,
// and Go moves a goroutine between them.
type realWin struct {
	once sync.Once
	work chan func()
	err  error
	uia  *comObject
	req  *comObject
	// clicked is when the last click ended.
	clicked time.Time
}

func newWinSystem() winSystem { return &realWin{} }

func (w *realWin) do(f func() error) error {
	w.once.Do(func() {
		w.work = make(chan func())
		ready := make(chan struct{})
		go func() {
			runtime.LockOSThread()
			// Coordinates are the screen's own pixels on every display.
			_, _, _ = procSetDpiContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
			w.err = w.load()
			close(ready)
			for job := range w.work {
				job()
			}
		}()
		<-ready
	})
	if w.err != nil {
		return w.err
	}
	done := make(chan error, 1)
	w.work <- func() { done <- f() }
	return <-done
}

func (w *realWin) load() error {
	fail := func(what string, err error) error {
		return mobiumerr.New(mobiumerr.Internal, "UI Automation: %s: %v", what, err)
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
		return fail("set up COM", err)
	}
	if r, _, _ := procCoCreate.Call(uintptr(unsafe.Pointer(&clsidUIA)), 0, 1,
		uintptr(unsafe.Pointer(&iidUIA)), uintptr(unsafe.Pointer(&w.uia))); int32(r) < 0 {
		return fail("start", syscall.Errno(uint32(r)))
	}
	// An app that has stopped answering fails the read; it does not hold it.
	for _, slot := range []int{uiaPutConnectTimeout, uiaPutAnswerTimeout} {
		if err := w.uia.call(slot, 5000); err != nil {
			return fail("set a time limit", err)
		}
	}
	if err := w.uia.call(uiaCreateCacheRequest, uintptr(unsafe.Pointer(&w.req))); err != nil {
		return fail("make a cache request", err)
	}
	for _, p := range cachedProps {
		if err := w.req.call(crAddProperty, p); err != nil {
			return fail("ask for property "+strconv.Itoa(int(p)), err)
		}
	}
	var cond *comObject
	if err := w.uia.call(uiaControlViewCondition, uintptr(unsafe.Pointer(&cond))); err != nil {
		return fail("get the control view", err)
	}
	defer cond.release()
	if err := w.req.call(crPutFilter, uintptr(unsafe.Pointer(cond))); err != nil {
		return fail("filter the tree", err)
	}
	if err := w.req.call(crPutScope, 7); err != nil { // the element and all below it
		return fail("set the scope", err)
	}
	return nil
}

func (w *realWin) Desktop() error {
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err == nil && session == 0 {
		return mobiumerr.New(mobiumerr.NotPermitted, "this process runs outside any signed-in user's desktop, as "+
			"a service or an SSH session does, so it cannot see or drive their apps").
			WithRemedy("sign in to Windows and start `mobium daemon start` from that desktop; a command from " +
				"anywhere else on the computer then uses it")
	}
	d, _, _ := procOpenInputDesktop.Call(0, 0, 0x0100) // DESKTOP_SWITCHDESKTOP
	if d == 0 {
		return mobiumerr.New(mobiumerr.NotPermitted, "the screen is locked, or Windows is asking for "+
			"permission on it").WithRemedy("unlock Windows, then try again")
	}
	_, _, _ = procCloseDesktop.Call(d)
	return nil
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func winAppOf(pid uint32) string {
	if p := processPath(pid); p != "" {
		return filepath.Base(p)
	}
	return "process " + strconv.Itoa(int(pid))
}

func ownerOf(hwnd uintptr) uint32 {
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return pid
}

func (w *realWin) Front() (uint32, string, error) {
	h, _, _ := procGetForeground.Call()
	if h == 0 {
		return 0, "", mobiumerr.New(mobiumerr.DeviceNotReady, "no app has a window in front")
	}
	pid := ownerOf(h)
	return pid, winAppOf(pid), nil
}

var (
	enumMu   sync.Mutex
	enumInto []uintptr
	enumCB   = syscall.NewCallback(func(h, _ uintptr) uintptr {
		enumInto = append(enumInto, h)
		return 1
	})
)

// windowsOf lists a process's windows on screen, front first.
func windowsOf(match func(pid uint32) bool) []uintptr {
	enumMu.Lock()
	enumInto = nil
	_ = windows.EnumWindows(enumCB, nil)
	all := enumInto
	enumMu.Unlock()
	// EnumWindows leaves out the shell's own and some modern apps' windows,
	// a notification among them, even while one has the keyboard.
	if front, _, _ := procGetForeground.Call(); front != 0 && !slices.Contains(all, front) {
		all = append([]uintptr{front}, all...)
	}
	var out []uintptr
	for _, h := range all {
		if !windows.IsWindowVisible(windows.HWND(h)) || !match(ownerOf(h)) {
			continue
		}
		// A window Windows keeps but does not draw, as a suspended app's.
		var cloaked uint32
		_, _, _ = procDwmGetAttribute.Call(h, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
		if cloaked == 0 {
			out = append(out, h)
		}
	}
	return out
}

func isPid(pid uint32) func(uint32) bool { return func(p uint32) bool { return p == pid } }

// answerWait is how long a window that gives no answer is asked again. A menu
// or a tip that is closing stops answering while it is still on screen.
const answerWait = 700 * time.Millisecond

// element reads a window as UI Automation caches it. It is nil for a window
// that closed since it was listed.
func (w *realWin) element(h uintptr, pid uint32) (*comObject, error) {
	for deadline := time.Now().Add(answerWait); ; time.Sleep(40 * time.Millisecond) {
		var e *comObject
		err := w.uia.call(uiaElementFromHandleCache, h, uintptr(unsafe.Pointer(w.req)), uintptr(unsafe.Pointer(&e)))
		if err == nil && e != nil {
			return e, nil
		}
		if !windows.IsWindow(windows.HWND(h)) || !windows.IsWindowVisible(windows.HWND(h)) {
			return nil, nil
		}
		if time.Now().After(deadline) {
			return nil, mobiumerr.New(mobiumerr.DeviceNotReady, "%s does not answer UI Automation: %v", winAppOf(pid), err).
				WithRemedy("app_terminate it and app_launch it again")
		}
	}
}

// roots walks a process's windows, front first.
func (w *realWin) roots(pid uint32, f func(*comObject) error) error {
	for _, h := range windowsOf(isPid(pid)) {
		e, err := w.element(h, pid)
		if err != nil {
			return err
		}
		if e == nil {
			continue
		}
		err = f(e)
		e.release()
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *comObject) children(f func(*comObject)) {
	var arr *comObject
	if c.call(elCachedChildren, uintptr(unsafe.Pointer(&arr))) != nil || arr == nil {
		return
	}
	defer arr.release()
	var n int32
	_ = arr.call(arrLength, uintptr(unsafe.Pointer(&n)))
	for i := int32(0); i < n; i++ {
		var k *comObject
		if arr.call(arrElement, uintptr(i), uintptr(unsafe.Pointer(&k))) == nil && k != nil {
			f(k)
			k.release()
		}
	}
}

func (c *comObject) kind() string {
	if i := c.num(propType) - 50000; i >= 0 && i < len(uiaTypes) {
		return uiaTypes[i]
	}
	return "Custom"
}

func (c *comObject) bounds() uitree.Rect {
	f, _ := c.prop(elCachedProperty, propRect).([]float64)
	if len(f) != 4 {
		return uitree.Rect{}
	}
	return uitree.Rect{X1: int(f[0]), Y1: int(f[1]), X2: int(f[0] + f[2]), Y2: int(f[1] + f[3])}
}

// seen holds the windows already read: one window can be listed on its own
// and again under the window that owns it.
func readElement(c *comObject, seen map[int]bool) *uitree.UIAElement {
	if h := c.num(propHandle); h != 0 {
		if seen[h] {
			return nil
		}
		seen[h] = true
	}
	e := &uitree.UIAElement{
		Type: c.kind(), Name: c.str(propName), AutomationID: c.str(propAutomationID), HelpText: c.str(propHelpText),
		Value: c.str(propValue), Bounds: c.bounds(), Enabled: c.flag(propEnabled), Offscreen: c.flag(propOffscreen),
		Focused: c.flag(propFocus), Focusable: c.flag(propFocusable), Password: c.flag(propPassword),
		Selected: c.flag(propSelected), Scrollable: c.flag(propScrollsX) || c.flag(propScrollsY), Toggle: -1,
		Expanded: c.num(propExpanded) == 1, Modal: c.flag(propModal),
	}
	if c.flag(propHasToggle) {
		e.Toggle = c.num(propToggle)
	}
	if v, ok := c.prop(elCachedProperty, propRangeValue).(float64); ok && e.Value == "" &&
		(e.Type == "Slider" || e.Type == "ProgressBar") {
		e.Value = strconv.FormatFloat(v, 'f', -1, 64)
	}
	c.children(func(k *comObject) {
		if n := readElement(k, seen); n != nil {
			e.Children = append(e.Children, n)
		}
	})
	return e
}

func (w *realWin) Windows(pid uint32) (out []*uitree.UIAElement, err error) {
	err = w.do(func() error {
		seen := map[int]bool{}
		return w.roots(pid, func(c *comObject) error {
			if e := readElement(c, seen); e != nil {
				out = append(out, e)
			}
			return nil
		})
	})
	return out, err
}

// find calls f with the live element a target names: the one of its type and
// id nearest its point.
func (w *realWin) find(pid uint32, t uiaTarget, f func(*comObject) error) error {
	return w.do(func() error {
		var best *comObject
		dist := 1 << 30
		var walk func(c *comObject)
		walk = func(c *comObject) {
			if id := c.str(propAutomationID); c.kind() == t.Type && (t.ID == "" || t.ID == id) {
				x, y := c.bounds().Center()
				if d := winAbs(x-t.X) + winAbs(y-t.Y); d < dist && (t.ID != "" || d < 40) {
					best.release()
					_, _, _ = syscall.SyscallN(c.vtbl[1], uintptr(unsafe.Pointer(c))) // AddRef
					best, dist = c, d
				}
			}
			c.children(walk)
		}
		if err := w.roots(pid, func(c *comObject) error { walk(c); return nil }); err != nil {
			return err
		}
		if best == nil {
			return mobiumerr.New(mobiumerr.NoSuchElement, "the %s is no longer on screen", strings.ToLower(t.Type)).
				WithRemedy("run app_map again")
		}
		defer best.release()
		return f(best)
	})
}

func winAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (w *realWin) Focus(pid uint32, t uiaTarget) error {
	return w.find(pid, t, func(c *comObject) error {
		deadline := time.Now().Add(time.Second)
		for {
			err := c.call(elSetFocus)
			if on, _ := c.prop(elCurrentProperty, propFocus).(bool); on {
				return nil
			}
			if time.Now().After(deadline) {
				return mobiumerr.New(mobiumerr.NotConfirmed, "the field did not take focus within 1s (%v)", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

func (w *realWin) Focused(pid uint32, t uiaTarget) (on bool, err error) {
	err = w.find(pid, t, func(c *comObject) error { on = c.flag(propFocus); return nil })
	return on, err
}

func (w *realWin) Value(pid uint32, t uiaTarget) (v string, err error) {
	err = w.find(pid, t, func(c *comObject) error { v = c.str(propValue); return nil })
	return v, err
}

func (w *realWin) WindowAt(x, y int) (pid uint32, app string, err error) {
	err = w.do(func() error {
		// A POINT is passed by value, in one register.
		h, _, _ := procWindowFromPoint.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
		if h == 0 {
			return mobiumerr.New(mobiumerr.ElementNotReachable, "no window is at (%d, %d)", x, y)
		}
		pid = ownerOf(h)
		app = winAppOf(pid)
		return nil
	})
	return pid, app, err
}

// integrity is a process's integrity level. Windows drops input sent to a
// window of a higher one, and reports it sent.
func integrity(pid uint32) (uint32, error) {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer func() { _ = windows.CloseHandle(p) }()
	var t windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t); err != nil {
		return 0, err
	}
	defer t.Close()
	buf := make([]byte, 256)
	var n uint32
	if err := windows.GetTokenInformation(t, windows.TokenIntegrityLevel, &buf[0], uint32(len(buf)), &n); err != nil {
		return 0, err
	}
	sid := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1), nil
}

func (w *realWin) MayDrive(pid uint32) error {
	mine, err := integrity(windows.GetCurrentProcessId())
	if err != nil {
		return mobiumerr.New(mobiumerr.Internal, "read this process's integrity level: %v", err)
	}
	if theirs, err := integrity(pid); err != nil || theirs > mine {
		return mobiumerr.New(mobiumerr.NotPermitted, "%s runs as administrator and mobium does not, so Windows "+
			"would drop every click and key sent to it", winAppOf(pid)).
			WithRemedy("start the app without administrator rights, or start mobium's daemon with them")
	}
	return nil
}

type winInput struct {
	kind uint32
	_    uint32
	// a MOUSEINPUT, or a KEYBDINPUT in its first bytes
	dx, dy      int32
	data, flags uint32
	stamp       uint32
	_           uint32
	extra       uintptr
}

type winKeyInput struct {
	kind uint32
	_    uint32
	vk   uint16
	scan uint16
	flag uint32
	time uint32
	_    uint32
	info uintptr
	_    [8]byte
}

func send(p unsafe.Pointer) error {
	if n, _, err := procSendInput.Call(1, uintptr(p), unsafe.Sizeof(winInput{})); n != 1 {
		return mobiumerr.New(mobiumerr.NotPermitted, "Windows refused the input: %v", err)
	}
	return nil
}

func metric(i uintptr) int { n, _, _ := procGetSystemMetrics.Call(i); return int(int32(n)) }

const (
	mouseMove, mouseLeftDown, mouseLeftUp = 0x1, 0x2, 0x4
	mouseRightDown, mouseRightUp          = 0x8, 0x10
	mouseWheel, mouseHWheel               = 0x800, 0x1000
	mouseAbsolute                         = 0x8000 | 0x4000 // over every display
	keyExtended, keyUp, keyUnicode        = 0x1, 0x2, 0x4
)

func winMoveTo(x, y int) error {
	left, top, wide, high := metric(76), metric(77), metric(78), metric(79)
	at := func(v, from, size int) int32 { return int32(((v-from)*65536 + 32768) / max(size, 1)) }
	return send(unsafe.Pointer(&winInput{dx: at(x, left, wide), dy: at(y, top, high), flags: mouseMove | mouseAbsolute}))
}

func (w *realWin) press(x, y int, down, up uint32, hold time.Duration) error {
	return w.do(func() error { return clickNow(x, y, down, up, hold) })
}

func clickNow(x, y int, down, up uint32, hold time.Duration) error {
	if err := winMoveTo(x, y); err != nil {
		return err
	}
	time.Sleep(30 * time.Millisecond)
	if err := send(unsafe.Pointer(&winInput{flags: down})); err != nil {
		return err
	}
	time.Sleep(hold)
	err := send(unsafe.Pointer(&winInput{flags: up}))
	time.Sleep(50 * time.Millisecond)
	return err
}

// Click waits out the double-click time after the last one: Windows tells a
// double click by time and place alone, so a second single click sent soon
// after the first would open what it was only meant to select.
func (w *realWin) Click(x, y, count int) error {
	return w.do(func() error {
		ms, _, _ := procDoubleClickTime.Call()
		if wait := time.Until(w.clicked.Add(time.Duration(ms)*time.Millisecond + 20*time.Millisecond)); wait > 0 {
			time.Sleep(wait)
		}
		defer func() { w.clicked = time.Now() }()
		for i := 0; i < count; i++ {
			if err := clickNow(x, y, mouseLeftDown, mouseLeftUp, 50*time.Millisecond); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *realWin) Move(x, y int) error { return w.do(func() error { return winMoveTo(x, y) }) }

func (w *realWin) Pointer() (x, y int, err error) {
	err = w.do(func() error {
		var p struct{ x, y int32 }
		if ok, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
			return err
		}
		x, y = int(p.x), int(p.y)
		return nil
	})
	return x, y, err
}

func (w *realWin) LeftButton(down bool) error {
	flag := uint32(mouseLeftUp)
	if down {
		flag = mouseLeftDown
	}
	return w.do(func() error { return send(unsafe.Pointer(&winInput{flags: flag})) })
}

func (w *realWin) RightClick(x, y int) error {
	return w.press(x, y, mouseRightDown, mouseRightUp, 50*time.Millisecond)
}

func (w *realWin) Press(x, y int, d time.Duration) error {
	return w.press(x, y, mouseLeftDown, mouseLeftUp, d)
}

// wheelPixels is about how far one notch, 120, moves a list: three lines.
const wheelPixels = 48

func (w *realWin) Wheel(x, y, dx, dy int, d time.Duration) error {
	return w.do(func() error {
		if err := winMoveTo(x, y); err != nil {
			return err
		}
		scale := w.scaleNow()
		for _, axis := range []struct {
			by   int
			flag uint32
			sign int
		}{{dy, mouseWheel, 1}, {dx, mouseHWheel, -1}} {
			notches := int(float64(winAbs(axis.by))/(wheelPixels*scale) + 0.5)
			if notches == 0 && axis.by != 0 {
				notches = 1
			}
			step := 120 * axis.sign
			if axis.by < 0 {
				step = -step
			}
			for i := 0; i < notches; i++ {
				if err := send(unsafe.Pointer(&winInput{data: uint32(int32(step)), flags: axis.flag})); err != nil {
					return err
				}
				time.Sleep(max(10*time.Millisecond, d/time.Duration(notches)))
			}
		}
		return nil
	})
}

func key(vk uint16, flags uint32) error {
	// The arrows and the keys beside them are the extended ones.
	if vk >= 0x21 && vk <= 0x2E || vk == 0x5B {
		flags |= keyExtended
	}
	return send(unsafe.Pointer(&winKeyInput{kind: 1, vk: vk, flag: flags}))
}

func (w *realWin) Key(code uint16, mods []uint16) error {
	return w.do(func() error {
		var err error
		held := 0
		for _, m := range mods {
			if err = key(m, 0); err != nil {
				break
			}
			held++
		}
		if err == nil {
			if err = key(code, 0); err == nil {
				time.Sleep(20 * time.Millisecond)
				err = key(code, keyUp)
			}
		}
		// Every modifier pressed is let go, whatever failed.
		for i := held - 1; i >= 0; i-- {
			if e := key(mods[i], keyUp); err == nil {
				err = e
			}
		}
		time.Sleep(30 * time.Millisecond)
		return err
	})
}

func (w *realWin) Text(s string) error {
	return w.do(func() error {
		for _, u := range utf16.Encode([]rune(s)) {
			if u == '\n' {
				if err := key(0x0D, 0); err != nil {
					return err
				}
				if err := key(0x0D, keyUp); err != nil {
					return err
				}
				continue
			}
			for _, f := range []uint32{keyUnicode, keyUnicode | keyUp} {
				if err := send(unsafe.Pointer(&winKeyInput{kind: 1, scan: u, flag: f})); err != nil {
					return err
				}
			}
			time.Sleep(4 * time.Millisecond)
		}
		return nil
	})
}

func (w *realWin) scaleNow() float64 {
	h, _, _ := procGetForeground.Call()
	if d, _, _ := procGetDpiForWindow.Call(h); d != 0 {
		return float64(d) / 96
	}
	return 1
}

func (w *realWin) Scale() (s float64) {
	s = 1
	_ = w.do(func() error { s = w.scaleNow(); return nil })
	return s
}

func (w *realWin) Screen() (r uitree.Rect) {
	_ = w.do(func() error {
		r = uitree.Rect{X1: metric(76), Y1: metric(77)}
		r.X2, r.Y2 = r.X1+metric(78), r.Y1+metric(79)
		return nil
	})
	return r
}

// Screenshot asks the window in front to draw itself, so no other app's
// window is in the picture.
func (w *realWin) Screenshot(pid uint32) (out []byte, x, y int, err error) {
	err = w.do(func() error {
		hwnd, _, _ := procGetForeground.Call()
		if hwnd == 0 || ownerOf(hwnd) != pid {
			return mobiumerr.New(mobiumerr.DeviceNotReady, "the app in front changed while it was captured")
		}
		var r struct{ Left, Top, Right, Bottom int32 }
		_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		width, height := int(r.Right-r.Left), int(r.Bottom-r.Top)
		if width <= 0 || height <= 0 {
			return mobiumerr.New(mobiumerr.DeviceNotReady, "the window in front has no size")
		}
		head := struct {
			size                     uint32
			w, h                     int32
			planes, bits             uint16
			comp, image              uint32
			xppm, yppm               int32
			used, important, palette uint32
		}{size: 40, w: int32(width), h: int32(-height), planes: 1, bits: 32}
		screen, _, _ := procGetDC.Call(0)
		defer func() { _, _, _ = procReleaseDC.Call(0, screen) }()
		dc, _, _ := procCreateDC.Call(screen)
		defer func() { _, _, _ = procDeleteDC.Call(dc) }()
		var bits unsafe.Pointer
		bmp, _, e := procCreateDIB.Call(dc, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bmp == 0 {
			return mobiumerr.New(mobiumerr.Internal, "make a bitmap: %v", e)
		}
		defer func() { _, _, _ = procDeleteObject.Call(bmp) }()
		old, _, _ := procSelectObject.Call(dc, bmp)
		defer func() { _, _, _ = procSelectObject.Call(dc, old) }()
		if ok, _, e := procPrintWindow.Call(hwnd, dc, 2); ok == 0 { // PW_RENDERFULLCONTENT
			return mobiumerr.New(mobiumerr.Internal, "capture the window: %v", e)
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		src := unsafe.Slice((*byte)(bits), width*height*4)
		for i := 0; i < len(src); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = src[i+2], src[i+1], src[i], 0xFF
		}
		// The window's rectangle includes an invisible border to resize it by.
		var f struct{ Left, Top, Right, Bottom int32 }
		crop := img.Bounds()
		if hr, _, _ := procDwmGetAttribute.Call(hwnd, 9, uintptr(unsafe.Pointer(&f)), 16); hr == 0 {
			crop = image.Rect(int(f.Left-r.Left), int(f.Top-r.Top), int(f.Right-r.Left), int(f.Bottom-r.Top)).Intersect(crop)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img.SubImage(crop)); err != nil {
			return mobiumerr.New(mobiumerr.Internal, "encode the screenshot: %v", err)
		}
		// The corner the picture was cut at, not the border's.
		out, x, y = buf.Bytes(), int(r.Left)+crop.Min.X, int(r.Top)+crop.Min.Y
		return nil
	})
	return out, x, y, err
}

func shellOpen(what string) error {
	file, err := windows.UTF16PtrFromString(what)
	if err != nil {
		return mobiumerr.New(mobiumerr.InvalidArgument, "open %q: %v", what, err)
	}
	if err := windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return mobiumerr.New(mobiumerr.InvalidArgument, "open %q: %v", what, err)
	}
	return nil
}

// Launch starts a program by its path, or by a name it registered as the Run
// box knows it. The registered path is read here: ShellExecute did not find a
// name under the user's own App Paths.
func (w *realWin) Launch(app string) error {
	path := app
	if !strings.ContainsAny(app, `\/`) {
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+winAppName(app), registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			p, _, err := k.GetStringValue("")
			_ = k.Close()
			if err == nil && p != "" {
				path = strings.Trim(p, `"`)
				break
			}
		}
	}
	return w.do(func() error { return shellOpen(path) })
}
func (w *realWin) OpenURL(url string) error { return w.do(func() error { return shellOpen(url) }) }

// pidsOf lists this session's processes of a program.
func pidsOf(app string) map[uint32]bool {
	out := map[uint32]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var mine uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mine)
	p := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		var session uint32
		if strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), app) &&
			windows.ProcessIdToSessionId(p.ProcessID, &session) == nil && session == mine {
			out[p.ProcessID] = true
		}
	}
	return out
}

func (w *realWin) Running(app string) bool { return len(pidsOf(app)) > 0 }

// Activate brings a program's front window to the front. Windows lets only
// the process behind the last input do so; a key that does nothing is one.
func (w *realWin) Activate(app string) error {
	return w.do(func() error {
		pids := pidsOf(app)
		hs := windowsOf(func(p uint32) bool { return pids[p] })
		if len(hs) == 0 {
			return mobiumerr.New(mobiumerr.DeviceNotReady, "%s has no window yet", app)
		}
		if small, _, _ := procIsIconic.Call(hs[0]); small != 0 {
			_, _, _ = procShowWindow.Call(hs[0], 9) // SW_RESTORE
		}
		if err := send(unsafe.Pointer(&winKeyInput{kind: 1, vk: 0xFC, flag: keyUp})); err != nil {
			return err
		}
		_, _, _ = procSetForeground.Call(hs[0])
		front, _, _ := procGetForeground.Call()
		if front == hs[0] || front == 0 {
			return nil
		}
		// A notification that has the keyboard keeps it from a window that
		// asks, and gives it to one that is clicked: OneDrive's did.
		return clickTitle(hs[0])
	})
}

// clickTitle clicks a window's title bar, left of its buttons and where
// nothing else is over it.
func clickTitle(hwnd uintptr) error {
	var r struct{ Left, Top, Right, Bottom int32 }
	_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	y := int(r.Top) + 14
	for x := int(r.Left) + 80; x < int(r.Right)-200; x += 40 {
		if h, _, _ := procWindowFromPoint.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32)); h != hwnd {
			continue
		}
		return clickNow(x, y, mouseLeftDown, mouseLeftUp, 50*time.Millisecond)
	}
	return nil
}

// Quit asks a program's windows to close, and ends it when it has not gone
// in three seconds: one that asks "save changes?" would never go.
func (w *realWin) Quit(app string) error {
	pids := pidsOf(app)
	if len(pids) == 0 {
		return nil
	}
	for _, h := range windowsOf(func(p uint32) bool { return pids[p] }) {
		if owner, _, _ := procGetWindow.Call(h, 4); owner == 0 {
			_, _, _ = procPostMessage.Call(h, 0x10, 0, 0) // WM_CLOSE
		}
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if !w.Running(app) {
			return nil
		}
	}
	for pid := range pidsOf(app) {
		p, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			return mobiumerr.New(mobiumerr.NotPermitted, "end %s: %v", app, err)
		}
		_ = windows.TerminateProcess(p, 1)
		_ = windows.CloseHandle(p)
	}
	return nil
}
