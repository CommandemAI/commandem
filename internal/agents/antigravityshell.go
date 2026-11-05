package agents

import (
	"path/filepath"
	"strings"
)

// This is a bounded recognizer, not a shell parser or an execution sandbox.
// Recognized commands are checked by name; dynamic/unsupported execution asks
// once, including Full access. It never evaluates expansions or executes code.
type antigravityShellAnalysis struct {
	Commands  [][]string
	Uncertain bool
}

func antigravityAnalyzeShell(command string) antigravityShellAnalysis {
	return antigravityAnalyzeShellDepth(command, 0)
}

func antigravityAnalyzeShellDepth(command string, depth int) (out antigravityShellAnalysis) {
	segments, uncertain := antigravityShellWords(command)
	out.Uncertain = uncertain
	for _, words := range segments {
		words, uncertain = antigravityUnwrapCommand(words)
		out.Uncertain = out.Uncertain || uncertain
		if len(words) == 0 {
			continue
		}
		words[0] = filepath.Base(words[0])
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
			inner := antigravityAnalyzeShellDepth(body, depth+1)
			out.Commands = append(out.Commands, inner.Commands...)
			out.Uncertain = out.Uncertain || inner.Uncertain
		case "eval", "source", ".", "xargs", "cd", "pushd", "popd", "if", "for", "while", "case", "function":
			out.Uncertain = true
			out.Commands = append(out.Commands, words)
		case "dash", "ksh", "fish", "csh", "tcsh", "python", "python3", "node", "ruby", "perl":
			// Unsupported shell dialects and embedded language code are not
			// classified by this bounded sh/bash recognizer; always ask once.
			out.Uncertain = true
			out.Commands = append(out.Commands, words)
		case "find":
			for _, word := range words[1:] {
				if word == "-exec" || word == "-execdir" {
					out.Uncertain = true
				}
			}
			out.Commands = append(out.Commands, words)
		default:
			out.Commands = append(out.Commands, words)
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
		case "command", "exec", "nohup":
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
func antigravityShellWords(s string) (segments [][]string, uncertain bool) {
	if len(s) == 0 || len(s) > 65536 {
		return nil, true
	}
	var word strings.Builder
	var words []string
	var quote byte
	started := false
	flush := func() {
		if started {
			words = append(words, word.String())
			word.Reset()
			started = false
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
			started = true
			continue
		}
		if quote == '"' {
			if c == quote {
				quote = 0
			} else {
				if c == '$' || c == '`' {
					uncertain = true
				}
				word.WriteByte(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			started = true
		case ' ', '\t', '\r':
			flush()
		case ';', '|', '&', '\n':
			if c == '&' && i > 0 && (s[i-1] == '>' || s[i-1] == '<') {
				uncertain = true
			}
			finish()
			if i+1 < len(s) && s[i+1] == c && (c == '|' || c == '&') {
				i++
			}
		case '>', '<':
			flush()
			op := string(c)
			if i+1 < len(s) && s[i+1] == c {
				i++
				op += string(c)
				if c == '<' {
					uncertain = true
				}
			}
			words = append(words, op)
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
	if quote != 0 {
		uncertain = true
	}
	finish()
	return segments, uncertain
}
