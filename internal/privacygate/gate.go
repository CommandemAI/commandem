// Package privacygate owns the mandatory, provider-neutral launch preflight.
// It is intentionally below every command surface: interactive chat,
// unattended runs, schedules, mobile, and remote dispatch all converge on an
// agents or llm spawn seam that calls Check before provider bytes can leave.
package privacygate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacyreceipt"
	"github.com/CommandemAI/commandem/internal/registry"
)

type Request struct {
	Project    string
	WorkingDir string
	Provider   string
	Account    string
	Prompt     string
	Unattended bool
	// Acknowledged is a one-shot owner verb acknowledging exactly this
	// request (`commandem transition --acknowledge-privacy`, whose process
	// makes its own named preflights and exits). Never set it from a
	// long-lived session: that is ProcessAck.
	Acknowledged bool
	// ProcessAck is the chat verb's legacy session-wide ack (--privacy-ack,
	// COMMANDEM_CHAT_PRIVACY_ACK). It is honoured only when the chat's own
	// stdin is a terminal, and for one refused request: see processAck.
	ProcessAck bool
	// TriggerKind names why the gate ran (TriggerKinds); empty defaults to
	// run_launch when Unattended, else provider_launch. Authorship is the
	// caller's declaration; ResolveAuthorship forces agent for unattended and
	// agent-process callers and unknown for anything unrecognised.
	TriggerKind string
	Authorship  string
	// CarriedContext is text the client did not compose (resume ledger,
	// continuation, compaction seed). It is scanned as its own segment with
	// path (owner request), so a clean owner turn is not charged for it and carried
	// findings can never be labelled away as the owner's.
	CarriedContext string
	// PrivacyMode is standard, incognito, or strict. Incognito changes local
	// retention at the adapter; strict additionally strengthens provider data
	// use to an attested/verified no-training or local posture here.
	PrivacyMode string
	// OpaqueWorkspace means the provider-native client can inspect files in
	// WorkingDir after spawn. Classification and configured restricted paths
	// therefore apply even when the current prompt does not name a file.
	OpaqueWorkspace bool
	// Only the explicit owner chat entry may supply these. No default grant.
	OverrideAuthorization *OverrideAuthorization         `json:"-"`
	OverrideOrigin        string                         `json:"-"`
	OverrideDisclose      func(OverrideDisclosure) error `json:"-"`
	ProfileHome           string                         `json:"-"`
	RuntimeHome           string                         `json:"-"`
}

type Result struct {
	Project  string          `json:"project,omitempty"`
	Provider string          `json:"provider"`
	Account  string          `json:"account"`
	Posture  privacy.Posture `json:"posture"`
	// Scope names what the decision was computed over. A prompt-scope decision
	// is not a claim about the workspace, and says so rather than implying one.
	Scope    Scope              `json:"scope"`
	Scan     privacy.ScanResult `json:"scan"`
	Decision privacy.Decision   `json:"decision"`
	// Categories are the finding kinds of a labelled owner message
	// (for example email_address); never values or locations.
	Categories []string            `json:"categories,omitempty"`
	Override   *OverrideDisclosure `json:"-"`
	policy     privacy.ProjectPolicy
	root       string
}

// Refusal is safe to display: it names policy and posture, never prompt text
// or a matched value. AckRequired distinguishes a reviewable interactive
// decision from a hard policy block.
type Refusal struct {
	Result      Result
	AckRequired bool
	// OccurrenceID names this refused decision for a protocol acknowledgement
	// (privacy_ack); Ackable is false for a block or an owner rule of (owner request).
	// Categories are finding kinds, never values.
	OccurrenceID string
	Ackable      bool
	Categories   []string
}

func (e *Refusal) Error() string {
	d := e.Result.Decision
	if e.AckRequired {
		return fmt.Sprintf("privacy gate requires acknowledgement: %s (classification=%s provider=%s account=%s)",
			d.Reason, d.Classification, e.Result.Provider, e.Result.Account)
	}
	return fmt.Sprintf("privacy gate blocked launch: %s (classification=%s provider=%s account=%s)",
		d.Reason, d.Classification, e.Result.Provider, e.Result.Account)
}

func IsRefusal(err error) bool {
	var refusal *Refusal
	return errors.As(err, &refusal)
}

type auditStage uint8

const (
	auditDigest auditStage = iota
	auditReceipt
)

// auditFailure preserves the decision independently of audit health. Its
// display text never includes the underlying filesystem error or scanned data.
// An append may write bytes before later maintenance fails, so this reports
// incomplete auditing rather than claiming no receipt exists.
type auditFailure struct {
	refusal error
	stage   auditStage
	cause   error
}

func (e *auditFailure) PrivacyAuditCause() string {
	switch e.stage {
	case auditDigest:
		return "finding_digest_failed"
	case auditReceipt:
		return "receipt_write_failed"
	default:
		return "audit_failed"
	}
}

func (e *auditFailure) Error() string {
	return "privacy gate: audit could not be completed (" + e.PrivacyAuditCause() + "); request not authorized"
}

func (e *auditFailure) Unwrap() []error {
	causes := make([]error, 0, 2)
	if e.refusal != nil {
		causes = append(causes, e.refusal)
	}
	if e.cause != nil {
		causes = append(causes, e.cause)
	}
	return causes
}

// Check is deterministic and performs no network access. It loads the nearest
// project manifest, resolves only non-secret Profile metadata, scans the
// outgoing text locally, and returns before any provider process or HTTP
// request is created.
func Check(req Request) (Result, error) {
	result, err := Decide(req)
	if err != nil {
		if req.OverrideAuthorization != nil {
			req.OverrideAuthorization.invalidate()
		}
		return result, err
	}
	decision := result.Decision
	if req.OverrideAuthorization != nil {
		// Observe security mismatches even if the compatibility audit below
		// fails; restoring inputs afterward must not revive this occurrence.
		req.OverrideAuthorization.observe(req, result)
	}
	// Determine admission before audit work can fail, but still require that
	// audit to complete. A recording failure must not erase a known refusal or
	// authorize an otherwise allowed request.
	ackScope := ""
	if result.Decision.Decision == privacy.DecisionRequireAck && !req.Unattended && !AgentProcess() {
		if req.Acknowledged || processAck(req, result) {
			ackScope = "process"
		} else if consumeAck(req, result) {
			ackScope = "turn"
		}
	}
	refusal := decisionRefusal(req, result, ackScope != "")
	digests, err := privacyreceipt.DigestFindings(result.Scan.Findings)
	if err != nil {
		return result, &auditFailure{refusal: refusal, stage: auditDigest, cause: err}
	}
	unknowns := []string{}
	if result.Posture.Status == privacy.StatusUnknown {
		unknowns = append(unknowns, "provider_data_use_unknown")
	}
	if req.OpaqueWorkspace {
		unknowns = append(unknowns, "provider_native_workspace_reads_not_fully_observable")
	}
	if result.Scan.Truncated {
		unknowns = append(unknowns, "workspace_scan_truncated_at_cap")
	}
	mode, err := privacy.ParseMode(req.PrivacyMode)
	if err != nil {
		return result, fmt.Errorf("privacy gate: %w", err)
	}
	trigger := req.TriggerKind
	if trigger == "" {
		trigger = TriggerProviderLaunch
		if req.Unattended {
			trigger = TriggerRunLaunch
		}
	}
	if err := privacyreceipt.Append(privacyreceipt.Receipt{
		DecisionID:       privacyreceipt.NewID(),
		TriggerKind:      trigger,
		Authorship:       string(ResolveAuthorship(req.Authorship, req.Unattended)),
		Project:          result.Project,
		Classification:   string(decision.Classification),
		Provider:         req.Provider,
		Account:          result.Account,
		ProductFamily:    result.Posture.ProductFamily,
		Posture:          string(result.Posture.Status),
		EvidenceRevision: result.Posture.RegistryRevision,
		Retention:        string(mode),
		Decision:         string(decision.Decision),
		Rule:             decision.Reason,
		FindingCounts:    result.Scan.Counts,
		FindingDigests:   digests,
		Restricted:       result.Scan.RestrictedContext,
		Acknowledged:     ackScope != "",
		AckScope:         ackScope,
		Unattended:       req.Unattended,
		Unknowns:         unknowns,
		RuleID:           decision.RuleID,
		RuleSource:       decision.RuleSource,
		Labelled:         decision.Labelled,
		Categories:       result.Categories,
	}); err != nil {
		return result, &auditFailure{refusal: refusal, stage: auditReceipt, cause: err}
	}
	return checkProjectOverride(req, result, refusal)
}

// Return an error interface explicitly so an admitted request cannot become a
// nonnil interface containing a nil *Refusal.
func decisionRefusal(req Request, result Result, acknowledged bool) error {
	switch result.Decision.Decision {
	case privacy.DecisionAllow:
		return nil
	case privacy.DecisionRequireAck:
		// A background run can never manufacture human consent. An explicit
		// acknowledgement is honored only on an interactive launch.
		// A process inside an agent run or plugin is not a human either: its
		// --privacy-ack flag or env is ignored (it used to be honored).
		if !req.Unattended && !AgentProcess() && acknowledged {
			return nil
		}
		r := &Refusal{Result: result, AckRequired: !req.Unattended}
		if !req.Unattended && !AgentProcess() {
			r.Categories = findingKinds(result.Scan.Findings)
			r.Ackable = ackable(req, result)
			r.OccurrenceID = registerOccurrence(req, result, r.Ackable)
			if r.OccurrenceID == "" {
				r.Ackable = false
			}
		}
		return r
	default:
		return &Refusal{Result: result}
	}
}

// Decide is the ONE decision function. `commandem privacy evaluate` and the
// mandatory launch seam both call it, so a preview and the launch it previews
// consume identical inputs and produce identical output WHEN the preview is
// given the same text and authorship (`privacy evaluate --text-file`); a
// preview without text scans an empty prompt and says nothing about a message.
// Decide performs no
// network access and writes no receipt; Check adds the receipt and the refusal.
func Decide(req Request) (Result, error) {
	mode, err := privacy.ParseMode(req.PrivacyMode)
	if err != nil {
		return Result{}, fmt.Errorf("privacy gate: %w", err)
	}
	req.Provider = canonicalProvider(req.Provider)
	if strings.TrimSpace(req.Account) == "" {
		req.Account = agentaccount.DefaultName
	}
	policy, project, dir, err := projectPolicy(req.WorkingDir, req.Project)
	if err != nil {
		return Result{}, fmt.Errorf("privacy gate: load project policy: %w", err)
	}
	posture, err := providerPosture(req.Provider, req.Account)
	if err != nil {
		return Result{}, fmt.Errorf("privacy gate: resolve provider posture: %w", err)
	}
	scan, err := privacy.ScanText(req.Prompt, policy)
	if err != nil {
		return Result{}, fmt.Errorf("privacy gate: scan context: %w", err)
	}
	if req.CarriedContext != "" {
		carried, cErr := privacy.ScanText(req.CarriedContext, policy)
		if cErr != nil {
			return Result{}, fmt.Errorf("privacy gate: scan carried context: %w", cErr)
		}
		for i := range carried.Findings {
			carried.Findings[i].Path = "context"
		}
		scan = mergeScans(scan, carried)
	}
	scope := ScopeFor(policy)
	if scope == ScopeWorkspace && dir != "" {
		// A provider-native client can read these files after spawn, so the
		// classification that authorizes workspace enforcement also obliges the
		// gate to look at the workspace, not only at this turn's text.
		workspace, wsErr := WorkspaceScan(dir, policy)
		if wsErr != nil {
			return Result{}, fmt.Errorf("privacy gate: scan workspace: %w", wsErr)
		}
		scan = mergeScans(scan, workspace)
	}
	if req.OpaqueWorkspace {
		if policy.EffectiveClassification() == privacy.ClassificationRestricted {
			scan.AddRestrictedSource(privacy.RestrictedOpaqueClassification)
		}
		if len(policy.RestrictedPaths) > 0 {
			scan.AddRestrictedSource(privacy.RestrictedOpaquePath)
		}
	}
	decision := privacy.EvaluateProject(policy, posture.Status, scan)
	decision, err = privacy.ApplyMode(decision, mode)
	if err != nil {
		return Result{}, fmt.Errorf("privacy gate: %w", err)
	}
	result := Result{Project: project, Provider: req.Provider, Account: req.Account, Posture: posture, Scope: scope, Scan: scan, Decision: decision, policy: policy, root: dir}
	return applyOwnerContent(req, mode, result), nil
}

func mergeScans(prompt, workspace privacy.ScanResult) privacy.ScanResult {
	merged := privacy.ScanResult{
		SchemaVersion:     1,
		FilesScanned:      workspace.FilesScanned,
		BytesScanned:      prompt.BytesScanned + workspace.BytesScanned,
		Findings:          append(append([]privacy.Finding{}, prompt.Findings...), workspace.Findings...),
		Counts:            map[string]int{},
		RestrictedContext: prompt.RestrictedContext || workspace.RestrictedContext,
		RestrictedSources: prompt.NormalizedRestrictedSources() | workspace.NormalizedRestrictedSources(),
		Truncated:         prompt.Truncated || workspace.Truncated,
	}
	for _, counts := range []map[string]int{prompt.Counts, workspace.Counts} {
		for key, value := range counts {
			merged.Counts[key] += value
		}
	}
	return merged
}

func canonicalProvider(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "openai" {
		return "codex"
	}
	if p == "" {
		return "claude"
	}
	return p
}

func providerPosture(provider, account string) (privacy.Posture, error) {
	if provider == "local" || provider == "apple" {
		return privacy.Posture{PolicyFact: privacy.PolicyFact{Status: privacy.StatusLocal}, Reason: "local_execution"}, nil
	}
	if !agentaccount.Supports(provider) {
		return privacy.Posture{PolicyFact: privacy.PolicyFact{Status: privacy.StatusUnknown}, Reason: "provider_posture_unavailable"}, nil
	}
	profile, err := agentaccount.Resolve(provider, account)
	if err != nil {
		// Public command surfaces resolve named Profiles before they reach this
		// seam. Low-level adapters and tests may supply only an already-selected
		// runtime home; represent absent metadata as unknown so confidential or
		// restricted policy still fails closed without inventing identity facts.
		return privacy.Posture{PolicyFact: privacy.PolicyFact{Status: privacy.StatusUnknown}, Reason: "profile_metadata_unavailable"}, nil
	}
	return agentaccount.EffectiveDataUse(provider, profile, time.Now()), nil
}

// projectPolicy also returns the resolved project root so a workspace-scope
// decision scans the manifest's directory, never the caller's cwd.
func projectPolicy(workingDir, fallbackName string) (privacy.ProjectPolicy, string, string, error) {
	dir := strings.TrimSpace(workingDir)
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return privacy.ProjectPolicy{}, fallbackName, "", err
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return privacy.ProjectPolicy{}, fallbackName, "", err
	}
	for current := filepath.Clean(abs); ; current = filepath.Dir(current) {
		if registry.HasManifest(current) {
			cfg, loadErr := registry.LoadManifest(current)
			if loadErr != nil {
				return privacy.ProjectPolicy{}, fallbackName, "", loadErr
			}
			return cfg.Privacy, cfg.Name, current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	// Unmanaged paths retain the safe, backward-compatible internal default.
	return privacy.ProjectPolicy{}, fallbackName, "", nil
}
