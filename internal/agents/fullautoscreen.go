package agents

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

// Full auto allows a call the shell classifier cannot judge, so the floor and
// protected-path screens must run on EVERY command before that allow, with
// the same eyes for quoting and wrappers the shell has (security review
// grok1, 2026-12-06). fullAutoScreen only ever adds a prompt; it never lifts
// one. It is deliberately over-conservative: a false hit costs one card, a
// miss runs a floor command or rewrites a git hook unseen.

// fullAutoWords splits a command line into command segments of words with the
// shell's quote joining ('ss”h' is one word, ssh). It does not expand
// anything.
func fullAutoWords(line string) [][]string {
	var segs [][]string
	var words []string
	var cur strings.Builder
	inWord := false
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	end := func() {
		flush()
		if len(words) > 0 {
			segs = append(segs, words)
			words = nil
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\'':
			inWord = true
			j := strings.IndexByte(line[i+1:], '\'')
			if j < 0 {
				cur.WriteString(line[i+1:])
				i = len(line)
				break
			}
			cur.WriteString(line[i+1 : i+1+j])
			i += j + 1
		case c == '"':
			inWord = true
			for i++; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' && i+1 < len(line) {
					i++
				}
				cur.WriteByte(line[i])
			}
		case c == '\\':
			if i+1 < len(line) {
				if line[i+1] != '\n' {
					inWord = true
					cur.WriteByte(line[i+1])
				}
				i++
			}
		case c == ' ' || c == '\t':
			flush()
		case c == '\n' || c == ';' || c == '|' || c == '&' || c == '(' || c == ')' || c == '`':
			end()
		default:
			inWord = true
			cur.WriteByte(c)
		}
	}
	end()
	return segs
}

// Programs that only read or print. A floor word or a hooks path among their
// arguments is data, not something they run or change.
var fullAutoDataPrograms = map[string]bool{
	"echo": true, "printf": true, "cat": true, "ls": true, "head": true, "tail": true,
	"wc": true, "grep": true, "rg": true, "diff": true, "pwd": true, "true": true,
	"false": true, "which": true, "type": true, "stat": true, "file": true,
	"basename": true, "dirname": true, "tree": true, "less": true, "more": true,
}

var fullAutoWrappers = map[string]bool{
	"time": true, "builtin": true, "command": true, "nohup": true, "exec": true,
	"env": true, "nice": true, "sudo": true, "doas": true, "xargs": true, "stdbuf": true,
	"timeout": true, "!": true, "{": true, "}": true,
}

var fullAutoProtectedNames = []string{".git/hooks", ".agents", "hooks.json", "githooks", "hookspath", "core.hooks"}

// fullAutoScreen returns "floor" or "protected" when the command may run a
// hard-floor command or change a protected path under any wrapper, quoting or
// script body, else "".
//
// eff carries the owner's disclosed floor lifts: a lifted entry is not a floor
// hit here either, exactly as MatchFloorTool's callers treat it.
func fullAutoScreen(eff policy.Effective, cmd string) string { return fullAutoScreenDepth(eff, cmd, 0) }

var quotedHeredoc = regexp.MustCompile(`<<-?[ \t]*(?:'([A-Za-z_][A-Za-z0-9_]*)'|"([A-Za-z_][A-Za-z0-9_]*)")`)

// Receivers that consume a heredoc as data. Anything else (every shell and
// interpreter, and any unknown program) may EXECUTE it, so its body stays in the
// screened text.
var heredocDataReceivers = map[string]bool{
	"cat": true, "tee": true, "mail": true, "sendmail": true, "wc": true, "sort": true,
	"uniq": true, "head": true, "tail": true, "grep": true, "rg": true, "base64": true,
	"shasum": true, "md5": true, "md5sum": true, "gh": true, "git": true,
}

// heredocReceiver names the program a heredoc header at position pos feeds.
func heredocReceiver(cmd string, pos int) (string, []string) {
	prefix := cmd[:pos]
	if i := strings.LastIndexAny(prefix, ";|&(\n`"); i >= 0 {
		prefix = prefix[i+1:]
	}
	words := strings.Fields(prefix)
	for len(words) > 0 && (strings.Contains(words[0], "=") || fullAutoWrappers[strings.ToLower(filepath.Base(words[0]))]) {
		words = words[1:]
	}
	if len(words) == 0 {
		return "", nil
	}
	return strings.ToLower(filepath.Base(words[0])), words[1:]
}

// stripQuotedHeredocBodies removes the body of a quoted heredoc only when its
// receiver reads it as data (git commit -F -, cat, tee to an unprotected path,
// gh --body-file -, mail). A quoted delimiter stops expansion, not execution:
// python3 <<'PY' and bash <<'EOF' run their bodies, so those stay screened.
func stripQuotedHeredocBodies(cmd string) string {
	searchFrom := 0
	for {
		loc := quotedHeredoc.FindStringSubmatchIndex(cmd[searchFrom:])
		if loc == nil {
			return cmd
		}
		for k := range loc {
			if loc[k] >= 0 {
				loc[k] += searchFrom
			}
		}
		prog, args := heredocReceiver(cmd, loc[0])
		// A python3 heredoc that provably only reads is data too: the whole
		// command must be that one heredoc (see pythonReadOnlyHeredoc).
		pyData := strings.HasPrefix(prog, "python") && pythonReadOnlyHeredoc(strings.TrimSpace(cmd))
		if !pyData && (!heredocDataReceivers[prog] || (prog == "tee" && protectedArgs(args))) {
			searchFrom = loc[1]
			continue
		}
		delim := ""
		for _, g := range []int{2, 4} {
			if loc[g] >= 0 {
				delim = cmd[loc[g]:loc[g+1]]
			}
		}
		nl := strings.IndexByte(cmd[loc[1]:], '\n')
		if nl < 0 {
			return cmd
		}
		bodyStart := loc[1] + nl + 1
		rest := cmd[bodyStart:]
		cut := len(rest)
		off := 0
		for _, line := range strings.SplitAfter(rest, "\n") {
			if strings.TrimRight(strings.TrimLeft(line, "\t"), "\r\n") == delim {
				cut = off + len(line)
				break
			}
			off += len(line)
		}
		cmd = cmd[:bodyStart] + rest[cut:]
		searchFrom = loc[1]
	}
}

func protectedArgs(args []string) bool {
	for _, a := range args {
		la := strings.ToLower(a)
		for _, n := range fullAutoProtectedNames {
			if strings.Contains(la, n) {
				return true
			}
		}
	}
	return false
}

func fullAutoScreenDepth(eff policy.Effective, cmd string, depth int) string {
	cmd = stripQuotedHeredocBodies(cmd)
	if depth > 3 {
		return "floor" // too deep to judge: ask
	}
	protectedCwd := false
	for _, words := range fullAutoWords(cmd) {
		// A leading assignment or wrapper hides the real program.
		start := 0
		for start < len(words) && (strings.Contains(words[start], "=") && !strings.HasPrefix(words[start], "-") &&
			!strings.ContainsAny(words[start], " /")) {
			start++
		}
		seg := words[start:]
		if len(seg) == 0 {
			continue
		}
		prog := strings.ToLower(filepath.Base(seg[0]))
		data := fullAutoDataPrograms[prog]
		// cd into a protected directory taints the rest of the line.
		if prog == "cd" && len(seg) > 1 {
			for _, n := range fullAutoProtectedNames {
				if strings.Contains(seg[1], n) || seg[1] == ".git" || strings.HasSuffix(seg[1], "/.git") {
					protectedCwd = true
				}
			}
			continue
		}
		if prog == "eval" || ((prog == "sh" || prog == "bash" || prog == "zsh" || prog == "dash") && containsWord(seg, "-c")) ||
			(prog == "sh" || prog == "bash" || prog == "zsh" || prog == "dash") && len(seg) > 2 && strings.HasPrefix(seg[1], "-") && strings.Contains(seg[1], "c") {
			if r := fullAutoScreenDepth(eff, strings.Join(seg[1:], " "), depth+1); r != "" {
				return r
			}
		}
		if data {
			if protectedWrite(seg, true) {
				return "protected"
			}
			continue
		}
		// Floor: every suffix at a word boundary (wrappers), and inside each
		// word at every non-alphanumeric boundary (script bodies, qw/ssh host/).
		for i := range seg {
			if c := strings.Join(seg[i:], " "); fullAutoFloor(eff, c) {
				return "floor"
			}
			w := seg[i]
			if prog == "git" {
				continue // a commit message or pathspec is data; git is judged by the floor and hook rules
			}
			for j := 1; j < len(w); j++ {
				if isWordChar(w[j-1]) {
					continue
				}
				cand := w[j:]
				if i+1 < len(seg) {
					cand += " " + strings.Join(seg[i+1:], " ")
				}
				if fullAutoFloor(eff, cand) {
					return "floor"
				}
			}
		}
		if protectedWrite(seg, protectedCwd) {
			return "protected"
		}
	}
	return ""
}

func containsWord(ws []string, w string) bool {
	for _, x := range ws {
		if x == w {
			return true
		}
	}
	return false
}

func isWordChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
}

var fullAutoReadOnlyGit = map[string]bool{
	"status": true, "log": true, "show": true, "diff": true, "ls-files": true, "branch": true,
	"rev-parse": true, "describe": true, "blame": true, "grep": true, "remote": true, "config": false,
}

// protectedWrite reports whether the segment may modify a protected path: it
// names one (or runs in a protected directory with a path-ish argument) and is
// not a command that only reads. readOnlyCtx is true for the data programs and
// when no protected directory is involved.
func protectedWrite(seg []string, ctx bool) bool {
	prog := strings.ToLower(filepath.Base(seg[0]))
	named := false
	for _, w := range seg {
		lw := strings.ToLower(w)
		for _, n := range fullAutoProtectedNames {
			if strings.Contains(lw, n) {
				named = true
			}
		}
	}
	inProtectedDir := ctx && !fullAutoDataPrograms[prog]
	if !named && !inProtectedDir {
		return false
	}
	switch {
	case fullAutoDataPrograms[prog]:
		// Reads and prints. Output redirection and tee are writes.
		for _, w := range seg {
			if strings.HasPrefix(w, ">") {
				return true
			}
		}
		return false
	case prog == "git":
		skip := false
		for _, w := range seg[1:] {
			// git -C <dir> and git -c <k=v> take an argument; it is not the
			// subcommand (a read-only git -C <dir> rev-parse was judged a write).
			if skip {
				skip = false
				continue
			}
			if w == "-C" || w == "-c" {
				skip = true
				continue
			}
			if !strings.HasPrefix(w, "-") {
				return !fullAutoReadOnlyGit[w]
			}
		}
		return false
	case prog == "find":
		for _, w := range seg {
			switch w {
			case "-exec", "-execdir", "-delete", "-ok", "-okdir", "-fprint", "-fprintf":
				return true
			}
		}
		return false
	}
	return true
}

func fullAutoFloor(eff policy.Effective, cand string) bool {
	_, floor := MatchFloorTool("Bash", cand)
	return floor && !floorDisclosedLift(eff, "Bash", cand)
}
