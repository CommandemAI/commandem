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
// &&, ||, ;, | and newlines. Splitting does not honor quoting; that only adds
// candidates, so it can make a deny match more often, never less, which is
// the fail-closed direction for an explicit deny. It is still best-effort
// against deliberate evasion (nested wrappers, eval, variables), the same
// documented class as the claude --disallowedTools floor.
func codexDenyCandidates(cmd string) []string {
	cmd = strings.TrimSpace(cmd)
	out := []string{cmd}
	body, ok := unwrapShellCommand(cmd)
	if !ok {
		body = cmd
	} else {
		out = append(out, body)
	}
	seps := strings.NewReplacer("&&", "\x00", "||", "\x00", ";", "\x00", "|", "\x00", "\n", "\x00")
	for _, seg := range strings.Split(seps.Replace(body), "\x00") {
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
		for _, segment := range strings.Split(seps.Replace(body), "\x00") {
			if segment = strings.TrimSpace(segment); segment != "" && segment != body {
				add(segment, steps, shellUsed)
			}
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
	switch filepath.Base(fields[0]) {
	case "command", "exec", "nohup", "time":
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
