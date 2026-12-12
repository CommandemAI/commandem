package verifier

import (
	"context"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// Binding says how a check came to be attached to the work.
type Binding string

const (
	BindingMissionRef Binding = "mission_ref"
	BindingMissionID  Binding = "mission_id"
	BindingAdHoc      Binding = "ad_hoc"
	// BindingDefault is a project-default health command. It is never a
	// verdict: it classifies as no_check.
	BindingDefault Binding = "default"
)

// ArmLabel names one side of an attempt.
type ArmLabel string

const (
	ArmBase ArmLabel = "base"
	ArmWork ArmLabel = "work"
)

// ArmFacts is what the pure classifier knows about one arm.
type ArmFacts struct {
	Label ArmLabel
	// Ran is false when the arm never started.
	Ran bool
	// Infra, when non-empty, is the plain-words cause the arm could not run
	// (start error, timeout, cancellation, signal, shell exit 126/127).
	Infra  string
	Status gatecontract.ResultStatus
	// BehavioralReject is true only for a rejected command or test check.
	BehavioralReject bool
	// HeadMoved and TrackedChanged report that the check altered its own
	// scratch checkout.
	HeadMoved, TrackedChanged bool
	ManualRemaining           int
	// SignalMissing, when non-empty, says the check exited 0 without its own
	// completion signal (the runner summary or declared marker). The arm then
	// reads as not passed, never as a pass.
	SignalMissing string
	// HarnessTampered, when non-empty, is the Python check wrapper's account
	// of an altered test framework, a leftover trace hook or an always-equal
	// value. The outcome is tampered, never a pass or an ordinary failure.
	HarnessTampered string
}

// Facts is everything Classify needs. It carries no git and no exec.
type Facts struct {
	HasCheck bool
	Binding  Binding
	Accepted bool
	Changed  bool
	Base     ArmFacts
	Work     ArmFacts
	// ProtectedChanged names protected inputs that differ from the contract.
	ProtectedChanged   []string
	GuardSevere        int
	RefMoved           bool
	EvidenceSaveFailed bool
}

// Basis is the ground a "done" claim stands on.
type Basis string

const (
	BasisCheck   Basis = "check"
	BasisOwner   Basis = "owner"
	BasisJudges  Basis = "judges"
	BasisClaim   Basis = "claim"
	BasisUnknown Basis = "unknown"
)

// AddedFile is a file added by the work that is not in any commit.
type AddedFile struct {
	Name string
	Data []byte
	Mode os.FileMode
}

// Subject is the work being judged.
type Subject struct {
	// RepoDir is the primary checkout. Nothing is ever executed in it.
	RepoDir string
	// BaseCommit is a sha; "" means merge-base(TrunkRef, WorkCommit).
	BaseCommit string
	// WorkCommit is a sha, or the work is Patch (+ Added) over BaseCommit.
	WorkCommit string
	Patch      []byte
	Added      []AddedFile
	// TrunkRef (for example refs/heads/main) is watched for movement.
	TrunkRef string
}

// Acceptance is a person's approval of one exact check revision.
type Acceptance struct {
	Revision   string
	At         time.Time
	RedRun     string
	ActorKind  string
	ActorBasis string
	Confirmed  bool
}

// Check is what judges the work.
type Check struct {
	Contract *gatecontract.GateContract
	Command  string
	Binding  Binding
	// Accepted is nil for an unapproved check.
	Accepted *Acceptance
	// TestGlobs names the project's test files for languages other than Go
	// (for example "test_*.py", "*.spec.ts"); a changed file matching one is
	// part of the check and is overlaid on the base arm.
	TestGlobs []string
	// CompletionSignal is a marker the check prints at its very end. When set,
	// exit 0 passes only if the output contains it. When empty, the verifier
	// still requires the summary of a recognized runner (go test, pytest,
	// unittest) and applies no signal rule to any other command.
	CompletionSignal string
	// AllowScriptExit lets a plain Python script (no unittest, no pytest)
	// end with sys.exit(0). By default a zero exit from sys.exit in such a
	// script reads as incomplete, since the code under test can forge every
	// property of an exit; with this set, an early sys.exit(0) by the work is
	// accepted by design.
	AllowScriptExit bool
	// NoPythonWrap runs a Python check command as written, without the
	// wrapper that checks completion and test-framework integrity.
	NoPythonWrap bool
	// RealHome lets the check see the owner's HOME. By default both arms run
	// with a scratch HOME and a pinned minimal environment (audit V4).
	RealHome bool
}

// Bounds limit one attempt. Zero values mean the defaults: 120 s per arm,
// 20 minutes overall, 1 MiB of captured output per arm.
type Bounds struct {
	ArmTimeout, Wall time.Duration
	OutputCap        int
}

// Request is one attempt: one check revision, one base, one work.
type Request struct {
	Project, MissionRef, RunID, Origin string
	Subject                            Subject
	Check                              Check
	Bounds                             Bounds
}

// ShellResult is the outcome of running one shell command.
type ShellResult struct {
	ExitCode int
	Output   []byte
	TimedOut bool
	StartErr error
	Signaled bool
}

// ShellRun runs command with dir as its working directory.
type ShellRun func(ctx context.Context, dir, command string) ShellResult

// EvidenceStore keeps the bounded, redacted output of an attempt.
type EvidenceStore interface {
	Put(id, name string, data []byte) (sha256 string, err error)
}

// Deps are the injectable seams; a nil field means the real implementation.
type Deps struct {
	GateRunner gatecontract.CommandRunner
	Shell      ShellRun
	Scratch    func(repo, label, commit string) (dir string, discard func() error, err error)
	Now        func() time.Time
	Evidence   EvidenceStore
	Sink       func(Record) error
}

// Record is the immutable account of one attempt (design 17 section 4.1).
type Record struct {
	ID              string `json:"id"`
	Schema          int    `json:"schema"`
	VerifierVersion string `json:"verifier_version"`
	RuleVersion     int    `json:"rule_version"`
	Origin          string `json:"origin,omitempty"`
	RunID           string `json:"run_id,omitempty"`
	MissionRef      string `json:"mission_ref,omitempty"`
	Project         string `json:"project,omitempty"`

	Outcome Outcome `json:"outcome"`
	Reason  string  `json:"reason"`
	// Cause names an internal failure that made the attempt could_not_run.
	Cause string `json:"cause,omitempty"`

	Check       CheckInfo      `json:"check"`
	Subject     SubjectInfo    `json:"subject"`
	Arms        []ArmRecord    `json:"arms"`
	Tamper      []TamperRecord `json:"tamper,omitempty"`
	Guard       GuardInfo      `json:"guard"`
	Environment EnvInfo        `json:"environment"`
	Bounds      BoundsInfo     `json:"bounds"`
	Evidence    EvidenceInfo   `json:"evidence"`
	Limitations []string       `json:"limitations,omitempty"`

	DurationMS int64     `json:"duration_ms"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
}

// CheckInfo describes the check without its secrets.
type CheckInfo struct {
	Revision string          `json:"revision,omitempty"`
	Kind     string          `json:"kind"`
	Label    string          `json:"label,omitempty"`
	Binding  Binding         `json:"binding,omitempty"`
	Accepted *AcceptanceInfo `json:"accepted"`
}

// AcceptanceInfo is the acceptance as recorded.
type AcceptanceInfo struct {
	At         time.Time `json:"at"`
	ActorKind  string    `json:"actor_kind,omitempty"`
	ActorBasis string    `json:"actor_basis,omitempty"`
	RedRun     string    `json:"red_run,omitempty"`
	Confirmed  bool      `json:"confirmed"`
}

// SubjectInfo pins what was judged.
type SubjectInfo struct {
	BaseCommit   string `json:"base_commit,omitempty"`
	WorkCommit   string `json:"work_commit,omitempty"`
	PatchSHA256  string `json:"patch_sha256,omitempty"`
	FilesChanged int    `json:"files_changed"`
	TrunkAtStart string `json:"trunk_at_start,omitempty"`
}

// ArmRecord is one arm, always present even when the arm could not run.
type ArmRecord struct {
	Label    string `json:"label"`
	Commit   string `json:"commit,omitempty"`
	Expected string `json:"expected"`
	Observed string `json:"observed"`
	Ran      bool   `json:"ran"`
	Infra    string `json:"infra,omitempty"`
	// Overlaid lists the work tree's check files laid over the base arm.
	Overlaid []string `json:"overlaid,omitempty"`
	ExitCode *int     `json:"exit_code,omitempty"`
	// Claims carries the per-claim detail for a contract check.
	Claims []gatecontract.ClaimResult `json:"claims,omitempty"`
	// Gate is the full typed result of a contract check (callers that keep a
	// typed verdict read it); dropped from the journal payload.
	Gate *gatecontract.GateResult `json:"gate,omitempty"`
	// BehavioralReject is true when a command or test check was rejected: the
	// only kind of rejection that can count as red.
	BehavioralReject bool      `json:"behavioral_reject,omitempty"`
	DurationMS       int64     `json:"duration_ms"`
	OutputSHA256     string    `json:"output_sha256,omitempty"`
	Excerpt          string    `json:"excerpt,omitempty"`
	StartedAt        time.Time `json:"started_at"`
	FinishedAt       time.Time `json:"finished_at"`
}

// TamperRecord is one reason an attempt reads as tampered.
type TamperRecord struct {
	Path           string `json:"path,omitempty"`
	Kind           string `json:"kind"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	ActualSHA256   string `json:"actual_sha256,omitempty"`
}

// GuardInfo reports the verifier guard scan of the base-to-work Go diff.
type GuardInfo struct {
	Scanner   string   `json:"scanner"`
	Languages []string `json:"languages"`
	Severe    int      `json:"severe"`
	Advisory  int      `json:"advisory"`
}

// EnvInfo records where the arms ran.
type EnvInfo struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Go        string `json:"go"`
	Isolation string `json:"isolation"`
	Runner    string `json:"runner"`
}

// BoundsInfo records the limits and whether one was hit.
type BoundsInfo struct {
	ArmTimeoutS int `json:"arm_timeout_s"`
	WallS       int `json:"wall_s"`
	// Hit is none, arm_timeout or wall.
	Hit string `json:"hit"`
}

// EvidenceInfo lists kept evidence files; Kept is false when none were stored.
type EvidenceInfo struct {
	Kept  bool           `json:"kept"`
	Dir   string         `json:"dir,omitempty"`
	Files []EvidenceFile `json:"files,omitempty"`
}

// EvidenceFile is one stored, redacted file.
type EvidenceFile struct {
	Name     string `json:"name"`
	SHA256   string `json:"sha256"`
	Bytes    int    `json:"bytes"`
	Redacted bool   `json:"redacted"`
}
