// Package templates embeds Commandem's built-in commandem.agent templates
// (section 3.2 of the agent builder design note (internal)). It owns no validation or
// compile logic; it is a read-only payload for internal/agentdef's
// TemplateStore.
//
// T1 shipped in two slices (Mission 778 task t-facb3efd). The flagship slice
// (D3, coordinator decision 2026-10-13) landed Blank, Deep researcher, and
// Bug hunter auditor (a single claude subagent standing in for the full
// swarm-lead row -- see bug-hunter-auditor.toml's header). A later unit shipped
// the remaining eleven: the ten other Console-derived templates (section
// 3.2 rows 2-7, 9-12) and the Commandem-native Swarm lead (row 13), for the
// original 14-template set the design doc names. The full Bug hunter LEAD +
// swarm-template fan-out (the rest of row 8) is T2, gated on Mission 772 S8.
//
// TEAM PERSONAS (Mission 778 task t-33230cfa) are a separate axis: not
// Console-derived templates, but Commandem's own standing fleet roles, made
// portable. owners-eye-doctor shipped first (a bounded, narrower stand-in
// for the full Owner's Eye role drafted in docs/agent-team-personas.md).
// feedback-triager, release-manager, and research-lead ship the other three
// personas that document named, each carrying its drafted system prompt
// plus one added paragraph naming the exact machine-checkable shape its
// outcome gate needs. commander and fable port the pre-existing
// .claude/agents/commander.md and fable.md subagents into this schema, so
// they compile to every engine instead of staying claude-only files. The
// runtime team-status surface (a Swift UI concern) remains open.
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
