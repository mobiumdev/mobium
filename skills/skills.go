// Package skills carries the agent skills in this folder inside the mobium
// binary, so `mobium skill install` writes the copy that matches the binary
// an agent will run. Every client that brings the binary brings them too.
package skills

import _ "embed"

// MobileCheckName is the skill's name, and the folder an agent looks in.
const MobileCheckName = "mobile-check"

// MobileCheck is mobile-check/SKILL.md.
//
//go:embed mobile-check/SKILL.md
var MobileCheck string
