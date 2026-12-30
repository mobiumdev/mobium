package device

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// heardGrayBox is a gray box whose app, process 1, has said it is on.
func heardGrayBox() *GrayBox {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	return g
}

// An app launched with the gray box before this one is still running, and
// says so as it leaves the screen. Its lines answered for the new app, which
// has no library. CHALLENGES 561.
func TestGrayBoxHearsOnlyTheLaunchedApp(t *testing.T) {
	g := heardGrayBox()
	g.Reset()
	for _, line := range []string{"away", "lift", "still busy=1", "busy=1 tag=old", "back", "biometric asking kind=face"} {
		g.Feed("MOBIUM-GRAYBOX "+line, 1, time.Now())
	}
	if g.On() {
		t.Fatal("the app launched before answered for the one launched now")
	}
	g.Feed("MOBIUM-GRAYBOX on", 2, time.Now())
	g.Feed("MOBIUM-GRAYBOX still busy=1", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX away", 1, time.Now())
	if w, err := g.AwaitIdle(context.Background(), Previous{}, time.Second); err != nil || w.Unwaited != "" || len(w.Busy) != 0 {
		t.Errorf("the old app's work was taken for the new one's: %+v, %v", w, err)
	}
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=new", 2, time.Now())
	if _, err := g.AwaitIdle(context.Background(), Previous{}, 100*time.Millisecond); err == nil {
		t.Error("the launched app's own work was not waited for")
	}
}

func TestGrayBoxIgnoresOtherLines(t *testing.T) {
	g := NewGrayBox()
	g.Feed("SpringBoard: something else", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX nonsense t=1", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX busy=x tag=a", 1, time.Now())
	if g.On() {
		t.Fatal("a line that is not the library's turned the gray box on")
	}
	g.Feed("MOBIUM-GRAYBOX on t=1791244770773", 1, time.Now())
	if !g.On() {
		t.Fatal("the library's first line did not turn the gray box on")
	}
}

func TestGrayBoxWaitsOutWork(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=quiet t=1", 1, time.Now())
	go func() {
		time.Sleep(300 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=quiet t=2", 1, time.Now())
	}()
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Waited < 250*time.Millisecond {
		t.Errorf("returned after %s, before the work finished", w.Waited)
	}
	if len(w.Busy) != 1 || w.Busy[0] != "quiet" {
		t.Errorf("busy = %v, want [quiet]", w.Busy)
	}
}

// A tap's busy line arrives just after its lift; until the grace after the
// lift has passed, a count of zero is not yet to be trusted.
func TestGrayBoxWaitsTheGraceAfterALift(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX lift t=1", 1, time.Now())
	go func() {
		time.Sleep(20 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=1 tag=late t=2", 1, time.Now())
		time.Sleep(200 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=late t=3", 1, time.Now())
	}()
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Waited < 200*time.Millisecond || len(w.Busy) != 1 {
		t.Errorf("waited %s for %v: the busy line after the lift was missed", w.Waited, w.Busy)
	}
}

func TestGrayBoxIdleAtOnceWhenQuiet(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now().Add(-time.Second))
	w, err := g.AwaitIdle(context.Background(), Previous{End: time.Now().Add(-time.Second)}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Waited > 20*time.Millisecond {
		t.Errorf("an idle app was waited for %s", w.Waited)
	}
}

func TestGrayBoxNamesWorkThatNeverEnds(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=poll", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX busy=2 tag=upload", 1, time.Now())
	w, err := g.AwaitIdle(context.Background(), Previous{}, 200*time.Millisecond)
	var me *mobiumerr.Error
	if !errors.As(err, &me) || me.Code != mobiumerr.Timeout {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if len(w.Busy) != 2 || w.Busy[0] != "poll" || w.Busy[1] != "upload" {
		t.Errorf("busy = %v, want [poll upload]", w.Busy)
	}
}

func TestGrayBoxResetForgets(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=a", 1, time.Now())
	g.Reset()
	if g.On() {
		t.Error("a reset gray box still reads as heard")
	}
	if _, err := g.AwaitIdle(context.Background(), Previous{}, 100*time.Millisecond); err != nil {
		t.Errorf("work from before the relaunch is still waited for: %v", err)
	}
}

// Busy is a lease: an app that stops restating it — crashed holding the
// work, or suspended — is not waited on past the lease, and the wait says so.
func TestGrayBoxBusyLeaseRunsOut(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=doomed", 1, time.Now())
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Unwaited == "" || !strings.Contains(w.Unwaited, "doomed") {
		t.Errorf("not waited = %q, want the lease's end naming doomed", w.Unwaited)
	}
	if w.Waited < grayBoxLease-100*time.Millisecond || w.Waited > grayBoxLease+500*time.Millisecond {
		t.Errorf("waited %s, want about the lease, %s", w.Waited, grayBoxLease)
	}
}

// A lease restated is held: still lines keep the wait going past the lease.
func TestGrayBoxStillHoldsTheLease(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=long", 1, time.Now())
	stop := make(chan struct{})
	go func() {
		for i := 0; i < 6; i++ {
			time.Sleep(400 * time.Millisecond)
			g.Feed("MOBIUM-GRAYBOX still busy=1", 1, time.Now())
		}
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=long", 1, time.Now())
		close(stop)
	}()
	w, err := g.AwaitIdle(context.Background(), Previous{}, 10*time.Second)
	<-stop
	if err != nil || w.Unwaited != "" {
		t.Fatalf("w=%+v err=%v: a restated lease was given up", w, err)
	}
	if w.Waited < 2*time.Second {
		t.Errorf("waited %s, want the whole of the work", w.Waited)
	}
}

func TestGrayBoxAwayIsNotWaitedOn(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=quiet", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX away", 1, time.Now())
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil || !strings.Contains(w.Unwaited, "background") || w.Waited > 100*time.Millisecond {
		t.Fatalf("w=%+v err=%v: an app in the background was waited on", w, err)
	}
	g.Feed("MOBIUM-GRAYBOX back", 1, time.Now())
	if w, _ := g.AwaitIdle(context.Background(), Previous{}, 200*time.Millisecond); w.Unwaited != "" {
		t.Errorf("back in front and still not waited on: %q", w.Unwaited)
	}
}

// A process starting over holds nothing the last one did.
func TestGrayBoxOnForgetsTheLastProcess(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=2 tag=a", 1, time.Now())
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	w, err := g.AwaitIdle(context.Background(), Previous{}, time.Second)
	if err != nil || w.Waited > 100*time.Millisecond {
		t.Fatalf("w=%+v err=%v: work from before a restart was waited on", w, err)
	}
}

// A tap on a button in an alert lifts in the alert's own window, which the
// library does not watch: with no lift during an action, the grace counts
// from the action's end.
func TestGrayBoxGraceAfterAnActionWithNoLift(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	start := time.Now().Add(-300 * time.Millisecond)
	prev := Previous{Start: start, End: time.Now(), Acted: true}
	go func() {
		time.Sleep(80 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=1 tag=alert", 1, time.Now())
		time.Sleep(300 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=alert", 1, time.Now())
	}()
	w, err := g.AwaitIdle(context.Background(), prev, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Waited < 300*time.Millisecond || len(w.Busy) != 1 {
		t.Errorf("waited %s for %v: work announced 80ms after an action with no lift was missed", w.Waited, w.Busy)
	}
	// A read cannot have started work: no grace after it.
	g2 := NewGrayBox()
	g2.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	w2, _ := g2.AwaitIdle(context.Background(), Previous{Start: start, End: time.Now(), Acted: false}, time.Second)
	if w2.Waited > grayBoxDelivery+30*time.Millisecond {
		t.Errorf("waited %s after a read", w2.Waited)
	}
}

func TestGrayBoxDeafIsSaid(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=quiet", 1, time.Now())
	g.Deaf("logcat stopped")
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil || !strings.Contains(w.Unwaited, "logcat stopped") {
		t.Fatalf("w=%+v err=%v", w, err)
	}
	g.Hearing()
	if w, _ := g.AwaitIdle(context.Background(), Previous{}, 100*time.Millisecond); strings.Contains(w.Unwaited, "logcat") {
		t.Errorf("still deaf after hearing: %q", w.Unwaited)
	}
}

// A stream regained after a drop: work in flight restates itself and is
// waited out; a count held from before the gap is not trusted either way.
func TestGrayBoxRegainedStreamWaitsForTheNextWord(t *testing.T) {
	g := heardGrayBox()
	g.Feed("MOBIUM-GRAYBOX busy=1 tag=quiet", 1, time.Now())
	g.Deaf("the phone's log stream stopped")
	g.Hearing()
	go func() {
		time.Sleep(400 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX still busy=1", 1, time.Now())
		time.Sleep(500 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=quiet", 1, time.Now())
	}()
	w, err := g.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil || w.Unwaited != "" || !w.Regained {
		t.Fatalf("w=%+v err=%v", w, err)
	}
	if w.Waited < 850*time.Millisecond {
		t.Errorf("waited %s: work restated after the gap was not waited out", w.Waited)
	}

	// Work that finished during the gap: idle once the app has had time
	// to say otherwise, not held until a stale lease runs out.
	g2 := heardGrayBox()
	g2.Feed("MOBIUM-GRAYBOX busy=1 tag=quiet", 1, time.Now())
	g2.Deaf("dropped")
	g2.Hearing()
	w2, err := g2.AwaitIdle(context.Background(), Previous{}, 5*time.Second)
	if err != nil || w2.Unwaited != "" || !w2.Regained {
		t.Fatalf("w2=%+v err=%v", w2, err)
	}
	if w2.Waited < grayBoxRecover-50*time.Millisecond || w2.Waited > grayBoxRecover+300*time.Millisecond {
		t.Errorf("waited %s, want about %s", w2.Waited, grayBoxRecover)
	}
	// And only once: the next wait is not held again.
	if w3, _ := g2.AwaitIdle(context.Background(), Previous{}, time.Second); w3.Regained || w3.Waited > 100*time.Millisecond {
		t.Errorf("the regained wait repeated: %+v", w3)
	}
}

// A hook's answer is read from its line, the library's own " t=" stamp left
// off, and collected once.
func TestGrayBoxHookAnswers(t *testing.T) {
	g := heardGrayBox()
	g.Feed(`MOBIUM-GRAYBOX hook id=k1 ok {"shown":true,"note":"a b t=c"} t=1791264643646`, 1, time.Now())
	g.Feed(`MOBIUM-GRAYBOX hook id=k2 error no hook named nosuch; registered: screen, signIn t=1791264643700`, 1, time.Now())
	a, err := g.AwaitAnswer(context.Background(), "k1", time.Second)
	if err != nil || !a.OK || a.Payload != `{"shown":true,"note":"a b t=c"}` {
		t.Fatalf("k1: %+v %v", a, err)
	}
	b, err := g.AwaitAnswer(context.Background(), "k2", time.Second)
	if err != nil || b.OK || b.Payload != "no hook named nosuch; registered: screen, signIn" {
		t.Fatalf("k2: %+v %v", b, err)
	}
	if _, err := g.AwaitAnswer(context.Background(), "k1", 50*time.Millisecond); err == nil {
		t.Error("an answer was collected twice")
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		g.Feed(`MOBIUM-GRAYBOX hook id=k3 ok "shown" t=1`, 1, time.Now())
	}()
	if c, err := g.AwaitAnswer(context.Background(), "k3", time.Second); err != nil || c.Payload != `"shown"` {
		t.Fatalf("k3: %+v %v", c, err)
	}
	var me *mobiumerr.Error
	if _, err := g.AwaitAnswer(context.Background(), "never", 50*time.Millisecond); !errors.As(err, &me) || me.Code != mobiumerr.Timeout {
		t.Errorf("no answer: %v, want a timeout", err)
	}
}

// An alert's button is handled after the alert has gone: the busy line comes
// later than the lift's grace, but within the action's own. The grace runs
// from the later of the two.
func TestGrayBoxGraceRunsFromTheActionsEndToo(t *testing.T) {
	g := NewGrayBox()
	g.Feed("MOBIUM-GRAYBOX on", 1, time.Now())
	start := time.Now().Add(-400 * time.Millisecond)
	g.Feed("MOBIUM-GRAYBOX lift", 1, start.Add(50*time.Millisecond))
	prev := Previous{Start: start, End: time.Now(), Acted: true}
	go func() {
		time.Sleep(100 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=1 tag=alert", 1, time.Now())
		time.Sleep(300 * time.Millisecond)
		g.Feed("MOBIUM-GRAYBOX busy=0 tag=alert", 1, time.Now())
	}()
	w, err := g.AwaitIdle(context.Background(), prev, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if w.Waited < 350*time.Millisecond || len(w.Busy) != 1 {
		t.Errorf("waited %s for %v: work announced after the lift's grace but within the action's was missed", w.Waited, w.Busy)
	}
}
