package contract

// MissionStep mirrors internal/missionstep.Result -- the derived,
// never-stored indicator of how far a Mission's REAL work has gotten,
// independent of its stored Status (Mission m-fed79cd3). Mirrored rather
// than imported for the same reason internal/contract's other
// project-specific types are mirrored (see roadmap.go's doc comment):
// internal/missionstep transitively imports internal/registry, internal/
// agents, internal/operation, and internal/sessiongraph, real
// project-specific dependencies this package's own doc comment says it
// does not pull in.
//
// Deliberately omits GateResult: the full outcome-gate evidence (claims,
// limitations, evidence refs) is a hover/context-menu-only payload per
// the progressive-disclosure render doctrine (docs/
// design-mission-phase-trust.md), not a field a mobile client renders
// always-visible -- this type exists for the handful of fields a client
// actually shows, the same documented-subset contract ReceiptSummary's
// doc comment already established.
//
// cmd/commandem's TestMissionStepFieldsExistOnRealResult (contract_
// webtypes_test.go) is the one-directional drift guard: every field here
// must exist, same JSON tag and kind, on the real missionstep.Result.
type MissionStep struct {
	Step      string   `json:"step"`
	StepIndex int      `json:"step_index"`
	Trust     string   `json:"trust"`
	Source    string   `json:"source"`
	Why       string   `json:"why"`
	Reasons   []string `json:"reasons,omitempty"`
	// TrustState names the exact evidence state behind Trust (contract/
	// vocab.json mission_trust_states); TrustLabel is that state in plain
	// words and KnownBy says which check, run and arm it rests on. A client
	// shows TrustLabel and KnownBy as given and never derives "verified".
	TrustState string `json:"trust_state,omitempty"`
	TrustLabel string `json:"trust_label,omitempty"`
	KnownBy    string `json:"known_by,omitempty"`
	// CheckApproved is the optional stronger mark on a verified step: the
	// check was also approved. It never gates Trust.
	CheckApproved bool   `json:"check_approved,omitempty"`
	RunRef        string `json:"run_ref,omitempty"`
	ReceiptRef    string `json:"receipt_ref,omitempty"`
	LandedSHA     string `json:"landed_sha,omitempty"`
	// LandedAt is the Land commit's committer time and CheckedAt the time
	// a verified result was recorded (set only when TrustState is
	// verified). RFC3339; empty when unknown. Additive (Mission m-3dcd3ddc).
	LandedAt  string `json:"landed_at,omitempty"`
	CheckedAt string `json:"checked_at,omitempty"`
}
