package mobiumdriver

import "testing"

func TestParseKeys(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"escape", "escape", true},
		{"Esc", "escape", true},
		{"cmd+shift+r", "cmd+shift+r", true},
		{"Shift+Command+R", "cmd+shift+r", true},
		{"ctrl+alt+delete", "option+ctrl+delete", true},
		{"cmd++", "cmd++", true},
		{"cmd+,", "cmd+,", true},
		{"a", "a", true},
		{"home", "", false}, // the hardware button, not the key
		{"cmd+home", "cmd+home", true},
		{"back", "", false},
		{"cmd+shift", "", false}, // no key
		{"cmd+cmd+r", "", false},
		{"hyper+r", "", false},
		{"enterr", "", false},
	} {
		k, ok := ParseKeys(c.in)
		if ok != c.ok || (ok && k.String() != c.want) {
			t.Errorf("ParseKeys(%q) = %q, %v; want %q, %v", c.in, k.String(), ok, c.want, c.ok)
		}
	}
}

func TestMacKey(t *testing.T) {
	k, _ := ParseKeys("cmd+shift+r")
	code, flags, err := macKey(k)
	if err != nil || code != 0x0F || flags != 0x100000|0x20000 {
		t.Errorf("cmd+shift+r = %#x, %#x, %v", code, flags, err)
	}
	k, _ = ParseKeys("cmd+?")
	if code, flags, err := macKey(k); err != nil || code != 0x2C || flags != 0x100000|0x20000 {
		t.Errorf("cmd+? = %#x, %#x, %v; want the / key with shift", code, flags, err)
	}
	k, _ = ParseKeys("é")
	if _, _, err := macKey(k); err == nil {
		t.Error("é has no key on a US keyboard and was pressed")
	}
}
