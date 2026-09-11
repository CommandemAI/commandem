package capbroker

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

// SampleInputs hashes the resolved-effect inputs the ceremony pins for a
// worktree: .git/config (the remote a git op would push to) and any explicitly
// named files. Empty/unreadable files are recorded as a fixed sentinel so an
// input appearing later is itself drift. The ceremony calls this at approval;
// the broker re-checks at exec.
func SampleInputs(workdir string, extra ...string) map[string]string {
	m := map[string]string{}
	paths := append([]string{workdir + "/.git/config"}, extra...)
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
		if url := gitRemoteURL(workdir); url != "" {
			out = append(out, "git remote origin -> "+url)
		}
	}
	return out
}

func gitRemoteURL(workdir string) string {
	b, err := os.ReadFile(workdir + "/.git/config")
	if err != nil {
		return ""
	}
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
		if inOrigin && strings.HasPrefix(t, "url = ") {
			return strings.TrimPrefix(t, "url = ")
		}
	}
	return ""
}
