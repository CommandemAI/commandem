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
	quoted bool // <<'EOF': the shell expands nothing in the body
}

// splitHeredocs removes heredoc operators and bodies from cmd and returns the
// bodies. Quotes are tracked, so a "<<" inside a quoted string is not an
// operator and cannot hide the lines after it.
func splitHeredocs(cmd string) (string, []heredocBody) {
	var out strings.Builder
	var docs []heredocBody
	type pend struct {
		delim  string
		quoted bool
		dash   bool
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
			if d.Len() > 0 {
				pending = append(pending, pend{d.String(), quoted, dash})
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
				docs = append(docs, heredocBody{body.String(), p.quoted})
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

var execCall = regexp.MustCompile(`(?i)(?:\b\w+\.)?\b(system|popen|run|call|Popen|check_output|check_call|exec\w*|spawn\w*|shell_exec|passthru|capture2e?|do shell script)\b\s*\(?\s*`)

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
		if !strings.Contains(blank[m[0]:m[1]], "(") && kw != "exec" && kw != "system" && kw != "do shell script" {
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
