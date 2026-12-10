package device

import (
	"errors"
	"testing"
)

func TestSchemeHandler(t *testing.T) {
	plists := map[string]string{
		"/shop.app":   `[{"CFBundleURLName":"dev.mobium.shop","CFBundleURLSchemes":["mobiumshop"]}]`,
		"/maps.app":   `[{"CFBundleURLSchemes":["maps","MAPITEM"]}]`,
		"/twin.app":   `[{"CFBundleURLSchemes":["twin"]}]`,
		"/twin2.app":  `[{"CFBundleURLSchemes":["Twin"]}]`,
		"/broken.app": `not json`,
	}
	read := func(path string) ([]byte, error) {
		if p, ok := plists[path]; ok {
			return []byte(p), nil
		}
		return nil, errors.New("no CFBundleURLTypes")
	}
	apps := map[string]string{
		"dev.mobium.shop": "/shop.app", "com.apple.Maps": "/maps.app", "a.twin": "/twin.app",
		"b.twin": "/twin2.app", "x.broken": "/broken.app", "x.none": "/none.app",
	}
	for scheme, want := range map[string]string{
		"mobiumshop": "dev.mobium.shop",
		"mapitem":    "com.apple.Maps", // schemes compare without case
		"twin":       "",               // two apps declare it: iOS picks one
		"nosuchapp":  "",
	} {
		if got := schemeHandler(apps, scheme, read); got != want {
			t.Errorf("schemeHandler(%q) = %q, want %q", scheme, got, want)
		}
	}
}

func TestLinkScheme(t *testing.T) {
	for url, want := range map[string]string{
		"mobiumshop://bugs?on=a&off=b": "mobiumshop",
		"MobiumShop://reset":           "mobiumshop",
		"tel:123":                      "tel",
		"no-scheme":                    "",
		"/path:with-colon":             "",
		":nothing":                     "",
	} {
		if got := linkScheme(url); got != want {
			t.Errorf("linkScheme(%q) = %q, want %q", url, got, want)
		}
	}
}
