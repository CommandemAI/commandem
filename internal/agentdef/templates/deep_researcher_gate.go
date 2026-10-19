package templates

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// These payloads are shipped bytes, not user-authored or reviewed contracts.
//
//go:embed deep_researcher_gate.py
var deepResearcherGateSource string

//go:embed testdata/gates/deep-researcher/red.md
var deepResearcherRed string

//go:embed testdata/gates/deep-researcher/green.md
var deepResearcherGreen string

const deepResearcherFixtureDir = ".commandem/gate-fixtures/deep-researcher-v1/"

// TemplateGateFile is a proposed file for explicit manual saving. Rendering
// never checks or writes its path. Content and its hash cover exact raw bytes.
type TemplateGateFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	SHA256  string `json:"sha256"`
}

// TemplateGateBundle exports ONE builtin's authored structure check. It is not
// installed, reviewed, preflighted, tied to HEAD, or evidence an agent ran.
type TemplateGateBundle struct {
	SchemaVersion   int                       `json:"schema_version"`
	Template        string                    `json:"template"`
	Project         string                    `json:"project"`
	TemplateVersion int                       `json:"template_version"`
	TemplateSHA256  string                    `json:"template_sha256"`
	CheckerSHA256   string                    `json:"checker_sha256"`
	EvidencePath    string                    `json:"evidence_path"`
	Status          string                    `json:"status"`
	Contract        gatecontract.GateContract `json:"contract"`
	Files           []TemplateGateFile        `json:"files"`
	Limits          []string                  `json:"limits"`
	NextStep        string                    `json:"next_step"`
}

// ValidateDeepResearcherEvidencePath is lexical only: it performs no project
// path probe. Accepted bytes stay exact and are also literal mutation patterns.
func ValidateDeepResearcherEvidencePath(path string) error {
	invalid := func() error {
		return fmt.Errorf("template gate requires a concrete portable relative UTF-8 evidence path (1-1024 bytes), outside the reserved .commandem namespace")
	}
	if path == "" || len(path) > 1024 || !utf8.ValidString(path) || strings.TrimSpace(path) != path ||
		strings.ContainsAny(path, `\:*?[]`) || strings.Contains(path, "{{") || strings.Contains(path, "}}") {
		return invalid()
	}
	for _, r := range path {
		if unicode.IsControl(r) {
			return invalid()
		}
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".commandem") {
			return invalid()
		}
	}
	return nil
}

func deepResearcherSHA(data string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
}

// DeepResearcherGateScript binds an explicit path as a Python string literal
// inside a fixed, quoted heredoc. It never starts a process. The fixed checker
// source hash differs from the existing check/contract hashes of bound bytes.
func DeepResearcherGateScript(evidencePath string) (string, error) {
	if err := ValidateDeepResearcherEvidencePath(evidencePath); err != nil {
		return "", err
	}
	literal, err := json.Marshal(evidencePath)
	if err != nil {
		return "", fmt.Errorf("template gate evidence path could not be encoded")
	}
	return "python3 -I - <<'COMMANDEM_DEEP_RESEARCHER_V1'\nEVIDENCE_PATH = " + string(literal) + "\n" +
		deepResearcherGateSource + "\nCOMMANDEM_DEEP_RESEARCHER_V1\n", nil
}

// RenderDeepResearcherGateBundle uses only shipped embedded source. It does not
// load edited project definitions or infer approval from template provenance.
func RenderDeepResearcherGateBundle(project, evidencePath string) (TemplateGateBundle, error) {
	if strings.TrimSpace(project) == "" || !utf8.ValidString(project) || strings.ContainsFunc(project, unicode.IsControl) {
		return TemplateGateBundle{}, fmt.Errorf("template gate requires a valid project label")
	}
	command, err := DeepResearcherGateScript(evidencePath)
	if err != nil {
		return TemplateGateBundle{}, err
	}
	doc, err := Store().LoadTemplate("deep-researcher")
	if err != nil || doc.Definition.Schema != agentdef.SchemaName || doc.Definition.Version != 1 || doc.Definition.Slug != "deep-researcher" {
		return TemplateGateBundle{}, fmt.Errorf("deep-researcher builtin unavailable or unsupported")
	}
	files := []TemplateGateFile{
		{Path: deepResearcherFixtureDir + "red.md", Content: deepResearcherRed, SHA256: deepResearcherSHA(deepResearcherRed)},
		{Path: deepResearcherFixtureDir + "green.md", Content: deepResearcherGreen, SHA256: deepResearcherSHA(deepResearcherGreen)},
	}
	limits := []string{
		"Authored unreviewed bundle only: no files saved, gate installed, review, preflight, agent, or provider execution.",
		"Checks report structure and citation-shaped text only; not source primacy, citation truth/liveness, research quality, or treatment provenance.",
		"Fixed checker_sha256 identifies unbound shipped source; the contract revision and check hash identify exact path-bound command bytes. No HEAD binding.",
		"Checker reader: confined regular file, no-follow components, at most 1 MiB plus one overflow probe; no elapsed, snapshot-stability, or descendant guarantee.",
		"Preflight reads fixture bytes before this checker; use only owned regular small fixtures there. Hostile-file safety is limited to direct checker execution.",
		"Requires POSIX shell, Python3 and descriptor-relative no-follow support; ambiguous root aliases refuse. Missing Python shell exit127 is existing ControlRed, not typed infrastructure; the positive control fails too.",
		"Ordinary CLI startup may recover abandoned sessions before this handler. Logging Init selects a level; it is not a disk writer. No global no-write claim.",
	}
	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "deep-researcher-report-v1", Title: "Deep researcher report structure",
		Project: project, Goal: "A report has subquestion sections, Confidence & gaps, and citation-shaped text under the disclosed structural predicate.",
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureRequirePerson,
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceProjectDefault, Reviewed: false},
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{evidencePath}, Change: []string{evidencePath}},
		Limitations:    append([]string(nil), limits...),
		Claims: []gatecontract.CompletionClaim{{
			ID: "report-structure", Statement: "Report has at least two subquestion sections, Confidence & gaps, and non-aggregator-looking citations per subquestion.",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "report", Kind: gatecontract.EvidenceArtifact, Path: evidencePath,
				Description: "Explicit caller-selected report; contents are inspected only when the checker is separately run."}},
			Checks: []gatecontract.GateCheck{{
				ID: "structure-and-citations", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"report"},
				Command: command, WorkingDirectory: ".", TimeoutSeconds: 30, Expected: gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: files[0].Path, FixtureSHA256: files[0].SHA256, Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: files[1].Path, FixtureSHA256: files[1].SHA256, Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	contract, err = contract.WithRevision()
	if err != nil || len(gatecontract.ValidateContract(contract)) != 0 {
		return TemplateGateBundle{}, fmt.Errorf("template gate contract could not be constructed")
	}
	return TemplateGateBundle{
		SchemaVersion: 1, Template: "deep-researcher", Project: project, TemplateVersion: 1,
		TemplateSHA256: deepResearcherSHA(string(doc.Data)), CheckerSHA256: deepResearcherSHA(deepResearcherGateSource),
		EvidencePath: evidencePath, Status: "authored_unreviewed_not_written", Contract: contract, Files: files, Limits: limits,
		NextStep: "Inspect and explicitly save the contract and fixtures, review its claims, then invoke existing gate preflight. Nothing was installed, reviewed, or run by this export.",
	}, nil
}
