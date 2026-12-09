package interactionevents

import (
	"path"
	"strings"
)

// subcommandTools are the binaries whose first word is a verb, not an
// argument. For every other binary only the binary name is kept, because the
// second word of "cat notes.txt" is a path.
var subcommandTools = map[string]bool{
	"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true,
	"docker": true, "cargo": true, "kubectl": true, "gh": true, "brew": true,
	"pip": true, "pip3": true, "swift": true,
	"commandem": true, "systemctl": true, "terraform": true, "aws": true,
	"gcloud": true, "launchctl": true, "defaults": true, "tart": true, "bundle": true,
}

// knownVerbs is the closed set of second words a head may carry. A second
// word outside it (a package, script or project name) is dropped, because only
// a fixed vocabulary is provably free of private names.
var knownVerbs = map[string]bool{
	"add": true, "apply": true, "approvals": true, "branch": true, "build": true, "bump": true,
	"cat-file": true, "check": true, "checkout": true, "cherry-pick": true, "clean": true,
	"clone": true, "commit": true, "config": true, "create": true, "delete": true, "deploy": true,
	"describe": true, "diff": true, "exec": true, "fetch": true, "fmt": true, "generate": true,
	"get": true, "help": true, "i": true, "init": true, "install": true, "list": true, "log": true,
	"logs": true, "ls": true, "merge": true, "mod": true, "pr": true, "ps": true, "pull": true,
	"push": true, "read": true, "rebase": true, "reset": true, "restore": true, "revert": true,
	"rm": true, "run": true, "show": true, "squadron": true, "start": true, "stash": true,
	"status": true, "stop": true, "tag": true, "test": true, "tidy": true, "update": true,
	"version": true, "vet": true, "workbench": true, "write": true,
}

// CommandHead summarizes a shell command as its binary plus at most one
// subcommand ("git rebase", "python3"). A compound command (chain, pipe,
// substitution, newline) reports its first binary plus "+chain". Arguments,
// paths, environment assignments and anything else never appear, so the
// result is safe for a content-free journal. Unrecognizable input yields "".
func CommandHead(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	chain := isCompound(command)
	fields := strings.Fields(command)
	i := 0
	for i < len(fields) && isEnvAssign(fields[i]) {
		i++
	}
	if i >= len(fields) {
		return ""
	}
	bin := binaryName(fields[i])
	if bin == "" {
		return ""
	}
	if chain {
		return bin + "+chain"
	}
	if subcommandTools[bin] && i+1 < len(fields) {
		if sub := fields[i+1]; knownVerbs[sub] {
			return bin + " " + sub
		}
	}
	return bin
}

func isCompound(c string) bool {
	return strings.ContainsAny(c, ";|&\n`<>") || strings.Contains(c, "$(")
}

func isEnvAssign(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for _, r := range tok[:eq] {
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// binaryName is the basename of the first word when it is a plain program
// name; a quoted, expanded or oddly shaped word yields "".
func binaryName(tok string) string {
	// A bare chain operator glued to the word ("cd;") is cut at the operator.
	if cut := strings.IndexAny(tok, ";|&<>`"); cut >= 0 {
		tok = tok[:cut]
	}
	tok = path.Base(tok)
	if tok == "." || tok == "/" || len(tok) > 32 || !safeWord(tok, true) || looksLikeSecret(tok) {
		return ""
	}
	return tok
}

// looksLikeSecret flags a first word shaped like a token (known prefixes, or a
// long word that mixes in digits), so a pasted credential is never journaled.
func looksLikeSecret(s string) bool {
	for _, p := range []string{"ghp_", "gho_", "ghs_", "github_pat_", "sk-", "xox", "akia", "eyj", "glpat-", "npm_"} {
		if strings.HasPrefix(strings.ToLower(s), p) {
			return true
		}
	}
	if len(s) >= 20 {
		for _, r := range s {
			if r >= '0' && r <= '9' {
				return true
			}
		}
		return strings.ContainsAny(s, "_")
	}
	return false
}

func safeWord(s string, allowDot bool) bool {
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '+'
		if allowDot && r == '.' {
			ok = true
		}
		if !ok {
			return false
		}
	}
	return s != ""
}

// validCommandHead is the journal gate: empty, or words from the safe set
// joined by one space or one "+chain" suffix, within 70 bytes.
func validCommandHead(h string) bool {
	if h == "" {
		return true
	}
	if len(h) > 70 {
		return false
	}
	h = strings.TrimSuffix(h, "+chain")
	parts := strings.Split(h, " ")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if !safeWord(p, true) {
			return false
		}
	}
	return true
}
