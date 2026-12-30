// Package webview attaches to the Chrome DevTools Protocol endpoints Android
// WebViews expose, so a hybrid app's web content can be mapped and acted on
// with the same refs as its native shell.
//
// The original plan was to hand a WebView to vibium and reuse its element
// commands unchanged. That does not work: vibium speaks WebDriver BiDi and
// nothing else, while an Android WebView exposes CDP 1.3 and has no BiDi
// endpoint at all (`GET /session` on the devtools socket returns 404). So the
// small slice of CDP that mobium needs — evaluate an expression, read the
// layout metrics — is implemented here instead.
//
// Only reading is done over CDP. Taps still go through the native driver,
// which already knows how to touch a point, so none of CDP's input domain is
// needed and a web element is acted on exactly like a native one.
package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Socket is a devtools endpoint published by an app on the device.
type Socket struct {
	// Name is the abstract socket name, e.g. "webview_devtools_remote_1508".
	Name string
	// Package is the owning app when the socket name reveals it.
	Package string
	// PID is the owning process when the socket name carries it.
	PID string
	// Frozen is a process Android's cached-apps freezer holds: its socket
	// accepts a connection and never answers it (CHALLENGES 379).
	Frozen bool
}

// Context is one attachable web target inside an app.
type Context struct {
	// ID is the name an agent switches to, e.g. "WEBVIEW_com.example".
	ID     string `json:"id"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Socket string `json:"-"`
	// TargetID is the page's CDP target id, which CloseTarget takes. Stable
	// for the page's life, where ID is a position in the listing.
	TargetID string `json:"-"`
	// Base is ID without its number: WEBVIEW_ and the owning app. A caller
	// that keeps names stable across listings numbers from it.
	Base string `json:"-"`
	// WSURL is the CDP WebSocket for this target.
	WSURL string `json:"-"`
	// App is the application the page belongs to, where the platform says.
	App string `json:"-"`
	// Behind says the platform reports the page's application is not the one
	// in front, so the page is not on screen and nothing can aim a tap into
	// it: coordinates come from the WebView the front app shows. iOS only,
	// from WebKit's own active flag.
	Behind bool `json:"-"`
}

// NativeContext is the name of the native, non-web context.
const NativeContext = "NATIVE_APP"

var socketRe = regexp.MustCompile(`@(webview_devtools_remote_(\S+)|chrome_devtools_remote(?:_(\S+))?)`)

// Sockets lists the devtools sockets currently open on the device.
//
// /proc/net/unix is the only place these are enumerable; there is no adb
// command for it.
func Sockets(ctx context.Context, adb *device.ADB) ([]Socket, error) {
	out, err := adb.Shell(ctx, "cat", "/proc/net/unix")
	if err != nil {
		return nil, fmt.Errorf("list devtools sockets: %w", err)
	}

	seen := map[string]bool{}
	var sockets []Socket
	for _, m := range socketRe.FindAllStringSubmatch(string(out), -1) {
		name := m[1]
		if seen[name] {
			continue
		}
		seen[name] = true

		s := Socket{Name: name}
		// A WebView socket is suffixed with the owning pid; Chrome's is not.
		if suffix := m[2]; suffix != "" {
			s.PID = suffix
		} else if _, err := strconv.Atoi(m[3]); err == nil {
			s.PID = m[3] // a browser that found the plain name taken
		}
		sockets = append(sockets, s)
	}
	sort.Slice(sockets, func(i, j int) bool { return sockets[i].Name < sockets[j].Name })
	frozen := frozenPIDs(ctx, adb, sockets)
	for i := range sockets {
		owner := sockets[i].PID
		if owner == "" {
			owner = browserOwner
		}
		sockets[i].Frozen = frozen[owner]
	}
	return sockets, nil
}

// browsers are the apps that publish chrome_devtools_remote, whose name does
// not say which process holds it.
const browsers = "com.android.chrome com.chrome.beta com.chrome.dev com.chrome.canary org.chromium.chrome " +
	"com.microsoft.emmx com.brave.browser com.opera.browser com.vivaldi.browser com.kiwibrowser.browser"

// browserOwner is their key in frozenPIDs' answer.
const browserOwner = "browser"

// frozenPIDs reads, in one shell call, which of the sockets' processes the
// cached-apps freezer holds. On the Android 15 emulator a WebView in the
// Google app's :search process, cached and frozen, took each GET to its
// socket to the 10 s timeout, and after a few such listings adbd stopped
// answering at all, so the nightly's emulator had to be killed (CHALLENGES
// 379). A frozen process is not one an agent can be looking at, so its
// socket is left alone. Where the cgroup file cannot be read nothing is
// frozen, which is how it was before. A browser's socket counts as frozen
// when every browser running is (CHALLENGES 515).
func frozenPIDs(ctx context.Context, adb *device.ADB, sockets []Socket) map[string]bool {
	var pids []string
	browser := false
	for _, s := range sockets {
		if s.PID != "" {
			pids = append(pids, s.PID)
		} else {
			browser = true
		}
	}
	frozen := map[string]bool{}
	if len(sockets) == 0 {
		return frozen
	}
	// Newer Android keeps it under apps/ (CHALLENGES 551).
	const state = `$(cat /sys/fs/cgroup/uid_*/pid_$p/cgroup.freeze /sys/fs/cgroup/*/uid_*/pid_$p/cgroup.freeze 2>/dev/null)`
	var script []string
	if len(pids) > 0 {
		script = append(script, "for p in "+strings.Join(pids, " ")+`; do echo "$p `+state+`"; done`)
	}
	if browser {
		script = append(script, "for p in $(pidof "+browsers+"); do echo \"browser "+state+"\"; done")
	}
	out, err := adb.Shell(ctx, strings.Join(script, "; "))
	if err != nil {
		return frozen
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		was, seen := frozen[f[0]]
		frozen[f[0]] = len(f) == 2 && f[1] == "1" && (was || !seen)
	}
	return frozen
}

// listTimeout bounds the HTTP calls to a forwarded devtools socket.
const listTimeout = 10 * time.Second

// target is one entry of /json/list.
type target struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// version is /json/version, which names the owning app.
type version struct {
	AndroidPackage string `json:"Android-Package"`
	Browser        string `json:"Browser"`
}

// Contexts enumerates every attachable web context on the device.
//
// Each socket is forwarded, queried and unforwarded in turn: leaving a forward
// per socket in place would leak a host port for every WebView the device ever
// opens.
func Contexts(ctx context.Context, adb *device.ADB) ([]Context, error) {
	sockets, err := Sockets(ctx, adb)
	if err != nil {
		return nil, err
	}

	var out []Context
	for _, s := range sockets {
		if s.Frozen {
			continue
		}
		_, found, err := contextsOn(ctx, adb, s, 2*listTimeout)
		if err != nil {
			// One unreachable socket must not hide the others: a WebView can
			// disappear between listing and querying.
			continue
		}
		out = append(out, found...)
	}
	return out, nil
}

// ContextsOf is Contexts for one app: only the sockets its name or its
// process owns are asked. Every socket answers slowly enough to matter —
// a Pixel 8 Pro with seven Chrome pages open behind an app took 20 seconds
// to list them all — and a question about the app in front needs none of
// the others (CHALLENGES 347). None found is no contexts, not an error.
func ContextsOf(ctx context.Context, adb *device.ADB, pkg string) ([]Context, error) {
	sockets, err := Sockets(ctx, adb)
	if err != nil {
		return nil, err
	}
	pids := map[string]bool{}
	if out, perr := adb.Shell(ctx, "pidof", pkg); perr == nil {
		for _, p := range strings.Fields(string(out)) {
			pids[p] = true
		}
	}
	var out []Context
	for _, s := range sockets {
		if s.Frozen || s.Package != pkg && (s.PID == "" || !pids[s.PID]) {
			continue
		}
		_, found, err := contextsOn(ctx, adb, s, 2*listTimeout)
		if err != nil {
			continue
		}
		out = append(out, found...)
	}
	return out, nil
}

// ErrAsleep is a browser that Android holds, or that is not running: it
// answers nothing until it is brought to the front.
var ErrAsleep = mobiumerr.New(mobiumerr.DeviceServer, "the browser is frozen or not running")

// PagesOf lists the pages of one running browser. An error means it did not
// say, as while it is frozen, starting or gone: then it may hold any pages,
// which is not the same as none (CHALLENGES 554). wait bounds each
// socket's answer.
func PagesOf(ctx context.Context, adb *device.ADB, pkg string, wait time.Duration) ([]Context, error) {
	sockets, err := Sockets(ctx, adb)
	if err != nil {
		return nil, err
	}
	out, err := adb.Shell(ctx, "pidof", pkg)
	pids := strings.Fields(string(out))
	if err != nil || len(pids) == 0 {
		return nil, ErrAsleep
	}
	var pages []Context
	answered := false
	for _, s := range sockets {
		if s.PID != "" && !slices.Contains(pids, s.PID) {
			continue
		}
		if s.Frozen {
			return nil, ErrAsleep
		}
		app, found, err := contextsOn(ctx, adb, s, wait)
		if app != "" && app != pkg {
			continue // another browser's
		}
		if err != nil {
			return nil, err
		}
		if app == pkg {
			pages, answered = append(pages, found...), true
		}
	}
	if !answered {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "%s did not list its pages", pkg)
	}
	return pages, nil
}

// contextsOn lists a socket's pages, and the app that says it owns them.
func contextsOn(ctx context.Context, adb *device.ADB, s Socket, wait time.Duration) (app string, pages []Context, err error) {
	port, err := adb.ForwardAbstract(ctx, s.Name)
	if err != nil {
		return "", nil, err
	}
	defer adb.RemoveForward(context.WithoutCancel(ctx), port)
	// Not the context the forward is removed with, which must outlive it.
	ask, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	pkg := s.Package
	if v, err := getJSON[version](ask, base+"/json/version"); err == nil && v.AndroidPackage != "" {
		pkg = v.AndroidPackage
	}

	targets, err := getJSON[[]target](ask, base+"/json/list")
	if err != nil {
		return pkg, nil, err
	}

	name := pkg
	if name == "" {
		name = strings.TrimPrefix(s.Name, "webview_devtools_remote_")
	}

	var out []Context
	for i, t := range *targets {
		if t.Type != "page" || t.WebSocketDebuggerURL == "" {
			continue
		}
		id := "WEBVIEW_" + name
		if i > 0 {
			id = fmt.Sprintf("%s_%d", id, i)
		}
		out = append(out, Context{
			ID:       id,
			Title:    t.Title,
			URL:      t.URL,
			Socket:   s.Name,
			TargetID: t.ID,
			Base:     "WEBVIEW_" + name,
			App:      pkg,
			// The URL embeds the port this forward used, which is torn down
			// on return; Attach re-forwards and rewrites it.
			WSURL: t.WebSocketDebuggerURL,
		})
	}
	// Android lists a page loaded from a string with a base URL as
	// about:blank for its whole life, while the page itself is at that base
	// (CHALLENGES 440): such a page is asked where it is.
	for i := range out {
		if out[i].URL != "" && out[i].URL != "about:blank" {
			continue
		}
		u, err := url.Parse(out[i].WSURL)
		if err != nil {
			continue
		}
		u.Host = "127.0.0.1:" + strconv.Itoa(port)
		if href, title, ok := pageAddress(ctx, u.String()); ok {
			out[i].URL, out[i].Title = href, title
		}
	}
	return pkg, out, nil
}

// pageAddress asks the page at a CDP WebSocket for its location and title,
// briefly: a page that does not answer keeps what the listing said.
func pageAddress(ctx context.Context, ws string) (href, title string, ok bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, resp, err := (&websocket.Dialer{HandshakeTimeout: 2 * time.Second}).DialContext(ctx, ws, nil)
	if resp != nil {
		resp.Body.Close()
	}
	if err != nil {
		return "", "", false
	}
	s := &Session{conn: conn}
	defer s.Close()
	raw, err := s.Evaluate(ctx, "JSON.stringify([location.href, document.title])")
	if err != nil {
		return "", "", false
	}
	var v []string
	if json.Unmarshal([]byte(raw), &v) != nil || len(v) != 2 || v[0] == "" || v[0] == "about:blank" {
		return "", "", false
	}
	return v[0], v[1], true
}

// CloseTarget closes one page — a browser tab — by its target id, through
// the devtools endpoint that published it. Chrome answers /json/close with
// "Target is closing"; an id it does not know is an error, so a tab already
// gone says so rather than passing silently.
func CloseTarget(ctx context.Context, adb *device.ADB, socket, targetID string) error {
	port, err := adb.ForwardAbstract(ctx, socket)
	if err != nil {
		return err
	}
	defer adb.RemoveForward(context.WithoutCancel(ctx), port)
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("http://127.0.0.1:%d/json/close/%s", port, targetID), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return mobiumerr.New(mobiumerr.DeviceServer, "closing tab %s: %s %s", targetID, resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func getJSON[T any](ctx context.Context, url string) (*T, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, mobiumerr.New(mobiumerr.DeviceServer, "GET %s: %s", url, resp.Status)
	}

	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	return &v, nil
}
