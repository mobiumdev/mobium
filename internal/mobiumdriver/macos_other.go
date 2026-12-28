//go:build !darwin

package mobiumdriver

import (
	"time"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
	"github.com/mobiumdev/mobium/internal/uitree"
)

// otherMac refuses everything: Accessibility exists only on macOS.
type otherMac struct{}

func newMacSystem() macSystem { return otherMac{} }

func errNotMac() error {
	return mobiumerr.New(mobiumerr.Unsupported, "the macOS driver runs only on macOS").
		WithRemedy("run mobium on the Mac whose apps it drives, or reach one with --remote")
}

func (otherMac) Trusted() bool                                                 { return false }
func (otherMac) Locked() bool                                                  { return false }
func (otherMac) Front() (int32, string, error)                                 { return 0, "", errNotMac() }
func (otherMac) Tree(int32) (*uitree.AXElement, error)                         { return nil, errNotMac() }
func (otherMac) ElementAt(float64, float64) (int32, string, error)             { return 0, "", errNotMac() }
func (otherMac) RightClick(float64, float64) error                             { return errNotMac() }
func (otherMac) Click(float64, float64, int) error                             { return errNotMac() }
func (otherMac) Move(float64, float64) error                                   { return errNotMac() }
func (otherMac) Drag(_, _, _, _ float64, _, _ time.Duration) error             { return errNotMac() }
func (otherMac) Wheel(float64, float64, float64, float64, time.Duration) error { return errNotMac() }
func (otherMac) Press(float64, float64, time.Duration) error                   { return errNotMac() }
func (otherMac) Key(uint16, uint64) error                                      { return errNotMac() }
func (otherMac) Text(string) error                                             { return errNotMac() }
func (otherMac) Focus(int32, axTarget) error                                   { return errNotMac() }
func (otherMac) Value(int32, axTarget) (string, error)                         { return "", errNotMac() }
func (otherMac) Caret(int32, axTarget) (int, error)                            { return 0, errNotMac() }
func (otherMac) Displays() []macDisplay                                        { return nil }
func (otherMac) Window(int32) (macRect, bool)                                  { return macRect{}, false }
func (otherMac) Screenshot(int32) ([]byte, float64, float64, error)            { return nil, 0, 0, errNotMac() }
func (otherMac) Open(...string) error                                          { return errNotMac() }
func (otherMac) Quit(string) error                                             { return errNotMac() }
