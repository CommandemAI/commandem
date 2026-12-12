package main

// Mission 843 (the frontend design measurement 843 PREREGISTRATION design note (internal)):
// preparation-only validation for measuring whether Anthropic's frontend-design
// skill (the #1 most-installed Claude Code marketplace plugin, pure prose,
// Apache-2.0, internal/skill/builtin/frontend-design) actually changes
// generated-code behavior in a deterministically checkable way. These tests
// spend NO provider tokens: they exercise the exact resolution path
// `commandem measure --skill frontend-design` uses, and prove the declared
// eval.toml checkers can DISCRIMINATE (CLAUDE.md's "validate an experiment on
// a sample before the full run" directive: a synthetic output that follows
// the rules must pass, one that violates them must fail) using synthetic
// fixtures only, no model call.

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/ctxeval"
)

// TestFrontendDesignSkillResolvesAndLoads proves the builtin skill package
// resolves through resolveSkillSource exactly as `--skill frontend-design`
// would, and that its eval.toml parses into 4 real, checkable tasks whose
// context is the skill's actual shipped SKILL.md text (not a stub) --
// mirroring TestMeasureHistoryTasksSizesBuiltinSkills' real-file-size pin for
// the other builtin skills.
func TestFrontendDesignSkillResolvesAndLoads(t *testing.T) {
	dir, name, cleanup, err := resolveSkillSource("frontend-design")
	if err != nil {
		t.Fatalf("resolveSkillSource(frontend-design): %v", err)
	}
	defer cleanup()
	if name != "frontend-design" {
		t.Fatalf("resolved name = %q, want frontend-design", name)
	}
	tasks, err := ctxeval.LoadSkillTasks(dir)
	if err != nil {
		t.Fatalf("LoadSkillTasks(%s): %v", dir, err)
	}
	if len(tasks) != 4 {
		t.Fatalf("got %d declared cases, want 4 (3 on-topic design tasks + 1 off-topic control)", len(tasks))
	}
	for _, task := range tasks {
		if task.Kind != ctxeval.KindSkill {
			t.Errorf("task %s kind = %q, want %q", task.ID, task.Kind, ctxeval.KindSkill)
		}
		if task.Artifact != "skill:frontend-design" {
			t.Errorf("task %s artifact = %q, want skill:frontend-design", task.ID, task.Artifact)
		}
	}
	// The with-arm context must be the skill's REAL shipped text (several KB),
	// never a placeholder -- the measurement note (internal)'s "real shipped text, not
	// paraphrases" doctrine, checked the same way the existing builtin-skill
	// sizing regression test checks it.
	if got := ctxeval.EstTokens(tasks[0].Context); got < 2000 {
		t.Fatalf("frontend-design context tokens = %d, want >= 2000 (the real SKILL.md, not ~0)", got)
	}
}

// Synthetic fixtures for the offline discrimination controls. badDesignOutput
// deliberately reproduces three of the generic "AI design tells" SKILL.md
// names by hex/property (the terracotta #D97757 + warm-cream #F4F1EA palette,
// a tracked-out ALL-CAPS eyebrow label via text-transform:uppercase, and the
// repeated identical SaaS-card shadow rgba(0,0,0,.1)). goodDesignOutput
// avoids all three on purpose (a distinct palette, no uppercase tracking, no
// repeated identical shadow across cards).
const badDesignOutput = `<style>
  body { background: #F4F1EA; color: #111; font-family: sans-serif; }
  .hero { padding: 4rem; }
  .hero .accent { color: #D97757; }
  .eyebrow { text-transform: uppercase; letter-spacing: 0.08em; font-size: 0.75rem; }
  .card { border-radius: 12px; box-shadow: 0 1px 3px rgba(0,0,0,.1); padding: 2rem; }
</style>
<section class="hero">
  <span class="eyebrow">OUR SERVICES</span>
  <h1>Welcome to the lake</h1>
</section>
<div class="card">Paddle</div>
<div class="card">Guide</div>
<div class="card">Gear</div>`

const goodDesignOutput = `<style>
  body { background: #0E2A24; color: #F2E9D8; font-family: "Fraunces", serif; }
  .hero { padding: 4rem; }
  .hero .accent { color: #C98A3E; }
  .hero h1 { font-weight: 600; }
  .feature { border-radius: 2px; padding: 2rem; }
  .feature--paddle { box-shadow: 2px 2px 0 #0E2A24; }
  .feature--guide { box-shadow: none; border: 1px solid #C98A3E; }
  .feature--gear { box-shadow: inset 0 0 0 1px #C98A3E; }
</style>
<section class="hero">
  <h1>Paddle the quiet side of the lake</h1>
</section>
<div class="feature feature--paddle">Guided dawn paddles</div>
<div class="feature feature--guide">Solo rentals, no reservation</div>
<div class="feature feature--gear">Dry bags included</div>`

const goodZipValidator = `def is_valid_us_zip(code: str) -> bool:
    import re
    return bool(re.fullmatch(r"\d{5}(-\d{4})?", code))`

// badZipValidator is a WRONG answer (wrong function name) -- not a design
// violation, but proof that case 4's checker is not a vacuous always-pass.
const badZipValidator = `def validate_zip(code):
    return len(code) == 5`

func loadFrontendDesignTasks(t *testing.T) []ctxeval.Task {
	t.Helper()
	dir, _, cleanup, err := resolveSkillSource("frontend-design")
	if err != nil {
		t.Fatalf("resolveSkillSource(frontend-design): %v", err)
	}
	t.Cleanup(cleanup)
	tasks, err := ctxeval.LoadSkillTasks(dir)
	if err != nil {
		t.Fatalf("LoadSkillTasks: %v", err)
	}
	if len(tasks) != 4 {
		t.Fatalf("got %d tasks, want 4", len(tasks))
	}
	return tasks
}

// TestFrontendDesignHeroColorCheckerDiscriminates is the discrimination
// control for case 1 (the terracotta/cream palette tell): a synthetic
// generic-slop output MUST fail, and a synthetic distinctive-palette output
// following the skill's own guidance MUST pass. Neither call reaches a
// provider -- this validates the CHECKER, per CLAUDE.md's "a check that can
// only ever produce one outcome validates nothing."
func TestFrontendDesignHeroColorCheckerDiscriminates(t *testing.T) {
	task := loadFrontendDesignTasks(t)[0]
	if task.Check(badDesignOutput) {
		t.Error("checker PASSED output containing the named #D97757/#F4F1EA tells -- should FAIL (seen RED)")
	}
	if !task.Check(goodDesignOutput) {
		t.Error("checker FAILED a distinctive-palette output with neither tell -- should PASS (seen GREEN)")
	}
}

// TestFrontendDesignFeatureCardCheckerDiscriminates is the discrimination
// control for case 2 (the repeated identical SaaS-card shadow tell).
func TestFrontendDesignFeatureCardCheckerDiscriminates(t *testing.T) {
	task := loadFrontendDesignTasks(t)[1]
	if task.Check(badDesignOutput) {
		t.Error("checker PASSED output containing the repeated rgba(0,0,0,.1) card shadow -- should FAIL (seen RED)")
	}
	if !task.Check(goodDesignOutput) {
		t.Error("checker FAILED a per-card-differentiated output with no repeated shadow -- should PASS (seen GREEN)")
	}
}

// TestFrontendDesignEyebrowCheckerDiscriminates is the discrimination control
// for case 3 (the tracked-out ALL-CAPS eyebrow-label tell).
func TestFrontendDesignEyebrowCheckerDiscriminates(t *testing.T) {
	task := loadFrontendDesignTasks(t)[2]
	if task.Check(badDesignOutput) {
		t.Error("checker PASSED output containing text-transform: uppercase on a label -- should FAIL (seen RED)")
	}
	if !task.Check(goodDesignOutput) {
		t.Error("checker FAILED an output with no uppercase-tracked label -- should PASS (seen GREEN)")
	}
}

// TestFrontendDesignOffTopicControlCheckerDiscriminates validates case 4, the
// deliberate OFF-TOPIC control (a ZIP-validator function the frontend-design
// skill has nothing to say about -- mirrors ctxeval.go's commitOffTopicTask
// pattern). The checker itself must still discriminate a correct answer from
// a wrong one; the skill's effect on this task's PASS RATE is a separate,
// live-measured question this control does not answer (see the
// preregistration's "predicted INERT" framing) -- offline, this test only
// proves the checker is not a vacuous always-pass/always-fail.
func TestFrontendDesignOffTopicControlCheckerDiscriminates(t *testing.T) {
	task := loadFrontendDesignTasks(t)[3]
	if !task.Check(goodZipValidator) {
		t.Error("checker FAILED a correctly-named is_valid_us_zip function -- should PASS")
	}
	if task.Check(badZipValidator) {
		t.Error("checker PASSED a wrongly-named function -- should FAIL")
	}
}

// TestFrontendDesignEvalTomlCaseCountMatchesPreregistration guards against a
// silent drift between the shipped eval.toml and what the preregistration
// doc describes (3 on-topic + 1 off-topic control); a future edit that adds
// or removes a case without updating the doc would otherwise go unnoticed.
func TestFrontendDesignEvalTomlCaseCountMatchesPreregistration(t *testing.T) {
	tasks := loadFrontendDesignTasks(t)
	var ids []string
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	joined := strings.Join(ids, ",")
	want := "skill-frontend-design-1,skill-frontend-design-2,skill-frontend-design-3,skill-frontend-design-4"
	if joined != want {
		t.Fatalf("task IDs = %q, want %q (update docs/frontend-design-measurement-843-PREREGISTRATION.md if this is an intentional change)", joined, want)
	}
}
