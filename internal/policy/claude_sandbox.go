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
	//
	// Two raw keys can name one canonical path (a symlink spelling, a trailing
	// slash). Map order must not decide between them: identical entries count
	// once, and entries that disagree are refused. The refusal stays confined
	// (mode on, network off) at that path and says so in Note.
	type match struct {
		key, path string
		entry     claudeSandboxEntry
	}
	byKey := map[string]match{}
	for path, entry := range f.ClaudeSandbox.Projects {
		key := canonicalPath(path)
		if key == "" || dir == "" || !pathWithin(key, dir) {
			continue
		}
		if prior, dup := byKey[key]; dup {
			if sameSandboxEntry(prior.entry, entry) {
				if path < prior.path { // keep the lowest raw spelling so Source is stable
					byKey[key] = match{key, path, entry}
				}
				continue
			}
			byKey[key] = match{key, key, claudeSandboxEntry{Mode: "on", Network: "off"}}
			out.Note = "conflicting claude_sandbox entries for " + key + "; the sandbox stays on and the network stays off there"
			continue
		}
		byKey[key] = match{key, path, entry}
	}
	matches := make([]match, 0, len(byKey))
	for _, m := range byKey {
		matches = append(matches, m)
	}
	sort.SliceStable(matches, func(i, j int) bool {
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

func sameSandboxEntry(a, b claudeSandboxEntry) bool {
	if a.Mode != b.Mode || a.Network != b.Network || len(a.AllowHosts) != len(b.AllowHosts) {
		return false
	}
	for i := range a.AllowHosts {
		if a.AllowHosts[i] != b.AllowHosts[i] {
			return false
		}
	}
	return true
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
