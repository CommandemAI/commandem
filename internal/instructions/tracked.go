package instructions

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// repoFiles are the per-worktree instruction files by engine.
var repoFiles = []struct{ rel, engine string }{
	{"CLAUDE.md", "claude"},
	{"CLAUDE.local.md", "claude"},
	{filepath.Join(".claude", "CLAUDE.md"), "claude"},
	{"AGENTS.md", "codex"},
	{"AGENTS.override.md", "codex"},
	{"GEMINI.md", "gemini"},
}

// EncodeClaudeDir is Claude's session-directory encoding of a working dir.
func EncodeClaudeDir(dir string) string { return strings.ReplaceAll(dir, "/", "-") }

// TrackedFiles lists the files to watch for one target. Repo files are listed
// whether or not they exist (a later appearance is a change); memory files are
// found by reading the known homes, never by scanning the disk. Codex, Gemini
// and Antigravity memory paths are not tracked until they are verified against
// real installs (spec stage 6).
func TrackedFiles(t Target) []Tracked {
	var out []Tracked
	for _, f := range repoFiles {
		out = append(out, Tracked{Path: filepath.Join(t.Dir, f.rel), Name: f.rel, Engine: f.engine, Kind: "repo", Project: t.Project})
	}
	for _, h := range t.Homes {
		if h.Engine != "claude" || h.Dir == "" {
			continue
		}
		mem := filepath.Join(h.Dir, "projects", EncodeClaudeDir(t.Dir), "memory")
		ents, err := os.ReadDir(mem)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, Tracked{Path: filepath.Join(mem, n), Name: n, Engine: "claude", Kind: "memory", Project: t.Project})
		}
	}
	return out
}

// UserFiles lists the per-home user-level files, tracked once per home.
func UserFiles(homes []Home) []Tracked {
	var out []Tracked
	for _, h := range homes {
		if h.Engine == "claude" && h.Dir != "" {
			out = append(out, Tracked{Path: filepath.Join(h.Dir, "CLAUDE.md"), Name: "CLAUDE.md", Engine: "claude", Kind: "memory"})
		}
	}
	return out
}
