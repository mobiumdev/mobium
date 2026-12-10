package mobiumdriver

import (
	"context"

	"github.com/mobiumdev/mobium/internal/device"
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Toasts is implemented by backends that can read the system toasts on
// screen. Android has them; iOS has none, and a toast an app draws itself is
// on the screen like any other text.
//
// Toasts reads only app's toasts when app is set. A real phone's toasts are
// its owner's, so there a read without app is refused, as the shade's is
// (CHALLENGES 420).
type Toasts interface {
	Toasts(ctx context.Context, app string) ([]device.Toast, error)
}

type toastQueue interface {
	IsEmulator(context.Context) bool
	Toasts(context.Context) ([]device.Toast, error)
}

func androidToasts(ctx context.Context, adb toastQueue, app string) ([]device.Toast, error) {
	if app == "" && !adb.IsEmulator(ctx) {
		return nil, PrivateToastsError()
	}
	list, err := adb.Toasts(ctx)
	if err != nil {
		return nil, err
	}
	if app == "" {
		return list, nil
	}
	out := []device.Toast{}
	for _, t := range list {
		if t.Package == app {
			out = append(out, t)
		}
	}
	return out, nil
}

// PrivateToastsError refuses to read every app's toasts on a real phone.
func PrivateToastsError() error {
	return mobiumerr.New(mobiumerr.InvalidArgument, "a real phone's toasts are its owner's, so "+
		"they are read one app at a time: name the app whose toasts to read").
		WithRemedy("pass app with the package whose toasts to read")
}

// Toasts lists the system toasts on screen and queued, the one on screen first.
func (a *Android) Toasts(ctx context.Context, app string) ([]device.Toast, error) {
	return androidToasts(ctx, a.adb, app)
}

// Toasts lists the system toasts on screen and queued, the one on screen first.
func (u *UIA2) Toasts(ctx context.Context, app string) ([]device.Toast, error) {
	return androidToasts(ctx, u.adb, app)
}
