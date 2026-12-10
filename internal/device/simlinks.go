package device

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// LinkHandler names the app a simulator would open url in, without opening
// it, or "" when that cannot be known before it opens.
//
// iOS says which app took a link only after it opened. But an app declares
// the schemes it handles in its Info.plist (CFBundleURLTypes), and every
// installed app's bundle is on the Mac, so a custom scheme is resolved by
// reading them: 39 apps took 0.24 s on an iOS 26.5 simulator. Two answers
// stay "": a scheme two apps declare, because iOS picks one of them, and a
// web link, which a universal link can send to an app other than the one
// declaring http (Safari).
func (s *Simctl) LinkHandler(ctx context.Context, url string) (string, error) {
	scheme := linkScheme(url)
	if scheme == "" || scheme == "http" || scheme == "https" {
		return "", nil
	}
	raw, err := s.Run(ctx, "listapps", s.UDID)
	if err != nil {
		return "", err
	}
	data, err := plistToJSON(ctx, raw)
	if err != nil {
		return "", err
	}
	var parsed map[string]struct {
		CFBundleIdentifier string `json:"CFBundleIdentifier"`
		Path               string `json:"Path"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("could not read the app list: %w", err)
	}
	apps := map[string]string{}
	for bundle, info := range parsed {
		id := info.CFBundleIdentifier
		if id == "" {
			id = bundle
		}
		if info.Path != "" {
			apps[id] = info.Path
		}
	}
	return schemeHandler(apps, scheme, func(app string) ([]byte, error) {
		// An app that declares no scheme has no such key: plutil fails, and
		// that app handles none.
		return exec.CommandContext(ctx, "plutil", "-extract", "CFBundleURLTypes", "json", "-o", "-",
			"--", filepath.Join(app, "Info.plist")).Output()
	}), nil
}

// schemeHandler is the one app among apps (bundle id to bundle path) whose
// URL types declare scheme, or "" for none or more than one. urlTypes reads
// a bundle's CFBundleURLTypes as JSON; an error means it declares none.
func schemeHandler(apps map[string]string, scheme string, urlTypes func(path string) ([]byte, error)) string {
	found := ""
	for id, path := range apps {
		out, err := urlTypes(path)
		if err != nil {
			continue
		}
		var types []struct {
			Schemes []string `json:"CFBundleURLSchemes"`
		}
		if json.Unmarshal(out, &types) != nil {
			continue
		}
		claims := false
		for _, t := range types {
			for _, sc := range t.Schemes {
				claims = claims || strings.EqualFold(sc, scheme)
			}
		}
		if !claims {
			continue
		}
		if found != "" {
			return ""
		}
		found = id
	}
	return found
}

// linkScheme is url's scheme, lowercased, or "" when it has none.
func linkScheme(url string) string {
	scheme, _, ok := strings.Cut(url, ":")
	if !ok || scheme == "" || strings.ContainsAny(scheme, "/?#") {
		return ""
	}
	return strings.ToLower(scheme)
}
