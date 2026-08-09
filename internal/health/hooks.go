package health

// Fleet distribution of the enforcement hooks (hooks-audit G2+G3, owner
// approved): two checks + fixes that install (a) the roadmap-commit binding
// pre-push hook and (b) the capture-only memory post-commit hook into a
// repo's .git/hooks. This is the measured story completing itself: the
// "keep the roadmap current" directive is brief-distributed to the fleet as
// INSTRUCTION, and docs/measure-analysis-2026-08.md says that class of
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
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// prePushHookScript is the roadmap-binding pre-push hook, embedded so
// `health --apply` can install it in repos that don't have commandem's
// scripts/ tree. scripts/git-hooks/pre-push stays the canonical source;
// TestPrePushHookLockstep pins the two byte-identical so they cannot drift.
//
//go:embed prepush_hook.sh
var prePushHookScript string

// Markers identifying OUR hooks (vs a foreign hook we must never clobber).
// The pre-push marker matches the make-hooks courtesy check; the post-commit
// markers match `commandem post-commit --install` (+ the pre-rename legacy).
const (
	prePushMarker = "commandem pre-push"
	captureLine   = "commandem post-commit 2>/dev/null || true\n"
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

// checkRoadmapPushBinding verifies the roadmap-commit binding pre-push hook
// is installed. A foreign pre-push (no commandem marker) is reported but
// deliberately NOT fixable -- the never-clobber courtesy `make hooks` shows;
// the hook itself is safe in any repo (a manifest-less repo passes silently
// by the script's own construction).
func checkRoadmapPushBinding(workingDir string) Result {
	r := Result{Name: "roadmap_push_binding"}
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		r.Status = StatusSkip
		r.Message = "not a git repo"
		return r
	}
	data, err := os.ReadFile(filepath.Join(hooksDir, "pre-push"))
	switch {
	case err == nil && strings.Contains(string(data), prePushMarker):
		r.Status = StatusPass
		r.Message = "installed"
	case err == nil:
		r.Status = StatusFail
		r.Message = "foreign pre-push hook present (never overwritten)"
		r.FixHint = "chain the commandem binding from your hook yourself, or remove it and re-run --apply"
	default:
		r.Status = StatusFail
		r.Message = "not installed"
		r.Fixable = true
		r.FixHint = "run `commandem health --apply --check roadmap_push_binding`"
	}
	return r
}

func applyFixRoadmapPushBinding(workingDir string, c *Result) bool {
	hooksDir := gitHooksDir(workingDir)
	if hooksDir == "" {
		return false
	}
	hookPath := filepath.Join(hooksDir, "pre-push")
	// Re-verify never-clobber at apply time (the check ran earlier; a hook
	// may have appeared since).
	if data, err := os.ReadFile(hookPath); err == nil && !strings.Contains(string(data), prePushMarker) {
		fmt.Fprintf(os.Stderr, "commandem: %s: foreign pre-push hook present; not overwriting\n", workingDir)
		return false
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install pre-push in %s: %v\n", workingDir, err)
		return false
	}
	if err := os.WriteFile(hookPath, []byte(prePushHookScript), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: install pre-push in %s: %v\n", workingDir, err)
		return false
	}
	c.Status = StatusPass
	c.Message = "roadmap-binding pre-push hook installed"
	fmt.Printf("    (applied) installed roadmap-binding pre-push hook in %s\n", workingDir)
	return true
}

// checkMemoryCaptureHook verifies the post-commit memory capture line is
// wired (the free, deterministic per-commit lesson capture -- the moat
// populates by default only where this is installed; measured at 1 of 43
// fleet repos when the hooks audit ran). Unlike pre-push, a foreign
// post-commit IS fixable: the fix APPENDS one line (the `commandem
// post-commit --install` semantics), never replacing the existing hook.
func checkMemoryCaptureHook(workingDir string) Result {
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
