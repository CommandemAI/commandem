// Package errleak is the shared checker for the remote-error sweep: a response
// body (HTTP, WebSocket frame, ACP message) must never carry a stack trace, a
// file path, the home directory, a token, or a raw Go error string. Errors are
// a stable code plus a safe message; the detail is logged server-side only.
// Tests across the web, mobile, ACP, node and team-mode endpoints call Check on
// every response they drive.
package errleak

import (
	"os"
	"regexp"
	"strings"
)

var patterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{"absolute path", regexp.MustCompile(`(^|[\s"'(:=,\[])/(Users|home|var|tmp|private|etc|opt|root|usr|Library|Volumes|proc|dev|mnt)(/|\b)[^\s"']*`)},
	{"windows path", regexp.MustCompile(`[A-Za-z]:\\[^\s"']+`)},
	{"open /", regexp.MustCompile(`\b(open|stat|read|write|mkdir|remove|rename|lstat|chmod|readdir|create) /`)},
	{"goroutine trace", regexp.MustCompile(`goroutine \d+|runtime\.|\bpanic:|\.go:\d+`)},
	{"os error text", regexp.MustCompile(`(?i)no such file or directory|permission denied|is a directory|not a directory|file exists|read-only file system|too many open files|broken pipe|connection refused|dial tcp|i/o timeout`)},
	{"raw go json error", regexp.MustCompile(`invalid character .* (looking for|after)|unexpected end of JSON input|json: (cannot unmarshal|unknown field)|cannot unmarshal .* into Go`)},
	{"raw go error", regexp.MustCompile(`exit status \d+|\*fs\.PathError|&\w+\.\w+\{|context deadline exceeded|\bEOF\b`)},
	{"token", regexp.MustCompile(`Bearer [A-Za-z0-9._\-]{8,}|\bsk-[A-Za-z0-9_\-]{10,}|\bgh[pousr]_[A-Za-z0-9]{10,}|\beyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}`)},
}

// Check returns one finding per forbidden pattern in body. secrets are exact
// strings (a fixture token, a temp directory) that must also not appear; the
// current $HOME is always checked.
func Check(body string, secrets ...string) []string {
	var out []string
	for _, p := range patterns {
		if m := p.re.FindString(body); m != "" {
			out = append(out, p.name+": "+strings.TrimSpace(clip(m)))
		}
	}
	all := append([]string(nil), secrets...)
	if home := os.Getenv("HOME"); len(home) > 3 {
		all = append(all, home)
	}
	for _, s := range all {
		if len(s) > 3 && strings.Contains(body, s) {
			out = append(out, "forbidden string: "+clip(s))
		}
	}
	return out
}

func clip(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}
