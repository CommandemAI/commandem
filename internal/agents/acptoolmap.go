package agents

import (
	"encoding/json"
	"path/filepath"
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

var (
	blindVarRef     = regexp.MustCompile("\\$(?:\\{([A-Za-z_][A-Za-z0-9_]*)\\}|([A-Za-z_][A-Za-z0-9_]*))")
	blindSpecialVar = regexp.MustCompile(`\$[^({A-Za-z_]|\$$`)
	blindSubst      = regexp.MustCompile(`\$\(([^()]*)\)`)
	blindAssign     = regexp.MustCompile("(?:^|[\\s;&|(])([A-Za-z_][A-Za-z0-9_]*)=(?:\"[^\"$`]*\"|'[^']*'|[^\\s\"'$`;&|]*)")
	blindLeadAssign = regexp.MustCompile("^([A-Za-z_][A-Za-z0-9_]*)=(?:\"[^\"$`]*\"|'[^']*'|[^\\s\"'$`;&|]*)")
	blindStripOK    = strings.NewReplacer("2>&1", " ", ">/dev/null", " ", "2>/dev/null", " ", "&>/dev/null", " ")
	blindReadWords  = map[string]bool{"echo": true, "printf": true, "wc": true, "diff": true, "cmp": true, "head": true, "tail": true,
		"cat": true, "ls": true, "true": true, "false": true, "grep": true, "stat": true, "file": true, "pwd": true, "test": true, "git": true}
	blindGitRead = map[string]bool{"rev-parse": true, "log": true, "diff": true, "show": true, "status": true, "ls-files": true,
		"rev-list": true, "describe": true, "cat-file": true, "ls-tree": true}
)

// classifierBlind reports a command the protected-path classifier cannot
// fully judge, so a protected-name match on it must stay a stop (a deny in
// Full, never a card) instead of being waved through because the classifier
// found nothing. It is a lexical check and only ever adds a stop: an unknown
// variable, a command substitution or backtick whose body is not provably
// read-only, `ln`, eval or source, `--config-env`, and GIT_CONFIG_*
// assignments. Variables assigned a literal in the same command count as
// known, but then every command in the line must be read-only, because the
// classifier does not follow an assigned variable into a write target.
func classifierBlind(cmd string) bool {
	cmd = unwrapExecuteTitle(cmd)
	if strings.Contains(cmd, "<(") || strings.Contains(cmd, ">(") {
		return true
	}
	if strings.Contains(cmd, "`") || strings.Contains(cmd, "--config-env") || strings.Contains(cmd, "GIT_CONFIG_") ||
		blindSpecialVar.MatchString(cmd) {
		return true
	}
	// Command position only: "source" or "ln" inside an echoed string is text.
	for _, seg := range strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(";&|\n(", r) }) {
		words := strings.Fields(seg)
		for len(words) > 0 && blindAssign.MatchString(" "+words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		switch prog := filepath.Base(words[0]); prog {
		case "ln", "eval", "source", ".":
			return true
		case "env", "xargs", "command", "sudo", "nice", "time", "exec", "builtin", "nohup":
			for _, w := range words[1:] {
				if w == "ln" || w == "eval" || w == "source" {
					return true
				}
			}
		}
	}
	bodies := blindSubst.FindAllStringSubmatch(cmd, -1)
	outer := blindSubst.ReplaceAllString(cmd, "X")
	if strings.Contains(outer, "$(") {
		return true
	}
	// Only a standalone assignment statement makes a name known. A name
	// assigned only as a command prefix (X=v cmd "$X") is expanded by bash
	// from the OUTER value, so it stays unknown.
	assigned := map[string]bool{}
	for _, seg := range strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(";&|\n(", r) }) {
		rest := strings.TrimSpace(seg)
		var names []string
		for {
			loc := blindLeadAssign.FindStringSubmatchIndex(rest)
			if loc == nil {
				break
			}
			names = append(names, rest[loc[2]:loc[3]])
			rest = strings.TrimSpace(rest[loc[1]:])
		}
		// A prefix on a read-only program stays known: with output flags
		// refused it cannot write through the name. Any other prefixed
		// program (cp, tee, ...) leaves the name unknown.
		if rest == "" || len(names) > 0 && blindReadWords[filepath.Base(strings.Fields(rest)[0])] {
			for _, n := range names {
				assigned[n] = true
			}
		}
	}
	refs := 0
	for _, m := range blindVarRef.FindAllStringSubmatch(cmd, -1) {
		if !assigned[m[1]+m[2]] {
			return true
		}
		refs++
	}
	if refs == 0 && len(bodies) == 0 {
		return readerWritesOutput(outer)
	}
	for _, b := range bodies {
		if !readOnlyLine(b[1]) {
			return true
		}
	}
	return !readOnlyLine(outer)
}

// wordsHaveOutputFlag reports an output flag, which turns a reader into a
// writer (git diff --output=F, -o F, -oF, abbreviations such as --out).
func wordsHaveOutputFlag(words []string) bool {
	for _, w := range words {
		w = strings.Trim(w, "\"'")
		name, _, _ := strings.Cut(w, "=")
		// --oneline and the like are not output flags; --ou, --out ... are.
		if len(name) >= 4 && strings.HasPrefix("--output", name) || strings.HasPrefix(name, "--output") || strings.HasPrefix(w, "-o") {
			return true
		}
	}
	return false
}

// readerHasBadFlag reports a flag that makes a read-only program write or run
// another program: an output flag, git --ext-diff or --textconv (they run a
// configured program), and file -C (compiles and writes a magic database).
func readerHasBadFlag(prog string, words []string) bool {
	if wordsHaveOutputFlag(words) {
		return true
	}
	for _, w := range words {
		w = strings.Trim(w, "\"'")
		switch {
		case prog == "git" && (w == "--ext-diff" || w == "--textconv"):
			return true
		case prog == "file" && (strings.HasPrefix(w, "--compile") || strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") && strings.Contains(w, "C")):
			return true
		}
	}
	return false
}

// readerWritesOutput reports a read-only program in the line given an output
// flag, which the protected-path classifier does not judge.
func readerWritesOutput(line string) bool {
	for _, seg := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(";&|\n(", r) }) {
		words := strings.Fields(seg)
		for len(words) > 0 && blindAssign.MatchString(" "+words[0]) {
			words = words[1:]
		}
		if len(words) > 0 && blindReadWords[filepath.Base(words[0])] && readerHasBadFlag(filepath.Base(words[0]), words[1:]) {
			return true
		}
	}
	return false
}

// provablyReadOnlyNamed is the allowlist behind a Full-mode allow of a
// command that names a protected path: the WHOLE line (every segment, every
// substitution body) is made of programs on the read-only list with read-only
// git subcommands, no output flag, no redirect, no GIT_* assignment and no
// unprovable variable. The protected-path classifier reads literal operands
// only (find -fprint, xargs, perl, checkout-index, worktree add and
// --output-directory all slip it), so anything outside this list is a deny.
func provablyReadOnlyNamed(cmd string) bool {
	cmd = unwrapExecuteTitle(cmd)
	if classifierBlind(cmd) || !readOnlyLine(cmd) {
		return false
	}
	for _, seg := range strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(";&|\n(", r) }) {
		for _, w := range strings.Fields(seg) {
			if strings.HasPrefix(w, "GIT_") {
				return false
			}
		}
	}
	for _, b := range blindSubst.FindAllStringSubmatch(cmd, -1) {
		if !readOnlyLine(b[1]) {
			return false
		}
	}
	return true
}

// readOnlyLine reports a command line made only of read-only commands with
// no output redirect.
func readOnlyLine(line string) bool {
	line = blindStripOK.Replace(line)
	// Process substitution runs its body as a command, which no segment split
	// here sees: refuse it outright (<( and >( anywhere in the line).
	if strings.Contains(line, ">") || strings.Contains(line, "<(") {
		return false
	}
	for _, seg := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(";&|\n", r) }) {
		words := strings.Fields(seg)
		for len(words) > 0 && blindAssign.MatchString(" "+words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		prog := filepath.Base(words[0])
		if !blindReadWords[prog] {
			return false
		}
		if readerHasBadFlag(prog, words[1:]) {
			return false
		}
		if prog != "git" {
			continue
		}
		i := 1
		for i < len(words) && (words[i] == "--no-pager" || words[i] == "-C" && i+1 < len(words)) {
			if words[i] == "-C" {
				i++
			}
			i++
		}
		if i >= len(words) {
			return false
		}
		if sub := words[i]; sub == "config" {
			ok := false
			for _, w := range words[i+1:] {
				switch {
				case w == "--get" || w == "--get-all" || w == "--list" || w == "-l":
					ok = true
				case strings.HasPrefix(w, "--unset") || strings.HasPrefix(w, "--add") || strings.HasPrefix(w, "--replace") ||
					strings.HasPrefix(w, "--edit") || w == "-e" || strings.HasPrefix(w, "--remove") || strings.HasPrefix(w, "--rename") ||
					strings.HasPrefix(w, "--file") || w == "-f":
					return false
				}
			}
			if !ok {
				return false
			}
		} else if !blindGitRead[sub] {
			return false
		}
	}
	return true
}
