// Pure domain types: no filesystem/path/provider/registry imports.
package agentattribution

import "context"

type Agent string

const (
	Claude  Agent = "claude"
	Codex   Agent = "codex"
	Gemini  Agent = "gemini"
	Copilot Agent = "copilot"
	Aider   Agent = "aider"
	Grok    Agent = "grok"
)

type Scope string

const (
	User         Scope = "user"
	Project      Scope = "project"
	ProjectLocal Scope = "project_local"
	Effective    Scope = "effective"
)

type Knowledge string

const (
	Known       Knowledge = "known"
	Unknown     Knowledge = "unknown"
	NotObserved Knowledge = "not_observed"
)

type Support string

const (
	Supported      Support = "supported"
	Unsupported    Support = "unsupported"
	SupportUnknown Support = "unknown"
)

type Installation string

const (
	Installed           Installation = "installed"
	NotInstalled        Installation = "not_installed"
	InstallationUnknown Installation = "unknown"
)

type ConfiguredState string

const (
	ConfigDefault  ConfiguredState = "default"
	ConfigEnabled  ConfiguredState = "enabled"
	ConfigDisabled ConfiguredState = "disabled"
	ConfigCustom   ConfiguredState = "custom"
	ConfigUnknown  ConfiguredState = "unknown"
)

type EffectiveState string

const (
	EffectiveEnabled  EffectiveState = "enabled"
	EffectiveDisabled EffectiveState = "disabled"
	EffectiveCustom   EffectiveState = "custom"
	EffectiveUnknown  EffectiveState = "unknown"
)

// Reason is an authored content-free code, never a native filesystem error.
type Reason string

const (
	NoReason                  Reason = ""
	ControlNotEstablished     Reason = "documented_control_not_established"
	AdapterNotImplemented     Reason = "adapter_not_implemented"
	VersionNotObserved        Reason = "version_not_observed"
	VersionUnsupported        Reason = "version_unsupported"
	ScopeUnsupported          Reason = "scope_unsupported"
	HigherScopeUnverified     Reason = "higher_scope_unverified"
	ConflictingAliases        Reason = "conflicting_aliases"
	InvalidShape              Reason = "invalid_settings_shape"
	InvalidJSON               Reason = "invalid_settings_json"
	LimitExceeded             Reason = "settings_limit_exceeded"
	UnsafePath                Reason = "unsafe_settings_path"
	PreimageChanged           Reason = "settings_preimage_changed"
	LockRefused               Reason = "settings_lock_refused"
	IORefused                 Reason = "settings_io_refused"
	DurabilityUnknown         Reason = "settings_durability_unknown"
	ExplicitSelectionRequired Reason = "explicit_selection_required"
	ApplyNotSupported         Reason = "apply_not_supported"
	Cancelled                 Reason = "cancelled"
)

type Version struct{ Major, Minor, Patch uint64 }
type VersionEvidence struct {
	State      Knowledge
	Version    Version // Normalized parsed version only, never native stdout.
	Prerelease bool
	Support    Support // Computed for selected contract, not CLI self-assertion.
	Reason     Reason
}
type ControlKnowledge string

const (
	Documented     ControlKnowledge = "documented"
	ControlUnknown ControlKnowledge = "unknown"
)

type CapabilityContract struct {
	ID                     string
	Agent                  Agent
	CommitControl          ControlKnowledge
	PRControl              ControlKnowledge
	DecoderImplemented     bool
	WriterImplemented      bool
	ModernObjectMinimum    *Version // nil = threshold not established.
	WholeFalseMinimum      *Version
	LegacyControlMinimum   *Version
	RepositoryScopeSupport Support
	SourceURLs             []string
}

const (
	ClaudeContract  = "claude.attribution.commit-pr.v1"
	CodexContract   = "codex.attribution.unknown.v1"
	GeminiContract  = "gemini.attribution.unknown.v1"
	CopilotContract = "copilot.commit-coauthor.v1"
	AiderContract   = "aider.git-attribution.documented.v1"
	GrokContract    = "grok.attribution.unknown.v1"
)

// Selected logical identities only; no arbitrary filesystem path.
type Request struct {
	Agents  []Agent
	Scope   Scope
	Profile string
	Project string
}
type ApplyRequest struct {
	Agent         Agent
	Scope         Scope
	Profile       string
	Project       string
	AgentExplicit bool
	ScopeExplicit bool
	ProjectExact  bool
}

// Strict IO creates and verifies these opaque private location/preimage tokens.
// They are not public file digests or a portable atomic-CAS claim.
type LocationID struct{ nonce [32]byte }
type SnapshotToken struct{ nonce [32]byte }
type FileState string

const (
	FileMissing FileState = "missing"
	FilePresent FileState = "present"
	FileRefused FileState = "refused"
)

type ReadLimits struct {
	MaxBytes int64
	MaxDepth int
}
type Snapshot struct {
	location LocationID
	token    SnapshotToken
	state    FileState
	document []byte
	reason   Reason
}
type Observation struct {
	Agent                               Agent
	Scope                               Scope
	Installation                        Installation
	Version                             VersionEvidence
	snapshot                            Snapshot
	HigherScopesComplete                bool
	SessionAndInstructionInputsComplete bool
}
type LeafState struct {
	Configured ConfiguredState `json:"configured"`
	Effective  EffectiveState  `json:"effective"`
	Reason     Reason          `json:"reason,omitempty"`
}
type CapabilityReport struct {
	ContractID       string           `json:"contract_id"`
	CommitControl    ControlKnowledge `json:"commit_control"`
	PRControl        ControlKnowledge `json:"pr_control"`
	InstalledSupport Support          `json:"installed_support"`
}
type ReportItem struct {
	Agent          Agent            `json:"agent"`
	Profile        string           `json:"profile,omitempty"`
	Project        string           `json:"project,omitempty"`
	Scope          Scope            `json:"scope"`
	Installation   Installation     `json:"installation"`
	VersionState   Knowledge        `json:"version_state"`
	Version        string           `json:"version,omitempty"` // Only normalized parsed version.
	Capability     CapabilityReport `json:"capability"`
	Commit         LeafState        `json:"commit"`
	PR             LeafState        `json:"pr"`
	ApplySupported bool             `json:"apply_supported"`
	Reason         Reason           `json:"reason,omitempty"`
}
type Report struct {
	SchemaVersion int          `json:"schema_version"`
	Mode          string       `json:"mode"`
	Items         []ReportItem `json:"items"` // Non-nil; deterministic six-agent order.
	Summary       Summary      `json:"summary"`
}
type Summary struct {
	Items        int `json:"items"`
	Unknown      int `json:"unknown"`
	ChangedFiles int `json:"changed_files"`
}

// Each enum means empty exactly the documented Claude text leaf.
// sessionUrl and arbitrary key/path/value edits are deliberately absent.
type LeafEdit uint8

const (
	ClaudeCommitEmpty LeafEdit = iota + 1
	ClaudePREmpty
)

type PlanDisposition string

const (
	WouldChange     PlanDisposition = "would_change"
	AlreadyDisabled PlanDisposition = "unchanged"
	PlanRefused     PlanDisposition = "refused"
)

// Plan creates a nonzero plan; CLI callers cannot author arbitrary edits.
type EditPlan struct {
	agent       Agent
	scope       Scope
	contractID  string
	location    LocationID
	preimage    SnapshotToken
	disposition PlanDisposition
	edits       []LeafEdit
	replacement []byte
	reason      Reason
}
type PlanResult struct {
	Disposition PlanDisposition
	ChangedKeys []string // Fixed names only, never values, paths or raw bytes.
	Reason      Reason
	plan        EditPlan
}
type ApplyState string

const (
	Unchanged       ApplyState = "unchanged"
	Applied         ApplyState = "applied"
	Refused         ApplyState = "refused"
	PossiblyChanged ApplyState = "possibly_changed"
)

type ApplyOutcome struct {
	State       ApplyState `json:"state"`
	ChangedKeys []string   `json:"changed_keys"`
	Reason      Reason     `json:"reason,omitempty"`
}

// IO owns confined reads and strict transactions. Tokens are created only by
// a selected fixed-target store. No unlocked fallback or raw error rendering.
type StrictStore interface {
	Read(context.Context, LocationID, ReadLimits) (Snapshot, error)
	Commit(context.Context, EditPlan) (ApplyOutcome, error)
}

// Concrete method signatures. Observe/Plan are pure; Apply delegates only a
// validated opaque plan to strict IO. No filesystem imports enter domain.
type Service interface {
	Observe(context.Context, Request, []Observation) (Report, error)
	Plan(context.Context, ApplyRequest, Observation) (PlanResult, error)
	Apply(context.Context, StrictStore, PlanResult) (ApplyOutcome, error)
}
type SafeError struct{ Reason Reason }

func (e SafeError) Error() string { return string(e.Reason) }

// SettingsTarget is created by the CLI from a selected trusted root, never a raw path flag.
type SettingsTarget struct {
	Agent     Agent
	Scope     Scope
	Directory string
}

const MaxSettingsBytes int64 = 1 << 20
const MaxSettingsDepth = 64
