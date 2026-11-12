package compile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

// TestAllTemplatesValidateCompileAndGate is the T1 table test (Mission 778
// task t-facb3efd): it iterates EVERY built-in template -- not just the
// three-template flagship slice TestFlagshipTemplatesCompileForClaude
// already covers -- and asserts, for each:
//
//  1. Validate: the embedded TOML parses and passes agentdef.Validate (also
//     exercised by templates.Store().LoadTemplate itself, reasserted here
//     explicitly so this test stands on its own).
//  2. Compile: the definition compiles for every local engine target
//     (claude, codex, gemini, antigravity, local) without error, with one
//     documented, pre-existing exception: a template whose [model].id is
//     pinned to a specific claude model id (deep-researcher,
//     bug-hunter-auditor -- both landed before this unit, out of its scope
//     to alter) is REFUSED by compileCodex's engine-mismatch guard
//     (codex.go, TestCodexRefusesClaudeModel) by design, not by accident --
//     a claude model id under codex's own provider is a guaranteed mismatch
//     at spawn time. None of this unit's own 11 templates pin a model, so
//     none hit it.
//  3. Gate red/green: for every template that declares
//     properties.outcome.gate (every template except Blank, which row 0 of
//     section 3.2 and TestBlankTemplateHasNoGateOrMultiagent deliberately
//     carry none for), the template's real outcome gate -- built from the
//     same gatecontract.GateContract shape `commandem gate` evaluates, run
//     through the real gatecontract.Preflight evaluator (an actual
//     /bin/sh -c subprocess per control, nothing stubbed) -- must FAIL
//     against a negative-control fixture where the deliverable is absent or
//     incomplete, and PASS against a positive-control fixture where it is
//     present. A gate that cannot tell red from green is not evidence of
//     anything (CLAUDE.md "a gate never seen red is not known to work").
//
// gateCases below is deliberately a closed table keyed by slug: a template
// gaining an outcome gate without a matching entry here fails loudly
// (below, "declares an outcome gate but has no gateCases entry"), so the
// red/green discrimination can never silently go unchecked for a future
// template.
func TestAllTemplatesValidateCompileAndGate(t *testing.T) {
	slugs, err := templates.Store().ListTemplates()
	if err != nil {
		t.Fatalf("list templates: %v", err)
	}
	want := []string{
		"blank", "bug-hunter-auditor", "bug-repro", "commander", "contract-deadline-tracker",
		"data-analyst", "debugger", "deep-researcher", "demo-changelog-video", "developer",
		"docs-issue-responder", "fable", "feedback-triager", "incident-responder",
		"orchestrator", "owners-eye-doctor", "planner", "release-manager", "research-lead",
		"researcher", "reviewer", "spec-extractor", "stack-monitor", "swarm-lead", "tester",
		"upstream-watchlist", "weekly-retro",
	}
	if len(slugs) != len(want) {
		t.Fatalf("template slugs = %v (%d), want %v (%d)", slugs, len(slugs), want, len(want))
	}
	for i, w := range want {
		if slugs[i] != w {
			t.Fatalf("template slugs = %v, want %v", slugs, want)
		}
	}

	// codexModelPinned: see the function doc above. Pre-existing, landed
	// before this unit; recorded here so the exception is explicit rather
	// than a silently-skipped failure. commander (TEAM PERSONAS, Mission 778
	// t-33230cfa) joins the set: it ports its source .claude/agents/
	// commander.md's pinned "claude-opus-4-8" model verbatim, which is the
	// same guaranteed codex engine-mismatch as the three above. fable (same
	// task) does NOT join it: its ported model.id is "fable" (the project's
	// own adversarial-auditor model alias), which does not match the
	// "claude"-prefix refusal, so it compiles on every engine.
	codexModelPinned := map[string]bool{"bug-hunter-auditor": true, "deep-researcher": true, "owners-eye-doctor": true, "commander": true}

	for _, slug := range slugs {
		t.Run(slug, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			doc, err := templates.Store().LoadTemplate(slug)
			if err != nil {
				t.Fatalf("load template: %v", err)
			}
			if err := agentdef.Validate(doc.Definition); err != nil {
				t.Fatalf("validate: %v", err)
			}
			for _, target := range EngineTargets() {
				plan, err := Compile(doc.Definition, target, t.TempDir())
				if err != nil {
					if codexModelPinned[slug] && target == agentdef.CompileCodex {
						continue // documented engine-mismatch refusal, see doc comment
					}
					t.Fatalf("compile %s: %v", target, err)
				}
				if len(plan.Files) == 0 && target != agentdef.CompileLocal {
					t.Fatalf("compile %s produced no files", target)
				}
			}

			gc, hasCase := gateCases[slug]
			if !hasCase {
				if doc.Definition.Properties.Outcome != nil {
					t.Fatalf("template %q declares an outcome gate (%+v) but has no gateCases entry in this table test -- every gated template needs a red/green discrimination case", slug, doc.Definition.Properties.Outcome)
				}
				return // Blank: no outcome gate by design (section 3.2 row 0)
			}
			if doc.Definition.Properties.Outcome == nil {
				t.Fatalf("gateCases has an entry for %q but its template declares no properties.outcome", slug)
			}
			assertGateDiscriminates(t, slug, gc)
		})
	}
}

// gateCase names one template's negative/positive control fixtures (under
// ../templates/testdata/gates/<slug>/, relative to this package dir) and the
// real check command gatecontract.Preflight runs against each.
type gateCase struct {
	// ext is the fixture file extension ("json" or "md").
	ext string
	// evidencePath is the canonical, UNtemplated path the check script reads
	// by default (COMMANDEM_GATE_FIXTURE overrides it during a control run).
	// Deliberately distinct from the template's own properties.artifact.path,
	// which may carry {{date}}/{{slug}} placeholders for the real deployed
	// location -- the same split the shipped deep-researcher/bug-hunter-
	// auditor gates already use (evidence "research/report.md" /
	// "findings.json" vs. a templated artifact.path).
	evidencePath string
	mutationAdd  []string
	script       string
}

var gateCases = map[string]gateCase{
	"owners-eye-doctor": {
		ext: "json", evidencePath: "owners-eye/doctor-report.json",
		// Only an explicitly authorized caller captures stdout; the persona
		// itself has no artifact writer or write permission.
		mutationAdd: []string{"owners-eye/doctor-report.json"},
		script:      templates.OwnerEyeDoctorGateScript(),
	},
	// deep-researcher and bug-hunter-auditor predate this unit (A3/T1
	// flagship slice) and already have their OWN dedicated red/green tests
	// (TestDeepResearcherGateControls, TestBugHunterAuditorGateControls in
	// ../templates/templates_test.go, against the exact same fixture files
	// this table reuses). They are included here too; Deep researcher uses
	// its shipped checker and the auditor retains its test copy, so this is a
	// complete, single source of "every template's gate was proven red and
	// green" -- the guard above (a gated template with no gateCases entry
	// fails loudly) would otherwise never fire for these two, since they
	// predate the guard.
	"deep-researcher": {
		ext: "md", evidencePath: "research/report.md", mutationAdd: []string{"research/**"},
	},
	"bug-hunter-auditor": {
		ext: "json", evidencePath: "findings.json", mutationAdd: []string{"findings.json"},
		script: bugHunterAuditorAllTemplatesCheckScript,
	},
	"spec-extractor": {
		ext: "json", evidencePath: "tasks.json", mutationAdd: []string{"tasks/**"},
		script: specExtractorCheckScript,
	},
	"stack-monitor": {
		ext: "md", evidencePath: "briefs/report.md", mutationAdd: []string{"briefs/**"},
		script: stackMonitorCheckScript,
	},
	"incident-responder": {
		ext: "md", evidencePath: "incidents/report.md", mutationAdd: []string{"incidents/**"},
		script: incidentResponderCheckScript,
	},
	"bug-repro": {
		ext: "json", evidencePath: "repro/report.json", mutationAdd: []string{"repro/**"},
		script: bugReproCheckScript,
	},
	"weekly-retro": {
		ext: "md", evidencePath: "retros/report.md", mutationAdd: []string{"retros/**"},
		script: weeklyRetroCheckScript,
	},
	"data-analyst": {
		ext: "json", evidencePath: "analysis/manifest.json", mutationAdd: []string{"analysis/**"},
		script: dataAnalystCheckScript,
	},
	"docs-issue-responder": {
		ext: "md", evidencePath: "replies/reply.md", mutationAdd: []string{"replies/**"},
		script: docsIssueResponderCheckScript,
	},
	"contract-deadline-tracker": {
		ext: "json", evidencePath: "obligations/obligations.json", mutationAdd: []string{"obligations/**"},
		script: contractDeadlineTrackerCheckScript,
	},
	"upstream-watchlist": {
		ext: "md", evidencePath: "watchlist/report.md", mutationAdd: []string{"watchlist/**"},
		script: upstreamWatchlistCheckScript,
	},
	"demo-changelog-video": {
		ext: "json", evidencePath: "demo/manifest.json", mutationAdd: []string{"demo/**"},
		script: demoChangelogVideoCheckScript,
	},
	"swarm-lead": {
		ext: "json", evidencePath: "swarm/report.json", mutationAdd: []string{"swarm/**"},
		script: swarmLeadCheckScript,
	},
	// TEAM PERSONAS (Mission 778 t-33230cfa): feedback-triager, release-manager,
	// research-lead, and fable. commander is deliberately absent from this map
	// (it has no outcome gate; see commander.toml's header comment and
	// TestCommanderTemplateHasNoGate in ../templates/templates_test.go), and the
	// guard above (a gated template with no gateCases entry fails loudly) would
	// catch it if that status ever drifted.
	"feedback-triager": {
		ext: "md", evidencePath: "feedback-triager/ledger.md", mutationAdd: []string{"feedback-triager/**"},
		script: feedbackTriagerAllTemplatesCheckScript,
	},
	"release-manager": {
		ext: "json", evidencePath: "release-manager/report.json", mutationAdd: []string{"release-manager/**"},
		script: releaseManagerAllTemplatesCheckScript,
	},
	"research-lead": {
		ext: "md", evidencePath: "research-lead/writeup.md", mutationAdd: []string{"research-lead/**"},
		script: researchLeadAllTemplatesCheckScript,
	},
	"fable": {
		ext: "md", evidencePath: "fable/audit.md", mutationAdd: []string{"fable/**"},
		script: fableAllTemplatesCheckScript,
	},
}

// assertGateDiscriminates builds a minimal, valid gatecontract.GateContract
// around gc's single check and runs it through gatecontract.Preflight --
// the real evaluator, an actual subprocess per control -- against the
// template's own red.<ext>/green.<ext> fixtures. A passing result here is
// evidence the check discriminates a complete deliverable from an
// incomplete/absent one, not merely that the command runs.
func assertGateDiscriminates(t *testing.T, slug string, gc gateCase) {
	t.Helper()
	command := gc.script
	if slug == "deep-researcher" {
		var err error
		command, err = templates.DeepResearcherGateScript(gc.evidencePath)
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	fixtureDir := filepath.Join("..", "templates", "testdata", "gates", slug)
	redHash := copyGateFixture(t, filepath.Join(fixtureDir, "red."+gc.ext), filepath.Join(root, "fixtures", "red."+gc.ext))
	greenHash := copyGateFixture(t, filepath.Join(fixtureDir, "green."+gc.ext), filepath.Join(root, "fixtures", "green."+gc.ext))

	exit := 0
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: slug, Title: slug + " outcome gate",
		Project: "example", Goal: slug + " deliverable is present and well-formed",
		Aggregation:    gatecontract.AggregateAll,
		FailurePolicy:  gatecontract.FailureStop,
		Limitations:    []string{"T1 table-test gate: discrimination only, not a live re-execution of the agent's own method."},
		Provenance:     gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		MutationPolicy: gatecontract.MutationPolicy{Add: gc.mutationAdd},
		Claims: []gatecontract.CompletionClaim{{
			ID:        "deliverable",
			Statement: "The " + slug + " deliverable exists and is well-formed.",
			Evidence: []gatecontract.EvidenceRequirement{{
				ID: "deliverable", Kind: gatecontract.EvidenceArtifact, Path: gc.evidencePath,
				Description: "The " + slug + " template's rendered deliverable.",
			}},
			Checks: []gatecontract.GateCheck{{
				ID: "check", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"deliverable"},
				Command: command, WorkingDirectory: ".", TimeoutSeconds: 30,
				Expected:        gatecontract.CheckExpectation{ExitCode: &exit},
				NegativeControl: &gatecontract.ControlSpec{Fixture: "fixtures/red." + gc.ext, FixtureSHA256: redHash, Expected: gatecontract.ControlRed},
				PositiveControl: &gatecontract.ControlSpec{Fixture: "fixtures/green." + gc.ext, FixtureSHA256: greenHash, Expected: gatecontract.ControlGreen},
			}},
		}},
	}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatalf("contract revision: %v", err)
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
}

func copyGateFixture(t *testing.T, src, dst string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fixture %s: %v", src, err)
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

// The auditor retains its dedicated test copy; Deep researcher now uses
// the one shipped authored checker via DeepResearcherGateScript.
const bugHunterAuditorAllTemplatesCheckScript = `python3 - <<'PY'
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

const specExtractorCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "tasks.json")
try:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
except Exception as e:
    print("tasks JSON does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("tasks must be a nonempty JSON array")
    sys.exit(1)
valid_types = {"bug", "feature", "chore", "research"}
for i, item in enumerate(data):
    if not isinstance(item, dict):
        print("task " + str(i) + " is not an object")
        sys.exit(1)
    title = item.get("title")
    typ = item.get("type")
    detail = item.get("detail")
    if not isinstance(title, str) or not title.strip():
        print("task " + str(i) + " is missing a title")
        sys.exit(1)
    if typ not in valid_types:
        print("task " + str(i) + " has invalid type " + repr(typ))
        sys.exit(1)
    if not isinstance(detail, str) or not detail.strip():
        print("task " + str(i) + " is missing a detail")
        sys.exit(1)
print("ok")
PY
`

const stackMonitorCheckScript = `python3 - <<'PY'
import os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "briefs/report.md")
if not os.path.isfile(path):
    print("missing brief: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
required = ["## Dependencies", "## Agent CLIs", "## Vulnerabilities", "## Release notes"]
missing = [h for h in required if h not in text]
if missing:
    print("missing sections: " + ", ".join(missing))
    sys.exit(1)
print("ok")
PY
`

const incidentResponderCheckScript = `python3 - <<'PY'
import os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "incidents/report.md")
if not os.path.isfile(path):
    print("missing triage report: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
required = ["## Signal", "## Suspected cause", "## Staged next action"]
missing = [h for h in required if h not in text]
if missing:
    print("missing sections: " + ", ".join(missing))
    sys.exit(1)
print("ok")
PY
`

const bugReproCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "repro/report.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("repro JSON does not parse: " + str(e))
    sys.exit(1)
test_name = data.get("test_name")
test_file = data.get("test_file")
fails_on_base = data.get("fails_on_base")
issue = data.get("issue_link_draft")
if not isinstance(test_name, str) or not test_name.strip():
    print("missing test_name")
    sys.exit(1)
if not isinstance(test_file, str) or not test_file.strip():
    print("missing test_file")
    sys.exit(1)
if fails_on_base is not True:
    print("fails_on_base is not confirmed true: " + repr(fails_on_base))
    sys.exit(1)
if not isinstance(issue, str) or not issue.strip():
    print("missing issue_link_draft")
    sys.exit(1)
print("ok")
PY
`

const weeklyRetroCheckScript = `python3 - <<'PY'
import os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "retros/report.md")
if not os.path.isfile(path):
    print("missing retro: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
required = ["## Shipped this week", "## Receipts", "## Merges"]
missing = [h for h in required if h not in text]
if missing:
    print("missing sections: " + ", ".join(missing))
    sys.exit(1)
if "Assignee:" in text:
    print("retro carries a team-attribution field; this agent is single-user")
    sys.exit(1)
print("ok")
PY
`

const dataAnalystCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "analysis/manifest.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("manifest JSON does not parse: " + str(e))
    sys.exit(1)
criteria = data.get("criteria")
charts = data.get("charts")
if not isinstance(criteria, str) or not criteria.strip():
    print("missing criteria")
    sys.exit(1)
if not isinstance(charts, list) or not charts:
    print("charts must be a nonempty array")
    sys.exit(1)
for i, c in enumerate(charts):
    if not isinstance(c, dict) or not c.get("name"):
        print("chart " + str(i) + " missing name")
        sys.exit(1)
    if c.get("regenerated") is not True:
        print("chart " + str(i) + " (" + str(c.get("name")) + ") was not regenerated this run")
        sys.exit(1)
print("ok")
PY
`

const docsIssueResponderCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "replies/reply.md")
if not os.path.isfile(path):
    print("missing reply: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
url_re = re.compile(r"https?://\S+")
path_re = re.compile(r"` + "`" + `[\w./-]+\.\w+` + "`" + `|(?:internal|docs|cmd)/[\w./-]+")
if not url_re.search(text) and not path_re.search(text):
    print("reply cites no repo path or doc URL")
    sys.exit(1)
print("ok")
PY
`

const contractDeadlineTrackerCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "obligations/obligations.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("obligations JSON does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("obligations must be a nonempty array")
    sys.exit(1)
valid_kinds = {"token", "cert", "license", "cli-version", "credit"}
for i, item in enumerate(data):
    if not isinstance(item, dict):
        print("obligation " + str(i) + " is not an object")
        sys.exit(1)
    obligation = item.get("obligation")
    if not isinstance(obligation, str) or not obligation.strip():
        print("obligation " + str(i) + " missing its name")
        sys.exit(1)
    if item.get("kind") not in valid_kinds:
        print("obligation " + str(i) + " has invalid kind " + repr(item.get("kind")))
        sys.exit(1)
    due = item.get("due")
    evergreen = item.get("evergreen")
    if not due and evergreen is not True:
        print("obligation " + str(i) + " is a bare reminder: no due date and not marked evergreen")
        sys.exit(1)
print("ok")
PY
`

const upstreamWatchlistCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "watchlist/report.md")
if not os.path.isfile(path):
    print("missing watchlist: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
parts = re.split(r"(?m)^## ", text)[1:]
if not parts:
    print("report has no '## ' sections")
    sys.exit(1)
keywords = ["no changes", "release", "breaking", "cve"]
for p in parts:
    title = p.splitlines()[0].strip()
    body = p.lower()
    if not any(k in body for k in keywords):
        print("section '" + title + "' names no change and no explicit 'no changes'")
        sys.exit(1)
print("ok")
PY
`

const demoChangelogVideoCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "demo/manifest.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("manifest JSON does not parse: " + str(e))
    sys.exit(1)
if not isinstance(data, list) or not data:
    print("manifest must be a nonempty array")
    sys.exit(1)
for i, step in enumerate(data):
    if not isinstance(step, dict) or not step.get("caption"):
        print("step " + str(i) + " missing caption")
        sys.exit(1)
    if not step.get("frame_path"):
        print("step " + str(i) + " missing frame_path")
        sys.exit(1)
    if step.get("frame_captured") is not True:
        print("step " + str(i) + " (" + str(step.get("caption")) + ") has no captured frame")
        sys.exit(1)
print("ok")
PY
`

const swarmLeadCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "swarm/report.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("swarm report JSON does not parse: " + str(e))
    sys.exit(1)
verdict = data.get("verdict")
executed = data.get("executed_by_lead")
if not isinstance(verdict, str) or not verdict.strip():
    print("missing verdict")
    sys.exit(1)
if executed is not False:
    print("lead claims to have executed the fan-out itself: " + repr(executed))
    sys.exit(1)
print("ok")
PY
`

const feedbackTriagerAllTemplatesCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "feedback-triager/ledger.md")
if not os.path.isfile(path):
    print("missing ledger: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
entry_re = re.compile(r"^- \[(\d{4}-\d{2}-\d{2})\] (.+)$", re.MULTILINE)
entries = entry_re.findall(text)
if not entries:
    print("ledger has no entries in the required format")
    sys.exit(1)
seen = {}
for date, rest in entries:
    is_repeat = "(repeat of" in rest.lower()
    ask = rest.split("->", 1)[0]
    ask = re.sub(r"\(repeat of[^)]*\)", "", ask, flags=re.IGNORECASE).strip().lower()
    if ask in seen and not is_repeat:
        print("ask " + repr(ask) + " repeats entry dated " + seen[ask] + " without a REPEAT flag")
        sys.exit(1)
    if ask not in seen:
        seen[ask] = date
print("ok")
PY
`

const releaseManagerAllTemplatesCheckScript = `python3 - <<'PY'
import json, os, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "release-manager/report.json")
try:
    data = json.load(open(path, encoding="utf-8"))
except Exception as e:
    print("release report does not parse: " + str(e))
    sys.exit(1)
if data.get("suite_passed") is not True:
    print("suite_passed is not true: " + repr(data.get("suite_passed")))
    sys.exit(1)
head = data.get("head_commit")
installed = data.get("installed_commit")
if not isinstance(head, str) or not head:
    print("missing head_commit")
    sys.exit(1)
if installed != head:
    print("installed_commit " + repr(installed) + " != head_commit " + repr(head))
    sys.exit(1)
if data.get("merged_past_failure") is not False:
    print("merged_past_failure not explicitly false: " + repr(data.get("merged_past_failure")))
    sys.exit(1)
print("ok")
PY
`

const researchLeadAllTemplatesCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "research-lead/writeup.md")
if not os.path.isfile(path):
    print("missing write-up: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
required = ["## Preregistration", "## Discrimination control", "## Verdict per criterion"]
missing = [h for h in required if h not in text]
if missing:
    print("missing sections: " + ", ".join(missing))
    sys.exit(1)
sections = re.split(r"(?m)^## ", text)[1:]
control_body = verdict_body = ""
for sec in sections:
    name, _, body = sec.partition("\n")
    name = name.strip()
    if name == "Discrimination control":
        control_body = body
    elif name == "Verdict per criterion":
        verdict_body = body
if "as designed" not in control_body.lower():
    print("discrimination control does not confirm it behaved as designed")
    sys.exit(1)
if not re.search(r"\b(PASS|FAIL)\b", verdict_body):
    print("verdict section has no explicit PASS/FAIL")
    sys.exit(1)
print("ok")
PY
`

const fableAllTemplatesCheckScript = `python3 - <<'PY'
import os, re, sys
path = os.environ.get("COMMANDEM_GATE_FIXTURE", "fable/audit.md")
if not os.path.isfile(path):
    print("missing audit report: " + path)
    sys.exit(1)
text = open(path, encoding="utf-8").read()
required = ["## Verdict per item", "## Top findings", "## What to fix first"]
missing = [h for h in required if h not in text]
if missing:
    print("missing sections: " + ", ".join(missing))
    sys.exit(1)
sections = re.split(r"(?m)^## ", text)[1:]
verdict_body = findings_body = fix_body = ""
for sec in sections:
    name, _, body = sec.partition("\n")
    name = name.strip()
    if name == "Verdict per item":
        verdict_body = body
    elif name == "Top findings":
        findings_body = body
    elif name == "What to fix first":
        fix_body = body
if not re.search(r"\b(SOLID|SOFT|UNSUPPORTED)\b", verdict_body):
    print("verdict grades nothing SOLID/SOFT/UNSUPPORTED")
    sys.exit(1)
cite_re = re.compile(r"[\w./-]+\.\w+:\d+")
findings = [ln for ln in findings_body.splitlines() if ln.strip().startswith("-")]
if not findings:
    print("top findings lists no findings")
    sys.exit(1)
for ln in findings:
    if not cite_re.search(ln):
        print("finding cites no file:line: " + ln.strip())
        sys.exit(1)
if not fix_body.strip():
    print("what-to-fix-first is empty")
    sys.exit(1)
print("ok")
PY
`
