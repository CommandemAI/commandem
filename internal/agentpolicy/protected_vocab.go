package agentpolicy

// Wire vocabulary for the default-floor entries and the approval list
// (Mission m-9f0d252a, packages FA-2 and FA-10). The lists are pinned against
// contract/vocab.json by cmd/commandem's contract test; the classifier that
// matches them is FA-10's. A lift of any entry is an ordinary unsafe_allow
// string in the owner's global policy.toml.

// Default-floor entries added beside the command-prefix entries.
const (
	FloorCriticalRM    = "critical-rm"
	FloorProtectedPath = "protected-paths"
	FloorPublishing    = "publishing"
)

// Approval-list entries: catastrophic or self-modifying actions that card even
// in Full auto and under YOLO, until the owner lifts that exact entry.
const (
	ApprovalWipe        = "approval:wipe"
	ApprovalPolicyFiles = "approval:policy-files"
	ApprovalGateConfig  = "approval:gate-config"
)

// DefaultFloorRules lists the named default-floor entries.
func DefaultFloorRules() []string {
	return []string{FloorCriticalRM, FloorProtectedPath, FloorPublishing}
}

// ApprovalListEntries lists the approval list, in card-priority order.
func ApprovalListEntries() []string {
	return []string{ApprovalWipe, ApprovalPolicyFiles, ApprovalGateConfig}
}

// ApprovalListLabels is the card text per approval-list entry (no em-dashes;
// the app reads these through contract/vocab.json, never as literals).
func ApprovalListLabels() map[string]string {
	return map[string]string{
		ApprovalWipe:        "This would erase your home folder, a disk, or Commandem's own data.",
		ApprovalPolicyFiles: "This changes Commandem's own permission files.",
		ApprovalGateConfig:  "This changes the file that runs Commandem's approval gate for this chat.",
	}
}
