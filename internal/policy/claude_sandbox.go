package policy

import (
	"os"
	"path/filepath"
	"sort"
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
//	network = "off"                   # "off" (default: model API only) | "allowlist" | "open"
//	allow_hosts = ["github.com", ".npmjs.org"]   # extra hosts for network = "allowlist"
//	[claude_sandbox.projects."/abs/path/to/project"]
//	mode = "off"                      # a per-project override; the longest matching path wins
//	network = "allowlist"             # a project may also set network and allow_hosts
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
	// Network is "off" (the model API hosts only, through a per-chat proxy),
	// "allowlist" (those plus AllowHosts) or "open" (egress not confined).
	Network string
	// AllowHosts are the owner's extra hosts; used only when Network is
	// "allowlist". Entries are a host or a leading-dot suffix (".npmjs.org").
	AllowHosts []string
}

// Lifted reports that the owner turned the sandbox off for this chat.
func (s ClaudeSandbox) Lifted() bool { return s.Mode == "off" }

type claudeSandboxTable struct {
	Mode       string                        `toml:"mode"`
	Network    string                        `toml:"network"`
	AllowHosts []string                      `toml:"allow_hosts"`
	Projects   map[string]claudeSandboxEntry `toml:"projects"`
}

type claudeSandboxEntry struct {
	Mode       string   `toml:"mode"`
	Network    string   `toml:"network"`
	AllowHosts []string `toml:"allow_hosts"`
}

type claudeSandboxFile struct {
	ClaudeSandbox claudeSandboxTable `toml:"claude_sandbox"`
}

// SnapshotClaudeSandbox reads the owner's setting for workingDir once.
func SnapshotClaudeSandbox(workingDir string) ClaudeSandbox {
	out := ClaudeSandbox{Mode: "on", Source: "default", Network: "off"}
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
	applyNetwork := func(entry claudeSandboxEntry) {
		switch n := strings.ToLower(strings.TrimSpace(entry.Network)); n {
		case "":
		case "off", "allowlist", "open":
			out.Network = n
		default:
			out.Network = "off"
			out.Note = "unrecognized claude_sandbox network " + entry.Network + "; the network stays off"
		}
		for _, host := range entry.AllowHosts {
			host = strings.ToLower(strings.TrimSpace(host))
			if host == "" || strings.ContainsAny(host, " /*:@") {
				out.Note = "ignored invalid claude_sandbox allow_hosts entry " + host
				continue
			}
			out.AllowHosts = append(out.AllowHosts, host)
		}
	}
	apply(f.ClaudeSandbox.Mode, "global")
	applyNetwork(claudeSandboxEntry{Network: f.ClaudeSandbox.Network, AllowHosts: f.ClaudeSandbox.AllowHosts})
	dir := canonicalPath(workingDir)
	// Matching project entries apply from the shortest path to the longest, so
	// the longest wins on a conflict, a child that leaves a key unset inherits
	// it from its parent, and allow_hosts accumulate in path order. Never in
	// map order.
	type match struct {
		key, path string
		entry     claudeSandboxEntry
	}
	var matches []match
	for path, entry := range f.ClaudeSandbox.Projects {
		key := canonicalPath(path)
		if key == "" || dir == "" || !pathWithin(key, dir) {
			continue
		}
		matches = append(matches, match{key, path, entry})
	}
	sort.Slice(matches, func(i, j int) bool {
		if len(matches[i].key) != len(matches[j].key) {
			return len(matches[i].key) < len(matches[j].key)
		}
		return matches[i].key < matches[j].key
	})
	for _, m := range matches {
		apply(m.entry.Mode, "project "+m.path)
		applyNetwork(m.entry)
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
