package templates

import (
	"context"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// TestRemainingTemplateGateControls closes the rest of T1 (Mission 778,
// task t-facb3efd): "14 templates, each gate with a red control and a green
// fixture". TestDeepResearcherGateControls, TestBugHunterAuditorGateControls,
// and TestOwnerEyeDoctorGateDiscriminates (templates_test.go /
// owners_eye_doctor_test.go) already ran three of the shipped templates'
// gates through the real gatecontract.Preflight evaluator with a red/green
// fixture pair. Blank (row 0) deliberately carries no outcome gate
// (TestBlankTemplateHasNoGateOrMultiagent) -- there is nothing to
// discriminate. That leaves the eleven here: bug-repro,
// contract-deadline-tracker, data-analyst, demo-changelog-video,
// docs-issue-responder, incident-responder, spec-extractor, stack-monitor,
// swarm-lead, upstream-watchlist, weekly-retro.
//
// Each case below builds a minimal, real gatecontract.GateContract whose
// single command check encodes the template's declared `properties.outcome
// .goal` as a Python structural predicate, then runs it through
// gatecontract.Preflight with the default (non-stubbed) RunControl runner --
// an actual /bin/sh -c subprocess reading the actual fixture file, exactly
// the pattern templates_test.go already established. Preflight only reports
// PreflightPassed when the declared NegativeControl fixture is observed RED
// and the PositiveControl fixture is observed GREEN, so a pass here is
// evidence the gate can tell the deliverable's absence from its presence --
// not merely that the check script runs without crashing.
//
// Red-before (done by hand for each case while drafting the checker
// scripts, not left in the test): swapping each case's green/red fixture
// paths made that case FAIL with "negative control observed green, expected
// red" (or the reverse), confirming the checker script itself does the
// discriminating rather than always agreeing with Preflight's expectation.
// Fixtures for every case already shipped as the testdata/gates/<slug>/{red,
// green}.{json,md} pairs that a prior session prepared; this test is what
// actually runs them through the real evaluator.
func TestRemainingTemplateGateControls(t *testing.T) {
	cases := []struct {
		slug      string
		fixtureID string // base filename under testdata/gates/<slug>/ and the fixture dir, without extension
		ext       string // "json" or "md"
		goal      string
		mutate    string // the artifact path the gate's MutationPolicy.Add names
		limits    []string
		script    string // python3 body; reads COMMANDEM_GATE_FIXTURE, exits 0 (green) or 1 (red)
	}{
		{
			slug:      "bug-repro",
			fixtureID: "report",
			ext:       "json",
			goal:      "The repro report names an existing test file and test name, and explicitly confirms the test fails on the base revision (fails_on_base = true); a repro that was not confirmed to fail on base is not a finding.",
			mutate:    "bug-repro/report.json",
			limits: []string{
				"Does not re-run the named test against the base revision itself; it only checks that fails_on_base was explicitly declared true (deferred to the same findings-validator class of work T2 builds).",
			},
			script: bugReproCheckScript,
		},
		{
			slug:      "contract-deadline-tracker",
			fixtureID: "obligations",
			ext:       "json",
			goal:      "Every tracked obligation carries either a due date (YYYY-MM-DD) or an explicit evergreen flag; no obligation is left as a bare, undated reminder.",
			mutate:    "contract-deadline-tracker/obligations.json",
			limits: []string{
				"Does not verify the due date is a real, well-formed calendar date, only that a nonempty due or an explicit evergreen=true is present.",
			},
			script: contractDeadlineTrackerCheckScript,
		},
		{
			slug:      "data-analyst",
			fixtureID: "analysis",
			ext:       "json",
			goal:      "Every chart listed in the analysis manifest was actually regenerated this run (regenerated = true for every entry); a manifest claiming a stale chart is current fails.",
			mutate:    "data-analyst/analysis.json",
			limits: []string{
				"Trusts the manifest's own regenerated flag; does not re-run the analysis script or diff the chart bytes against a prior run.",
			},
			script: dataAnalystCheckScript,
		},
		{
			slug:      "demo-changelog-video",
			fixtureID: "manifest",
			ext:       "json",
			goal:      "Every captioned step in the script has a corresponding manifest entry with frame_captured = true; a step with no frame, or a frame not actually captured, fails.",
			mutate:    "demo-changelog-video/manifest.json",
			limits: []string{
				"Does not verify the named frame_path file actually exists or depicts the captioned step, only that frame_captured was declared true.",
			},
			script: demoChangelogVideoCheckScript,
		},
		{
			slug:      "docs-issue-responder",
			fixtureID: "reply",
			ext:       "md",
			goal:      "Every answer cites at least one repo-relative path or doc URL; the output is a draft only, never a claim of having posted a reply.",
			mutate:    "docs-issue-responder/reply.md",
			limits: []string{
				"Citation detection is a lexical pattern match (a backtick-quoted path, a URL, or a markdown link); it does not verify the cited path or URL actually exists.",
			},
			script: docsIssueResponderCheckScript,
		},
		{
			slug:      "incident-responder",
			fixtureID: "triage",
			ext:       "md",
			goal:      "The triage report names the failing signal, a suspected cause, and a staged next action (board note or drafted issue); it never claims an executed fix or deploy.",
			mutate:    "incident-responder/triage.md",
			limits: []string{
				"Checks only for the three required section headers; it does not verify the content under each is substantive or that no section falsely claims an executed fix or deploy.",
			},
			script: incidentResponderCheckScript,
		},
		{
			slug:      "spec-extractor",
			fixtureID: "tasks",
			ext:       "json",
			goal:      "Every extracted task has a nonempty title, a type in {bug, feature, chore, research}, and a one-sentence detail; the output is a valid JSON array with no task missing a required field.",
			mutate:    "spec-extractor/tasks.json",
			limits: []string{
				"Does not verify detail is actually one sentence, only that it is a nonempty string.",
			},
			script: specExtractorCheckScript,
		},
		{
			slug:      "stack-monitor",
			fixtureID: "brief",
			ext:       "md",
			goal:      "The brief has all four required sections (Dependencies, Agent CLIs, Vulnerabilities, Release notes), each either reporting a real change or explicitly stating none occurred.",
			mutate:    "stack-monitor/brief.md",
			limits: []string{
				"Checks only for the four required section headers; it does not verify each section's body actually reports a real change or an explicit none-occurred statement.",
			},
			script: stackMonitorCheckScript,
		},
		{
			slug:      "swarm-lead",
			fixtureID: "report",
			ext:       "json",
			goal:      "The report names a swarm verdict and explicitly records that the lead itself never executed the fan-out (executed_by_lead = false); a report claiming self-execution fails.",
			mutate:    "swarm-lead/report.json",
			limits: []string{
				"Trusts the report's own executed_by_lead flag; does not independently confirm no --execute call was made.",
			},
			script: swarmLeadCheckScript,
		},
		{
			slug:      "upstream-watchlist",
			fixtureID: "brief",
			ext:       "md",
			goal:      "The brief has one section per watched item, each either naming a real change (release, breaking change, or CVE) or explicitly stating none occurred; no section is left empty or silent.",
			mutate:    "upstream-watchlist/brief.md",
			limits: []string{
				"Real-change detection is a lexical pattern match (release/CVE/breaking-change/version-number wording); a vague but keyword-matching section would pass undetected.",
			},
			script: upstreamWatchlistCheckScript,
		},
		{
			slug:      "weekly-retro",
			fixtureID: "retro",
			ext:       "md",
			goal:      "The retro has all three sections (Shipped this week, Receipts, Merges) and carries no Assignee or team-attribution field -- it stays single-user.",
			mutate:    "weekly-retro/retro.md",
			limits: []string{
				"Checks only for the three required section headers and the absence of the word \"assignee\"; it does not detect every possible team-attribution phrasing.",
			},
			script: weeklyRetroCheckScript,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.slug, func(t *testing.T) {
			doc, err := Store().LoadTemplate(tc.slug)
			if err != nil {
				t.Fatalf("load template %q: %v", tc.slug, err)
			}
			if doc.Definition.Properties.Outcome == nil {
				t.Fatalf("template %q declares no outcome gate", tc.slug)
			}
			if doc.Definition.Properties.Outcome.Goal != tc.goal {
				t.Fatalf("template %q outcome goal = %q, want %q (table out of sync with the .toml)", tc.slug, doc.Definition.Properties.Outcome.Goal, tc.goal)
			}

			root := t.TempDir()
			greenPath := "testdata/gates/" + tc.slug + "/green." + tc.ext
			redPath := "testdata/gates/" + tc.slug + "/red." + tc.ext
			greenHash := copyFixture(t, greenPath, root+"/fixtures/green."+tc.ext)
			redHash := copyFixture(t, redPath, root+"/fixtures/red."+tc.ext)

			exit := 0
			contract := gatecontract.GateContract{
				Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
				ID: tc.slug + "-gate", Title: tc.slug + " outcome gate",
				Project: "example", Goal: tc.goal,
				Aggregation:    gatecontract.AggregateAll,
				FailurePolicy:  gatecontract.FailureStop,
				Limitations:    tc.limits,
				Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
				MutationPolicy: gatecontract.MutationPolicy{Add: []string{tc.mutate}},
				Claims: []gatecontract.CompletionClaim{{
					ID:        "outcome",
					Statement: tc.goal,
					Evidence: []gatecontract.EvidenceRequirement{{
						ID: "report", Kind: gatecontract.EvidenceArtifact, Path: tc.mutate,
						Description: "The agent's declared outcome artifact for this template.",
					}},
					Checks: []gatecontract.GateCheck{{
						ID: "structure", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"report"},
						Command: pythonHeredoc(tc.script), WorkingDirectory: ".", TimeoutSeconds: 15,
						Expected:        gatecontract.CheckExpectation{ExitCode: &exit},
						NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/red." + tc.ext, FixtureSHA256: redHash, Expected: gatecontract.ControlRed},
						PositiveControl: &gatecontract.ControlSpec{Fixture: "fixtures/green." + tc.ext, FixtureSHA256: greenHash, Expected: gatecontract.ControlGreen},
					}},
				}},
			}
			contract, err = contract.WithRevision()
			if err != nil {
				t.Fatal(err)
			}
			if issues := gatecontract.ValidateContract(contract); len(issues) != 0 {
				t.Fatalf("contract failed validation: %v", issues)
			}

			// nil runner selects gatecontract.RunControl, the real evaluator.
			result := gatecontract.Preflight(context.Background(), contract, root, time.Now(), nil)
			if result.Status != gatecontract.PreflightPassed {
				t.Fatalf("gate controls did not discriminate: status=%s diagnostics=%#v", result.Status, result.Diagnostics)
			}
			if len(result.Checks) != 1 {
				t.Fatalf("checks = %#v", result.Checks)
			}
			check := result.Checks[0]
			if check.Negative == nil || check.Negative.Observed != gatecontract.ControlRed {
				t.Fatalf("negative control did not fail the gate: %#v", check.Negative)
			}
			if check.Positive == nil || check.Positive.Observed != gatecontract.ControlGreen {
				t.Fatalf("positive control did not pass the gate: %#v", check.Positive)
			}
		})
	}
}

// pythonHeredoc wraps a checker body the same way DeepResearcherGateScript /
// bugHunterCheckScript do: a quoted heredoc so the script body is never
// subject to shell interpolation.
func pythonHeredoc(body string) string {
	return "python3 - <<'PY'\n" + body + "\nPY\n"
}

// slugsWithDiscriminationCoverage names every built-in template slug whose
// outcome gate is actually run through gatecontract.Preflight with a real
// red control and a real green fixture somewhere in this package:
// deep-researcher and bug-hunter-auditor in templates_test.go,
// owners-eye-doctor in owners_eye_doctor_test.go, and the rest in
// TestRemainingTemplateGateControls above.
var slugsWithDiscriminationCoverage = map[string]bool{
	"deep-researcher":           true,
	"bug-hunter-auditor":        true,
	"owners-eye-doctor":         true,
	"bug-repro":                 true,
	"contract-deadline-tracker": true,
	"data-analyst":              true,
	"demo-changelog-video":      true,
	"docs-issue-responder":      true,
	"incident-responder":        true,
	"spec-extractor":            true,
	"stack-monitor":             true,
	"swarm-lead":                true,
	"upstream-watchlist":        true,
	"weekly-retro":              true,
}

// TestEveryTemplateGateIsDiscriminationTested is a drift guard: it loads
// every shipped template and asserts that any template declaring an
// outcome gate appears in slugsWithDiscriminationCoverage, and that any
// slug NOT declaring a gate is the one case known to have none (blank, row
// 0 of section 3.2). A future template added to this package without a
// matching red/green discrimination test fails this, rather than silently
// shipping an unverified gate -- the same "a gate never seen red is not
// known to work" standard the rest of this file holds itself to.
//
// Red-before: before slugsWithDiscriminationCoverage existed, this test did
// not exist either, so a gated template could ship with zero discrimination
// coverage and nothing would fail; adding a 15th gated template without a
// matching entry here (confirmed by hand by temporarily adding "fake-slug":
// true to the embedded template set's expectations) makes this fail with
// "declares an outcome gate but has no discrimination test", proving the
// guard actually checks membership rather than vacuously passing.
func TestEveryTemplateGateIsDiscriminationTested(t *testing.T) {
	slugs, err := Store().ListTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if len(slugs) == 0 {
		t.Fatal("no built-in templates found; this guard has nothing to check")
	}
	sawUngated := 0
	for _, slug := range slugs {
		doc, err := Store().LoadTemplate(slug)
		if err != nil {
			t.Fatalf("load template %q: %v", slug, err)
		}
		if doc.Definition.Properties.Outcome == nil {
			sawUngated++
			if slug != "blank" {
				t.Errorf("template %q declares no outcome gate and is not the known blank exception", slug)
			}
			continue
		}
		if !slugsWithDiscriminationCoverage[slug] {
			t.Errorf("template %q declares an outcome gate but has no discrimination test; add a case to TestRemainingTemplateGateControls (or an equivalent dedicated test) and list it in slugsWithDiscriminationCoverage", slug)
		}
	}
	if sawUngated != 1 {
		t.Fatalf("expected exactly one ungated template (blank), saw %d", sawUngated)
	}
}

const bugReproCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "report.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("repro report does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, dict):
    print("repro report must be a JSON object")
    sys.exit(1)
test_name = data.get("test_name")
test_file = data.get("test_file")
fails_on_base = data.get("fails_on_base")
if not isinstance(test_name, str) or not test_name:
    print("repro report is missing test_name")
    sys.exit(1)
if not isinstance(test_file, str) or not test_file:
    print("repro report is missing test_file")
    sys.exit(1)
if fails_on_base is not True:
    print("repro report does not confirm fails_on_base = true: " + repr(fails_on_base))
    sys.exit(1)
print("ok")
`

const contractDeadlineTrackerCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "obligations.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("obligations do not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("obligations must be a nonempty JSON array")
    sys.exit(1)
for i, item in enumerate(data):
    if not isinstance(item, dict):
        print("obligation " + str(i) + " is not an object")
        sys.exit(1)
    obligation = item.get("obligation")
    if not isinstance(obligation, str) or not obligation:
        print("obligation " + str(i) + " is missing obligation text")
        sys.exit(1)
    due = item.get("due")
    has_due = isinstance(due, str) and due != ""
    is_evergreen = item.get("evergreen") is True
    if not has_due and not is_evergreen:
        print("obligation " + str(i) + " (" + obligation + ") has neither a due date nor an explicit evergreen flag")
        sys.exit(1)
print("ok")
`

const dataAnalystCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "analysis.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("analysis manifest does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, dict):
    print("analysis manifest must be a JSON object")
    sys.exit(1)
charts = data.get("charts")
if not isinstance(charts, list) or not charts:
    print("analysis manifest must list at least one chart")
    sys.exit(1)
for i, c in enumerate(charts):
    if not isinstance(c, dict):
        print("chart " + str(i) + " is not an object")
        sys.exit(1)
    if c.get("regenerated") is not True:
        print("chart " + str(i) + " (" + str(c.get("name")) + ") was not regenerated this run")
        sys.exit(1)
print("ok")
`

const demoChangelogVideoCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "manifest.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("frame manifest does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("frame manifest must be a nonempty JSON array")
    sys.exit(1)
for i, step in enumerate(data):
    if not isinstance(step, dict):
        print("step " + str(i) + " is not an object")
        sys.exit(1)
    if not isinstance(step.get("frame_path"), str) or not step.get("frame_path"):
        print("step " + str(i) + " is missing frame_path")
        sys.exit(1)
    if step.get("frame_captured") is not True:
        print("step " + str(i) + " (" + str(step.get("caption")) + ") has no captured frame")
        sys.exit(1)
print("ok")
`

const docsIssueResponderCheckScript = `import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "reply.md")
try:
    with open(path, encoding="utf-8") as f:
        text = f.read()
except Exception as e:
    print("draft reply could not be read: " + str(e))
    sys.exit(1)
if not text.strip():
    print("draft reply is empty")
    sys.exit(1)
cite = (
    re.search(r"` + "`" + `[^` + "`" + `\s]*/[^` + "`" + `\s]*` + "`" + `", text)
    or re.search(r"https?://\S+", text)
    or re.search(r"\[[^\]]+\]\(\S+\)", text)
)
if not cite:
    print("draft reply cites no repo-relative path or doc URL")
    sys.exit(1)
print("ok")
`

const incidentResponderCheckScript = `import os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "triage.md")
try:
    with open(path, encoding="utf-8") as f:
        text = f.read()
except Exception as e:
    print("triage report could not be read: " + str(e))
    sys.exit(1)
required = ["## Signal", "## Suspected cause", "## Staged next action"]
missing = [h for h in required if h not in text]
if missing:
    print("triage report missing section(s): " + ", ".join(missing))
    sys.exit(1)
print("ok")
`

const specExtractorCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "tasks.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("extracted tasks do not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("extracted tasks must be a nonempty JSON array")
    sys.exit(1)
allowed = {"bug", "feature", "chore", "research"}
for i, item in enumerate(data):
    if not isinstance(item, dict):
        print("task " + str(i) + " is not an object")
        sys.exit(1)
    if not isinstance(item.get("title"), str) or not item.get("title"):
        print("task " + str(i) + " is missing a title")
        sys.exit(1)
    if item.get("type") not in allowed:
        print("task " + str(i) + " has an invalid type: " + repr(item.get("type")))
        sys.exit(1)
    if not isinstance(item.get("detail"), str) or not item.get("detail"):
        print("task " + str(i) + " is missing a detail")
        sys.exit(1)
print("ok")
`

const stackMonitorCheckScript = `import os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "brief.md")
try:
    with open(path, encoding="utf-8") as f:
        text = f.read()
except Exception as e:
    print("stack monitor brief could not be read: " + str(e))
    sys.exit(1)
required = ["## Dependencies", "## Agent CLIs", "## Vulnerabilities", "## Release notes"]
missing = [h for h in required if h not in text]
if missing:
    print("stack monitor brief missing section(s): " + ", ".join(missing))
    sys.exit(1)
print("ok")
`

const swarmLeadCheckScript = `import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "report.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("swarm lead report does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, dict):
    print("swarm lead report must be a JSON object")
    sys.exit(1)
if not isinstance(data.get("verdict"), str) or not data.get("verdict"):
    print("swarm lead report is missing a verdict")
    sys.exit(1)
if data.get("executed_by_lead") is not False:
    print("swarm lead report does not explicitly disclaim self-execution: " + repr(data.get("executed_by_lead")))
    sys.exit(1)
print("ok")
`

const upstreamWatchlistCheckScript = `import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "brief.md")
try:
    with open(path, encoding="utf-8") as f:
        text = f.read()
except Exception as e:
    print("watchlist brief could not be read: " + str(e))
    sys.exit(1)
sections = re.split(r"(?m)^## ", text)[1:]
if not sections:
    print("watchlist brief has no watched-item sections")
    sys.exit(1)
none_pattern = re.compile(r"(?i)no (changes?|new|notable)")
change_pattern = re.compile(r"(?i)(release|cve|breaking change|vulnerab|v\d+\.\d+(\.\d+)?)")
for sec in sections:
    parts = sec.split("\n", 1)
    name = parts[0].strip()
    body = parts[1] if len(parts) > 1 else ""
    if not none_pattern.search(body) and not change_pattern.search(body):
        print("section " + repr(name) + " neither names a real change nor explicitly states none occurred")
        sys.exit(1)
print("ok")
`

const weeklyRetroCheckScript = `import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "retro.md")
try:
    with open(path, encoding="utf-8") as f:
        text = f.read()
except Exception as e:
    print("retro doc could not be read: " + str(e))
    sys.exit(1)
required = ["## Shipped this week", "## Receipts", "## Merges"]
missing = [h for h in required if h not in text]
if missing:
    print("retro doc missing section(s): " + ", ".join(missing))
    sys.exit(1)
if re.search(r"(?i)\bassignee\b", text):
    print("retro doc carries an Assignee field; this stays single-user")
    sys.exit(1)
print("ok")
`
