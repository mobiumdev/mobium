package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/fakecmd"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// tabBrowser is a device whose Chrome has two tabs of the user's.
type tabBrowser struct {
	tabs   []string
	closed []string
	mute   bool   // answers nothing, as while it starts
	hangs  bool   // takes the question and never answers
	owner  string // the browser whose tabs these are
	log    string
	// freezer is the file its frozen state is read from.
	freezer string
}

func (b *tabBrowser) session(t *testing.T, launched, activities, frozen string) *session {
	if b.owner == "" {
		b.owner = "com.android.chrome"
	}
	b.tabs = []string{"USER1", "USER2"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, isClose := strings.CutPrefix(r.URL.Path, "/json/close/")
		switch {
		case b.hangs:
			<-r.Context().Done()
		case b.mute:
			w.WriteHeader(http.StatusServiceUnavailable)
		case isClose:
			b.closed = append(b.closed, id)
		case r.URL.Path == "/json/version":
			fmt.Fprintf(w, `{"Android-Package":%q}`, b.owner)
		default:
			var all []string
			for _, id := range b.tabs {
				all = append(all, fmt.Sprintf(`{"id":%q,"type":"page","url":"https://example.com/","webSocketDebuggerUrl":"ws://x/%s"}`, id, id))
			}
			fmt.Fprint(w, "["+strings.Join(all, ",")+"]")
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	dir := t.TempDir()
	b.log, b.freezer = filepath.Join(dir, "calls.log"), filepath.Join(dir, "freezer")
	if err := os.WriteFile(b.freezer, []byte("browser "+frozen+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOBIUM_ADB_PATH", fakecmd.Script(t, dir, "adb", "echo \"$@\" >> "+fakecmd.Path(b.log)+`
case "$*" in
  "devices -l") echo "List of devices attached"; echo "emulator-5554 device model:x" ;;
  *query-activities*"-d http: -p"*`+launched+`*) `+activities+` ;;
  *"cat /proc/net/unix"*) echo "0000: 00000002 00000000 00010000 0001 01 1 @chrome_devtools_remote" ;;
  *cgroup.freeze*) cat "`+fakecmd.Path(b.freezer)+`" ;;
  *pidof*) echo 100 ;;
  *forward*tcp:0*) echo `+u.Port()+` ;;
esac
`))
	was := tabsWait
	tabsWait = 300 * time.Millisecond
	t.Cleanup(func() { tabsWait = was })
	return &session{dev: &device.Device{Serial: "emulator-5554"}, driver: &buttonDriver{tree: &uitree.Tree{}}, backend: BackendUIA2, launched: launched}
}

const (
	aBrowser = "echo '1 activities found:'"
	noAnswer = "exit 1"
	anApp    = "echo 'No activities found'"
)

// Only a browser's tabs are listed before a link (CHALLENGES 552).
func TestTabsAreListedOnlyForABrowser(t *testing.T) {
	for _, c := range []struct {
		name, launched, activities string
		listed                     bool
	}{
		{"an app", "com.example", anApp, false},
		{"a browser", "com.android.chrome", aBrowser, true},
		{"no answer", "com.android.chrome", noAnswer, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := &tabBrowser{}
			before := (&Handlers{}).tabsBefore(context.Background(), b.session(t, c.launched, c.activities, "0"))
			calls, _ := os.ReadFile(b.log)
			if listed := strings.Contains(string(calls), "/proc/net/unix"); (before != nil) != c.listed || listed != c.listed {
				t.Errorf("before = %v, sockets listed = %v; want %v:\n%s", before, listed, c.listed, calls)
			}
		})
	}
}

// The end closes the link's tab, and never one the user had: a browser that
// did not list its tabs before the link has not said it had none
// (CHALLENGES 554).
func TestOnlyTheLinksTabIsClosed(t *testing.T) {
	for _, c := range []struct {
		name, frozen string
		mute         bool
		want         []string
	}{
		{"answers", "0", false, []string{"LINK"}},
		{"frozen", "1", false, nil},
		{"does not answer", "0", true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := &tabBrowser{mute: c.mute}
			s := b.session(t, "com.android.chrome", aBrowser, c.frozen)
			h, ctx := &Handlers{}, context.Background()
			before := h.tabsBefore(ctx, s)
			// The link brings the browser forward, and it answers again.
			b.mute, b.tabs = false, append(b.tabs, "LINK")
			if err := os.WriteFile(b.freezer, []byte("browser 0\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			h.trackOpenedTabs(ctx, s, "com.android.chrome", before)
			h.closeOpenedTabs(ctx, s)
			if !slices.Equal(b.closed, c.want) {
				t.Errorf("closed %v, want %v", b.closed, c.want)
			}
		})
	}
}

// Tabs that turn up together were not all the link's.
func TestTabsListedLateAreNotTheLinks(t *testing.T) {
	b := &tabBrowser{}
	s := b.session(t, "com.android.chrome", aBrowser, "0")
	h, ctx := &Handlers{}, context.Background()
	all := b.tabs
	b.tabs = nil
	before := h.tabsBefore(ctx, s)
	b.tabs = append(all, "LINK")
	h.trackOpenedTabs(ctx, s, "com.android.chrome", before)
	if h.closeOpenedTabs(ctx, s); before == nil || len(b.closed) != 0 {
		t.Errorf("before = %v, closed %v; want a list, and none closed", before, b.closed)
	}
}

// A browser that cannot or does not list its tabs is not known to have none,
// and is not waited for past the limit.
func TestABrowserThatDoesNotListItsTabs(t *testing.T) {
	for _, c := range []struct {
		name, frozen string
		b            tabBrowser
		most         time.Duration
	}{
		{"frozen", "1", tabBrowser{}, 2 * time.Second},
		{"hangs", "0", tabBrowser{hangs: true}, 6 * time.Second},
		{"another browser answers", "0", tabBrowser{owner: "org.chromium.chrome"}, 6 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := c.b.session(t, "com.android.chrome", aBrowser, c.frozen)
			tabsWait = 3 * time.Second
			start := time.Now()
			if before := (&Handlers{}).tabsBefore(context.Background(), s); before != nil {
				t.Errorf("before = %v, want not known", before)
			}
			if took := time.Since(start); took > c.most {
				t.Errorf("took %s, want under %s", took, c.most)
			}
		})
	}
}
