package agentdef

// Property glue: pure renderers from a Definition's Properties (section 3.1
// of the agent builder design note (internal)) into the shape the rest of commandem
// already understands -- a triggers rule, a gate contract file, a confined
// artifact path. These functions never touch the filesystem for anything
// other than READ-ONLY symlink resolution during artifact confinement; they
// return bytes and paths, and writing them is the CLI's job (A4).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/triggers"
)

// ScheduleRuleName derives the deterministic triggers.Rule name for an
// agent's Recurring property, so re-rendering the same agent (and merging
// by name) is idempotent instead of piling up duplicate rules.
func ScheduleRuleName(slug string) string {
	return "agent-" + slug
}

// RenderSchedule turns a Recurring agent's Properties.Schedule into exactly
// one triggers.Rule that stages a plan-only task.
//
// The rendered Action is ALWAYS triggers.ActionEnqueue. It is written into
// the triggers.Rule literal as the package constant, never assembled from
// def's fields (goal, description, name, profile, project) or from
// Schedule.Mode -- so there is no input, however adversarial, that can
// cause this function to emit a rule with any other Do. Schedule.Mode must
// equal "stage" exactly (D5: Recurring stays local and stage-only; a
// scheduled agent never executes and never launches a swarm on its own) or
// RenderSchedule refuses outright and emits nothing.
//
// The returned bytes are a single [[rule]] TOML block built through
// triggers.Config and the BurntSushi structured encoder -- never string
// formatting -- so a goal/description/profile/project value containing TOML
// metacharacters (quotes, newlines, a literal "[[rule]]" or "do = ...")
// cannot break out of its field and inject a second rule or a different
// action; the encoder escapes it into one TOML string value. The caller
// (A4) merges the block into triggers.toml.
func RenderSchedule(def Definition, project string) ([]byte, triggers.Rule, error) {
	if !IsSlug(def.Slug) {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: invalid agent slug %q", def.Slug)
	}
	sched := def.Properties.Schedule
	if sched == nil {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: definition has no schedule property")
	}
	if sched.Mode != "stage" {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: mode must be \"stage\", not %q; a schedule never executes an agent", sched.Mode)
	}
	cron := strings.TrimSpace(sched.Cron)
	if cron == "" {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: cron is required")
	}
	if _, err := triggers.ParseSchedule(cron); err != nil {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: %w", err)
	}

	task := firstNonEmpty(
		def.Properties.Outcome.goalOrEmpty(),
		def.Description,
		def.Name,
	)
	if task == "" {
		task = "Run agent " + def.Slug + "."
	}

	rule := triggers.Rule{
		Name:     ScheduleRuleName(def.Slug),
		Project:  strings.TrimSpace(project),
		Schedule: cron,
		Do:       string(triggers.ActionEnqueue), // hardcoded: see doc comment above
		Task:     task,
		Profile:  strings.TrimSpace(def.Routing.Account),
	}

	cfg := triggers.Config{Rules: []triggers.Rule{rule}}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(cfg); err != nil {
		return nil, triggers.Rule{}, fmt.Errorf("agent schedule: encode trigger rule: %w", err)
	}
	return buf.Bytes(), rule, nil
}

// goalOrEmpty reads Outcome.Goal defensively: a Recurring agent need not
// also be Outcome-optimizing, so Outcome may be nil.
func (o *Outcome) goalOrEmpty() string {
	if o == nil {
		return ""
	}
	return strings.TrimSpace(o.Goal)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// RenderOutcomeGate turns an Outcome-optimizing agent's Properties.Outcome
// into a draft gatecontract.GateContract: one claim stating the goal,
// backed by a single manual-review check. This is deliberately a SKELETON,
// not a finished gate -- the template-specific completion checks (the Deep
// researcher report shape, the Bug repro inverted gate, a command that must
// exit 0, ...) are authored content that belongs to the template (T1), not
// something four words of Outcome.Goal can derive. What this renders is a
// real, gatecontract.ValidateContract-clean contract a template or the
// owner tightens (adding command/artifact/diff checks and control
// fixtures) before `gate preflight` or `gate resolve` ever runs against it.
// Provenance is recorded as model-suggested and unreviewed, so nothing
// downstream mistakes a freshly rendered gate for one ready to arm.
//
// Returns the encoded JSON bytes and the gate's project-relative path
// (Properties.Outcome.Gate if set, else the conventional
// ".commandem/gates/<slug>.json"). The path is confined the same way
// Validate already confines it (relative, no ".." escape); writing it
// through gatecontract.ContractPath (A4's job) adds the symlink-aware,
// filesystem-backed confinement gatecontract itself already owns.
func RenderOutcomeGate(def Definition, project string) ([]byte, string, error) {
	if !IsSlug(def.Slug) {
		return nil, "", fmt.Errorf("agent outcome: invalid agent slug %q", def.Slug)
	}
	outcome := def.Properties.Outcome
	if outcome == nil {
		return nil, "", fmt.Errorf("agent outcome: definition has no outcome property")
	}
	goal := strings.TrimSpace(outcome.Goal)
	if goal == "" {
		return nil, "", fmt.Errorf("agent outcome: goal is required")
	}
	project = strings.TrimSpace(project)
	if project == "" {
		return nil, "", fmt.Errorf("agent outcome: project is required")
	}
	title := strings.TrimSpace(def.Name)
	if title == "" {
		return nil, "", fmt.Errorf("agent outcome: agent name is required for the gate title")
	}

	relPath := strings.TrimSpace(outcome.Gate)
	if relPath == "" {
		relPath = gatecontract.ProjectGateDirectory + "/" + def.Slug + ".json"
	}
	if err := confinedPath(relPath); err != nil {
		return nil, "", fmt.Errorf("agent outcome.gate: %w", err)
	}

	contract := gatecontract.GateContract{
		Format:        gatecontract.ContractFormat,
		SchemaVersion: gatecontract.SchemaVersion,
		ID:            def.Slug,
		Title:         title,
		Project:       project,
		Goal:          goal,
		Claims: []gatecontract.CompletionClaim{{
			ID:        "deliverable",
			Statement: goal,
			Evidence: []gatecontract.EvidenceRequirement{{
				ID:          "owner-review",
				Kind:        gatecontract.EvidenceManualReview,
				Description: "The owner reviews the agent's output against the stated goal.",
			}},
			Checks: []gatecontract.GateCheck{{
				ID:          "owner-approves",
				Kind:        gatecontract.CheckManualReview,
				EvidenceIDs: []string{"owner-review"},
				Expected:    gatecontract.CheckExpectation{ReviewDecision: gatecontract.ReviewApproved},
			}},
		}},
		Aggregation:   gatecontract.AggregateAll,
		FailurePolicy: gatecontract.FailureRequirePerson,
		Limitations: []string{
			"This is an unreviewed skeleton gate rendered from properties.outcome: it only confirms the owner reviewed the output against the stated goal, not that the deliverable has any particular shape.",
		},
		Provenance: gatecontract.Provenance{Source: gatecontract.ProvenanceModelSuggested},
	}

	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		return nil, "", fmt.Errorf("agent outcome: rendered gate contract failed validation: %s", issues.Error())
	}

	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("agent outcome: encode gate contract: %w", err)
	}
	return append(data, '\n'), relPath, nil
}

// ConfineArtifactPath validates an Artifact.Path template against repoRoot
// and returns the cleaned, repo-relative path.
//
// It refuses:
//   - an absolute path or a Windows volume/drive form (confinedPath, the
//     same string-level check Validate already applies to this field);
//   - a ".." segment that would walk above repoRoot, however it is spelled
//     (confinedPath again, via filepath.Clean);
//   - a path whose deepest EXISTING ancestor resolves outside repoRoot once
//     symlinks are followed -- the one escape a string-only check cannot
//     see, because a repo-relative-looking path can still point outside
//     the repo if some ancestor directory is a symlink planted there.
//
// It does not require the final, possibly templated leaf
// ("{{date}}-{{slug}}.md") to exist: only existing ancestor directories are
// resolved, so a brand-new nested artifact path is accepted.
func ConfineArtifactPath(def Definition, repoRoot string) (string, error) {
	artifact := def.Properties.Artifact
	if artifact == nil {
		return "", fmt.Errorf("agent artifact: definition has no artifact property")
	}
	if !contains(ArtifactKinds(), artifact.Kind) {
		return "", fmt.Errorf("agent artifact: unknown artifact kind %q", artifact.Kind)
	}
	if err := confinedPath(artifact.Path); err != nil {
		return "", fmt.Errorf("agent artifact.path: %w", err)
	}
	if strings.TrimSpace(repoRoot) == "" {
		return "", fmt.Errorf("agent artifact.path: repo root is required")
	}

	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", fmt.Errorf("agent artifact.path: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("agent artifact.path: resolve repo root: %w", err)
	}

	clean := filepath.Clean(filepath.FromSlash(artifact.Path))
	target := filepath.Join(root, clean)

	// Walk up to the deepest ancestor that actually exists. EvalSymlinks on
	// that single ancestor resolves every symlink in the chain up to it in
	// one call, so we never need to resolve the (possibly nonexistent)
	// templated leaf itself.
	ancestor := target
	for {
		if _, statErr := os.Lstat(ancestor); statErr == nil {
			break
		} else if !os.IsNotExist(statErr) {
			return "", fmt.Errorf("agent artifact.path: %w", statErr)
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			break // reached a filesystem root; root itself always exists
		}
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", fmt.Errorf("agent artifact.path: %w", err)
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("agent artifact.path: escapes the project root")
	}
	return filepath.ToSlash(clean), nil
}
