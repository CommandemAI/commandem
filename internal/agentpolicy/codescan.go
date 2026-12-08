package agentpolicy

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Shared lexical helpers for the floor classifier and the publishing matcher:
// heredoc splitting, command substitutions, string literals and the shell
// strings that interpreter code hands to an exec call. All best effort.

type heredocBody struct {
	text   string
	quoted bool   // <<'EOF': the shell expands nothing in the body
	before string // the command line up to the operator
	after  string // the rest of that line, after the delimiter
	tail   string // everything in the call after the body's closing line
}

// splitHeredocs removes heredoc operators and bodies from cmd and returns the
// bodies. Quotes are tracked, so a "<<" inside a quoted string is not an
// operator and cannot hide the lines after it.
func splitHeredocs(cmd string) (string, []heredocBody) {
	var out strings.Builder
	var docs []heredocBody
	type pend struct {
		delim         string
		quoted        bool
		dash          bool
		before, after string
	}
	var pending []pend
	inS, inD := false, false
	i := 0
	for i < len(cmd) {
		ch := cmd[i]
		switch {
		case inS:
			if ch == '\'' {
				inS = false
			}
		case inD:
			if ch == '\\' && i+1 < len(cmd) {
				out.WriteByte(ch)
				i++
				ch = cmd[i]
			} else if ch == '"' {
				inD = false
			}
		case ch == '\\' && i+1 < len(cmd):
			out.WriteByte(ch)
			i++
			ch = cmd[i]
		case ch == '\'':
			inS = true
		case ch == '"':
			inD = true
		case ch == '<' && strings.HasPrefix(cmd[i:], "<<<"):
			out.WriteString("<<<")
			i += 3
			continue
		case ch == '<' && strings.HasPrefix(cmd[i:], "<<"):
			j := i + 2
			dash := false
			if j < len(cmd) && cmd[j] == '-' {
				dash = true
				j++
			}
			for j < len(cmd) && (cmd[j] == ' ' || cmd[j] == '\t') {
				j++
			}
			quoted := false
			var d strings.Builder
			for j < len(cmd) {
				cj := cmd[j]
				if cj == '\'' || cj == '"' {
					quoted = true
					j++
					for j < len(cmd) && cmd[j] != cj {
						d.WriteByte(cmd[j])
						j++
					}
					j++
					continue
				}
				if cj == '\\' && j+1 < len(cmd) {
					quoted = true
					j++
					d.WriteByte(cmd[j])
					j++
					continue
				}
				if strings.IndexByte(" \t\n;&|()<>", cj) >= 0 {
					break
				}
				d.WriteByte(cj)
				j++
			}
			if j > len(cmd) {
				j = len(cmd) // an unterminated quote ran off the end
			}
			if d.Len() > 0 {
				ls := strings.LastIndexByte(cmd[:i], '\n') + 1
				le := strings.IndexByte(cmd[j:], '\n')
				if le < 0 {
					le = len(cmd) - j
				}
				pending = append(pending, pend{d.String(), quoted, dash, cmd[ls:i], cmd[j : j+le]})
				i = j
				continue
			}
		case ch == '\n' && len(pending) > 0:
			out.WriteByte('\n')
			i++
			for _, p := range pending {
				var body strings.Builder
				for i < len(cmd) {
					k := strings.IndexByte(cmd[i:], '\n')
					line := cmd[i:]
					next := len(cmd)
					if k >= 0 {
						line = cmd[i : i+k]
						next = i + k + 1
					}
					cmp := strings.TrimRight(line, " \r")
					if p.dash {
						cmp = strings.TrimLeft(cmp, "\t")
					}
					i = next
					if cmp == p.delim {
						break
					}
					body.WriteString(line)
					body.WriteByte('\n')
				}
				docs = append(docs, heredocBody{body.String(), p.quoted, p.before, p.after, cmd[min(i, len(cmd)):]})
			}
			pending = nil
			continue
		}
		out.WriteByte(ch)
		i++
	}
	return out.String(), docs
}

// cmdSubs returns the inner text of every $(...) and `...` span in s. A
// backslash-escaped $ or backtick is literal, as in an unquoted heredoc body.
func cmdSubs(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case s[i] == '$' && i+1 < len(s) && s[i+1] == '(':
			depth, j := 1, i+2
			for ; j < len(s) && depth > 0; j++ {
				switch s[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			if depth == 0 {
				out = append(out, s[i+2:j-1])
			}
			i = j - 1
		case s[i] == '`':
			j := i + 1
			for ; j < len(s) && s[j] != '`'; j++ {
				if s[j] == '\\' {
					j++
				}
			}
			if j < len(s) {
				out = append(out, s[i+1:j])
				i = j
			}
		}
	}
	return out
}

// shellSubs returns the command substitutions of a command line that the shell
// runs: $(...) and backtick spans outside single quotes, including inside
// double quotes. Heredoc bodies must be removed first (splitHeredocs).
func shellSubs(cmd string) []string {
	var out []string
	inS, inD := false, false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case inS:
			if c == '\'' {
				inS = false
			}
		case c == '\\':
			i++
		case c == '\'' && !inD:
			inS = true
		case c == '"':
			inD = !inD
		case c == '$' && i+1 < len(cmd) && cmd[i+1] == '(':
			depth, j := 1, i+2
			for ; j < len(cmd) && depth > 0; j++ {
				switch cmd[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			if depth == 0 {
				out = append(out, cmd[i+2:j-1])
			}
			i = j - 1
		case c == '`':
			j := i + 1
			for ; j < len(cmd) && cmd[j] != '`'; j++ {
				if cmd[j] == '\\' {
					j++
				}
			}
			if j < len(cmd) {
				out = append(out, cmd[i+1:j])
				i = j
			}
		}
	}
	return out
}

// unescapeHeredoc applies what the shell does to an unquoted heredoc body
// before the consumer sees it: \$, \` and \\ lose their backslash.
func unescapeHeredoc(body string) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) && strings.IndexByte("$`\\", body[i+1]) >= 0 {
			i++
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

// stringLiterals returns the quoted string literals of code, scanning left to
// right so a closing quote is never paired with the next opening one.
func stringLiterals(text string) []string {
	var out []string
	for i := 0; i < len(text); i++ {
		q := text[i]
		if q != '\'' && q != '"' {
			continue
		}
		var b strings.Builder
		j := i + 1
		for ; j < len(text) && text[j] != q; j++ {
			if text[j] == '\\' && j+1 < len(text) {
				j++
			}
			b.WriteByte(text[j])
		}
		if j >= len(text) {
			break
		}
		out = append(out, b.String())
		i = j
	}
	return out
}

var execCall = regexp.MustCompile(`(?i)(?:\b\w+\.)?\b(system|popen|run|call|Popen|check_output|check_call|exec\w*|spawn\w*|shell_exec|passthru|capture2e?|getline|do shell script)\b\s*\(?\s*`)

// blankLiterals returns text with every string literal's contents replaced by
// spaces (quotes kept), so an exec call can be found without matching words
// that are only mentioned inside a string.
func blankLiterals(text string) string {
	b := []byte(text)
	for i := 0; i < len(b); i++ {
		q := b[i]
		if q != '\'' && q != '"' {
			continue
		}
		j := i + 1
		for ; j < len(b) && b[j] != q; j++ {
			if b[j] == '\\' && j+1 < len(b) {
				b[j] = ' '
				j++
			}
			b[j] = ' '
		}
		i = j
	}
	return string(b)
}

// execShellStrings returns the shell command lines an interpreter program
// hands to an exec-style call: system("..."), subprocess.run(["a","b"]),
// execSync('...'), exec "...", do shell script "...", and backtick spans. A
// string that is merely mentioned (print("os.system(npm publish)")) is not
// returned. When an exec call's argument cannot be bound to a literal (a
// variable), every string literal in the program is returned instead: worse
// to miss than to over-read.
func execShellStrings(text string) []string {
	var out []string
	unbound := false
	blank := blankLiterals(text)
	for _, m := range execCall.FindAllStringSubmatchIndex(blank, -1) {
		kw := strings.ToLower(blank[m[2]:m[3]])
		if !strings.Contains(blank[m[0]:m[1]], "(") && kw != "exec" && kw != "system" && kw != "getline" && kw != "do shell script" {
			continue // run, call, Popen... count only as a call
		}
		rest := text[m[1]:]
		// an optional string prefix (f, r, b, u, rb ...) before the quote
		var parts []string
		for {
			rest = strings.TrimLeft(rest, " \t\n[],")
			k := 0
			for k < len(rest) && k < 2 && strings.IndexByte("frbuFRBU", rest[k]) >= 0 {
				k++
			}
			if k < len(rest) && (rest[k] == '\'' || rest[k] == '"') {
				rest = rest[k:]
			} else {
				break
			}
			lits := stringLiterals(rest)
			if len(lits) == 0 {
				break
			}
			parts = append(parts, lits[0])
			q := rest[0]
			j := 1
			for ; j < len(rest) && rest[j] != q; j++ {
				if rest[j] == '\\' && j+1 < len(rest) {
					j++
				}
			}
			rest = rest[min(j+1, len(rest)):]
		}
		if len(parts) > 0 {
			out = append(out, strings.Join(parts, " "))
		} else {
			unbound = true
		}
	}
	if unbound {
		out = append(out, stringLiterals(text)...)
	}
	out = append(out, backtickSpans(text)...)
	return out
}

func backtickSpans(s string) []string {
	var out []string
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(s[i+1:], '`')
		if j < 0 {
			return out
		}
		out = append(out, s[i+1:i+1+j])
		s = s[i+j+2:]
	}
}

// literalRun is the longest run of literal characters in a glob component,
// bracket expressions and wildcards excluded.
func literalRun(p string) int {
	best, cur := 0, 0
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '*', '?':
			cur = 0
		case '[':
			cur = 0
			if j := strings.IndexByte(p[i:], ']'); j > 0 {
				i += j
			}
		case '\\':
			i++
			cur++
		default:
			cur++
		}
		if cur > best {
			best = cur
		}
	}
	return best
}

// matchAllPattern reports a glob component with no literal run of two or more
// characters (*, ?*, [a-z]*, **, .*): it can name any child.
func matchAllPattern(p string) bool { return literalRun(p) < 2 }

var paramExp = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)([^}A-Za-z0-9_][^}]*)\}`)

// expandParams rewrites ${NAME<operator>...} to its worst-case text before the
// shell tokenizer sees it. A known NAME keeps its value (a % strip of /* gives
// the parent); an unknown NAME with a default gives the default; ${NAME:?}
// and the strip operators of an unknown NAME stay unknown.
func expandParams(cmd string, known map[string]string) string {
	if !strings.Contains(cmd, "${") {
		return cmd
	}
	return paramExp.ReplaceAllStringFunc(cmd, func(m string) string {
		sub := paramExp.FindStringSubmatch(m)
		name, op := sub[1], sub[2]
		v, ok := known[name]
		switch {
		case strings.HasPrefix(op, ":-"), strings.HasPrefix(op, ":="), strings.HasPrefix(op, ":+"):
			if ok {
				return v
			}
			return op[2:]
		case strings.HasPrefix(op, "-"), strings.HasPrefix(op, "="), strings.HasPrefix(op, "+"):
			if ok {
				return v
			}
			return op[1:]
		case strings.HasPrefix(op, "%"), strings.HasPrefix(op, "#"):
			if !ok {
				return unknownVar
			}
			if strings.HasSuffix(op, "/*") && strings.HasPrefix(op, "%") {
				return filepath.Dir(v)
			}
			return v
		default: // :? ? :offset
			if ok {
				return v
			}
			return unknownVar
		}
	})
}

var interpreterName = regexp.MustCompile(`^(python[0-9.]*|pypy[0-9.]*|node|nodejs|deno|bun|tsx|ts-node|perl|ruby|php|lua|osascript|uv)$`)

// isInterpreter reports a program that runs source code (python3.12, pypy3,
// tsx and uv run - included).
func isInterpreter(prog string) bool { return interpreterName.MatchString(prog) }

// programReader reports a program that runs what it reads: a shell, an
// interpreter, source, eval.
func programReader(prog string) bool {
	b := filepath.Base(prog)
	return shellNames[b] || isInterpreter(b) || b == "source" || b == "." || b == "eval"
}

// peelSegment returns the words of a segment with redirections removed and
// leading assignments and wrappers (sudo -u x, env A=1, nohup, exec, command,
// time, nice, timeout) skipped.
func peelSegment(seg []word) []word {
	var w []word
	for i := 0; i < len(seg); i++ {
		if seg[i].op {
			i++
			continue
		}
		w = append(w, seg[i])
	}
	for n := 0; n < 8 && len(w) > 0; n++ {
		if isAssign(w[0]) {
			w = w[1:]
			continue
		}
		prog := filepath.Base(w[0].text)
		vf, ok := wrapperValueFlags[prog]
		if !ok || prog == "xargs" {
			break
		}
		a := w[1:]
		for len(a) > 0 {
			t := a[0].text
			if isAssign(a[0]) {
				a = a[1:]
				continue
			}
			if strings.HasPrefix(t, "-") && t != "-" {
				if vf[t] && len(a) > 1 {
					a = a[2:]
				} else {
					a = a[1:]
				}
				continue
			}
			break
		}
		if prog == "timeout" && len(a) > 0 {
			a = a[1:]
		}
		w = a
	}
	return w
}

// stdinShell reports a segment that is a shell reading its program from stdin:
// sh, bash -s, bash -euo pipefail, sh /dev/stdin, sudo -n bash, env A=1 sh,
// with any redirections.
func stdinShell(seg []word) bool {
	w := peelSegment(seg)
	if len(w) == 0 || !shellNames[filepath.Base(w[0].text)] {
		return false
	}
	args := w[1:]
	sawS := false
	for i := 0; i < len(args); i++ {
		a := args[i].text
		switch {
		case (strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+")) && strings.HasSuffix(a, "o") && !shellCFlag.MatchString(a):
			i++ // -o NAME, -euo NAME
		case a == "/dev/stdin" || a == "-" || a == "--":
		case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
			if shellCFlag.MatchString(a) {
				return false
			}
			if !strings.HasPrefix(a, "--") && strings.Contains(a, "s") {
				sawS = true // bash -s foo: the operands are arguments to the stdin program
			}
		default:
			if !sawS {
				return false
			}
		}
	}
	return true
}

// echoText is the text an echo, printf or yes segment prints ("" for anything
// else), with the escapes echo -e and printf apply.
func echoText(seg []word) string {
	w := peelSegment(seg)
	if len(w) == 0 {
		return ""
	}
	prog := filepath.Base(w[0].text)
	if prog != "echo" && prog != "printf" && prog != "yes" {
		return ""
	}
	var parts []string
	escapes := prog == "printf"
	for _, a := range w[1:] {
		if strings.HasPrefix(a.text, "-") && len(parts) == 0 && prog != "printf" {
			if strings.Contains(a.text, "e") {
				escapes = true
			}
			continue
		}
		parts = append(parts, a.text)
	}
	t := strings.Join(parts, " ")
	if escapes {
		t = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(t)
	}
	return t
}

var pipeAfter = regexp.MustCompile(`^\s*(?:\d*>>?\s*\S+\s*)*\|[^|]`)

// docIsCode reports whether a heredoc body is read as a program. It is when
// its consumer is a shell or interpreter, when any later command in the whole
// call is a shell or interpreter reading stdin (the body reaches it through a
// pipe, tee, sed, cat, a redirect or a subshell), or when a later command runs
// the file the body is written to (sh /tmp/x.sh, ./x.sh, sh < x.sh). It is
// data when nothing of the kind touches the pipe or the file.
func docIsCode(d heredocBody, segs func(string) [][]word) bool {
	before := segs(d.before)
	if len(before) == 0 {
		return false
	}
	idx := len(before) - 1
	full := d.before + " " + d.after + "\n" + d.tail
	all := segs(full)
	if idx >= len(all) {
		return false
	}
	cs := all[idx]
	w := peelSegment(cs)
	if len(w) > 0 && programReader(w[0].text) {
		return true
	}
	targets := map[string]bool{}
	addRedirects := func(seg []word) {
		for i, x := range seg {
			if x.op && i+1 < len(seg) {
				targets[filepath.Base(seg[i+1].text)] = true
			}
		}
	}
	addTee := func(pw []word) {
		if len(pw) > 0 && filepath.Base(pw[0].text) == "tee" {
			for _, a := range pw[1:] {
				if !strings.HasPrefix(a.text, "-") {
					targets[filepath.Base(a.text)] = true
				}
			}
		}
	}
	addRedirects(cs)
	addTee(w)
	for _, seg := range all[idx+1:] {
		addRedirects(seg)
		addTee(peelSegment(seg))
	}
	for _, seg := range all[idx+1:] {
		pw := peelSegment(seg)
		if len(pw) == 0 {
			continue
		}
		if programReader(pw[0].text) {
			if readsStdin(pw) {
				return true
			}
			if sc, ok := scriptOperand(pw); ok && targets[filepath.Base(sc)] {
				return true
			}
		} else if targets[filepath.Base(pw[0].text)] && (strings.Contains(pw[0].text, "/") || strings.HasPrefix(pw[0].text, ".")) {
			return true // the file is run directly
		}
	}
	for t := range targets {
		if t != "" && t != "." && regexp.MustCompile(`\b(?:sh|bash|zsh|dash|ksh|source|python[0-9.]*|node|\.)\b[^;&|\n]*<\s*["']?[^\s"']*`+regexp.QuoteMeta(t)).MatchString(full) {
			return true
		}
	}
	return false
}

var stdinNames = map[string]bool{"/dev/stdin": true, "/dev/fd/0": true, "/proc/self/fd/0": true, "-": true}

// scriptOperand is the file a shell or interpreter runs: the first operand
// after its options (and their values) and a run subcommand. ok is false when
// the program runs inline code (-c, -e, -m) or reads stdin.
func scriptOperand(w []word) (string, bool) {
	prog := filepath.Base(w[0].text)
	valueFlags := map[string]bool{"-o": true, "+o": true, "-O": true, "+O": true, "--rcfile": true, "--init-file": true,
		"-W": true, "-X": true, "-Q": true, "-r": true, "--require": true, "--import": true, "--loader": true,
		"--with": true, "--with-requirements": true, "--python": true, "-p": true, "--project": true, "--env-file": true}
	sub := prog == "deno" || prog == "uv" || prog == "bun" || prog == "pipx"
	for i := 1; i < len(w); i++ {
		a := w[i].text
		switch {
		case a == "-c" || a == "-e" || a == "-E" || a == "-m" || a == "--eval" || a == "-r" && prog != "node" && false:
			return "", false
		case stdinNames[a]:
			return "", false
		case strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+"):
			if valueFlags[a] && i+1 < len(w) {
				i++
			}
		case sub && (a == "run" || a == "exec" || a == "eval"):
			sub = false
		default:
			return a, true
		}
	}
	return "", false
}

// readsStdin reports a shell or interpreter with no script operand and no
// inline code: it reads its program from stdin.
func readsStdin(w []word) bool {
	prog := filepath.Base(w[0].text)
	if shellNames[prog] {
		return stdinShell(w)
	}
	if !isInterpreter(prog) && prog != "source" && prog != "." {
		return false
	}
	for _, a := range w[1:] {
		if a.text == "-c" || a.text == "-e" || a.text == "-m" || a.text == "--eval" || a.text == "--version" {
			return false
		}
	}
	if _, ok := scriptOperand(w); ok {
		return false
	}
	return true
}

// procSubPrograms returns the text a shell reads through a process
// substitution: sh <(echo 'rm -rf ~'), sh < <(...), source <(...), . <(...).
// Each result is the substitution's command and the text an echo in it prints.
func procSubPrograms(cmd string, segs func(string) [][]word) []string {
	var out []string
	for i := 0; i+1 < len(cmd); i++ {
		if cmd[i] != '<' || cmd[i+1] != '(' {
			continue
		}
		head := strings.TrimRight(cmd[:i], " \t<")
		k := strings.LastIndexAny(head, ";&|(\n") + 1
		hs := segs(head[k:])
		if len(hs) == 0 {
			continue
		}
		w := peelSegment(hs[len(hs)-1])
		if len(w) == 0 || !programReader(w[0].text) {
			continue
		}
		depth, j := 1, i+2
		for ; j < len(cmd) && depth > 0; j++ {
			switch cmd[j] {
			case '(':
				depth++
			case ')':
				depth--
			}
		}
		if depth != 0 {
			continue
		}
		inner := cmd[i+2 : j-1]
		out = append(out, inner)
		for _, seg := range segs(inner) {
			if t := echoText(seg); t != "" {
				out = append(out, t)
			}
		}
		i = j - 1
	}
	return out
}

// awkProgram is the program text of an awk call, skipping -v X=Y, -F SEP and
// other options; "" when the program is read from a file (-f).
func awkProgram(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-f" || strings.HasPrefix(a, "-f"):
			return ""
		case a == "-v" || a == "-F" || a == "-e" && false:
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a
		}
	}
	return ""
}
