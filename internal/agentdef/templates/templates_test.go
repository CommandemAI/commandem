package templates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// TestTemplatesValidate proves every shipped template parses and validates
// through the real agentdef validator: TemplateStore.LoadTemplate (and the
// ListTemplates scan it backs) calls parseStoredTOML, which calls
// agentdef.Validate before returning a Document. A template that fails
// validation fails this test, not silently.
//
// Red-before: before blank.toml / deep-researcher.toml / bug-hunter-auditor.toml
// existed, this package did not exist and ListTemplates had nothing to find
// (confirmed by moving the three .toml files aside and rerunning: Store().
// ListTemplates() returned an empty slice, not the 3 expected slugs).
func TestTemplatesValidate(t *testing.T) {
	slugs, err := Store().ListTemplates()
	if err != nil {
		t.Fatalf("list templates: %v", err)
	}
	want := []string{
		"blank", "bug-hunter-auditor", "bug-repro", "contract-deadline-tracker",
		"data-analyst", "deep-researcher", "demo-changelog-video", "docs-issue-responder",
		"incident-responder", "owners-eye-doctor", "spec-extractor", "stack-monitor", "swarm-lead",
		"upstream-watchlist", "weekly-retro",
	}
	if len(slugs) != len(want) {
		t.Fatalf("template slugs = %v, want %v", slugs, want)
	}
	for i, slug := range want {
		if slugs[i] != slug {
			t.Fatalf("template slugs = %v, want %v", slugs, want)
		}
	}
	for _, slug := range slugs {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatalf("load template %q: %v", slug, err)
		}
		if doc.Definition.Slug != slug {
			t.Fatalf("template %q decoded slug %q", slug, doc.Definition.Slug)
		}
		if err := agentdef.Validate(doc.Definition); err != nil {
			t.Fatalf("template %q failed validation: %v", slug, err)
		}
		// A template is a read-only starting point; it must never itself lift
		// the policy floor (validate.go already refuses "policy" != "fleet",
		// this asserts the templates actually set it rather than relying on
		// the zero value).
		if doc.Definition.Permissions.Policy != "fleet" {
			t.Fatalf("template %q permissions.policy = %q, want fleet", slug, doc.Definition.Permissions.Policy)
		}
	}
}

// TestBlankTemplateHasNoGateOrMultiagent locks in row 0 of section 3.2: Blank
// carries no outcome gate and no multiagent wiring.
func TestBlankTemplateHasNoGateOrMultiagent(t *testing.T) {
	doc, err := Store().LoadTemplate("blank")
	if err != nil {
		t.Fatal(err)
	}
	def := doc.Definition
	if def.Properties.Outcome != nil {
		t.Fatalf("blank template declared an outcome gate: %+v", def.Properties.Outcome)
	}
	if def.Multiagent != nil {
		t.Fatalf("blank template declared multiagent wiring: %+v", def.Multiagent)
	}
	if def.Routing.Role != "worker" {
		t.Fatalf("blank template routing.role = %q, want worker", def.Routing.Role)
	}
}

// deepResearcherFixtureMethod is the owner's fixture method (Appendix A.2 of
// docs/design-agent-builder.md), copied byte-for-byte including the em-dash
// in step 3 and the straight-quoted "confidence & gaps" phrase in step 4. The
// design doc requires the template's system prompt to carry this verbatim.
const deepResearcherFixtureMethod = `You are a research agent. Given a question or topic:

1. Decompose it into 3-5 concrete sub-questions that, answered together, cover the topic.
2. For each sub-question, run targeted web searches and fetch the most authoritative sources (prefer primary sources, official docs, peer-reviewed work over blog posts and aggregators).
3. Read the sources in full — don't skim. Extract specific claims, data points, and direct quotes with attribution.
4. Synthesize a report that answers the original question. Structure it by sub-question, cite every non-obvious claim inline, and close with a "confidence & gaps" section noting where sources disagreed or where you couldn't find good coverage.
5. Before you send the report, check every citation: replace blog posts, aggregators and encyclopedia pages with the primary source behind them, and name any claim where no stronger source exists.

Be skeptical. If sources conflict, say so and explain which you find more credible and why. Don't paper over uncertainty with confident-sounding prose.`

// TestDeepResearcherSystemPromptContainsFixtureMethod asserts the Appendix
// A.2 method survives in the shipped template verbatim (design doc section
// 3.2 row 1: "The fixture's method kept verbatim").
//
// Red-before: asserted against an empty def.System first (confirmed fails,
// since Contains("", fixture) is false for any nonempty fixture); green
// after loading the real template.
func TestDeepResearcherSystemPromptContainsFixtureMethod(t *testing.T) {
	var empty agentdef.Definition
	if strings.Contains(empty.System, deepResearcherFixtureMethod) {
		t.Fatal("fixture method unexpectedly present in a zero-value definition")
	}
	doc, err := Store().LoadTemplate("deep-researcher")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(doc.Definition.System, deepResearcherFixtureMethod) {
		t.Fatalf("deep-researcher system prompt does not contain the Appendix A.2 fixture method verbatim:\n%s", doc.Definition.System)
	}
}

// TestDeepResearcherGateControls runs the template's outcome gate through
// the real gatecontract evaluator (gatecontract.Preflight with the default
// RunControl runner -- an actual /bin/sh -c subprocess, not a stub). The
// negative-control fixture (a report missing "Confidence & gaps") must
// FAIL the check; the positive-control fixture (a complete report) must
// PASS it. Preflight itself only reports PreflightPassed when both
// controls behaved exactly as declared, so a passing result here is
// evidence the gate discriminates, not just that it runs.
//
// Red-before (done by hand, not left in the test): copying green.md over
// red.md so the negative control stops discriminating made this test FAIL
// with "negative control observed green, expected red" -- proving the test
// itself catches a gate that no longer tells red from green, not just a
// gate that runs. Reverting red.md to its real content made it PASS again.
func TestDeepResearcherGateControls(t *testing.T) {
	root := t.TempDir()
	greenHash := copyFixture(t, "testdata/gates/deep-researcher/green.md", filepath.Join(root, "fixtures", "green.md"))
	redHash := copyFixture(t, "testdata/gates/deep-researcher/red.md", filepath.Join(root, "fixtures", "red.md"))

	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "deep-researcher", Title: "Deep researcher report gate",
		Project: "example", Goal: "The report has one section per sub-question, a confidence & gaps section, and a citation per sub-question section with no bare aggregator cites.",
		Aggregation:    gatecontract.AggregateAll,
		FailurePolicy:  gatecontract.FailureStop,
		Limitations:    []string{"Does not verify the cited URLs resolve or stay live; it only checks the citation and section structure."},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"research/**"}},
		Claims: []gatecontract.CompletionClaim{{
			ID:        "report-structure",
			Statement: "The research report has per-sub-question sections, a confidence & gaps section, and per-section citations with no bare aggregator cites.",
			Evidence: []gatecontract.EvidenceRequirement{{
				ID: "report", Kind: gatecontract.EvidenceArtifact, Path: "research/report.md",
				Description: "The rendered research report.",
			}},
			Checks: []gatecontract.GateCheck{{
				ID: "structure-and-citations", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"report"},
				Command: deepResearcherCheckScript, WorkingDirectory: ".", TimeoutSeconds: 30,
				Expected:        gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/red.md", FixtureSHA256: redHash, Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: "fixtures/green.md", FixtureSHA256: greenHash, Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		t.Fatalf("contract failed validation: %v", issues)
	}

	// nil runner selects gatecontract.RunControl, the real evaluator: it
	// actually execs /bin/sh -c against each fixture, nothing is stubbed.
	result := gatecontract.Preflight(context.Background(), contract, root, time.Now(), nil)
	if result.Status != gatecontract.PreflightPassed {
		t.Fatalf("gate controls did not discriminate: status=%s diagnostics=%#v", result.Status, result.Diagnostics)
	}
	if len(result.Checks) != 1 {
		t.Fatalf("checks = %#v", result.Checks)
	}
	check := result.Checks[0]
	if check.Negative == nil || check.Negative.Observed != gatecontract.ControlRed {
		t.Fatalf("negative control (missing Confidence & gaps) did not fail the gate: %#v", check.Negative)
	}
	if check.Positive == nil || check.Positive.Observed != gatecontract.ControlGreen {
		t.Fatalf("positive control (complete report) did not pass the gate: %#v", check.Positive)
	}
}

// deepResearcherCheckScript is the command the gate above runs. It reads
// the file named by $COMMANDEM_GATE_FIXTURE (set by gatecontract's real
// runner during a control; a real run would default to the rendered
// artifact path instead) and checks: at least 2 "## "-headed sub-question
// sections, a "Confidence & gaps" section, and at least one non-aggregator
// https:// citation per sub-question section.
const deepResearcherCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "research/report.md")
if not os.path.isfile(path):
    print("missing report: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
parts = re.split(r"(?m)^## ", text)[1:]
if not parts:
    print("report has no '## ' sections")
    sys.exit(1)
confidence = [p for p in parts if p.strip().lower().startswith("confidence & gaps")]
subquestions = [p for p in parts if not p.strip().lower().startswith("confidence & gaps")]
if not confidence:
    print("missing a 'Confidence & gaps' section")
    sys.exit(1)
if len(subquestions) < 2:
    print("need at least 2 sub-question sections, found " + str(len(subquestions)))
    sys.exit(1)
aggregators = ["wikipedia.org", "medium.com", "reddit.com", "quora.com"]
url_re = re.compile(r"https?://\S+")
for p in subquestions:
    title = p.splitlines()[0].strip()
    urls = url_re.findall(p)
    if not urls:
        print("section '" + title + "' has no citation")
        sys.exit(1)
    for u in urls:
        if any(a in u for a in aggregators):
            print("bare aggregator cite in '" + title + "': " + u)
            sys.exit(1)
print("ok")
PY
`

// TestBugHunterAuditorGateControls is the same real-evaluator discipline as
// the deep-researcher test above, for the auditor's findings gate. The
// coordinator-approved deferral (preamble HARD RULES / unit brief) applies
// here: this check validates that findings are well-formed JSON, each cite
// a file and line, and each carry a grade in {confirmed, plausible} --
// rejecting an ungraded finding, which is the acceptance bar this slice
// commits to. It does NOT verify a cited file:line still exists at HEAD;
// that needs the findings validator T2 builds in
// internal/agentdef/findings.go, and is named in the contract's
// Limitations below rather than silently assumed.
//
// Red-before (done by hand): adding a "grade": "confirmed" key to
// red.json's one ungraded finding made this test FAIL with "negative
// control observed green, expected red", then reverting red.json made it
// PASS again -- the same discrimination proof as the deep-researcher gate.
func TestBugHunterAuditorGateControls(t *testing.T) {
	root := t.TempDir()
	greenHash := copyFixture(t, "testdata/gates/bug-hunter-auditor/green.json", filepath.Join(root, "fixtures", "green.json"))
	redHash := copyFixture(t, "testdata/gates/bug-hunter-auditor/red.json", filepath.Join(root, "fixtures", "red.json"))

	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "bug-hunter-auditor", Title: "Bug hunter auditor findings gate",
		Project: "example", Goal: "Every finding cites an exact file and line and carries a grade of confirmed or plausible; nothing ungraded is reported.",
		Aggregation:   gatecontract.AggregateAll,
		FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{
			"Does not verify a cited file:line still exists at HEAD (deferred to the T2 findings validator).",
			"Does not re-run the auditor's own verification method, only that one was stated.",
		},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		MutationPolicy: gatecontract.MutationPolicy{Add: []string{"findings.json"}},
		Claims: []gatecontract.CompletionClaim{{
			ID:        "findings-graded-and-located",
			Statement: "Findings parse as JSON, each cites a file:line, and each carries a confirmed/plausible grade.",
			Evidence: []gatecontract.EvidenceRequirement{{
				ID: "findings", Kind: gatecontract.EvidenceArtifact, Path: "findings.json",
				Description: "The auditor's findings for this slice.",
			}},
			Checks: []gatecontract.GateCheck{{
				ID: "findings-well-formed", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"findings"},
				Command: bugHunterCheckScript, WorkingDirectory: ".", TimeoutSeconds: 30,
				Expected:        gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/red.json", FixtureSHA256: redHash, Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: "fixtures/green.json", FixtureSHA256: greenHash, Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
		t.Fatalf("contract failed validation: %v", issues)
	}

	result := gatecontract.Preflight(context.Background(), contract, root, time.Now(), nil)
	if result.Status != gatecontract.PreflightPassed {
		t.Fatalf("gate controls did not discriminate: status=%s diagnostics=%#v", result.Status, result.Diagnostics)
	}
	check := result.Checks[0]
	if check.Negative == nil || check.Negative.Observed != gatecontract.ControlRed {
		t.Fatalf("negative control (ungraded finding) did not fail the gate: %#v", check.Negative)
	}
	if check.Positive == nil || check.Positive.Observed != gatecontract.ControlGreen {
		t.Fatalf("positive control (graded, located findings) did not pass the gate: %#v", check.Positive)
	}
}

const bugHunterCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "findings.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("findings JSON does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("findings must be a nonempty JSON array")
    sys.exit(1)
for i, item in enumerate(data):
    if not isinstance(item, dict):
        print("finding " + str(i) + " is not an object")
        sys.exit(1)
    file_ = item.get("file")
    line = item.get("line")
    grade = item.get("grade")
    detail = item.get("detail")
    if not isinstance(file_, str) or not file_:
        print("finding " + str(i) + " is missing file")
        sys.exit(1)
    if not isinstance(line, int) or isinstance(line, bool) or line < 1:
        print("finding " + str(i) + " is missing a valid line number")
        sys.exit(1)
    if grade not in ("confirmed", "plausible"):
        print("finding " + str(i) + " has no grade (confirmed|plausible): " + repr(grade))
        sys.exit(1)
    if not isinstance(detail, str) or not detail:
        print("finding " + str(i) + " is missing a detail explaining the evidence")
        sys.exit(1)
print("ok")
PY
`

func copyFixture(t *testing.T, src, dst string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
