package agents

import "strings"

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
	return out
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
