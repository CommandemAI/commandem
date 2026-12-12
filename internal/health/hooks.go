package health

// Fleet distribution of the enforcement hooks (hooks-audit G2+G3, owner
// approved): two checks + fixes that install (a) the roadmap-commit binding
// pre-push hook and (b) the capture-only memory post-commit hook into a
// repo's .git/hooks. This is the measured story completing itself: the
// "keep the roadmap current" directive is brief-distributed to the fleet as
// INSTRUCTION, and the measure analysis 2026 08 note (internal) says that class of
// directive is inert -- these fixes distribute the ENFORCEMENT instead. The
// memory hook closes the measured 1-of-43 coverage gap ("populates by
// default" was true in exactly one repo).
//
// Never distributed: commandem's own rebuild/install post-commit half -- that
// is repo-specific (it runs make install / build.sh). Only the one-line
// capture invocation ships, append-composed exactly like `commandem
// post-commit --install` does.

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/managedhook"
)

// prePushHookScript is the roadmap-binding pre-push hook, embedded so
// `health --apply` can install it in repos that don't have commandem's
// scripts/ tree. scripts/git-hooks/pre-push stays the canonical source;
// TestPrePushHookLockstep pins the two byte-identical so they cannot drift.
//
//go:embed prepush_hook.sh
var prePushHookScript string

// prepareMsgHookScript is the ticket-stamp prepare-commit-msg hook: it stamps
// `Ticket: <slug>#<issue>` from the active promoted phase so auto-stamped
// feat/fix/perf commits satisfy the pre-push binding without hand-editing.
// Embed-only (no scripts/ counterpart -- make hooks does not install it here;
// distribution is the health fix, and commandem's own repo gets it through
// the same sweep).
//
//go:embed preparemsg_hook.sh
var prepareMsgHookScript string

// Markers identifying OUR hooks (vs a foreign hook we must never clobber).
// The pre-push marker matches the make-hooks courtesy check; the post-commit
// markers match `commandem post-commit --install` (+ the pre-rename legacy).
const (
	prePushMarker    = "commandem pre-push"
	prepareMsgMarker = "commandem prepare-commit-msg"
	captureLine      = "commandem post-commit 2>/dev/null || true\n"
)

var captureMarkers = []string{"commandem post-commit", "polaris post-commit"}

// gitHooksDir resolves a repo's real hooks dir, following a gitdir pointer
// file (iCloud hygiene: .git may be plain text pointing at .git.nosync).
// Empty string when workingDir is not a git repo.
func gitHooksDir(workingDir string) string {
	gitPath := filepath.Join(workingDir, ".git")
	fi, err := os.Stat(gitPath)
	if err != nil {
		return ""
	}
	if fi.IsDir() {
		return filepath.Join(gitPath, "hooks")
	}
	if fi.Mode().IsRegular() {
		if data, err := os.ReadFile(gitPath); err == nil {
			content := strings.TrimSpace(string(data))
			if strings.HasPrefix(content, "gitdir: ") {
				real := content[len("gitdir: "):]
				if !filepath.IsAbs(real) {
					real = filepath.Join(workingDir, real)
				}
				return filepath.Join(real, "hooks")
			}
		}
	}
	return ""
}

// checkManagedHooks audits the primary Commandem checkout and any hook that
// is configured, present or explicitly requested elsewhere.
func checkManagedHooks(dir string, primaryCommandem bool, requested map[string]bool) []Result {
	hooks := []struct {
		name  string
		check func(string, Posture) Result
	}{
		{"roadmap_push_binding", checkRoadmapPushBinding},
		{"memory_capture_hook", checkMemoryCaptureHook},
		{"ticket_stamp_hook", checkTicketStampHook},
	}
	posture := LoadPosture(dir)
	hooksDir := gitHooksDir(dir)
	results := make([]Result, 0, len(hooks))
	for _, hook := range hooks {
		configured := posture.manifestHooks[hook.name]
		if primaryCommandem || configured || requested[hook.name] || hookFilePresent(hooksDir, hookFiles[hook.name].file) {
			results = append(results, hook.check(dir, posture))
		} else {
			results = append(results, Result{
				Name: hook.name, Status: StatusSkip, StatusReason: ReasonNotConfigured,
				Message: "managed hook is absent and has no explicit configuration",
			})
		}
	}
	return results
}

func hookFilePresent(hooksDir, name string) bool {
	if hooksDir == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(hooksDir, name))
	return !errors.Is(err, os.ErrNotExist)
}

// checkManagedHook is the shared shape of a whole-file distributed hook:
// missing -> fixable; OURS (marker) but byte-different from the current
// embedded script -> fixable "outdated" (re-apply UPDATES IN PLACE, so a
// fleet sweep rolls out hook changes); OURS and current -> pass; FOREIGN
// (no marker) -> reported, deliberately NOT fixable -- the never-clobber
// courtesy `make hooks` shows. The content compare is the distribution's
// version check: the embedded script IS the desired state, no separate
// version stamp to drift.
func checkManagedHook(name, hookFile, marker, script, workingDir string) Result {
	r := Result{Name: name}
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		r.Status = StatusSkip
		r.Message = "not a git repo"
		return r
	}
	switch managedhook.Inspect(hooksDir, hookFile, marker, script) {
	case managedhook.Current:
		r.Status = StatusPass
		r.Message = "installed (current)"
	case managedhook.Outdated:
		r.Status = StatusFail
		r.Message = "installed but outdated (re-apply updates in place)"
		r.Fixable = true
		r.FixHint = "run `commandem health --apply --check " + name + "`"
	case managedhook.Foreign:
		r.Status = StatusFail
		r.Message = "foreign " + hookFile + " hook present (never overwritten)"
		r.FixHint = "chain the commandem hook from yours yourself, or remove it and re-run --apply"
	default:
		r.Status = StatusFail
		r.Message = "not installed"
		r.Fixable = true
		r.FixHint = "run `commandem health --apply --check " + name + "`"
	}
	return r
}

// applyFixManagedHook installs (or updates in place) a managed whole-file
// hook. Never-clobber is re-verified at apply time: a marker-less file that
// appeared since the check is refused, never overwritten.
func applyFixManagedHook(hookFile, marker, script, workingDir string, c *Result, label string) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	if err := managedhook.Install(hooksDir, hookFile, marker, script); err != nil {
		if errors.Is(err, managedhook.ErrForeign) {
			fmt.Fprintf(os.Stderr, "commandem: %s: foreign %s hook present; not overwriting\n", workingDir, hookFile)
		} else {
			fmt.Fprintf(os.Stderr, "commandem: install %s in %s: %v\n", hookFile, workingDir, err)
		}
		return false
	}
	c.Status = StatusPass
	c.Message = label + " installed"
	fmt.Printf("    (applied) installed %s in %s\n", label, workingDir)
	return true
}

// hookFiles maps a hook check name to the hook filename + marker identifying
// OUR distributed copy. Used by the posture skip path to offer removal of our
// marked copy only (never a foreign/unmarked one).
var hookFiles = map[string]struct{ file, marker string }{
	"roadmap_push_binding": {"pre-push", prePushMarker},
	"ticket_stamp_hook":    {"prepare-commit-msg", prepareMsgMarker},
	// memory_capture_hook appends a line to post-commit rather than owning the
	// whole file, so its removal path is line-scoped (removeCaptureLine).
	"memory_capture_hook": {"post-commit", ""},
}

// postureSkip is the shared entry: if the posture quiet-skips this hook (forge
// off, or the hook disabled by pref), it returns a StatusSkip Result carrying
// the disclosed reason -- and, when OUR marked copy is currently installed, a
// removal hint + Fixable so `--apply` can remove just our copy (never a foreign
// one). Returns (Result{}, false) when the real check should run.
func postureSkip(name, workingDir string, p Posture) (Result, bool) {
	reason, skip := p.hookSkip(name)
	if !skip {
		return Result{}, false
	}
	r := skipResult(name, reason)
	// If our marked copy is installed while the guard is disabled, surface a
	// removal hint so a stale guard doesn't silently keep running.
	if ourManagedHookInstalled(name, workingDir) {
		r.Message = reason + "; our hook is still installed"
		r.Fixable = true
		r.FixHint = "remove OUR copy: `commandem health --apply --check " + name + "`"
	}
	return r, true
}

// ourManagedHookInstalled reports whether OUR distributed copy of the named
// hook is present in the repo (marker match for whole-file hooks; the capture
// line for memory_capture_hook). A foreign/unmarked hook is NOT ours and is
// never reported here -- we must never offer to remove it.
func ourManagedHookInstalled(name, workingDir string) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	hf, ok := hookFiles[name]
	if !ok {
		return false
	}
	data, err := os.ReadFile(filepath.Join(hooksDir, hf.file))
	if err != nil {
		return false
	}
	if name == "memory_capture_hook" {
		for _, m := range captureMarkers {
			if strings.Contains(string(data), m) {
				return true
			}
		}
		return false
	}
	return strings.Contains(string(data), hf.marker)
}

// checkRoadmapPushBinding: the roadmap-commit binding pre-push hook. The
// hook itself is safe in any repo (a manifest-less repo passes silently by
// the script's own construction). Posture-aware: a `forge = "none"` project or
// a disabled `roadmap_push_binding` pref quiet-skips with a disclosed reason.
func checkRoadmapPushBinding(workingDir string, p Posture) Result {
	if r, skip := postureSkip("roadmap_push_binding", workingDir, p); skip {
		return r
	}
	return checkManagedHook("roadmap_push_binding", "pre-push", prePushMarker, prePushHookScript, workingDir)
}

func applyFixRoadmapPushBinding(workingDir string, c *Result) bool {
	return applyFixManagedHook("pre-push", prePushMarker, prePushHookScript, workingDir, c,
		"roadmap-binding pre-push hook")
}

// checkTicketStampHook: the prepare-commit-msg ticket stamp (the second half
// of the binding story: the gate ACCEPTS `Ticket: ...#<issue>`, this hook
// EMITS it from the active promoted phase, so compliant commits happen by
// default). Inert by construction in repos with no promoted now-phase and no
// commandem.ticket config. Posture-aware like roadmap_push_binding (forge-
// coupled: it emits a GitHub-issue ticket, so `forge = "none"` quiet-skips it).
func checkTicketStampHook(workingDir string, p Posture) Result {
	if r, skip := postureSkip("ticket_stamp_hook", workingDir, p); skip {
		return r
	}
	return checkManagedHook("ticket_stamp_hook", "prepare-commit-msg", prepareMsgMarker, prepareMsgHookScript, workingDir)
}

func applyFixTicketStampHook(workingDir string, c *Result) bool {
	return applyFixManagedHook("prepare-commit-msg", prepareMsgMarker, prepareMsgHookScript, workingDir, c,
		"ticket-stamp prepare-commit-msg hook")
}

// checkMemoryCaptureHook verifies the post-commit memory capture line is
// wired (the free, deterministic per-commit lesson capture -- the moat
// populates by default only where this is installed; measured at 1 of 43
// fleet repos when the hooks audit ran). Unlike pre-push, a foreign
// post-commit IS fixable: the fix APPENDS one line (the `commandem
// post-commit --install` semantics), never replacing the existing hook.
func checkMemoryCaptureHook(workingDir string, p Posture) Result {
	if r, skip := postureSkip("memory_capture_hook", workingDir, p); skip {
		return r
	}
	r := Result{Name: "memory_capture_hook"}
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		r.Status = StatusSkip
		r.Message = "not a git repo"
		return r
	}
	data, err := os.ReadFile(filepath.Join(hooksDir, "post-commit"))
	if err == nil {
		for _, m := range captureMarkers {
			if strings.Contains(string(data), m) {
				r.Status = StatusPass
				r.Message = "installed"
				return r
			}
		}
		r.Status = StatusFail
		r.Message = "existing post-commit lacks the capture line (fix appends, never replaces)"
		r.Fixable = true
		r.FixHint = "run `commandem health --apply --check memory_capture_hook`"
		return r
	}
	r.Status = StatusFail
	r.Message = "not installed"
	r.Fixable = true
	r.FixHint = "run `commandem health --apply --check memory_capture_hook`"
	return r
}

func applyFixMemoryCapture(workingDir string, c *Result) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install post-commit capture in %s: %v\n", workingDir, err)
		return false
	}
	hookPath := filepath.Join(hooksDir, "post-commit")
	existing, _ := os.ReadFile(hookPath)
	for _, m := range captureMarkers {
		if strings.Contains(string(existing), m) {
			c.Status = StatusPass
			c.Message = "already installed"
			return true
		}
	}
	script := captureLine
	if len(existing) == 0 {
		script = "#!/bin/sh\n" + captureLine
	} else if !strings.HasSuffix(string(existing), "\n") {
		script = "\n" + captureLine
	}
	f, err := os.OpenFile(hookPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o755)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install post-commit capture in %s: %v\n", workingDir, err)
		return false
	}
	_, werr := f.WriteString(script)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		fmt.Fprintf(os.Stderr, "commandem: install post-commit capture in %s: write failed\n", workingDir)
		return false
	}
	if err := os.Chmod(hookPath, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install post-commit capture in %s: chmod: %v\n", workingDir, err)
		return false
	}
	c.Status = StatusPass
	c.Message = "memory-capture post-commit line installed"
	fmt.Printf("    (applied) installed memory-capture post-commit line in %s\n", workingDir)
	return true
}

// applyRemoveManagedHook removes OUR distributed copy of a whole-file hook,
// but ONLY if the file still carries our marker (a foreign/unmarked file that
// appeared since the check is left untouched -- the never-clobber rule applies
// to removal too). Used when a hook is disabled by pref / forge-off yet our
// copy is still installed. A no-op (returns false) if the file is absent or not
// ours.
func applyRemoveManagedHook(hookFile, marker, workingDir string, c *Result, label string) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	hookPath := filepath.Join(hooksDir, hookFile)
	data, err := os.ReadFile(hookPath)
	if err != nil {
		return false // nothing installed
	}
	if !strings.Contains(string(data), marker) {
		// Foreign/unmarked: never remove someone else's hook.
		fmt.Fprintf(os.Stderr, "commandem: %s: foreign %s hook present; not removing\n", workingDir, hookFile)
		return false
	}
	if err := os.Remove(hookPath); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: remove %s in %s: %v\n", hookFile, workingDir, err)
		return false
	}
	c.Message = label + " removed (disabled by posture)"
	fmt.Printf("    (applied) removed %s in %s\n", label, workingDir)
	return true
}

// applyRemoveCaptureLine removes ONLY the commandem post-commit capture line
// from an existing post-commit hook, preserving every other line (the inverse
// of the append-compose install). If, after removal, nothing remains but a
// shebang (our own install shape), the file is removed entirely. A foreign
// post-commit that never had our line is left untouched (no-op).
func applyRemoveCaptureLine(workingDir string, c *Result) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	hookPath := filepath.Join(hooksDir, "post-commit")
	data, err := os.ReadFile(hookPath)
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	var kept []string
	removed := false
	for _, ln := range lines {
		isOurs := false
		for _, m := range captureMarkers {
			if strings.Contains(ln, m) {
				isOurs = true
				break
			}
		}
		if isOurs {
			removed = true
			continue
		}
		kept = append(kept, ln)
	}
	if !removed {
		return false // our line was not present; nothing to do
	}
	// If only a shebang (and blank lines) remain, this was our own capture-only
	// install -- drop the whole file.
	onlyShebang := true
	for _, ln := range kept {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#!") {
			continue
		}
		onlyShebang = false
		break
	}
	if onlyShebang {
		if err := os.Remove(hookPath); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: remove post-commit in %s: %v\n", workingDir, err)
			return false
		}
		c.Message = "memory-capture post-commit removed (disabled by posture)"
		fmt.Printf("    (applied) removed post-commit in %s\n", workingDir)
		return true
	}
	out := strings.Join(kept, "\n")
	if err := os.WriteFile(hookPath, []byte(out), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: rewrite post-commit in %s: %v\n", workingDir, err)
		return false
	}
	c.Message = "memory-capture line removed from post-commit (disabled by posture; other hooks kept)"
	fmt.Printf("    (applied) removed memory-capture line from post-commit in %s\n", workingDir)
	return true
}

// applyRemoveHook dispatches to the right removal helper for a disabled hook.
func applyRemoveHook(name, workingDir string, c *Result) bool {
	switch name {
	case "roadmap_push_binding":
		return applyRemoveManagedHook("pre-push", prePushMarker, workingDir, c, "roadmap-binding pre-push hook")
	case "ticket_stamp_hook":
		return applyRemoveManagedHook("prepare-commit-msg", prepareMsgMarker, workingDir, c, "ticket-stamp prepare-commit-msg hook")
	case "memory_capture_hook":
		return applyRemoveCaptureLine(workingDir, c)
	}
	return false
}
