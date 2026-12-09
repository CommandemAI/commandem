package policy

// Hook-bypass rule: a deterministic, token-aware replacement for the
// substring globs the owner used to keep in the agent CLI settings
// (Bash(*<long bypass flag>*) and Bash(*core.hooksPath*)).
//
// TRIGGER: those globs matched anywhere in the command TEXT, so they refused
// harmless commands that merely mention the words (an announce note, a grep,
// a commit message about the rule) and the owner had to disable the rule or
// work around it. A substring cannot tell a flag from prose; a tokenizer can.
//
// MECHANISM: parse the command line into shell words (quotes honored, so
// prose inside quotes is ONE word and never a flag), split it into command
// segments on && || ; | & newlines, parentheses, command substitutions and
// backticks, skip env-assignment and common wrapper prefixes, unwrap
// `sh -c "<body>"` and `eval`, then walk git's own global options (-C, -c,
// --git-dir, --work-tree, ...) to the subcommand and judge its arguments.
//
// DENIED (owner rule, CLAUDE.md "Commits": "No --no-verify. If a hook fails,
// fix and recommit."):
//   - a hook-running subcommand (commit, push, merge, rebase, am,
//     cherry-pick, revert, pull) given the long bypass flag (git accepts any
//     unambiguous abbreviation, so a long prefix of it counts); for `commit`
//     only, the short -n, alone or inside a cluster such as -nm or -an;
//   - setting core.hooksPath via `git config [scope] core.hooksPath <v>`
//     (also --add, --replace-all and `git config set`), key matched
//     case-insensitively as git does;
//   - `git -c core.hooksPath=<v> ...` and `git --config-env=core.hooksPath=..`
//     for any subcommand, and a GIT_CONFIG_KEY_n / GIT_CONFIG_PARAMETERS
//     environment prefix that carries the key.
//
// ALLOWED: reads (`git config core.hooksPath`, --get, --get-all,
// --get-regexp, --list, `git config get`), the literals inside quoted
// arguments to any other program, and a commit message that mentions the flag
// in prose. --unset / --unset-all are allowed ON PURPOSE: removing a hooks
// override restores the repository's own hooks, which is the direction the
// rule wants.
//
// UNPARSEABLE LINES: today the policy path never refuses a line for being
// unparseable. Effective.Test and the gate's candidate splitter
// (agents.codexDenyCandidates: "best-effort lexical recognition, not a shell
// parser") accept any string; an unterminated quote simply runs to the end
// of the text. This matcher keeps exactly that behavior: an unbalanced quote
// or substitution is read as running to end of input, whatever was recognized
// is judged, and the line is neither denied nor loosened for being malformed.
//
// OVERRIDE: the owner adds an explicit global allow rule shaped like the
// command (`commandem policy add allow "<the exact command>"`, disclosed by
// `commandem policy ls`). See hookBypassAllowed.
//
// HONEST SCOPE: a best-effort floor like the rest of the tool deny list. It
// does not follow variables, aliases, scripts that call git, `xargs git`, or
// direct edits of .git/config. The real boundary is the sandbox.

import (
	"regexp"
	"strings"
)

// HookBypass describes one detected attempt to skip or redirect git hooks.
type HookBypass struct {
	Kind   string // "no-verify" or "hooks-path"
	Detail string // short human description of what matched
}

// Entry is the synthetic rule label shown when this rule denies a command.
func (h HookBypass) Entry() string { return "Bash(git hook-bypass:*)" }

// hookBypassNoVerifyRule and hookBypassHooksPathRule quote the owner's rules.
const (
	hookBypassNoVerifyRule   = `No --no-verify. If a hook fails, fix and recommit.`
	hookBypassHooksPathRule  = `Never redirect or disable git hooks (core.hooksPath); run "make hooks" once after cloning.`
	hookBypassOverrideAdvice = `Owner override: commandem policy add allow "<the exact command>" (shown by commandem policy ls). ` +
		`Inside the agent git shim, the owner can run the one command with COMMANDEM_ALLOW_HOOK_BYPASS=1 (logged).`
)

// Message is the refusal text: the owner rule, what matched, the override.
func (h HookBypass) Message() string {
	rule := hookBypassNoVerifyRule
	if h.Kind == "hooks-path" {
		rule = hookBypassHooksPathRule
	}
	return "refused -- git hook bypass (" + h.Detail + "). Owner rule: \"" + rule + "\" " + hookBypassOverrideAdvice
}

// hookRunningSubcommands are git subcommands that run commit-time or
// push-time hooks and accept the bypass flag.
var hookRunningSubcommands = map[string]bool{
	"commit": true, "push": true, "merge": true, "rebase": true, "am": true,
	"cherry-pick": true, "revert": true, "pull": true,
}

// valueOptions are the options (per subcommand) whose NEXT word is a value,
// so a flag-looking value ("-m --no-verify" is a message) is not a flag.
var valueOptions = map[string]map[string]bool{
	"commit": setOf("-m", "-F", "-C", "-c", "-t", "--message", "--file", "--reuse-message",
		"--reedit-message", "--template", "--author", "--date", "--cleanup", "--trailer",
		"--fixup", "--squash", "--pathspec-from-file"),
	"merge":       setOf("-m", "-F", "-s", "-X", "--message", "--file", "--strategy", "--strategy-option"),
	"rebase":      setOf("-x", "-s", "-X", "--exec", "--strategy", "--strategy-option", "--onto"),
	"push":        setOf("-o", "--push-option", "--repo", "--receive-pack", "--exec"),
	"pull":        setOf("-s", "-X", "--strategy", "--strategy-option"),
	"cherry-pick": setOf("-m", "-s", "-X", "--mainline", "--strategy", "--strategy-option"),
	"revert":      setOf("-m", "-s", "-X", "--mainline", "--strategy", "--strategy-option"),
}

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

// DetectHookBypass judges a shell command line. See the file comment.
func DetectHookBypass(command string) (HookBypass, bool) {
	return detectInLine(command, 0)
}

// GitArgvHookBypass judges the argv of one git invocation (everything after
// "git"). The agent git shim calls this so it shares every rule with the
// policy path instead of duplicating it.
func GitArgvHookBypass(args []string) (HookBypass, bool) {
	return checkGit(args, nil)
}

const maxHookBypassDepth = 4

func detectInLine(line string, depth int) (HookBypass, bool) {
	if depth > maxHookBypassDepth {
		return HookBypass{}, false
	}
	// An export reaches every later segment (H4), whatever separator joins them.
	var exported []string
	for _, seg := range shellSegments(line) {
		if hb, ok := detectInSegment(seg, depth, exported); ok {
			return hb, true
		}
		if len(seg) > 0 && seg[0] == "export" {
			for _, w := range seg[1:] {
				if envAssignRe.MatchString(w) {
					exported = append(exported, w)
				}
			}
		}
	}
	return HookBypass{}, false
}

var envAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func detectInSegment(words []string, depth int, inherited []string) (HookBypass, bool) {
	env := append([]string(nil), inherited...)
	i := 0
prefix:
	for i < len(words) {
		w := words[i]
		switch w {
		case "{", "}", "!", "time", "command", "builtin", "exec", "nohup", "(", ")":
			i++
			continue
		case "env":
			i++
			for i < len(words) {
				switch {
				case envAssignRe.MatchString(words[i]):
					env = append(env, words[i])
					i++
				case words[i] == "-S" && i+1 < len(words):
					// env -S splits its argument into a command line and runs it.
					line := strings.Join(env, " ") + " " + words[i+1] + " " + strings.Join(words[i+2:], " ")
					return detectInLine(line, depth+1)
				case words[i] == "-u" || words[i] == "-C" || words[i] == "-S":
					i += 2
				case strings.HasPrefix(words[i], "-"):
					i++
				default:
					continue prefix
				}
			}
			continue
		case "sudo", "doas", "nice":
			i++
			for i < len(words) && strings.HasPrefix(words[i], "-") {
				switch words[i] {
				case "-u", "-g", "-h", "-C", "-p", "-n":
					i += 2
				default:
					i++
				}
			}
			continue
		}
		if envAssignRe.MatchString(w) {
			env = append(env, w)
			i++
			continue
		}
		break
	}
	if i >= len(words) {
		return HookBypass{}, false
	}
	prog := words[i]
	if j := strings.LastIndex(prog, "/"); j >= 0 && j+1 < len(prog) {
		prog = prog[j+1:]
	}
	rest := words[i+1:]
	switch strings.ToLower(prog) {
	case "git":
		return checkGit(rest, env)
	case "sh", "bash", "zsh", "dash", "ksh":
		for k, a := range rest {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") {
				if k+1 < len(rest) {
					return detectInLine(rest[k+1], depth+1)
				}
				break
			}
		}
	case "eval":
		return detectInLine(strings.Join(rest, " "), depth+1)
	}
	return HookBypass{}, false
}

var hooksPathKey = "core.hookspath"

func isHooksPathKey(k string) bool { return strings.EqualFold(k, hooksPathKey) }

// isIncludeKey reports include.path / includeIf.<cond>.path: an include can pull
// in a file that sets core.hooksPath without the command naming it (H3).
func isIncludeKey(k string) bool {
	k = strings.ToLower(k)
	return strings.HasPrefix(k, "include") && strings.HasSuffix(k, ".path")
}

func isHooksRedirectKey(k string) bool { return isHooksPathKey(k) || isIncludeKey(k) }

// isNoVerify reports whether a long option is the bypass flag, allowing git's
// unambiguous-abbreviation rule (at least "--no-veri").
func isNoVerify(name string) bool {
	const full = "--no-verify"
	return len(name) >= len("--no-veri") && strings.HasPrefix(full, name)
}

func checkGit(args []string, env []string) (HookBypass, bool) {
	hooksPathHit := HookBypass{Kind: "hooks-path", Detail: "core.hooksPath set for this git command"}
	setsHooksPath := false
	for _, e := range env {
		name, val, _ := strings.Cut(e, "=")
		up := strings.ToUpper(name)
		if strings.HasPrefix(up, "GIT_CONFIG_KEY_") && isHooksRedirectKey(val) {
			setsHooksPath = true
		}
		if up == "GIT_CONFIG_PARAMETERS" {
			low := strings.ToLower(val)
			if strings.Contains(low, hooksPathKey) || strings.Contains(low, "include") && strings.Contains(low, ".path") {
				setsHooksPath = true
			}
		}
		// A redirected global or system config file can set core.hooksPath.
		if (up == "GIT_CONFIG_GLOBAL" || up == "GIT_CONFIG_SYSTEM") && val != "" {
			setsHooksPath = true
		}
	}
	i := 0
walk:
	for i < len(args) {
		a := args[i]
		switch {
		case a == "-C" || a == "--git-dir" || a == "--work-tree" || a == "--namespace" ||
			a == "--super-prefix" || a == "--attr-source":
			i += 2
		case a == "-c" || a == "--config-env":
			if i+1 < len(args) {
				key, _, _ := strings.Cut(args[i+1], "=")
				if isHooksRedirectKey(key) {
					setsHooksPath = true
				}
			}
			i += 2
		case strings.HasPrefix(a, "--config-env="):
			key, _, _ := strings.Cut(strings.TrimPrefix(a, "--config-env="), "=")
			if isHooksRedirectKey(key) {
				setsHooksPath = true
			}
			i++
		case strings.HasPrefix(a, "-"):
			// Any other global option (--git-dir=x, --no-pager, -p, --bare,
			// --exec-path[=x], ...) is skipped as a flag.
			i++
		default:
			break walk
		}
	}
	if i < len(args) {
		sub := args[i]
		rest := args[i+1:]
		switch {
		case hookRunningSubcommands[sub]:
			// An explicit flag remains a refusal even if the command also
			// supplies a hooks-path setting eligible for a fixture exception.
			if bypass, found := checkBypassFlag(sub, rest); found {
				return bypass, true
			}
		case sub == "config":
			if bypass, found := checkGitConfig(rest); found {
				return bypass, true
			}
		}
	}
	if setsHooksPath {
		return hooksPathHit, true
	}
	return HookBypass{}, false
}

func checkBypassFlag(sub string, args []string) (HookBypass, bool) {
	hit := HookBypass{Kind: "no-verify", Detail: "git " + sub + " given the hook-bypass flag"}
	vals := valueOptions[sub]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return HookBypass{}, false
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		if strings.HasPrefix(a, "--") {
			name, _, hasVal := strings.Cut(a, "=")
			if isNoVerify(name) {
				return hit, true
			}
			if vals[name] && !hasVal {
				i++
			}
			continue
		}
		if sub == "commit" {
			cluster := a[1:]
			for k := 0; k < len(cluster); k++ {
				switch ch := cluster[k]; ch {
				case 'n':
					return HookBypass{Kind: "no-verify", Detail: "git commit -n skips hooks"}, true
				case 'm', 'F', 'C', 'c', 't':
					if k+1 == len(cluster) {
						i++ // value is the next word
					}
					k = len(cluster)
				case 'u', 'S':
					k = len(cluster) // optional attached value
				}
			}
			continue
		}
		if vals[a] {
			i++
		}
	}
	return HookBypass{}, false
}

func checkGitConfig(args []string) (HookBypass, bool) {
	valueFlags := setOf("-f", "--file", "--blob", "--default", "--comment", "--type", "-t")
	var pos []string
	readOrUnset := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			name, _, hasVal := strings.Cut(a, "=")
			switch name {
			case "--get", "--get-all", "--get-regexp", "--get-urlmatch", "--get-color", "--get-colorbool",
				"--list", "-l", "--edit", "-e", "--unset", "--unset-all", "--remove-section", "--rename-section":
				readOrUnset = true
			}
			if valueFlags[name] && !hasVal {
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	if readOrUnset || len(pos) == 0 {
		return HookBypass{}, false
	}
	hit := HookBypass{Kind: "hooks-path", Detail: "git config sets core.hooksPath"}
	switch pos[0] {
	case "get", "list", "unset", "edit", "rename-section", "remove-section":
		return HookBypass{}, false
	case "set":
		if len(pos) >= 2 && isHooksRedirectKey(pos[1]) {
			return hit, true
		}
		return HookBypass{}, false
	}
	if len(pos) >= 2 && isHooksRedirectKey(pos[0]) {
		return hit, true
	}
	return HookBypass{}, false
}

// hookBypassAllowed is the owner override: an explicit GLOBAL allow rule that
// is itself a hook-bypass shaped command and token-prefixes this one. A broad
// allow such as "git commit" cannot lift the rule, and a repository's own
// policy cannot lift it (it would be an agent-writable self-escalation).
func (e Effective) hookBypassAllowed(normalized string) bool {
	for _, r := range e.Allow {
		if r.Source != "global" {
			continue
		}
		pat := FriendlyName(r.Entry)
		if _, ok := DetectHookBypass(pat); !ok {
			continue
		}
		if tokenPrefix(normalized, strings.ToLower(pat)) {
			return true
		}
	}
	return false
}

// shellSegments splits a command line into command segments of unquoted
// words. Command substitutions and backtick bodies become segments of their
// own, so a hidden bypass inside them is still judged. Never fails: see the
// UNPARSEABLE LINES note in the file comment.
func shellSegments(line string) [][]string {
	var segs [][]string
	var words []string
	var cur strings.Builder
	inWord := false
	flushWord := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	endSeg := func() {
		flushWord()
		if len(words) > 0 {
			segs = append(segs, words)
			words = nil
		}
	}
	// sub records the body of a substitution as its own line of segments.
	sub := func(body string) { segs = append(segs, shellSegments(body)...) }

	n := len(line)
	// matchParen returns the index of the ')' closing a "$(" that opened
	// before position i, or n when unterminated.
	matchParen := func(i int) int {
		depth := 1
		for ; i < n; i++ {
			switch line[i] {
			case '\'':
				for i++; i < n && line[i] != '\''; i++ {
				}
			case '\\':
				i++
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return i
				}
			}
		}
		return n
	}
	for i := 0; i < n; i++ {
		c := line[i]
		switch {
		case c == '\'':
			inWord = true
			j := i + 1
			for j < n && line[j] != '\'' {
				j++
			}
			cur.WriteString(line[i+1 : min(j, n)])
			i = j
		case c == '"':
			inWord = true
			i++
			for i < n && line[i] != '"' {
				switch {
				case line[i] == '\\' && i+1 < n:
					if strings.IndexByte("\"\\$`", line[i+1]) < 0 {
						cur.WriteByte('\\')
					}
					cur.WriteByte(line[i+1])
					i += 2
				case line[i] == '$' && i+1 < n && line[i+1] == '(':
					end := matchParen(i + 2)
					sub(line[i+2 : end])
					i = end + 1
				case line[i] == '`':
					j := strings.IndexByte(line[i+1:], '`')
					if j < 0 {
						j = n - i - 1
					}
					sub(line[i+1 : i+1+j])
					i += j + 2
				default:
					cur.WriteByte(line[i])
					i++
				}
			}
		case c == '\\':
			if i+1 < n {
				if line[i+1] != '\n' {
					inWord = true
					cur.WriteByte(line[i+1])
				}
				i++
			}
		case c == '$' && i+1 < n && line[i+1] == '\'':
			// ANSI-C quoting: bash turns $'--no\x2dverify' into the flag (H5).
			inWord = true
			j := i + 2
			for j < n && line[j] != '\'' {
				if line[j] == '\\' {
					j++
				}
				j++
			}
			cur.WriteString(ansiCUnquote(line[i+2 : min(j, n)]))
			i = j
		case c == '$' && i+1 < n && line[i+1] == '(':
			end := matchParen(i + 2)
			sub(line[i+2 : end])
			i = end
			inWord = true
		case c == '`':
			j := strings.IndexByte(line[i+1:], '`')
			if j < 0 {
				j = n - i - 1
			}
			sub(line[i+1 : i+1+j])
			i += j + 1
			inWord = true
		case c == '#' && !inWord:
			for i < n && line[i] != '\n' {
				i++
			}
			endSeg()
		case c == ' ' || c == '\t':
			flushWord()
		case c == '\n' || c == ';' || c == '|' || c == '(' || c == ')':
			endSeg()
		case c == '&':
			// "2>&1", ">&2" and "&>file" are redirections, not separators.
			if (i > 0 && (line[i-1] == '>' || line[i-1] == '<')) || (i+1 < n && line[i+1] == '>') {
				inWord = true
				cur.WriteByte(c)
			} else {
				endSeg()
			}
		default:
			inWord = true
			cur.WriteByte(c)
		}
	}
	endSeg()
	return segs
}

// ansiCUnquote decodes the body of $'...': the common escapes, \xHH, \NNN
// octal and \uHHHH. An unknown escape keeps its backslash.
func ansiCUnquote(b string) string {
	var out strings.Builder
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			out.WriteByte(b[i])
			continue
		}
		i++
		switch c := b[i]; c {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		case 'a':
			out.WriteByte(7)
		case 'b':
			out.WriteByte(8)
		case 'e', 'E':
			out.WriteByte(27)
		case 'f':
			out.WriteByte(12)
		case 'v':
			out.WriteByte(11)
		case '\\', '\'', '"', '?':
			out.WriteByte(c)
		case 'x':
			v, k := 0, 0
			for k < 2 && i+1 < len(b) && isHex(b[i+1]) {
				v = v*16 + hexVal(b[i+1])
				i++
				k++
			}
			if k == 0 {
				out.WriteString("\\x")
			} else {
				out.WriteByte(byte(v))
			}
		case 'u', 'U':
			max := 4
			if c == 'U' {
				max = 8
			}
			v, k := 0, 0
			for k < max && i+1 < len(b) && isHex(b[i+1]) {
				v = v*16 + hexVal(b[i+1])
				i++
				k++
			}
			out.WriteRune(rune(v))
		default:
			if c >= '0' && c <= '7' {
				v := int(c - '0')
				for k := 0; k < 2 && i+1 < len(b) && b[i+1] >= '0' && b[i+1] <= '7'; k++ {
					v = v*8 + int(b[i+1]-'0')
					i++
				}
				out.WriteByte(byte(v))
			} else {
				out.WriteByte('\\')
				out.WriteByte(c)
			}
		}
	}
	return out.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

// hookBypassUnlifted reports the bypass in command that no owner allow entry
// covers. An allow entry lifts only the segment it matches (M1): the later
// commands on the same line are judged on their own. A bypass that only exists
// across segments (an exported environment) is lifted only by an entry that
// prefixes the whole line.
func (e Effective) hookBypassUnlifted(command string) (HookBypass, bool) {
	whole, ok := DetectHookBypass(command)
	if !ok {
		return HookBypass{}, false
	}
	found := false
	for _, seg := range shellSegments(command) {
		text := strings.Join(seg, " ")
		hb, hit := DetectHookBypass(text)
		if !hit {
			continue
		}
		found = true
		if !e.hookBypassAllowed(strings.ToLower(text)) {
			return hb, true
		}
	}
	if found {
		return HookBypass{}, false
	}
	if e.hookBypassAllowed(strings.ToLower(command)) {
		return HookBypass{}, false
	}
	return whole, true
}
