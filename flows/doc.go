// Package flows embeds the skills (dev-flow, pr-explanation, pr-review, and slide)
// that saki gives to coding agents. Each skill is a directory holding SKILL.md and the files it refers to, and
// `saki skill show` prints them. The directory shared isn't a skill: it holds the files that
// two or more of the skills share, and every skill shows them as shared/<path>.
//
// The directory isn't named skills, because `gh skill install` also finds nested
// skills/*/SKILL.md and would see two skills of the same name: these and the thin
// skills under the repository's skills directory.
package flows

import "embed"

// FS holds the skills. Files whose names start with "." or "_", such as __pycache__,
// are left out by go:embed.
//
//go:embed dev-flow pr-explanation pr-review shared slide
var FS embed.FS
