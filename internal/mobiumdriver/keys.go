package mobiumdriver

import (
	"context"
	"sort"
	"strings"

	"github.com/mobiumdev/mobium/internal/mobiumerr"
)

// Keys is implemented by backends with a keyboard to press keys on: a Mac.
// A key is a named key or one character, after modifiers joined by "+":
// "escape", "cmd+shift+r". Text is typed with app_type, not pressed.
type Keys interface {
	PressKeys(ctx context.Context, keys KeyCombo) error
}

// RightTapper is implemented by backends with a secondary click: a Mac. A
// touch screen holds a touch for a context menu instead.
type RightTapper interface {
	RightTap(ctx context.Context, x, y int) error
}

// Hoverer is implemented by backends with a pointer that can rest on
// something without pressing it: a Mac. A touch screen has none.
type Hoverer interface {
	Hover(ctx context.Context, x, y int) error
}

// KeyCombo is a parsed chord: its modifiers and the one key they modify.
type KeyCombo struct {
	Mods []string // "cmd", "shift", "option", "ctrl", in that order
	Key  string   // a named key, or one character
}

// String is the chord as it is written.
func (k KeyCombo) String() string {
	return strings.Join(append(append([]string(nil), k.Mods...), k.Key), "+")
}

var keyModifiers = map[string]string{
	"cmd": "cmd", "command": "cmd", "win": "cmd",
	"shift":  "shift",
	"option": "option", "opt": "option", "alt": "option",
	"ctrl": "ctrl", "control": "ctrl",
}

var modifierOrder = []string{"cmd", "shift", "option", "ctrl"}

// NamedKeys are the keys pressed by name rather than by their character.
var NamedKeys = []string{
	"escape", "return", "tab", "space", "delete", "forward-delete",
	"up", "down", "left", "right", "page-up", "page-down", "home", "end",
	"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
}

var keyAliases = map[string]string{"esc": "escape", "enter": "return", "backspace": "delete", "del": "delete"}

// ParseKeys reads a chord. ok is false for anything that is not one: a
// hardware button's name stays a button, and is not read as a key unless
// a modifier comes with it.
func ParseKeys(s string) (KeyCombo, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	if len(parts) == 0 {
		return KeyCombo{}, false
	}
	key := parts[len(parts)-1]
	if key == "" && len(parts) >= 2 && parts[len(parts)-2] == "" {
		key = "+" // "cmd++" presses the plus key
		parts = parts[:len(parts)-1]
	}
	held := map[string]bool{}
	for _, p := range parts[:len(parts)-1] {
		m, ok := keyModifiers[p]
		if !ok || held[m] {
			return KeyCombo{}, false
		}
		held[m] = true
	}
	if a, ok := keyAliases[key]; ok {
		key = a
	}
	named := false
	for _, n := range NamedKeys {
		named = named || n == key
	}
	if !named && len([]rune(key)) != 1 {
		return KeyCombo{}, false
	}
	// "home" alone is the hardware button on a phone.
	if len(held) == 0 && isButton(key) {
		return KeyCombo{}, false
	}
	var mods []string
	for _, m := range modifierOrder {
		if held[m] {
			mods = append(mods, m)
		}
	}
	return KeyCombo{Mods: mods, Key: key}, true
}

func isButton(s string) bool {
	for _, b := range AllButtons() {
		if b == s {
			return true
		}
	}
	return false
}

// KeyNames lists the named keys for an error message.
func KeyNames() string {
	out := append([]string(nil), NamedKeys...)
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// macKeyCodes are the virtual key codes of a US keyboard's keys. A shortcut
// is matched by the character its key makes, so another layout may need a
// different key for the same character.
var macKeyCodes = map[string]uint16{
	"a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06, "x": 0x07,
	"c": 0x08, "v": 0x09, "b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E, "r": 0x0F, "y": 0x10,
	"t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "6": 0x16, "5": 0x17, "=": 0x18,
	"9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C, "0": 0x1D, "]": 0x1E, "o": 0x1F, "u": 0x20,
	"[": 0x21, "i": 0x22, "p": 0x23, "l": 0x25, "j": 0x26, "'": 0x27, "k": 0x28, ";": 0x29,
	"\\": 0x2A, ",": 0x2B, "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F, "`": 0x32,
	"return": 0x24, "tab": 0x30, "space": 0x31, "delete": 0x33, "escape": 0x35,
	"forward-delete": 0x75, "home": 0x73, "end": 0x77, "page-up": 0x74, "page-down": 0x79,
	"left": 0x7B, "right": 0x7C, "down": 0x7D, "up": 0x7E,
	"f1": 0x7A, "f2": 0x78, "f3": 0x63, "f4": 0x76, "f5": 0x60, "f6": 0x61, "f7": 0x62,
	"f8": 0x64, "f9": 0x65, "f10": 0x6D, "f11": 0x67, "f12": 0x6F,
}

// macShifted are characters a US keyboard makes with shift held.
var macShifted = map[string]string{
	"!": "1", "@": "2", "#": "3", "$": "4", "%": "5", "^": "6", "&": "7", "*": "8", "(": "9", ")": "0",
	"_": "-", "+": "=", "{": "[", "}": "]", "|": "\\", ":": ";", "\"": "'", "<": ",", ">": ".", "?": "/", "~": "`",
}

var macModFlags = map[string]uint64{"cmd": 0x100000, "shift": 0x20000, "option": 0x80000, "ctrl": 0x40000}

// macKey is the key code and modifier flags for a chord on a US keyboard.
func macKey(k KeyCombo) (uint16, uint64, error) {
	var flags uint64
	for _, m := range k.Mods {
		flags |= macModFlags[m]
	}
	key := k.Key
	if base, ok := macShifted[key]; ok {
		key, flags = base, flags|macModFlags["shift"]
	}
	code, ok := macKeyCodes[key]
	if !ok {
		return 0, 0, mobiumerr.New(mobiumerr.InvalidArgument, "%q has no key on a US keyboard; type it with "+
			"app_type, or press a named key: %s", k.Key, KeyNames())
	}
	return code, flags, nil
}
