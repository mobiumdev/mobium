package main

import "testing"

func TestModuleVersion(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"v0.2.0", "0.2.0"},
		{"v0.0.0-20261223214500-56102ab4b120", "0.0.0-20261223214500-56102ab4b120"},
		{"0.2.0", "0.2.0"},
		{"(devel)", "dev"},
		{"", "dev"},
	} {
		if got := moduleVersion(c.in, "dev"); got != c.want {
			t.Errorf("moduleVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
