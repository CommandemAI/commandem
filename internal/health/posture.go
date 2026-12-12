package health

// Phase 122: forge + per-hook preferences. The roadmap/ticket enforcement
// hooks commandem distributes couple to a code-forge (GitHub issues/PRs) and
// are OFF-BY-INTENT for a user who doesn't use one. This file resolves the
// effective posture -- forge on/off + each hook enabled/disabled -- from the
// three-tier precedence (project manifest > global settings.toml > built-in
// default) and defines the DISCLOSED skip-reason strings the health checks use
// so a deliberate opt-out is visible, never silent (the doctor --deps pattern).
//
// Absent everywhere = today's behavior EXACTLY: forge defaults to "github",
// every hook defaults enabled. Only an explicit "none" / false changes a check.

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// Skip-reason messages (the disclosed opt-out surface). Kept as consts so the
// health checks and their tests agree on the exact string a user sees.
const (
	// SkipNoForge is the message when a forge-coupled check is skipped because
	// the project (or the fleet) declared `forge = "none"`.
	SkipNoForge = "skipped (no forge)"
	// SkipDisabledPref is the message when a hook check is skipped because the
	// standing [hooks] posture disabled it.
	SkipDisabledPref = "skipped (disabled by pref)"
)

// forgeCoupledHooks are the enforcement hooks whose whole purpose is a
// code-forge ticket/PR (roadmap-binding pre-push accepts `Ticket: <slug>#N`;
// the prepare-commit-msg stamp EMITS it from a promoted GitHub issue). With
// `forge = "none"` they are meaningless, so they quiet-skip. The memory-capture
// hook is deliberately NOT here -- it records a cross-project lesson regardless
// of any forge, so it is only ever gated by its own pref, never by forge.
var forgeCoupledHooks = map[string]bool{
	"roadmap_push_binding": true,
	"ticket_stamp_hook":    true,
}

// Posture is the resolved forge + per-hook standing state for one project,
// combining the project manifest with the global settings.toml default. It is
// computed once per project (loadPosture) and consulted by the hook checks.
type Posture struct {
	// Forge is the normalized effective forge ("github" | "none" | a future
	// value), manifest overriding global overriding the built-in "github".
	Forge string
	// hooks holds explicit effective preferences. An absent hook defaults to enabled.
	hooks         map[string]bool
	manifestHooks map[string]bool
}

// ForgeActive reports whether a code-forge is in play (anything other than the
// explicit "none"). A project's identifier/deep-links keep working forge-free;
// only the forge-COUPLED checks care about this.
func (p Posture) ForgeActive() bool { return p.Forge != registry.ForgeNone }

// HookEnabled reports the effective on/off for a named hook (default enabled).
func (p Posture) HookEnabled(name string) bool {
	if p.hooks == nil {
		return true
	}
	v, ok := p.hooks[name]
	if !ok {
		return true
	}
	return v
}

// hookSkip returns (skipReason, true) if the named hook check should quiet-skip
// under this posture, else ("", false). A hook explicitly DISABLED by pref
// reports that first (the most specific standing intent); a forge-coupled hook
// under `forge = "none"` reports the forge skip. Enabled + forge-active =
// (","false), i.e. run the real check.
func (p Posture) hookSkip(name string) (string, bool) {
	if !p.HookEnabled(name) {
		return SkipDisabledPref, true
	}
	if forgeCoupledHooks[name] && !p.ForgeActive() {
		return SkipNoForge, true
	}
	return "", false
}

// resolveForge applies the three-tier precedence for the forge value:
// project-manifest > global settings.toml > built-in default ("github").
func resolveForge(manifestForge, globalForge string) string {
	if manifestForge != "" {
		return registry.ForgeOrDefault(manifestForge)
	}
	if globalForge != "" {
		return registry.ForgeOrDefault(globalForge)
	}
	return registry.ForgeGitHub
}

// resolveHook applies the three-tier precedence for one hook: a manifest *bool
// wins, else the global *bool, else the built-in enabled default (true).
func resolveHook(manifest, global *bool) bool {
	if manifest != nil {
		return *manifest
	}
	if global != nil {
		return *global
	}
	return true
}

// ResolvePosture computes the effective posture from a project's manifest
// [forge]/[hooks] and the global settings.toml default. Pure + injectable so
// it is unit-testable without touching disk.
func ResolvePosture(mForge string, mHooks registry.HooksConfig, gForge string, gHooks support.HooksPref) Posture {
	hooks := map[string]bool{}
	manifestHooks := map[string]bool{}
	for _, pref := range []struct {
		name             string
		manifest, global *bool
	}{
		{"roadmap_push_binding", mHooks.RoadmapPushBinding, gHooks.RoadmapPushBinding},
		{"memory_capture_hook", mHooks.MemoryCaptureHook, gHooks.MemoryCaptureHook},
		{"ticket_stamp_hook", mHooks.TicketStampHook, gHooks.TicketStampHook},
	} {
		if pref.manifest != nil {
			manifestHooks[pref.name] = true
		}
		if pref.manifest != nil || pref.global != nil {
			hooks[pref.name] = resolveHook(pref.manifest, pref.global)
		}
	}
	return Posture{Forge: resolveForge(mForge, gForge), hooks: hooks, manifestHooks: manifestHooks}
}

// LoadPosture reads a project's effective posture from disk: its in-repo
// manifest (best-effort -- a manifest-less repo contributes nothing) merged
// over the global settings.toml (also best-effort). Absent everywhere yields
// the all-default posture (forge github, every hook enabled), so a project
// that never mentions forge/hooks behaves exactly as before this phase.
// Exported once a second consumer appeared (the doctor no-remote check;
// the extract-on-proven-reuse rule).
func LoadPosture(workingDir string) Posture {
	var mForge string
	var mHooks registry.HooksConfig
	if m, err := registry.LoadManifest(workingDir); err == nil {
		mForge = m.Forge
		mHooks = m.Hooks
	}
	var gForge string
	var gHooks support.HooksPref
	if prefs, err := support.LoadPreferences(); err == nil {
		gForge = prefs.Forge
		gHooks = prefs.Hooks
	}
	return ResolvePosture(mForge, mHooks, gForge, gHooks)
}

// skipResult builds a Result for a hook check quiet-skipped under the posture,
// with the disclosed reason as its message.
func skipResult(name, reason string) Result {
	return Result{Name: name, Status: StatusSkip, Message: reason}
}
