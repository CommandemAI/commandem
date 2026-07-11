// Package secrets redacts likely credentials from text commandem DISPLAYS or
// SERVES -- log tails, diffs, search hits, the web/control surfaces -- so a
// leaked API key doesn't end up on screen, in a screenshot, or over the LAN
// dashboard. It is deliberately conservative (specific, well-known token
// shapes + a keyed-assignment heuristic) to avoid corrupting legitimate output
// like git SHAs or UUIDs. It is NOT a secret scanner or a git-history cleaner;
// it's a display-time mask. On by default; COMMANDEM_NO_REDACT=1 disables it.
package secrets

import (
	"bufio"
	"io"
	"os"
	"regexp"
	"strings"
)

// rule is one detector: a compiled pattern and how to mask a match. When
// keepPrefixGroup is true the first submatch (e.g. `api_key=`) is preserved and
// only the value is masked; otherwise the whole match is replaced.
type rule struct {
	kind            string
	re              *regexp.Regexp
	keepPrefixGroup bool
}

// rules are ordered most-specific-first. The token shapes are anchored on
// vendor prefixes + lengths so they don't fire on ordinary identifiers.
var rules = []rule{
	{"private-key", regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`), false},
	{"aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA)[0-9A-Z]{16}\b`), false},
	{"github-token", regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36}\b`), false},
	{"github-pat", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{60,}\b`), false},
	{"anthropic-key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), false},
	{"openai-key", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}`), false},
	{"google-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), false},
	{"slack-token", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`), false},
	{"stripe-key", regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{20,}\b`), false},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), false},
	{"bearer", regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]{16,}`), true},
	// Keyed assignment: a secret-ish key name then a longish value. The key +
	// separator (group 1) is kept so context survives; only the value is masked.
	{"assignment", regexp.MustCompile(`(?i)((?:api[_-]?key|secret|token|password|passwd|pwd|access[_-]?key|auth[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"'` + "`" + `]{8,})`), true},
}

const maskLabel = "[redacted"

// Redact returns text with likely credentials masked, and the number of masks
// applied. Deterministic; safe to call repeatedly (a `[redacted:...]` token
// won't re-match).
func Redact(text string) (string, int) {
	total := 0
	for _, r := range rules {
		mask := maskLabel + ":" + r.kind + "]"
		if r.keepPrefixGroup {
			text = r.re.ReplaceAllStringFunc(text, func(m string) string {
				sub := r.re.FindStringSubmatch(m)
				if len(sub) < 3 {
					return m
				}
				total++
				return sub[1] + mask
			})
		} else {
			text = r.re.ReplaceAllStringFunc(text, func(string) string {
				total++
				return mask
			})
		}
	}
	return text, total
}

// Enabled reports whether display-time redaction is on. Default true; set
// COMMANDEM_NO_REDACT=1 (or true) to turn it off for a session.
func Enabled() bool {
	v := strings.TrimSpace(os.Getenv("COMMANDEM_NO_REDACT"))
	if v == "" {
		return true
	}
	return v == "0" || strings.EqualFold(v, "false")
}

// Apply redacts text only when Enabled(); the one-liner every display/egress
// call site uses so the env gate lives in one place.
func Apply(text string) string {
	if !Enabled() {
		return text
	}
	out, _ := Redact(text)
	return out
}

// CopyRedacted streams src to dst line by line, masking each line, so a live
// tail (`tail -f`) stays redacted without buffering the whole stream. Per-line,
// so a multi-line secret (a PEM block) is only partially covered here -- an
// accepted limitation of the streaming path; the whole-string Redact/Apply is
// used where the full text is in hand.
func CopyRedacted(dst io.Writer, src io.Reader) error {
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line, _ := Redact(sc.Text())
		if _, err := io.WriteString(dst, line+"\n"); err != nil {
			return err
		}
	}
	return sc.Err()
}
