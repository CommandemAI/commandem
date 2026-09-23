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
	// OpaqueWorkspace means the provider-native client can inspect files in
	// WorkingDir after spawn. Classification and configured restricted paths
	// therefore apply even when the current prompt does not name a file.
	OpaqueWorkspace bool
}

type Result struct {
	Project  string             `json:"project,omitempty"`
	Provider string             `json:"provider"`
	Account  string             `json:"account"`
	Posture  privacy.Posture    `json:"posture"`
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
	req.Provider = canonicalProvider(req.Provider)
	if strings.TrimSpace(req.Account) == "" {
		req.Account = agentaccount.DefaultName
	}
	policy, project, err := projectPolicy(req.WorkingDir, req.Project)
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
	if req.OpaqueWorkspace && (policy.EffectiveClassification() == privacy.ClassificationRestricted || len(policy.RestrictedPaths) > 0) {
		scan.RestrictedContext = true
	}
	decision := privacy.EvaluateProject(policy, posture.Status, scan)
	result := Result{Project: project, Provider: req.Provider, Account: req.Account, Posture: posture, Scan: scan, Decision: decision}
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

func projectPolicy(workingDir, fallbackName string) (privacy.ProjectPolicy, string, error) {
	dir := strings.TrimSpace(workingDir)
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return privacy.ProjectPolicy{}, fallbackName, err
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return privacy.ProjectPolicy{}, fallbackName, err
	}
	for current := filepath.Clean(abs); ; current = filepath.Dir(current) {
		if registry.HasManifest(current) {
			cfg, loadErr := registry.LoadManifest(current)
			if loadErr != nil {
				return privacy.ProjectPolicy{}, fallbackName, loadErr
			}
			return cfg.Privacy, cfg.Name, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}
	// Unmanaged paths retain the safe, backward-compatible internal default.
	return privacy.ProjectPolicy{}, fallbackName, nil
}
