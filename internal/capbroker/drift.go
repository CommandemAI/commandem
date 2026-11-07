package capbroker

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// gitConfigPath resolves the real git config for a workdir, handling the case
// (audit finding #4) where workdir/.git is a FILE (a `gitdir:` pointer, as in
// every `autopilot --worktree` run) rather than a directory. For a worktree the
// shared config lives at the common dir (<gitdir>/commondir points to it), not
// at workdir/.git/config -- which does not exist there, so the old path made
// the effects card + drift gate silently no-op in the primary run mode.
func gitConfigPath(workdir string) string {
	fallback := filepath.Join(workdir, ".git", "config")
	dotgit := filepath.Join(workdir, ".git")
	info, err := os.Stat(dotgit)
	if err != nil {
		return fallback
	}
	if info.IsDir() {
		return fallback
	}
	b, err := os.ReadFile(dotgit)
	if err != nil {
		return fallback
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "gitdir:"))
	if gitdir == "" {
		return fallback
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(workdir, gitdir)
	}
	if cb, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		cd := strings.TrimSpace(string(cb))
		if !filepath.IsAbs(cd) {
			cd = filepath.Join(gitdir, cd)
		}
		return filepath.Join(cd, "config")
	}
	return filepath.Join(gitdir, "config")
}

// SampleInputs hashes the resolved-effect inputs the ceremony pins for a
// worktree: .git/config (the remote a git op would push to) and any explicitly
// named files. Empty/unreadable files are recorded as a fixed sentinel so an
// input appearing later is itself drift. The ceremony calls this at approval;
// the broker re-checks at exec.
func SampleInputs(workdir string, extra ...string) map[string]string {
	m := map[string]string{}
	paths := append([]string{gitConfigPath(workdir)}, extra...)
	for _, p := range paths {
		m[p] = hashFile(p)
	}
	return m
}

func hashFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "absent"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// driftedInput returns the first bound input whose current hash differs from
// the approval-time hash, or "" if none drifted. A grant with no bound inputs
// never drifts (nothing was pinned).
func driftedInput(g *Grant) string {
	for path, want := range g.BoundConfigHashes {
		if hashFile(path) != want {
			return path
		}
	}
	return ""
}

// ResolveEffects turns a pattern into the human-readable "resolved effects"
// shown on the card -- supervisor-computed facts, never the agent's words.
// Phase 1 resolves the git remote (where a git op would actually push) from
// the worktree's .git/config; richer resolution (aws endpoint/profile, ssh
// HostName) lands with the vault in phase 2.
func ResolveEffects(workdir, pattern string) []string {
	var out []string
	if strings.Contains(pattern, "git ") && (strings.Contains(pattern, "push") || strings.Contains(pattern, "remote")) {
		urls := []string{}
		if strings.Contains(pattern, "push") {
			urls = gitRemoteValues(workdir, "pushurl")
		}
		if len(urls) == 0 {
			urls = gitRemoteValues(workdir, "url")
		}
		for _, url := range urls {
			out = append(out, "git remote origin -> "+url)
		}
	}
	return out
}

func gitRemoteURL(workdir string) string {
	urls := gitRemoteValues(workdir, "url")
	if len(urls) > 0 {
		return urls[0]
	}
	return ""
}

func gitRemoteValues(workdir, key string) []string {
	b, err := os.ReadFile(gitConfigPath(workdir))
	if err != nil {
		return nil
	}
	var urls []string
	inOrigin := false
	for _, ln := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[remote \"origin\"]") {
			inOrigin = true
			continue
		}
		if strings.HasPrefix(t, "[") {
			inOrigin = false
		}
		if inOrigin {
			k, v, ok := strings.Cut(t, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), key) && strings.TrimSpace(v) != "" {
				urls = append(urls, strings.TrimSpace(v))
			}
		}
	}
	return urls
}
