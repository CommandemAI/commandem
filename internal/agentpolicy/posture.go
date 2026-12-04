package agentpolicy

import (
	"path/filepath"
	"sort"
	"strings"
)

// Posture files (Mission m-9f0d252a step 1, owner decision 2026-12-04): the
// support-dir files that say what an agent may do. An agent with an ordinary
// write tool or a shell can rewrite them, so a call that changes one is never
// silent: in Full access it is allowed but journaled with cause gate_control
// and flagged on the Bridge until the owner dismisses it; in every other mode
// it asks. This only classifies; the gate applies it.
var PostureFiles = []string{
	"policy.toml",
	"settings.toml",
	"permissions.json",
	"owner-present-permissions.json",
	"policy_audit.jsonl",
}

// readOnlyPrograms never mutate their file arguments (absent a redirect).
var readOnlyPrograms = map[string]bool{
	"cat": true, "head": true, "tail": true, "less": true, "more": true, "grep": true,
	"rg": true, "egrep": true, "fgrep": true, "ls": true, "wc": true, "diff": true,
	"stat": true, "jq": true, "file": true, "cmp": true, "sha256sum": true,
	"shasum": true, "md5": true, "nl": true, "bat": true, "tree": true,
}

// PostureTargets lists the posture files (base names, sorted) that a tool call
// would change. supportDir is the Commandem support directory. filePath is the
// target of a file tool (Write, Edit, MultiEdit, NotebookEdit), "" otherwise.
// candidates are the command's shell segments for a Bash call. A shell mention
// counts when it names the support dir or a bare file name (a path into some
// other directory is not ours) and the segment is not a plain read.
func PostureTargets(supportDir, tool, filePath string, candidates []string) []string {
	found := map[string]bool{}
	supportDir = filepath.Clean(supportDir)
	if filePath != "" {
		p := filepath.Clean(filePath)
		if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
			p = filepath.Join(real, filepath.Base(p))
		}
		realSupport := supportDir
		if real, err := filepath.EvalSymlinks(supportDir); err == nil {
			realSupport = real
		}
		for _, name := range PostureFiles {
			if p == filepath.Join(supportDir, name) || p == filepath.Join(realSupport, name) {
				found[name] = true
			}
		}
	}
	if tool == "Bash" {
		for _, seg := range candidates {
			for _, name := range PostureFiles {
				if !strings.Contains(seg, name) || !mentionsSupportOrBare(seg, name, supportDir) {
					continue
				}
				if segmentMutates(seg) {
					found[name] = true
				}
			}
		}
	}
	out := make([]string, 0, len(found))
	for name := range found {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func mentionsSupportOrBare(seg, name, supportDir string) bool {
	if strings.Contains(seg, supportDir) || strings.Contains(seg, "Application Support/commandem") ||
		strings.Contains(seg, "COMMANDEM_HOME") || strings.Contains(seg, "COMMANDEM_SUPPORT_DIR") {
		return true
	}
	// A bare name (no path separator before it) is relative to wherever the
	// shell is, which may be the support dir; a path into another directory is
	// somebody else's file of the same name.
	for _, f := range strings.Fields(seg) {
		f = strings.Trim(f, `"'`+"`;&|()<>")
		if f == name {
			return true
		}
	}
	return false
}

func segmentMutates(seg string) bool {
	if strings.Contains(seg, ">") {
		return true
	}
	fields := strings.Fields(seg)
	for len(fields) > 0 && strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "=") {
		fields = fields[1:] // leading VAR=value assignments
	}
	if len(fields) == 0 {
		return false
	}
	prog := filepath.Base(strings.Trim(fields[0], `"'`))
	if prog == "commandem" && len(fields) > 1 {
		// The CLI's own read verbs (`commandem policy ls`) change nothing here.
		switch fields[1] {
		case "policy", "audit":
			return len(fields) > 2 && fields[2] != "ls" && fields[2] != "test" && fields[2] != "show"
		}
		return true
	}
	return !readOnlyPrograms[prog]
}
