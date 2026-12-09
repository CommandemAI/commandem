package interactionevents

import (
	"path"
	"strings"
)

// subcommandTools are the binaries whose first word is a verb, not an
// argument. For every other binary only the binary name is kept, because the
// second word of "cat notes.txt" is a path.
var subcommandTools = map[string]bool{
	"git": true, "go": true, "npm": true, "npx": true, "pnpm": true, "yarn": true,
	"docker": true, "cargo": true, "kubectl": true, "gh": true, "brew": true,
	"pip": true, "pip3": true, "swift": true,
	"commandem": true, "systemctl": true, "terraform": true, "aws": true,
	"gcloud": true, "launchctl": true, "defaults": true, "tart": true, "bundle": true,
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
		if sub := fields[i+1]; isVerb(sub) {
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
	if tok == "." || tok == "/" || len(tok) > 32 || !safeWord(tok, true) {
		return ""
	}
	return tok
}

func isVerb(s string) bool {
	return len(s) <= 24 && s[0] >= 'a' && s[0] <= 'z' && safeWord(s, false)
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
