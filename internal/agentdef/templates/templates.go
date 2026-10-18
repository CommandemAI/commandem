// Package templates embeds Commandem's built-in commandem.agent templates
// (section 3.2 of docs/design-agent-builder.md). It owns no validation or
// compile logic; it is a read-only payload for internal/agentdef's
// TemplateStore.
//
// T1 shipped in two slices (Mission 778 task t-facb3efd). The flagship slice
// (D3, coordinator decision 2026-10-13) landed Blank, Deep researcher, and
// Bug hunter auditor (a single claude subagent standing in for the full
// swarm-lead row -- see bug-hunter-auditor.toml's header). This unit ships
// the remaining eleven: the ten other Console-derived templates (section
// 3.2 rows 2-7, 9-12) and the Commandem-native Swarm lead (row 13), for the
// original 14-template set the design doc names. A separate bounded
// Owner's Eye doctor reporter adds one declaration (t-33230cfa); the broader
// team-personas task and runtime audit readiness remain open. The full Bug hunter LEAD +
// swarm-template fan-out (the rest of row 8) is T2, gated on Mission 772 S8.
package templates

import (
	"embed"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// FS holds every built-in template at its root (slug.toml), matching the
// shape agentdef.TemplateStore.LoadTemplate expects (fs.FS, path = slug +
// ".toml"). go:embed cannot reach outside this directory, which is also why
// this package lives beside the .toml files rather than in internal/agentdef
// itself.
//
//go:embed *.toml
var FS embed.FS

// Store opens the embedded template set through the shared, read-only
// TemplateStore boundary (internal/agentdef/store.go).
func Store() *agentdef.TemplateStore { return agentdef.OpenTemplates(FS) }

//go:embed owners_eye_doctor_gate.py
var ownerEyeDoctorGate string

// OwnerEyeDoctorGateScript checks captured stdout shape and internal roll-up.
// It never invokes a doctor or agent and does not verify provenance. The
// existing POSIX/Python gate evaluator owns execution; this is not a deployed,
// reviewed contract or an automatic output-capture mechanism.
func OwnerEyeDoctorGateScript() string {
	return "python3 - <<'PY'\n" + ownerEyeDoctorGate + "\nPY\n"
}
