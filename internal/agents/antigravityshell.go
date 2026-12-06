package agents

import (
	"path/filepath"
	"strings"
)

// This is a bounded recognizer, not a shell parser or an execution sandbox.
// Recognized commands are checked by name; dynamic/unsupported execution asks
// once, including Full access. It never evaluates expansions or executes code.
type antigravityShellAnalysis struct {
	Commands     [][]string
	HomeCommands []string
	Uncertain    bool
	// Cwd is the literal path of a leading `cd <path> &&` prefix, relative
	// paths in the commands are resolved against it. Empty when absent.
	Cwd string
}

func antigravityAnalyzeShell(command string) antigravityShellAnalysis {
	return antigravityAnalyzeShellDepth(command, 0, false)
}

func antigravityAnalyzeShellDepth(command string, depth int, full bool) (out antigravityShellAnalysis) {
	// `cd <literal> && <cmd>` is <cmd> run in <path>: classify <cmd> exactly
	// as it would be standalone. The path is kept as the working directory
	// for the protected-control check, which resolves relative operands.
	if depth == 0 {
		if path, rest, ok := antigravityCDPrefix(command); ok {
			out = antigravityAnalyzeShellDepth(rest, 0, full)
			out.Cwd = path
			return out
		}
	}
	segments, uncertain := antigravityShellWords(command, full)
	out.Uncertain = uncertain
	for _, words := range segments {
		words, redirects, redirectUnknown := antigravitySeparateRedirects(words)
		out.Uncertain = out.Uncertain || redirectUnknown
		words, uncertain = antigravityUnwrapCommand(words)
		out.Uncertain = out.Uncertain || uncertain
		if len(words) == 0 {
			out.Uncertain = true
			out.Commands = append(out.Commands, redirects)
			continue
		}
		homePath := antigravityHomeCommand(words[0])
		if !homePath && !antigravityPlainCommand(words[0]) {
			out.Uncertain = true
		}
		words[0] = filepath.Base(words[0])
		if homePath {
			out.HomeCommands = append(out.HomeCommands, strings.Join(words, " "))
		}
		switch words[0] {
		case "sh", "bash", "zsh":
			if depth >= 1 {
				out.Uncertain = true
				continue
			}
			body := ""
			if len(words) >= 3 && (words[1] == "-c" || words[1] == "-lc" || words[1] == "-ec") {
				body = words[2]
			}
			if len(words) >= 4 && words[1] == "-l" && words[2] == "-c" {
				body = words[3]
			}
			if body == "" {
				out.Uncertain = true
				continue
			}
			inner := antigravityAnalyzeShellDepth(body, depth+1, full)
			if len(inner.Commands) > 0 {
				inner.Commands[0] = append(inner.Commands[0], redirects...)
			} else if len(redirects) > 0 {
				inner.Commands = append(inner.Commands, append(words, redirects...))
			}
			out.Commands = append(out.Commands, inner.Commands...)
			out.HomeCommands = append(out.HomeCommands, inner.HomeCommands...)
			out.Uncertain = out.Uncertain || inner.Uncertain
		case "eval", "source", ".", "xargs", "pushd", "popd", "if", "for", "while", "case", "function":
			out.Uncertain = true
			out.Commands = append(out.Commands, append(words, redirects...))
		case "python", "python3":
			// Full treats explicit inline code and script operands as ordinary
			// Python invocations. Shell expansion and policy checks still apply.
			inline := len(words) >= 3 && words[1] == "-c"
			script := len(words) >= 2 && !strings.HasPrefix(words[1], "-")
			out.Uncertain = out.Uncertain || !full || !(inline || script)
			out.Commands = append(out.Commands, append(words, redirects...))
		case "dash", "ksh", "fish", "csh", "tcsh", "node", "ruby", "perl":
			// Unsupported shell dialects and embedded language code are not
			// classified by this bounded sh/bash recognizer; always ask once.
			out.Uncertain = true
			out.Commands = append(out.Commands, append(words, redirects...))
		case "find":
			for _, word := range words[1:] {
				if word == "-exec" || word == "-execdir" {
					out.Uncertain = true
				}
			}
			out.Commands = append(out.Commands, append(words, redirects...))
		default:
			out.Commands = append(out.Commands, append(words, redirects...))
		}
	}
	// A changed cwd can change the meaning of writer operands. Classify
	// bounded reader shapes without guessing write targets. Inspect the
	// original segments so wrappers cannot masquerade as direct reads.
	for _, words := range out.Commands {
		if len(words) > 0 && words[0] == "cd" {
			for _, other := range segments {
				if !antigravityReadShape(other) {
					out.Uncertain = true
				}
			}
		}
	}
	return out
}

func antigravityAssignment(word string) bool {
	key, _, ok := strings.Cut(word, "=")
	if !ok || key == "" {
		return false
	}
	for i, c := range key {
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func antigravityUnwrapCommand(words []string) ([]string, bool) {
	for n := 0; n < 8 && len(words) > 0; n++ {
		if antigravityAssignment(words[0]) {
			words = words[1:]
			continue
		}
		switch filepath.Base(words[0]) {
		case "env":
			words = words[1:]
			for len(words) > 0 {
				if words[0] == "--" {
					words = words[1:]
					break
				}
				if words[0] == "-i" || words[0] == "--ignore-environment" || antigravityAssignment(words[0]) || strings.HasPrefix(words[0], "--unset=") {
					words = words[1:]
					continue
				}
				if words[0] == "-u" && len(words) > 1 {
					words = words[2:]
					continue
				}
				break
			}
		case "command":
			if len(words) == 3 && (words[1] == "-v" || words[1] == "-V") && antigravityPlainCommand(words[2]) {
				return words, false // lookup, not execution of the named command
			}
			words = words[1:]
			if len(words) > 0 && (words[0] == "--" || words[0] == "-p") {
				words = words[1:]
			}
		case "exec", "nohup":
			words = words[1:]
			if len(words) > 0 && (words[0] == "--" || words[0] == "-p") {
				words = words[1:]
			}
		case "nice":
			words = words[1:]
			if len(words) > 1 && (words[0] == "-n" || words[0] == "--adjustment") {
				words = words[2:]
			} else if len(words) > 0 && strings.HasPrefix(words[0], "-") {
				return words, true
			}
		case "sudo", "doas":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				if words[0] == "--" {
					words = words[1:]
					break
				}
				if (words[0] == "-u" || words[0] == "-g") && len(words) > 1 {
					words = words[2:]
					continue
				}
				if words[0] == "-n" || words[0] == "-E" {
					words = words[1:]
					continue
				}
				return words, true
			}
		default:
			if strings.HasPrefix(words[0], "-") || words[0] == "" || words[0] == ">" || words[0] == "<" {
				return words, true
			}
			return words, false
		}
	}
	return words, len(words) > 0
}

// Tokenize only quoting, escapes, simple separators and redirections. Keep
// redirection tokens for the protected-control check. Unsupported grammar is
// marked uncertain rather than guessed safe. Separators inside quotes remain
// literal arguments, so printf '%s' 'ssh host' is a healthy opposed control.
func antigravityShellWords(s string, full bool) (segments [][]string, uncertain bool) {
	if len(s) == 0 || len(s) > 65536 {
		return nil, true
	}
	var word strings.Builder
	var words []string
	var quote byte
	var documents []literalHeredoc
	unsupportedDocument := false
	started, quoted := false, false
	flush := func() {
		if started {
			words = append(words, word.String())
			word.Reset()
			started, quoted = false, false
		}
	}
	finish := func() {
		flush()
		if len(words) > 0 {
			segments = append(segments, words)
			words = nil
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote == '\'' {
			if c == quote {
				quote = 0
			} else {
				word.WriteByte(c)
			}
			continue
		}
		if c == '\\' {
			if i+1 >= len(s) {
				uncertain = true
				break
			}
			i++
			// POSIX line continuation joins a split executable or path.
			if s[i] == '\n' {
				continue
			}
			word.WriteByte(s[i])
			started, quoted = true, true
			continue
		}
		if quote == '"' {
			if c == quote {
				quote = 0
			} else {
				// A quoted reference to the existing search path in an
				// export assignment is data. The shell does not execute
				// the expanded value or split it into command segments.
				pathReference := full && c == '$' && len(words) == 1 && words[0] == "export" &&
					strings.HasPrefix(word.String(), "PATH=") && antigravityPathReference(s[i:])
				if (c == '$' || c == '`') && !pathReference && !(len(words) == 0 && word.Len() == 0 && strings.HasPrefix(s[i:], "$HOME/")) {
					uncertain = true
				}
				word.WriteByte(c)
			}
			continue
		}
		if c == '>' || c == '<' || c == '&' && i+1 < len(s) && s[i+1] == '>' {
			if started && !quoted && antigravityDecimal(word.String()) {
				word.Reset()
				started = false
			} else {
				flush()
			}
			op := string(c)
			if c == '&' {
				i++
				op += ">"
				if i+1 < len(s) && s[i+1] == '>' {
					i++
					op += ">"
				}
			} else if i+1 < len(s) {
				next := s[i+1]
				if next == c || next == '&' || c == '>' && next == '|' || c == '<' && next == '>' {
					i++
					op += string(next)
					if op == "<<" {
						tail := s[i+1:]
						if doc, ok := readLiteralHeredoc(tail); ok {
							documents = append(documents, doc)
							if doc.stripTabs {
								i++
							}
						} else {
							unsupportedDocument = true
							uncertain = true
						}
					}
				}
			}
			words = append(words, op)
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			started, quoted = true, true
		case ' ', '\t', '\r':
			flush()
		case ';', '|', '&', '\n':
			if c == '&' && i > 0 && (s[i-1] == '>' || s[i-1] == '<') {
				uncertain = true
			}
			finish()
			if c == '\n' {
				if len(documents) > 0 && !unsupportedDocument {
					if end, subs := literalHeredocEnd(s, i+1, documents); end >= 0 && len(subs) == 0 {
						i = end - 1
					} else {
						uncertain = true
					}
				}
				documents = documents[:0]
				unsupportedDocument = false
			}
			if i+1 < len(s) && s[i+1] == c && (c == '|' || c == '&') {
				i++
			}
		case '$', '`', '(', ')', '{', '}':
			uncertain = true
			word.WriteByte(c)
			started = true
		case '#':
			if !started {
				for i+1 < len(s) && s[i+1] != '\n' {
					i++
				}
			} else {
				word.WriteByte(c)
			}
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if quote != 0 || len(documents) != 0 {
		uncertain = true
	}
	finish()
	return segments, uncertain
}

func antigravityPathReference(tail string) bool {
	if strings.HasPrefix(tail, "${PATH}") {
		return true
	}
	rest, ok := strings.CutPrefix(tail, "$PATH")
	return ok && (strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, `"`))
}

// These checks recognize a bounded lexical shape, not the behavior of an
// executable, script, alias or function that happens to have this name.
// antigravityHomeCommand recognizes tilde paths and quoted HOME paths.
// Unquoted variable expansion still receives the tokenizer's uncertainty flag.
func antigravityHomeCommand(word string) bool {
	for _, prefix := range []string{"~/", "$HOME/"} {
		if tail, ok := strings.CutPrefix(word, prefix); ok {
			return antigravityPlainCommand(tail)
		}
	}
	return false
}

func antigravityPlainCommand(word string) bool {
	if word == "" {
		return false
	}
	for _, c := range word {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_./+-", c)) {
			return false
		}
	}
	base := filepath.Base(word)
	return base != "." && base != ".." && base != "/" && len(base) > 0 && (base[0] == '_' || base[0] >= 'a' && base[0] <= 'z' || base[0] >= 'A' && base[0] <= 'Z')
}
func antigravityDecimal(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func antigravityRedirect(op string) bool {
	switch op {
	case ">", ">>", ">|", "&>", "&>>", "<", "<>", ">&", "<&", "<<":
		return true
	}
	return false
}
func antigravityOutputRedirect(op string) bool {
	switch op {
	case ">", ">>", ">|", "&>", "&>>", "<>", ">&":
		return true
	}
	return false
}
func antigravitySeparateRedirects(words []string) (command, redirects []string, uncertain bool) {
	for i := 0; i < len(words); i++ {
		if !antigravityRedirect(words[i]) {
			command = append(command, words[i])
			continue
		}
		if i+1 >= len(words) || antigravityRedirect(words[i+1]) {
			uncertain = true
			redirects = append(redirects, words[i])
			continue
		}
		redirects = append(redirects, words[i], words[i+1])
		i++
	}
	return
}
func antigravityGitStatus(words []string) bool {
	if len(words) == 0 || words[0] != "git" {
		return false
	}
	i := 1
	for i+1 < len(words) && words[i] == "-C" {
		i += 2
	}
	if i >= len(words) || words[i] != "status" {
		return false
	}
	for _, word := range words[i+1:] {
		if antigravityRedirect(word) {
			return false
		}
	}
	return true
}
func antigravityReadShape(words []string) bool {
	for len(words) > 0 && antigravityAssignment(words[0]) {
		key, _, _ := strings.Cut(words[0], "=")
		// Execution and Git overrides need their own classification rather
		// than inheriting the read-only shape of the command name.
		if key == "PATH" || strings.HasPrefix(key, "GIT_") ||
			strings.HasPrefix(key, "LD_") || strings.HasPrefix(key, "DYLD_") {
			return false
		}
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	for _, word := range words[1:] {
		if antigravityRedirect(word) {
			return false
		}
	}
	switch words[0] {
	case "cd":
		return len(words) == 2 && words[1] != "" && !strings.HasPrefix(words[1], "-")
	case "grep", "ls":
		return true
	case "git":
		if antigravityGitStatus(words) {
			return true
		}
		if len(words) < 2 || words[1] != "log" {
			return false
		}
		for _, word := range words[2:] {
			if word == "--output" || strings.HasPrefix(word, "--output=") ||
				word == "--ext-diff" || word == "--textconv" {
				return false
			}
		}
		return true
	case "command":
		return len(words) == 3 && (words[1] == "-v" || words[1] == "-V") && antigravityPlainCommand(words[2])
	default:
		return false
	}
}
