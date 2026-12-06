package agents

import (
	"path/filepath"
	"strconv"
	"strings"
)

// codexDenyCandidates returns every command string an explicit deny rule
// must be tested against for one command.
//
// Originally codex-only (name kept for history). Why (2026-10-13 live check
// of a228553d): codex reports a shell command as its executor runs it,
// `/bin/zsh -lc 'touch denied-marker x'`, and the deny check tested only
// that literal string, so a global deny rule for "touch denied-marker"
// never matched and the command ran. The gap held for every tier on the
// watched transport; it surfaced once Full routed every command through the
// handler.
//
// Generalized the same day (guardrail-parity follow-on): the logic here
// never depended on anything codex-specific -- it operates on a plain
// command string after one shell-unwrap -- so sharedDenied (shared across
// claude-hook/codex/gemini-acp/local) now calls it for every command-kind
// action, closing the identical compound/shell-wrapper gap on the other
// three adapters. See sharedDenied's doc comment and
// docs/guardrail-parity.md for the measured effect.
//
// It returns the raw command, the body of one shell wrapper
// (`[/path/]zsh|bash|sh` with -c, -lc or -l -c and a single- or
// double-quoted or bare body), and each segment of that body split on
// &&, ||, ;, |, &, grouping braces/parentheses, substitutions and newlines.
// Quoted and escaped data stays opaque; executable substitutions in double
// quotes are still inspected. This is best-effort lexical recognition, not a
// shell parser or a substitute for the native sandbox.
func codexDenyCandidates(cmd string) []string {
	// Keep coarse segments first, including exact quoted arguments named by an
	// existing policy. The fine pass appends executable grouping/substitution
	// bodies without treating quoted regex or display text as shell operators.
	out := codexDenyCandidatesWithSeparators(cmd, false)
	seen := make(map[string]bool, len(out))
	for _, candidate := range out {
		seen[candidate] = true
	}
	for _, candidate := range codexDenyCandidatesWithSeparators(cmd, true) {
		if !seen[candidate] {
			seen[candidate] = true
			out = append(out, candidate)
		}
	}
	return out
}

// Both passes use the same bounded prefix/single-shell candidate walker.
func codexDenyCandidatesWithSeparators(cmd string, fine bool) []string {
	cmd = strings.TrimSpace(cmd)
	out := []string{cmd}
	body, ok := unwrapShellCommand(cmd)
	if !ok {
		body = cmd
	} else {
		out = append(out, body)
	}
	for _, seg := range splitCommandCandidates(body, fine) {
		if seg = strings.TrimSpace(seg); seg != "" && seg != body {
			out = append(out, seg)
		}
	}
	// Keep the original raw/body/segment prefix and its order. Literal exec
	// prefixes add candidates, but must not turn command -v into execution or
	// introduce recursive shell parsing. Each path gets eight prefix steps
	// and at most the existing single shell unwrap.
	type candidate struct {
		command   string
		steps     int
		shellUsed bool
	}
	type visit struct {
		command   string
		shellUsed bool
	}
	queue := make([]candidate, 0, len(out))
	seen := make(map[string]bool, len(out))
	for _, command := range out {
		seen[command] = true
		queue = append(queue, candidate{command: command, shellUsed: ok})
	}
	visited := map[visit]int{}
	add := func(command string, steps int, shellUsed bool) {
		if !seen[command] {
			seen[command] = true
			out = append(out, command)
		}
		queue = append(queue, candidate{command, steps, shellUsed})
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := visit{current.command, current.shellUsed}
		if previous, found := visited[key]; found && previous <= current.steps {
			continue
		}
		visited[key] = current.steps
		if current.steps >= 8 {
			continue
		}
		tail, stripped := literalExecPrefixTail(current.command)
		if !stripped {
			continue
		}
		steps := current.steps + 1
		add(tail, steps, current.shellUsed)
		body, shellUsed := tail, current.shellUsed
		if !shellUsed {
			if unwrapped, wrapped := unwrapShellCommand(tail); wrapped {
				body, shellUsed = unwrapped, true
				add(body, steps, shellUsed)
			}
		}
		for _, segment := range splitCommandCandidates(body, fine) {
			if segment = strings.TrimSpace(segment); segment != "" && segment != body {
				add(segment, steps, shellUsed)
			}
		}
	}
	return out
}

// splitCommandCandidates recognizes literal shell separators outside quotes.
// The stack restores an enclosing double quote after an executable substitution;
// it never evaluates words, expands variables, or starts a shell.
func splitCommandCandidates(command string, fine bool) []string {
	type context struct{ quote, close byte }
	var stack []context
	var quote, close byte
	var documents []literalHeredoc
	var extra []string
	unsupportedHeader, opaqueSyntax, comment := false, false, false
	marked := []byte(command)
	for i := 0; i < len(command); i++ {
		c := command[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			i++ // Escaped operators and quote marks are data.
			continue
		}
		if quote == 0 && close != 0 && c == close {
			marked[i] = 0
			previous := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			quote, close = previous.quote, previous.close
			continue
		}
		if fine && (c == '`' || c == '$' && i+1 < len(command) && command[i+1] == '(') {
			stack = append(stack, context{quote, close})
			quote, close = 0, '`'
			marked[i] = 0
			if c == '$' {
				i++
				marked[i], close = 0, ')'
			}
			continue
		}
		if quote == '"' {
			if c == '"' {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			continue
		}
		if c == '#' && (i == 0 || strings.ContainsRune(" \t\n;|&()<>", rune(command[i-1]))) {
			comment = true
		}
		if !comment && (strings.HasPrefix(command[i:], "((") || strings.HasPrefix(command[i:], "[[") ||
			!fine && strings.HasPrefix(command[i:], "$((")) {
			opaqueSyntax = true
		}
		if !comment && strings.HasPrefix(command[i:], "<<") {
			if strings.HasPrefix(command[i:], "<<<") {
				i += 2 // Here-string, not a document.
				continue
			}
			doc, ok := readLiteralHeredoc(command[i+2:])
			if !ok || close == '`' {
				unsupportedHeader = true
			} else {
				documents = append(documents, doc)
			}
			i++
			continue
		}
		if c == '\n' {
			if !unsupportedHeader && !opaqueSyntax && len(documents) != 0 {
				if end, subs := literalHeredocEnd(command, i+1, documents); end >= 0 {
					// The raw candidate keeps its full action for exact policy
					// matches. Suppress only the generated body candidates.
					// Body text is data; an expansion in an unquoted body is
					// not, so its executable substitutions stay candidates.
					clear(marked[i:end])
					i = end - 1
					extra = append(extra, subs...)
				}
			}
			documents = documents[:0]
			unsupportedHeader, comment = false, false
			marked[i] = 0
			continue
		}
		if fine && c == '(' {
			stack = append(stack, context{quote, close})
			close, marked[i] = ')', 0
			continue
		}
		if c == '&' && !fine && (i+1 == len(command) || command[i+1] != '&') {
			continue
		}
		if c == '&' || c == '|' || c == ';' || fine && (c == ')' || c == '{' || c == '}') {
			marked[i] = 0
			if (c == '&' || c == '|') && i+1 < len(command) && command[i+1] == c {
				i++
				marked[i] = 0
			}
		}
	}
	out := strings.Split(string(marked), "\x00")
	for _, sub := range extra {
		out = append(out, splitCommandCandidates(sub, true)...)
	}
	return out
}

type literalHeredoc struct {
	delimiter string
	quoted    bool
	stripTabs bool
}

// readLiteralHeredoc supports simple words with optional whole-word quotes.
// Leave unfamiliar shell word syntax to the existing candidate scanner.
func readLiteralHeredoc(tail string) (literalHeredoc, bool) {
	doc := literalHeredoc{stripTabs: strings.HasPrefix(tail, "-")}
	if doc.stripTabs {
		tail = tail[1:]
	}
	tail = strings.TrimLeft(tail, " \t")
	if tail == "" {
		return doc, false
	}
	var quote byte
	if tail[0] == '\'' || tail[0] == '"' {
		quote, tail = tail[0], tail[1:]
		doc.quoted = true
	}
	n := 0
	for n < len(tail) {
		c := tail[n]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			break
		}
		n++
	}
	if n == 0 || doc.quoted && (n == len(tail) || tail[n] != quote) {
		return doc, false
	}
	doc.delimiter = tail[:n]
	if doc.quoted {
		n++
	}
	return doc, n == len(tail) || strings.ContainsRune(" \t\n;|&()<>", rune(tail[n]))
}

// literalHeredocEnd returns the end of a complete group of bodies, plus the
// bodies of any command substitutions an unquoted document can execute. A
// quoted document is pure data. An unquoted one expands, so only its $(...)
// and backtick bodies are returned for inspection; the surrounding text is
// data. A backslash continuation can hide the delimiter, so it falls back to
// the existing scanner (end -1).
func literalHeredocEnd(command string, start int, docs []literalHeredoc) (int, []string) {
	var subs []string
	for _, doc := range docs {
		for {
			line, _, hasNewline := strings.Cut(command[start:], "\n")
			start += len(line)
			if hasNewline {
				start++
			}
			if doc.stripTabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == doc.delimiter {
				break
			}
			if !hasNewline || !doc.quoted && strings.HasSuffix(line, "\\") {
				return -1, nil
			}
			if !doc.quoted && strings.ContainsAny(line, "$`") {
				subs = append(subs, heredocSubstitutions(line)...)
			}
		}
	}
	return start, subs
}

// heredocSubstitutions extracts the bodies of $(...) and `...` in one line of
// an unquoted heredoc. A substitution that spans lines is not tracked here:
// its first line is returned and the rest stays data, an accepted gap that
// the native sandbox covers (the floor is best-effort lexical recognition).
func heredocSubstitutions(line string) []string {
	var out []string
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\':
			i++
		case line[i] == '`':
			if j := strings.IndexByte(line[i+1:], '`'); j >= 0 {
				out = append(out, line[i+1:i+1+j])
				i += j + 1
			} else {
				return append(out, line[i+1:])
			}
		case line[i] == '$' && i+1 < len(line) && line[i+1] == '(':
			depth, j := 1, i+2
			for ; j < len(line) && depth > 0; j++ {
				switch line[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			if depth == 0 {
				out = append(out, line[i+2:j-1])
			} else {
				out = append(out, line[i+2:])
			}
			i = j - 1
		}
	}
	return out
}

// literalExecPrefixTail removes one supported literal execution prefix. It
// never evaluates a shell word. Unknown options, query forms and quoted or
// expanded env assignments stay opaque; the sandbox remains the boundary.
func literalExecPrefixTail(command string) (string, bool) {
	command = strings.TrimSpace(command)
	fields := strings.Fields(command)
	if len(fields) < 2 {
		return "", false
	}
	skip := 1
	if simpleAssignmentWord(fields[0]) {
		rest := strings.TrimSpace(command[len(fields[0]):])
		return rest, rest != ""
	}
	switch filepath.Base(fields[0]) {
	case "sudo", "doas":
		// Value-less flags are skipped; -u/-g/-C/-D/-h/-p/-r/-t/-T take one
		// value. An unknown flag leaves the command opaque.
		for skip < len(fields) && strings.HasPrefix(fields[skip], "-") && fields[skip] != "--" {
			switch fields[skip] {
			case "-n", "-E", "-H", "-S", "-b", "-k", "-A", "-B", "-P", "-K":
				skip++
			case "-u", "-g", "-C", "-D", "-h", "-p", "-r", "-t", "-T":
				skip += 2
			default:
				return "", false
			}
		}
		if skip < len(fields) && fields[skip] == "--" {
			skip++
		}
		if skip >= len(fields) {
			return "", false
		}
	case "xargs":
		// The target program is the first word that is not an option or an
		// option value. Value-taking options consume the next word.
		for skip < len(fields) && strings.HasPrefix(fields[skip], "-") && fields[skip] != "--" {
			switch fields[skip] {
			case "-n", "-I", "-P", "-L", "-s", "-d", "-E", "-a":
				skip += 2
			default:
				skip++
			}
		}
		if skip < len(fields) && fields[skip] == "--" {
			skip++
		}
		if skip >= len(fields) {
			return "", false
		}
	case "command":
		if fields[skip] == "-p" {
			skip++
		}
		if skip < len(fields) && fields[skip] == "--" {
			skip++
		}
	case "exec", "nohup", "time":
		if strings.HasPrefix(fields[1], "-") {
			return "", false
		}
	case "builtin":
		// builtin ssh cannot execute an external program. builtin command
		// can, so leave command itself to the next bounded prefix step.
		if fields[1] != "command" && fields[1] != "exec" {
			return "", false
		}
	case "nice":
		if fields[1] == "-n" {
			if len(fields) < 4 {
				return "", false
			}
			if _, err := strconv.Atoi(fields[2]); err != nil {
				return "", false
			}
			skip = 3
		}
	case "env":
		validName := func(name string) bool {
			if name == "" {
				return false
			}
			for i := range name {
				c := name[i]
				if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 0 && c >= '0' && c <= '9') {
					return false
				}
			}
			return true
		}
		assignments := false
	envArguments:
		for skip < len(fields) {
			word := fields[skip]
			switch {
			case !assignments && word == "-i":
				skip++
			case !assignments && word == "-C":
				// env -C DIR runs the program in DIR; the value is a path.
				if skip+1 >= len(fields) || strings.Contains(fields[skip+1], "=") {
					return "", false
				}
				skip += 2
			case !assignments && strings.HasPrefix(word, "--chdir="):
				skip++
			case !assignments && word == "-u":
				if skip+1 >= len(fields) || !validName(fields[skip+1]) {
					return "", false
				}
				skip += 2
			case strings.Contains(word, "="):
				name, value, _ := strings.Cut(word, "=")
				if !validName(name) || strings.ContainsAny(value, "'\"\\$`|&;<>*?[]{}()") {
					return "", false
				}
				assignments = true
				skip++
			default:
				break envArguments
			}
		}
	default:
		return "", false
	}
	if skip >= len(fields) || strings.HasPrefix(fields[skip], "-") {
		return "", false
	}
	for range skip {
		word := strings.Fields(command)[0]
		command = strings.TrimSpace(command[len(word):])
	}
	return command, command != ""
}

// unwrapShellCommand strips one `shell -c BODY` layer. It reports false
// when cmd is not such a wrapper.
func unwrapShellCommand(cmd string) (string, bool) {
	f := strings.Fields(cmd)
	if len(f) < 3 {
		return "", false
	}
	sh := f[0]
	if i := strings.LastIndex(sh, "/"); i >= 0 {
		sh = sh[i+1:]
	}
	switch sh {
	case "zsh", "bash", "sh":
	default:
		return "", false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(cmd, f[0]))
	switch {
	case strings.HasPrefix(rest, "-lc "):
		rest = rest[len("-lc "):]
	case strings.HasPrefix(rest, "-c "):
		rest = rest[len("-c "):]
	case strings.HasPrefix(rest, "-l -c "):
		rest = rest[len("-l -c "):]
	default:
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if len(rest) >= 2 && rest[0] == '\'' && rest[len(rest)-1] == '\'' {
		// POSIX single quoting: '\'' closes, escapes a quote, and reopens.
		return strings.ReplaceAll(rest[1:len(rest)-1], `'\''`, `'`), true
	}
	if len(rest) >= 2 && rest[0] == '"' && rest[len(rest)-1] == '"' {
		return strings.ReplaceAll(rest[1:len(rest)-1], `\"`, `"`), true
	}
	return rest, rest != ""
}

// simpleAssignmentWord reports a leading NAME=value shell assignment whose
// value has no quoting or expansion. Anything richer stays opaque.
func simpleAssignmentWord(word string) bool {
	name, value, ok := strings.Cut(word, "=")
	if !ok || name == "" {
		return false
	}
	for i := range name {
		c := name[i]
		if c != '_' && !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') && !(i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return !strings.ContainsAny(value, "'\"\\$`|&;<>*?[]{}()")
}
