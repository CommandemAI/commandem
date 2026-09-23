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
	Project      string
	WorkingDir   string
	Provider     string
	Account      string
	Prompt       string
	Unattended   bool
	Acknowledged bool
	// PrivacyMode is standard, incognito, or strict. Incognito changes local
	// retention at the adapter; strict additionally strengthens provider data
	// use to an attested/verified no-training or local posture here.
	PrivacyMode string
	// OpaqueWorkspace means the provider-native client can inspect files in
	// WorkingDir after spawn. Classification and configured restricted paths
	// therefore apply even when the current prompt does not name a file.
	OpaqueWorkspace bool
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
}

// Refusal is safe to display: it names policy and posture, never prompt text
// or a matched value. AckRequired distinguishes a reviewable interactive
// decision from a hard policy block.
type Refusal struct {
	Result      Result
	AckRequired bool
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

// Check is deterministic and performs no network access. It loads the nearest
// project manifest, resolves only non-secret Profile metadata, scans the
// outgoing text locally, and returns before any provider process or HTTP
// request is created.
func Check(req Request) (Result, error) {
	result, err := Decide(req)
	if err != nil {
		return result, err
	}
	decision := result.Decision
	digests, err := privacyreceipt.DigestFindings(result.Scan.Findings)
	if err != nil {
		return result, fmt.Errorf("privacy gate: hash content-free findings: %w", err)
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
	retention := strings.ToLower(strings.TrimSpace(req.PrivacyMode))
	if retention == "" {
		retention = "standard"
	}
	if err := privacyreceipt.Append(privacyreceipt.Receipt{
		DecisionID:       privacyreceipt.NewID(),
		Project:          result.Project,
		Classification:   string(decision.Classification),
		Provider:         req.Provider,
		Account:          result.Account,
		ProductFamily:    result.Posture.ProductFamily,
		Posture:          string(result.Posture.Status),
		EvidenceRevision: result.Posture.RegistryRevision,
		Retention:        retention,
		Decision:         string(decision.Decision),
		Rule:             decision.Reason,
		FindingCounts:    result.Scan.Counts,
		FindingDigests:   digests,
		Restricted:       result.Scan.RestrictedContext,
		Acknowledged:     req.Acknowledged && !req.Unattended,
		Unattended:       req.Unattended,
		Unknowns:         unknowns,
	}); err != nil {
		return result, fmt.Errorf("privacy gate: record content-free receipt: %w", err)
	}
	switch decision.Decision {
	case privacy.DecisionAllow:
		return result, nil
	case privacy.DecisionRequireAck:
		// A background run can never manufacture human consent. An explicit
		// acknowledgement is honored only on an interactive launch.
		if !req.Unattended && req.Acknowledged {
			return result, nil
		}
		return result, &Refusal{Result: result, AckRequired: !req.Unattended}
	default:
		return result, &Refusal{Result: result}
	}
}

// Decide is the ONE decision function. `commandem privacy evaluate` and the
// mandatory launch seam both call it, so a preview and the launch it previews
// consume identical inputs and produce identical output. Decide performs no
// network access and writes no receipt; Check adds the receipt and the refusal.
func Decide(req Request) (Result, error) {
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
	if req.OpaqueWorkspace && (policy.EffectiveClassification() == privacy.ClassificationRestricted || len(policy.RestrictedPaths) > 0) {
		scan.RestrictedContext = true
	}
	decision := privacy.EvaluateProject(policy, posture.Status, scan)
	if decision.Decision != privacy.DecisionBlock && strings.EqualFold(req.PrivacyMode, "strict") &&
		posture.Status != privacy.StatusLocal &&
		posture.Status != privacy.StatusVerifiedNoTraining &&
		posture.Status != privacy.StatusAttestedNoTraining {
		decision.Decision = privacy.DecisionBlock
		decision.RequiredPosture = privacy.StatusAttestedNoTraining
		decision.Reason = "Strict Privacy requires a local or no-training Profile"
	}
	return Result{Project: project, Provider: req.Provider, Account: req.Account, Posture: posture, Scope: scope, Scan: scan, Decision: decision}, nil
}

func mergeScans(prompt, workspace privacy.ScanResult) privacy.ScanResult {
	merged := privacy.ScanResult{
		SchemaVersion:     1,
		FilesScanned:      workspace.FilesScanned,
		BytesScanned:      prompt.BytesScanned + workspace.BytesScanned,
		Findings:          append(append([]privacy.Finding{}, prompt.Findings...), workspace.Findings...),
		Counts:            map[string]int{},
		RestrictedContext: prompt.RestrictedContext || workspace.RestrictedContext,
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
