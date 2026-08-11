package health

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// defaultPosture is the all-default posture (forge github, every hook enabled)
// -- exactly the pre-phase-122 behavior. Shared by the hook check tests.
func defaultPosture() Posture {
	return ResolvePosture("", registry.HooksConfig{}, "", support.HooksPref{})
}

func boolp(b bool) *bool { return &b }

// A default posture keeps forge active and every hook enabled, so a hook check
// runs its real logic (no quiet-skip). This pins the "absent = today's
// behavior" contract.
func TestDefaultPostureRunsChecks(t *testing.T) {
	p := defaultPosture()
	if !p.ForgeActive() {
		t.Fatal("default posture should have forge active (github)")
	}
	for _, h := range []string{"roadmap_push_binding", "memory_capture_hook", "ticket_stamp_hook"} {
		if !p.HookEnabled(h) {
			t.Fatalf("default posture should enable %s", h)
		}
		if _, skip := p.hookSkip(h); skip {
			t.Fatalf("default posture should not skip %s", h)
		}
	}
}

// forge = "none" flips the FORGE-COUPLED hooks to `skipped (no forge)` while the
// memory-capture hook (not forge-coupled) still runs.
func TestForgeNoneSkipsForgeCoupledHooks(t *testing.T) {
	p := ResolvePosture(registry.ForgeNone, registry.HooksConfig{}, "", support.HooksPref{})
	if p.ForgeActive() {
		t.Fatal("forge=none should be inactive")
	}
	for _, h := range []string{"roadmap_push_binding", "ticket_stamp_hook"} {
		reason, skip := p.hookSkip(h)
		if !skip || reason != SkipNoForge {
			t.Fatalf("%s under forge=none: got (%q, skip=%v), want (%q, true)", h, reason, skip, SkipNoForge)
		}
	}
	// memory_capture_hook is NOT forge-coupled -- it must still run.
	if _, skip := p.hookSkip("memory_capture_hook"); skip {
		t.Fatal("memory_capture_hook must not be skipped by forge=none (it is forge-independent)")
	}
}

// A hook disabled by pref reports `skipped (disabled by pref)`, for ANY hook,
// regardless of forge.
func TestHookDisabledByPrefSkips(t *testing.T) {
	p := ResolvePosture("", registry.HooksConfig{MemoryCaptureHook: boolp(false)}, "", support.HooksPref{})
	reason, skip := p.hookSkip("memory_capture_hook")
	if !skip || reason != SkipDisabledPref {
		t.Fatalf("disabled memory_capture_hook: got (%q, skip=%v), want (%q, true)", reason, skip, SkipDisabledPref)
	}
	// The other hooks stay enabled.
	if _, skip := p.hookSkip("roadmap_push_binding"); skip {
		t.Fatal("roadmap_push_binding should still run when only memory_capture_hook is disabled")
	}
}

// disabled-by-pref outranks the forge skip for a forge-coupled hook (the most
// specific standing intent wins the reason).
func TestDisabledPrefOutranksForgeSkip(t *testing.T) {
	p := ResolvePosture(registry.ForgeNone,
		registry.HooksConfig{RoadmapPushBinding: boolp(false)}, "", support.HooksPref{})
	reason, skip := p.hookSkip("roadmap_push_binding")
	if !skip || reason != SkipDisabledPref {
		t.Fatalf("disabled + forge=none: got (%q, skip=%v), want (%q, true)", reason, skip, SkipDisabledPref)
	}
}

// Precedence: the project manifest overrides the global settings.toml, which
// overrides the built-in default. Tested on both forge and a hook toggle.
func TestPosturePrecedence(t *testing.T) {
	// Forge: manifest none beats global github.
	if p := ResolvePosture(registry.ForgeNone, registry.HooksConfig{}, registry.ForgeGitHub, support.HooksPref{}); p.ForgeActive() {
		t.Fatal("manifest forge=none should override global github")
	}
	// Forge: global none applies when manifest is silent.
	if p := ResolvePosture("", registry.HooksConfig{}, registry.ForgeNone, support.HooksPref{}); p.ForgeActive() {
		t.Fatal("global forge=none should apply when manifest is silent")
	}
	// Forge: manifest github beats global none.
	if p := ResolvePosture(registry.ForgeGitHub, registry.HooksConfig{}, registry.ForgeNone, support.HooksPref{}); !p.ForgeActive() {
		t.Fatal("manifest forge=github should override global none")
	}
	// Hook: manifest false beats global true.
	pm := ResolvePosture("", registry.HooksConfig{MemoryCaptureHook: boolp(false)}, "", support.HooksPref{MemoryCaptureHook: boolp(true)})
	if pm.HookEnabled("memory_capture_hook") {
		t.Fatal("manifest hook=false should override global true")
	}
	// Hook: global false applies when the manifest is silent for that hook.
	pg := ResolvePosture("", registry.HooksConfig{}, "", support.HooksPref{TicketStampHook: boolp(false)})
	if pg.HookEnabled("ticket_stamp_hook") {
		t.Fatal("global hook=false should apply when the manifest is silent")
	}
}

// End-to-end through the check functions: forge=none skips the forge-coupled
// checks; --apply (ApplyFix on a StatusSkip result) must NOT install the hook.
func TestCheckAndApplyRespectForgeNone(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := ResolvePosture(registry.ForgeNone, registry.HooksConfig{}, "", support.HooksPref{})

	r := checkRoadmapPushBinding(dir, p)
	if r.Status != StatusSkip || r.Message != SkipNoForge {
		t.Fatalf("forge=none pre-push: got status=%s msg=%q, want skip/%q", r.Status, r.Message, SkipNoForge)
	}
	// The skip carries no Fixable (nothing installed), so --apply is a no-op AND
	// must never install the hook.
	if r.Fixable {
		t.Fatal("a clean forge=none skip should not be Fixable (nothing to remove)")
	}
	_ = ApplyFix("proj", dir, &r)
	if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", "pre-push")); err == nil {
		t.Fatal("--apply installed a forge-coupled hook despite forge=none")
	}
}

// A disabled hook whose OUR marked copy is already installed: the skip surfaces
// a removal hint + Fixable, and ApplyFix removes OUR copy only.
func TestDisabledHookRemovesOurCopyOnly(t *testing.T) {
	dir := t.TempDir()
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Install OUR pre-push copy, then disable the hook by pref.
	if err := os.WriteFile(filepath.Join(hooksDir, "pre-push"), []byte(prePushHookScript), 0o755); err != nil {
		t.Fatal(err)
	}
	p := ResolvePosture("", registry.HooksConfig{RoadmapPushBinding: boolp(false)}, "", support.HooksPref{})
	r := checkRoadmapPushBinding(dir, p)
	if r.Status != StatusSkip || !r.Fixable {
		t.Fatalf("disabled+installed: got status=%s fixable=%v, want skip/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix did not remove our installed copy of a disabled hook")
	}
	if _, err := os.Stat(filepath.Join(hooksDir, "pre-push")); err == nil {
		t.Fatal("our disabled hook copy was not removed")
	}
}

// Removal must never touch a FOREIGN (unmarked) hook, even when disabled.
func TestDisabledHookNeverRemovesForeign(t *testing.T) {
	dir := t.TempDir()
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := "#!/bin/sh\necho mine\n"
	hookPath := filepath.Join(hooksDir, "pre-push")
	if err := os.WriteFile(hookPath, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	p := ResolvePosture("", registry.HooksConfig{RoadmapPushBinding: boolp(false)}, "", support.HooksPref{})
	r := checkRoadmapPushBinding(dir, p)
	// A foreign hook is not ours, so the skip is not Fixable (nothing of ours to
	// remove) and the foreign file is untouched.
	if r.Status != StatusSkip {
		t.Fatalf("disabled+foreign: got status=%s, want skip", r.Status)
	}
	if r.Fixable {
		t.Fatal("skip should not be Fixable when only a foreign hook is present")
	}
	_ = applyRemoveHook("roadmap_push_binding", dir, &r)
	after, _ := os.ReadFile(hookPath)
	if string(after) != foreign {
		t.Fatalf("foreign hook bytes changed: %q", after)
	}
}

// memory_capture_hook removal is line-scoped: a foreign post-commit keeps its
// own lines, only our capture line goes.
func TestDisabledMemoryCaptureRemovesLineOnly(t *testing.T) {
	dir := t.TempDir()
	hooksDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(hooksDir, "post-commit")
	content := "#!/bin/sh\necho mine\n" + captureLine
	if err := os.WriteFile(hookPath, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	p := ResolvePosture("", registry.HooksConfig{MemoryCaptureHook: boolp(false)}, "", support.HooksPref{})
	r := checkMemoryCaptureHook(dir, p)
	if r.Status != StatusSkip || !r.Fixable {
		t.Fatalf("disabled+installed capture: got status=%s fixable=%v, want skip/fixable", r.Status, r.Fixable)
	}
	if !ApplyFix("proj", dir, &r) {
		t.Fatal("ApplyFix did not remove the capture line")
	}
	after, _ := os.ReadFile(hookPath)
	if got := string(after); got != "#!/bin/sh\necho mine\n" {
		t.Fatalf("capture-line removal did not preserve foreign lines: %q", got)
	}
}
