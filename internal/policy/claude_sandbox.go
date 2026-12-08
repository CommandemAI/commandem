package policy

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// ClaudeSandbox is the owner's setting for the Claude chat sandbox, read from
// the GLOBAL policy.toml only. The confined agent cannot write that file (it is
// outside every writable root) and a project commandem.toml is never consulted:
// a repository the agent can edit must not be able to lift its own sandbox.
//
//	[claude_sandbox]
//	mode = "on"                       # "on" (default) | "off"
//	[claude_sandbox.projects."/abs/path/to/project"]
//	mode = "off"                      # a per-project override; the longest matching path wins
//
// The value is a snapshot taken when the chat spawns (SnapshotClaudeSandbox),
// like the global policy pin: a mid-chat edit changes nothing for that chat.
// Anything unreadable or unrecognized resolves to "on" and says so in Note.
type ClaudeSandbox struct {
	// Mode is "on" or "off".
	Mode string
	// Source names where Mode came from: "default", "global" or "project <path>".
	Source string
	// Note carries a problem found while reading (never silent), or "".
	Note string
}

// Lifted reports that the owner turned the sandbox off for this chat.
func (s ClaudeSandbox) Lifted() bool { return s.Mode == "off" }

type claudeSandboxTable struct {
	Mode     string                        `toml:"mode"`
	Projects map[string]claudeSandboxEntry `toml:"projects"`
}

type claudeSandboxEntry struct {
	Mode string `toml:"mode"`
}

type claudeSandboxFile struct {
	ClaudeSandbox claudeSandboxTable `toml:"claude_sandbox"`
}

// SnapshotClaudeSandbox reads the owner's setting for workingDir once.
func SnapshotClaudeSandbox(workingDir string) ClaudeSandbox {
	out := ClaudeSandbox{Mode: "on", Source: "default"}
	b, err := os.ReadFile(GlobalPath())
	if err != nil {
		if !os.IsNotExist(err) {
			out.Note = "global policy cannot be read; the sandbox stays on"
		}
		return out
	}
	var f claudeSandboxFile
	if err := toml.Unmarshal(b, &f); err != nil {
		out.Note = "global policy is invalid TOML; the sandbox stays on"
		return out
	}
	apply := func(mode, source string) {
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "":
		case "on":
			out.Mode, out.Source = "on", source
		case "off":
			out.Mode, out.Source = "off", source
		default:
			out.Mode, out.Source = "on", source
			out.Note = "unrecognized claude_sandbox mode " + mode + "; the sandbox stays on"
		}
	}
	apply(f.ClaudeSandbox.Mode, "global")
	dir := canonicalPath(workingDir)
	best := ""
	for path, entry := range f.ClaudeSandbox.Projects {
		key := canonicalPath(path)
		if key == "" || dir == "" || !pathWithin(key, dir) || len(key) < len(best) {
			continue
		}
		best = key
		apply(entry.Mode, "project "+path)
	}
	return out
}

func canonicalPath(p string) string {
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return filepath.Clean(p)
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
