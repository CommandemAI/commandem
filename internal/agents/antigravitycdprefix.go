package agents

import "strings"

// antigravityCDPrefix recognizes exactly `cd <literal-path> && <rest>`: a
// leading plain cd, one literal path (bare or quoted, no expansion, glob,
// tilde, option or variable), exactly one `&&`, and a rest that is a single
// simple command (no ; | & newline, subshell or second &&). Anything else is
// not a prefix and keeps the old, stricter handling.
func antigravityCDPrefix(command string) (path, rest string, ok bool) {
	s := strings.TrimLeft(command, " \t")
	s, found := strings.CutPrefix(s, "cd")
	if !found || s == "" || (s[0] != ' ' && s[0] != '\t') {
		return "", "", false
	}
	s = strings.TrimLeft(s, " \t")
	var end int
	switch {
	case s == "":
		return "", "", false
	case s[0] == '\'':
		i := strings.IndexByte(s[1:], '\'')
		if i < 0 {
			return "", "", false
		}
		path, end = s[1:1+i], i+2
	case s[0] == '"':
		i := strings.IndexByte(s[1:], '"')
		if i < 0 {
			return "", "", false
		}
		path, end = s[1:1+i], i+2
		if strings.ContainsAny(path, "$`\\") {
			return "", "", false
		}
	default:
		for end < len(s) && s[end] != ' ' && s[end] != '\t' {
			end++
		}
		path = s[:end]
		if strings.ContainsAny(path, "$`\\'\"(){}<>|&;*?[]!#~\n\r") {
			return "", "", false
		}
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." {
			// A symlink in the path can redirect what ".." means (the shell
			// resolves it logically, our stat resolves it physically).
			return "", "", false
		}
	}
	if path == "" || strings.HasPrefix(path, "-") || strings.ContainsAny(path, "\n\r\x00") {
		return "", "", false
	}
	s = strings.TrimLeft(s[end:], " \t")
	s, found = strings.CutPrefix(s, "&&")
	if !found {
		return "", "", false
	}
	rest = strings.TrimSpace(s)
	if rest == "" || !antigravitySingleSimpleCommand(rest) || antigravityUnquotedGlob(rest) {
		return "", "", false
	}
	return path, rest, true
}

// antigravitySingleSimpleCommand reports that no unquoted control operator,
// subshell or newline appears in s.
func antigravitySingleSimpleCommand(s string) bool {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\\':
			i++
		case '\'', '"':
			quote = c
		case ';', '&', '|', '\n', '\r', '(', ')', '`':
			return false
		}
	}
	return quote == 0
}

// antigravityUnquotedGlob reports an unquoted * ? or [ in s. The protected-path
// walk judges literal operands only, so a glob after the cd (cd .agents && rm
// -rf ./*) must keep the command unclassifiable.
func antigravityUnquotedGlob(s string) bool {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\\':
			i++
		case '\'', '"':
			quote = c
		case '*', '?', '[':
			return true
		}
	}
	return false
}
