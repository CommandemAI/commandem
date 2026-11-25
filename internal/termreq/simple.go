package termreq

import "strings"

// ReasonNotSimple explains a paste where the text is not a plain command.
// It is listed in terminal_check_reasons.
const ReasonNotSimple = "not_simple"

// wrappers run another command, so the name-based policy would judge the
// wrapper and not the command it launches. They are never "simple".
var wrappers = map[string]bool{
	"env": true, "command": true, "builtin": true, "exec": true, "nohup": true, "time": true,
	"nice": true, "sudo": true, "doas": true, "xargs": true, "caffeinate": true, "timeout": true,
	"eval": true, "source": true, ".": true, "stdbuf": true, "setsid": true, "watch": true,
	"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true, "csh": true, "tcsh": true,
}

// interpreters are allowed to run a script file but not inline code.
var interpreters = map[string]bool{
	"python": true, "python2": true, "python3": true, "node": true, "nodejs": true, "ruby": true,
	"perl": true, "osascript": true, "php": true, "lua": true, "deno": true, "bun": true,
}

var inlineFlags = map[string]bool{
	"-c": true, "-e": true, "-E": true, "-p": true, "-pe": true, "-ne": true, "-i": true,
	"--eval": true, "--command": true, "--print": true, "-r": true, "-x": true,
}

func simpleRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return strings.ContainsRune("_./:=@%+,- ", r)
}

// IsSimple is a conservative classifier for one-click run and any future
// auto-allow. It accepts a bare command word followed by plain words, and
// nothing else: ASCII letters, digits and `_ . / : = @ % + , -` with single
// spaces only, so no quotes, backslashes, expansions, globs, braces, tildes,
// redirects, pipes, separators or tabs. The command word has no path and no
// assignment, is not a wrapper or shell, is not an interpreter given inline
// code, and a `git` subcommand is not preceded by a global option. The name
// based policy is judged separately and still decides deny.
func IsSimple(text string) bool {
	if text == "" || text != strings.TrimSpace(text) || strings.Contains(text, "  ") {
		return false
	}
	for _, r := range text {
		if !simpleRune(r) {
			return false
		}
	}
	words := strings.Split(text, " ")
	cmd := strings.ToLower(words[0])
	if strings.ContainsAny(cmd, "/=") || strings.HasPrefix(cmd, "-") || wrappers[cmd] {
		return false
	}
	if interpreters[cmd] || strings.HasPrefix(cmd, "python") || strings.HasPrefix(cmd, "ruby") || strings.HasPrefix(cmd, "perl") {
		for _, w := range words[1:] {
			if inlineFlags[w] || strings.HasPrefix(w, "--eval=") {
				return false
			}
		}
	}
	if cmd == "git" && len(words) > 1 && strings.HasPrefix(words[1], "-") {
		return false
	}
	return true
}
