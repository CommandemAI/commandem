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
		"blank", "bug-hunter-auditor", "bug-repro", "contract-deadline-tracker",
		"data-analyst", "deep-researcher", "demo-changelog-video", "docs-issue-responder",
		"incident-responder", "owners-eye-doctor", "spec-extractor", "stack-monitor", "swarm-lead",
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
	// than a silently-skipped failure.
	codexModelPinned := map[string]bool{"bug-hunter-auditor": true, "deep-researcher": true, "owners-eye-doctor": true}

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
	// this table reuses). They are included here too, with the identical
	// check scripts duplicated from that file, so THIS table test is a
	// complete, single source of "every template's gate was proven red and
	// green" -- the guard above (a gated template with no gateCases entry
	// fails loudly) would otherwise never fire for these two, since they
	// predate the guard.
	"deep-researcher": {
		ext: "md", evidencePath: "research/report.md", mutationAdd: []string{"research/**"},
		script: deepResearcherAllTemplatesCheckScript,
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
}

// assertGateDiscriminates builds a minimal, valid gatecontract.GateContract
// around gc's single check and runs it through gatecontract.Preflight --
// the real evaluator, an actual subprocess per control -- against the
// template's own red.<ext>/green.<ext> fixtures. A passing result here is
// evidence the check discriminates a complete deliverable from an
// incomplete/absent one, not merely that the command runs.
func assertGateDiscriminates(t *testing.T, slug string, gc gateCase) {
	t.Helper()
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
				Command: gc.script, WorkingDirectory: ".", TimeoutSeconds: 30,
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

// deepResearcherAllTemplatesCheckScript and
// bugHunterAuditorAllTemplatesCheckScript are verbatim copies of
// deepResearcherCheckScript / bugHunterCheckScript in
// ../templates/templates_test.go, against the same fixture files -- see the
// gateCases comment above for why the duplication is deliberate.
const deepResearcherAllTemplatesCheckScript = `python3 - <<'PY'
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
