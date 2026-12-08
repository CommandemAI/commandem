package agentpolicy

import (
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

// cmdSubs returns the inner text of every $(...) and `...` span in s.
func cmdSubs(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		switch {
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
				inner := s[i+2 : j-1]
				out = append(out, inner)
				out = append(out, cmdSubs(inner)...)
			}
			i = j - 1
		case s[i] == '`':
			j := strings.IndexByte(s[i+1:], '`')
			if j >= 0 {
				out = append(out, s[i+1:i+1+j])
				i += j + 1
			}
		}
	}
	return out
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

var execCall = regexp.MustCompile(`(?i)\b(os\.system|os\.popen|system|popen|subprocess\.\w+|Popen|check_output|check_call|exec\w*|spawn\w*|shell_exec|passthru|capture2e?|backtick)\s*\(\s*`)

// execShellStrings returns the shell command lines an interpreter program
// hands to an exec-style call: system("..."), subprocess.run(["a","b"]),
// execSync('...'), and backtick spans. A string that is merely mentioned
// (print("os.system(npm publish)")) is not returned.
func execShellStrings(text string) []string {
	var out []string
	for _, loc := range execCall.FindAllStringIndex(text, -1) {
		rest := text[loc[1]:]
		list := strings.HasPrefix(rest, "[")
		rest = strings.TrimLeft(rest, "[ \t\n")
		var parts []string
		for {
			if len(rest) == 0 || (rest[0] != '\'' && rest[0] != '"') {
				break
			}
			lits := stringLiterals(rest)
			if len(lits) == 0 {
				break
			}
			parts = append(parts, lits[0])
			// advance past this literal
			q := rest[0]
			j := 1
			for ; j < len(rest) && rest[j] != q; j++ {
				if rest[j] == '\\' && j+1 < len(rest) {
					j++
				}
			}
			rest = strings.TrimLeft(rest[min(j+1, len(rest)):], " \t\n")
			if list && strings.HasPrefix(rest, ",") {
				rest = strings.TrimLeft(rest[1:], " \t\n")
				continue
			}
			break
		}
		if len(parts) > 0 {
			out = append(out, strings.Join(parts, " "))
		}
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
