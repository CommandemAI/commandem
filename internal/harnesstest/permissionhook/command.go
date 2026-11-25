// Package permissionhook decodes the exact Claude hook command emitted by
// Commandem for provider fixtures. It does not interpret shell expressions.
package permissionhook

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Commandem shell-quotes every value. Single quotes within a value use the
// standard close, escaped quote, and reopen sequence.
const quoted = `'((?:[^'\r\n]|'\\'')*)'`

var commandPattern = regexp.MustCompile(`^` + quoted + ` __chat-permission-hook --sock ` + quoted +
	`(?: --posture '(default|acceptEdits|bypass|full)' --dir ` + quoted + ` --project ` + quoted + `( --private)?)?$`)

// Args returns the literal argv for either the legacy hook or a complete
// ownerless hook declaration. An unsupported command returns nil.
func Args(command string) []string {
	fields := commandPattern.FindStringSubmatch(command)
	if fields == nil {
		return nil
	}
	unquote := func(value string) string { return strings.ReplaceAll(value, `'\''`, "'") }
	exe, socket := unquote(fields[1]), unquote(fields[2])
	if !filepath.IsAbs(exe) || !filepath.IsAbs(socket) {
		return nil
	}
	args := []string{exe, "__chat-permission-hook", "--sock", socket}
	if fields[3] != "" {
		dir := unquote(fields[4])
		if !filepath.IsAbs(dir) {
			return nil
		}
		args = append(args, "--posture", fields[3], "--dir", dir, "--project", unquote(fields[5]))
		if fields[6] != "" {
			args = append(args, "--private")
		}
	}
	return args
}
