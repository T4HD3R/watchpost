// Package skills exposes the operations playbooks from this binary's revision.
package skills

import _ "embed"

//go:embed watchpost-ops/SKILL.md
var Ops string

//go:embed watchpost-integrate/SKILL.md
var Integrate string
