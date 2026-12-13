package policy

import "strings"

// Named floor entries (Mission m-9f0d252a, owner decision 2026-12-08, plan
// FA-10). Unlike the shipped floor, which is a list of command prefixes, these
// are CLASSES judged on resolved targets by internal/agentpolicy
// (ClassifyProtected). They share the floor's lift rule exactly: the owner
// lifts one by naming it in unsafe_allow of the GLOBAL policy.toml, a
// repository commandem.toml can never lift one (it lands in RefusedLifts), and
// a lift is pinned per session and disclosed at spawn like any other.
//
// Two tiers:
//
//	floor     refuse, or card when an owner is watching and the engine can card
//	approval  card in every mode; neither a mode, YOLO, approve-all, a saved
//	          grant nor the lift of ANY OTHER entry lifts it
//
// The names are Go constants here; wire vocabulary (contract/vocab.json) joins
// them through the FA-2 package, not this file.
const (
	EntryCriticalRm          = "critical-rm"
	EntryProtectedPaths      = "protected-paths"
	EntryApprovalWipe        = "approval:wipe"
	EntryApprovalPolicyFiles = "approval:policy-files"
	EntryApprovalGateConfig  = "approval:gate-config"

	// EntryUnclassifiable is the fail-closed hit of a classifier that could not
	// judge a call. It is deliberately NOT in NamedEntries: no unsafe_allow
	// lifts it (NamedEntryName does not know it), it cards every time, and it
	// is not part of the wire vocabulary lists.
	EntryUnclassifiable = "approval:unclassifiable"

	TierFloor    = "floor"
	TierApproval = "approval"
)

// NamedEntry describes one named floor entry.
type NamedEntry struct {
	Name string `json:"name"`
	Tier string `json:"tier"`
	// Summary completes "agents may ... without asking" in the lift disclosure
	// and the sentence "...is stopped" in listings.
	Summary string `json:"summary"`
}

// NamedEntries lists every named entry, floor tier first.
func NamedEntries() []NamedEntry {
	return []NamedEntry{
		{EntryCriticalRm, TierFloor, "delete the project root, a parent of it, .git, another project, or a path outside the workspace and temp"},
		{EntryProtectedPaths, TierFloor, "write git hooks, git config, agent settings (.claude except its commands, agents, skills, worktrees and projects folders), shell startup files or ~/.gitconfig"},
		{EntryApprovalWipe, TierApproval, "wipe the home folder, a volume root or the Commandem support directory, delete ~/Code, ~/Documents or ~/.ssh (or anything in them outside the workspace), or erase a disk"},
		{EntryApprovalPolicyFiles, TierApproval, "change policy, pin, grants or audit files, or run the policy-editing verbs"},
		{EntryApprovalGateConfig, TierApproval, "change the running gate's hook file or approval socket"},
	}
}

// NamedEntryName returns the canonical name when s names a named entry, in
// either its bare form or the Bash(...:*) form NormalizeEntry would give it,
// else "".
func NamedEntryName(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(v, "bash(") && strings.HasSuffix(v, ":*)") {
		v = v[len("bash(") : len(v)-len(":*)")]
	}
	for _, e := range NamedEntries() {
		if v == e.Name {
			return e.Name
		}
	}
	return ""
}

// nestedAgentEntries are the three nested-agent floor entries (policy.go,
// NestedCommandemAgent). They are liftable by name but are not in NamedEntries
// (they are not wire vocabulary), so they get their own exact table.
var nestedAgentEntries = map[string]string{
	"bash(commandem chat:*)":      "Bash(commandem chat:*)",
	"bash(commandem ask:*)":       "Bash(commandem ask:*)",
	"bash(commandem autopilot:*)": "Bash(commandem autopilot:*)",
}

// nestedAgentLiftName returns the canonical nested-agent entry when s is
// exactly one of the three entries (case and surrounding space aside), else "".
// Exact map lookup: no prefix or wildcard match, so one lift names one entry.
func nestedAgentLiftName(s string) string {
	return nestedAgentEntries[strings.ToLower(strings.TrimSpace(s))]
}

// liftName is the name an unsafe_allow string lifts through NamedLifts: a
// named entry or an exact nested-agent entry, else "".
func liftName(s string) string {
	if n := NamedEntryName(s); n != "" {
		return n
	}
	return nestedAgentLiftName(s)
}

// NamedTier is the tier of a named entry, "" for any other name.
func NamedTier(name string) string {
	for _, e := range NamedEntries() {
		if e.Name == name {
			return e.Tier
		}
	}
	return ""
}

// NamedSummary is the Summary of a named entry, "" for any other name.
func NamedSummary(name string) string {
	switch name {
	case "Bash(commandem chat:*)":
		return "start a nested commandem chat"
	case "Bash(commandem ask:*)":
		return "start a nested commandem ask"
	case "Bash(commandem autopilot:*)":
		return "start a nested commandem autopilot"
	}
	for _, e := range NamedEntries() {
		if e.Name == name {
			return e.Summary
		}
	}
	return ""
}

// NamedLifted reports whether the owner lifted exactly this named entry.
// Lifting one entry never lifts another: the check is an exact name match.
func (e Effective) NamedLifted(name string) bool {
	for _, l := range e.NamedLifts {
		if l.Entry == name {
			return true
		}
	}
	return false
}

// namedDisclosure renders the spawn disclosure line for one named lift.
func namedDisclosure(l Rule) string {
	if NamedTier(l.Entry) == TierApproval {
		return "policy: approval lifted: agents may " + NamedSummary(l.Entry) + " without asking (" + l.Entry + ", " + l.Source + " policy)"
	}
	return "policy: floor lifted: " + `"` + l.Entry + `"` + " is PERMITTED by unsafe_allow (" + l.Source + " policy): agents may " + NamedSummary(l.Entry) + " without asking"
}
