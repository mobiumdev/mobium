package device

import (
	"reflect"
	"testing"
)

// Shaped after an Android 17 emulator's dump: two toasts queued, one with a
// newline in its text, then the notification list, whose records must not
// be read as toasts.
const toastDump = `
Current Notification Manager state:
  Toast Queue:
    TextToastRecord{90288e0 2811:dev.mobium.mobiumapp/u0a245 isSystemToast=false token=android.os.BinderProxy@908b799 text=Saved draft 77 duration=0}
    TextToastRecord{1a2b3c4 2811:com.example.shop/u0a246 isSystemToast=false token=android.os.BinderProxy@11 text=Two
lines duration=1}
  
  Notification List:
    NotificationRecord(0x09fcfa5e: pkg=android user=UserHandle{-1} id=55 tag=null importance=2 key=-1|android|55|null|1000: Notification(channel=DEVELOPER))
`

func TestParseToastsReadsEachQueuedTextToast(t *testing.T) {
	got := parseToasts(toastDump)
	want := []Toast{
		{Package: "dev.mobium.mobiumapp", Text: "Saved draft 77"},
		{Package: "com.example.shop", Text: "Two\nlines"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseToasts = %#v, want %#v", got, want)
	}
}

func TestParseToastsWithNoQueueIsEmptyNotNil(t *testing.T) {
	got := parseToasts("Current Notification Manager state:\n  Notification List:\n")
	if got == nil || len(got) != 0 {
		t.Errorf("parseToasts = %#v, want an empty list", got)
	}
}
