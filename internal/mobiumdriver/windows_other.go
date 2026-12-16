//go:build !windows

package mobiumdriver

import (
	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// otherWin refuses to start: UI Automation exists only on Windows. Nothing
// past InVM is called on it, so the rest of winSystem is left out.
type otherWin struct{ winSystem }

func newWinSystem() winSystem { return otherWin{} }

func (otherWin) InVM() (bool, error) {
	return false, mobiumerr.New(mobiumerr.Unsupported, "the Windows driver runs only on Windows").
		WithRemedy("run mobium on the Windows computer whose apps it drives, or reach one with --remote")
}
