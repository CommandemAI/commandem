package agents

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Grok sometimes sends a title-style tool descriptor ("Count Package.swift
// lines") with no tool kind. The descriptor's own rawInput says what it runs,
// so read that before guessing from text; an unmappable title is an unknown
// tool and Full auto allows it and discloses it (owner rule: alert only on
// real problems; the hard floor still applies to the title text).

var acpKnownKinds = map[string]bool{
	"execute": true, "edit": true, "delete": true, "move": true, "fetch": true,
	"read": true, "search": true, "list": true,
}

// acpRawString returns the first non-empty string field of a rawInput object.
func acpRawString(raw json.RawMessage, keys ...string) string {
	if len(raw) == 0 {
		return ""
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	for _, k := range keys {
		var s string
		if json.Unmarshal(obj[k], &s) == nil && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// acpMapDescriptor gives a kind-less call the kind its rawInput proves.
func acpMapDescriptor(call acpToolCall) acpToolCall {
	if acpKnownKinds[call.Kind] {
		return call
	}
	if acpRawString(call.RawInput, "command", "cmd") != "" {
		call.Kind = "execute"
	}
	return call
}

// acpCommandText is the command a call will run: the descriptor's rawInput
// command when present, else the title.
func acpCommandText(call acpToolCall) string {
	if call.Kind == "execute" {
		if c := acpRawString(call.RawInput, "command", "cmd"); c != "" {
			return c
		}
	}
	return call.Title
}

var acpExecuteTitle = regexp.MustCompile("(?s)^(?:Execute|Run) `(.*)`$")

func unwrapExecuteTitle(cmd string) string {
	if m := acpExecuteTitle.FindStringSubmatch(strings.TrimSpace(cmd)); m != nil {
		return m[1]
	}
	return cmd
}

var (
	pyHeredocHead = regexp.MustCompile(`^python3?[ \t]*<<-?[ \t]*(?:'([A-Za-z_][A-Za-z0-9_]*)'|([A-Za-z_][A-Za-z0-9_]*))[ \t]*$`)
	pyImportLine  = regexp.MustCompile(`^\s*(?:import\s+([A-Za-z_][A-Za-z0-9_]*)|from\s+([A-Za-z_][A-Za-z0-9_]*)\s+import\s+.+)$`)
	pyOSWord      = regexp.MustCompile(`\bos\b|\bsh\b`)
	pyOpenCall    = regexp.MustCompile(`open\s*\(`)
)

var pyReadImports = map[string]bool{
	"pathlib": true, "re": true, "json": true, "csv": true, "collections": true,
	"itertools": true, "sys": true, "textwrap": true, "math": true, "glob": true,
	"fnmatch": true, "datetime": true, "statistics": true, "difflib": true,
	"string": true, "typing": true,
}

// Any of these anywhere in the body (strings included: deliberately
// over-conservative) keeps the heredoc out of the read-only class.
var pyDenied = []string{
	"__", "subprocess", "system", "popen", "spawn", "fork", "exec", "eval", "compile(",
	"socket", "urllib", "http", "request", "ftp", "smtp", "ssl", "ctypes", "importlib",
	"runpy", "shutil", "tempfile", "pickle", "marshal", "sqlite", "zipfile", "tarfile",
	"write", "dump(", "unlink", "remove", "rmdir", "rmtree", "rename", "replace(",
	"symlink", "link(", "mkdir", "touch", "chmod", "chown", "truncate", "savefig",
	"to_csv", "tofile", "getattr", "setattr", "globals", "locals", "vars(", "builtins",
	"input(", "kill", "signal", "copy", "move", "makedirs", "utime", "environ",
	"methodcaller", "attrgetter", "itemgetter", "sys.modules", "bytes(", "bytearray", "chr(", "decode", "file=", "reduce", "partial", "lambda",
}

// pythonReadOnlyHeredoc reports whether cmd is exactly one `python3 <<'TAG'`
// document that provably only reads: allowlisted imports, no file-modifying,
// process, network or dynamic-code construct. Anything else is not read-only.
func pythonReadOnlyHeredoc(cmd string) bool {
	lines := strings.Split(strings.TrimSpace(cmd), "\n")
	if len(lines) < 3 {
		return false
	}
	m := pyHeredocHead.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if m == nil {
		return false
	}
	tag, quoted := m[1], m[1] != ""
	if !quoted {
		tag = m[2]
	}
	if strings.TrimRight(lines[len(lines)-1], " \t") != tag {
		return false
	}
	body := lines[1 : len(lines)-1]
	for _, l := range body {
		if strings.TrimSpace(l) == tag {
			return false // a second terminator: trailing text follows
		}
	}
	text := strings.Join(body, "\n")
	if !quoted && strings.ContainsAny(text, "$`") {
		return false // an unquoted document expands
	}
	if strings.Contains(text, "\\\n") && !quoted {
		return false
	}
	low := strings.ToLower(text)
	for _, bad := range pyDenied {
		if strings.Contains(low, bad) {
			return false
		}
	}
	if pyOSWord.MatchString(low) {
		return false
	}
	for _, loc := range pyOpenCall.FindAllStringIndex(text, -1) {
		rest := text[loc[1]:]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			return false
		}
		args := rest[:end]
		if strings.ContainsAny(args, "(=") {
			return false
		}
		if i := strings.IndexByte(args, ','); i >= 0 {
			mode := strings.Trim(strings.TrimSpace(args[i+1:]), `'"`)
			if mode != "r" && mode != "rb" && mode != "rt" {
				return false
			}
		}
	}
	for _, l := range body {
		if im := pyImportLine.FindStringSubmatch(l); im != nil {
			if mod := im[1] + im[2]; !pyReadImports[mod] {
				return false
			}
		} else if t := strings.TrimSpace(l); strings.HasPrefix(t, "import ") || strings.HasPrefix(t, "from ") && strings.Contains(t, " import ") {
			return false // e.g. "import a, b"
		}
	}
	return true
}

var protectedNames = []string{".agents", "hooks.json", ".git/hooks", "githooks", "hookspath"}

// agyMayReachProtected is a lexical, over-conservative check for commands the
// literal protected-path walk cannot judge. A command that names a protected
// path and carries a glob or expansion, or any unclassifiable command that
// names one or uses a glob/variable that could reach one, must not be
// auto-allowed. It only ever adds a prompt; it never lifts one.
func agyMayReachProtected(cmd string, uncertain bool) bool {
	named := namesProtectedPath(cmd)
	reach := strings.ContainsAny(cmd, "*?[$~`")
	if uncertain {
		return named || reach || floorSuspect(cmd)
	}
	return named && reach
}

// namesProtectedPath reports whether the command text contains a protected
// name (hooks, .agents). It is a text match only: Full mode resolves the real
// targets before treating it as a protected call.
func namesProtectedPath(cmd string) bool {
	low := strings.ToLower(cmd)
	for _, n := range protectedNames {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

// floorSuspect reports whether any quote- or operator-delimited piece of an
// unparsed command matches the hard floor (for example the ssh inside
// dash -c 'ssh host true'). The parsed floor check cannot see inside shell
// strings it does not support, so such a command is asked about, never allowed.
func floorSuspect(cmd string) bool {
	pieces := strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune("'\"`;|&()\n", r) })
	for _, piece := range pieces {
		// Also every suffix: a wrapper such as env -C /tmp, nice -n 5 or a
		// VAR=x prefix hides the real program behind leading words.
		words := strings.Fields(piece)
		for i := range words {
			if _, floor := MatchFloorTool("Bash", strings.Join(words[i:], " ")); floor {
				return true
			}
		}
	}
	return false
}
