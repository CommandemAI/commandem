// Package gatecontract defines the versioned, provider-neutral contract shared
// by Gate Composer, guarded execution, receipts, evidence bundles, and Monitor.
package gatecontract

import "time"

const (
	ContractFormat = "commandem.gate.contract"
	ResultFormat   = "commandem.gate.result"
	SchemaVersion  = 1
)

type CheckKind string

const (
	CheckCommand      CheckKind = "command"
	CheckArtifact     CheckKind = "artifact"
	CheckDiff         CheckKind = "diff"
	CheckTest         CheckKind = "test"
	CheckManualReview CheckKind = "manual-review"
)

type EvidenceKind string

const (
	EvidenceArtifact     EvidenceKind = "artifact"
	EvidenceObservation  EvidenceKind = "observation"
	EvidenceDiff         EvidenceKind = "diff"
	EvidenceTest         EvidenceKind = "test"
	EvidenceManualReview EvidenceKind = "manual-review"
)

type ProtectedInputKind string

const (
	ProtectedTest         ProtectedInputKind = "test"
	ProtectedFixture      ProtectedInputKind = "fixture"
	ProtectedVerifier     ProtectedInputKind = "verifier"
	ProtectedLockFile     ProtectedInputKind = "lock-file"
	ProtectedBaseRevision ProtectedInputKind = "base-revision"
)

type FailureAction string

const (
	FailureContinue         FailureAction = "continue-with-feedback"
	FailureStop             FailureAction = "stop-honestly"
	FailureRequirePerson    FailureAction = "require-person"
	FailureMarkInconclusive FailureAction = "mark-inconclusive"
)

type AggregationRule string

const (
	AggregateAll          AggregationRule = "all"
	AggregateAny          AggregationRule = "any"
	AggregateManualReview AggregationRule = "manual-review"
)

type ProvenanceSource string

const (
	ProvenanceUserAuthored   ProvenanceSource = "user-authored"
	ProvenanceProjectDefault ProvenanceSource = "project-default"
	ProvenanceImported       ProvenanceSource = "imported"
	ProvenanceModelSuggested ProvenanceSource = "model-suggested"
)

type ArtifactState string

const (
	ArtifactPresent ArtifactState = "present"
	ArtifactAbsent  ArtifactState = "absent"
)

type DiffState string

const (
	DiffChanged   DiffState = "changed"
	DiffUnchanged DiffState = "unchanged"
)

type TestState string

const (
	TestPassed TestState = "passed"
	TestFailed TestState = "failed"
)

type ReviewDecision string

const (
	ReviewApproved ReviewDecision = "approved"
	ReviewRejected ReviewDecision = "rejected"
)

type ControlOutcome string

const (
	ControlRed                 ControlOutcome = "red"
	ControlGreen               ControlOutcome = "green"
	ControlInconclusive        ControlOutcome = "inconclusive"
	ControlInfrastructureError ControlOutcome = "infrastructure-error"
)

type PreflightStatus string

const (
	PreflightPassed              PreflightStatus = "passed"
	PreflightFailed              PreflightStatus = "failed"
	PreflightInfrastructureError PreflightStatus = "infrastructure-error"
)

type ResultStatus string

const (
	ResultPassed              ResultStatus = "passed"
	ResultRejected            ResultStatus = "rejected"
	ResultTampered            ResultStatus = "tampered"
	ResultVacuous             ResultStatus = "vacuous"
	ResultInconclusive        ResultStatus = "inconclusive"
	ResultInfrastructureError ResultStatus = "infrastructure-error"
)

type InputStatus string

const (
	InputUnchanged InputStatus = "unchanged"
	InputChanged   InputStatus = "changed"
	InputMissing   InputStatus = "missing"
)

type Readiness string

const (
	ReadinessMissing     Readiness = "missing"
	ReadinessDraft       Readiness = "draft"
	ReadinessNeedsReview Readiness = "needs_review"
	ReadinessPreflighted Readiness = "preflighted"
	ReadinessStale       Readiness = "stale"
	ReadinessFailed      Readiness = "failed"
)

// GateContract is the authored definition of done. Revision covers every
// authored field except Revision itself and Preflight, which is evidence about
// a revision rather than part of that revision.
type GateContract struct {
	Format          string            `json:"format"`
	SchemaVersion   int               `json:"schema_version"`
	ID              string            `json:"id"`
	Revision        string            `json:"revision"`
	Title           string            `json:"title"`
	Project         string            `json:"project"`
	MissionRef      string            `json:"mission_ref,omitempty"`
	Goal            string            `json:"goal"`
	BaseRevision    string            `json:"base_revision,omitempty"`
	Claims          []CompletionClaim `json:"claims"`
	ProtectedInputs []ProtectedInput  `json:"protected_inputs,omitempty"`
	MutationPolicy  MutationPolicy    `json:"mutation_policy"`
	Aggregation     AggregationRule   `json:"aggregation"`
	FailurePolicy   FailureAction     `json:"failure_policy"`
	Limitations     []string          `json:"limitations"`
	Provenance      Provenance        `json:"provenance"`
	Preflight       *GatePreflight    `json:"preflight,omitempty"`
}

type CompletionClaim struct {
	ID        string                `json:"id"`
	Statement string                `json:"statement"`
	Evidence  []EvidenceRequirement `json:"evidence"`
	Checks    []GateCheck           `json:"checks"`
}

type EvidenceRequirement struct {
	ID          string       `json:"id"`
	Kind        EvidenceKind `json:"kind"`
	Path        string       `json:"path,omitempty"`
	Description string       `json:"description"`
}

type GateCheck struct {
	ID               string           `json:"id"`
	Kind             CheckKind        `json:"kind"`
	EvidenceIDs      []string         `json:"evidence_ids"`
	Command          string           `json:"command,omitempty"`
	WorkingDirectory string           `json:"working_directory,omitempty"`
	TimeoutSeconds   int              `json:"timeout_seconds,omitempty"`
	Expected         CheckExpectation `json:"expected"`
	NegativeControl  *ControlSpec     `json:"negative_control,omitempty"`
	PositiveControl  *ControlSpec     `json:"positive_control,omitempty"`
}

// CheckExpectation is a tagged union selected by GateCheck.Kind.
type CheckExpectation struct {
	ExitCode       *int           `json:"exit_code,omitempty"`
	ArtifactState  ArtifactState  `json:"artifact_state,omitempty"`
	DiffState      DiffState      `json:"diff_state,omitempty"`
	TestState      TestState      `json:"test_state,omitempty"`
	ReviewDecision ReviewDecision `json:"review_decision,omitempty"`
}

type ControlSpec struct {
	Fixture       string         `json:"fixture"`
	FixtureSHA256 string         `json:"fixture_sha256"`
	Expected      ControlOutcome `json:"expected"`
}

type ProtectedInput struct {
	Kind     ProtectedInputKind `json:"kind"`
	Path     string             `json:"path,omitempty"`
	Revision string             `json:"revision,omitempty"`
	SHA256   string             `json:"sha256,omitempty"`
}

type MutationPolicy struct {
	Add    []string `json:"add,omitempty"`
	Change []string `json:"change,omitempty"`
	Rename []string `json:"rename,omitempty"`
	Delete []string `json:"delete,omitempty"`
}

type Provenance struct {
	Source     ProvenanceSource `json:"source"`
	Reviewed   bool             `json:"reviewed"`
	ReviewedAt *time.Time       `json:"reviewed_at,omitempty"`
}

// GatePreflight proves that the checks behaved against controlled inputs for
// one exact contract revision. It is embedded in a contract for transport but
// excluded from the contract revision hash.
type GatePreflight struct {
	SchemaVersion    int                      `json:"schema_version"`
	ContractID       string                   `json:"contract_id"`
	ContractRevision string                   `json:"contract_revision"`
	CheckSetHash     string                   `json:"check_set_hash"`
	Status           PreflightStatus          `json:"status"`
	BaseRevision     string                   `json:"base_revision,omitempty"`
	StartedAt        time.Time                `json:"started_at"`
	FinishedAt       time.Time                `json:"finished_at"`
	Checks           []PreflightCheck         `json:"checks"`
	ProtectedInputs  []ProtectedInputSnapshot `json:"protected_inputs,omitempty"`
	Diagnostics      []PreflightDiagnostic    `json:"diagnostics,omitempty"`
}

type PreflightDiagnostic struct {
	Path    string `json:"path,omitempty"`
	ClaimID string `json:"claim_id,omitempty"`
	CheckID string `json:"check_id,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PreflightCheck struct {
	ClaimID   string           `json:"claim_id"`
	CheckID   string           `json:"check_id"`
	CheckHash string           `json:"check_hash"`
	Negative  *ControlEvidence `json:"negative,omitempty"`
	Positive  *ControlEvidence `json:"positive,omitempty"`
	// Execution is the check run as the verifier will run it: against the
	// real checkout, with no fixture. It exists because a check that only
	// ever ran against fixtures can pass preflight and still read missing
	// files at gate time (Mission 1140, op-1795061088).
	Execution *ExecutionEvidence `json:"execution,omitempty"`
}

// ExecutionEvidence records one real-checkout run of a check. It is evidence
// about the check's inputs, not a verdict on the work: RED is expected there.
type ExecutionEvidence struct {
	ExitCode      *int   `json:"exit_code,omitempty"`
	DurationMS    int64  `json:"duration_ms"`
	OutputSHA256  string `json:"output_sha256,omitempty"`
	OutputExcerpt string `json:"output_excerpt,omitempty"`
	MissingInput  bool   `json:"missing_input,omitempty"`
	// Skipped says why the check was not run: it never runs without a
	// fixture, so a real-checkout run would only measure an empty path.
	Skipped string `json:"skipped,omitempty"`
}

type ControlEvidence struct {
	Fixture       string         `json:"fixture"`
	FixtureSHA256 string         `json:"fixture_sha256"`
	Expected      ControlOutcome `json:"expected"`
	Observed      ControlOutcome `json:"observed"`
	ExitCode      *int           `json:"exit_code,omitempty"`
	DurationMS    int64          `json:"duration_ms"`
	OutputSHA256  string         `json:"output_sha256,omitempty"`
	OutputExcerpt string         `json:"output_excerpt,omitempty"`
}

type ProtectedInputSnapshot struct {
	Kind           ProtectedInputKind `json:"kind"`
	Path           string             `json:"path,omitempty"`
	Revision       string             `json:"revision,omitempty"`
	SHA256         string             `json:"sha256,omitempty"`
	ExpectedSHA256 string             `json:"expected_sha256,omitempty"`
	Status         InputStatus        `json:"status,omitempty"`
	Detail         string             `json:"detail,omitempty"`
}

// GateResult retains claim and check identity so a receipt can explain which
// assertion passed and which evidence supports it without reopening the live
// contract.
type GateResult struct {
	Format           string                  `json:"format"`
	SchemaVersion    int                     `json:"schema_version"`
	ContractID       string                  `json:"contract_id"`
	ContractRevision string                  `json:"contract_revision"`
	RunID            string                  `json:"run_id,omitempty"`
	Status           ResultStatus            `json:"status"`
	Aggregation      AggregationRule         `json:"aggregation"`
	Preflight        *PreflightReference     `json:"preflight,omitempty"`
	Claims           []ClaimResult           `json:"claims"`
	ProtectedInputs  []ProtectedInputFinding `json:"protected_inputs,omitempty"`
	Evidence         []EvidenceReference     `json:"evidence,omitempty"`
	Limitations      []string                `json:"limitations"`
	StartedAt        time.Time               `json:"started_at"`
	FinishedAt       time.Time               `json:"finished_at"`
	Legacy           *LegacyProjection       `json:"legacy,omitempty"`
}

type PreflightReference struct {
	ContractRevision string          `json:"contract_revision"`
	CheckSetHash     string          `json:"check_set_hash"`
	Status           PreflightStatus `json:"status"`
	FinishedAt       time.Time       `json:"finished_at"`
}

type ClaimResult struct {
	ClaimID   string        `json:"claim_id"`
	Statement string        `json:"statement"`
	Status    ResultStatus  `json:"status"`
	Checks    []CheckResult `json:"checks"`
	Detail    string        `json:"detail,omitempty"`
}

type CheckResult struct {
	CheckID     string       `json:"check_id"`
	CheckHash   string       `json:"check_hash"`
	Status      ResultStatus `json:"status"`
	ExitCode    *int         `json:"exit_code,omitempty"`
	DurationMS  int64        `json:"duration_ms"`
	EvidenceIDs []string     `json:"evidence_ids,omitempty"`
	Detail      string       `json:"detail,omitempty"`
}

type ProtectedInputFinding struct {
	Kind           ProtectedInputKind `json:"kind"`
	Path           string             `json:"path,omitempty"`
	ExpectedSHA256 string             `json:"expected_sha256,omitempty"`
	ActualSHA256   string             `json:"actual_sha256,omitempty"`
	Status         InputStatus        `json:"status"`
}

type EvidenceReference struct {
	ID        string       `json:"id"`
	Kind      EvidenceKind `json:"kind"`
	Path      string       `json:"path,omitempty"`
	SHA256    string       `json:"sha256,omitempty"`
	MediaType string       `json:"media_type,omitempty"`
	SizeBytes int64        `json:"size_bytes,omitempty"`
	Redacted  bool         `json:"redacted,omitempty"`
}

// LegacyProjection preserves old flat verifier facts without promoting them
// to evidence-backed claims. A projected legacy success is inconclusive.
type LegacyProjection struct {
	VerifyFails   int    `json:"verify_fails,omitempty"`
	TestsRestored int    `json:"tests_restored,omitempty"`
	VacuousVerify bool   `json:"vacuous_verify,omitempty"`
	Graded        string `json:"graded,omitempty"`
}
