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
	"unicode"
	"unicode/utf8"
)

// rule is one detector: a compiled pattern and how to mask a match. When
// keepPrefixGroup is true the first submatch (e.g. `api_key=`) is preserved and
// only the value is masked; otherwise the whole match is replaced. scan marks
// the rule precise enough for the pre-commit SCANNER (Scan): masking a false
// positive costs a garbled display line, but REFUSING a commit on one costs
// real friction, so the scanner runs only the vendor-anchored high-precision
// subset (jwt/bearer/openai-generic are display-only -- eyJ fixtures and
// bearer headers litter test code, and bare `sk-` at 20+ chars is too loose).
type rule struct {
	kind            string
	re              *regexp.Regexp
	keepPrefixGroup bool
	scan            bool
}

// rules are ordered most-specific-first. The token shapes are anchored on
// vendor prefixes + lengths so they don't fire on ordinary identifiers.
var rules = []rule{
	{"private-key", regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`), false, false}, // Scan uses the per-line marker below
	{"aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA)[0-9A-Z]{16,}\b`), false, true},
	{"github-token", regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{30,}\b`), false, true},
	{"github-pat", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{40,}\b`), false, true},
	{"anthropic-key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), false, true},
	{"openai-key", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}`), false, false},
	{"google-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35,}`), false, true},
	{"slack-token", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`), false, true},
	{"stripe-key", regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{20,}\b`), false, true},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), false, false},
	{"bearer", regexp.MustCompile(`(?i)(bearer\s+)([A-Za-z0-9._~+/=-]{16,})`), true, false},
	// Keyed assignment: a secret-ish key name then a longish value. The key +
	// separator (group 1) is kept so context survives; only the value is masked.
	// scan=false BY MEASUREMENT (2026-08-09): over this repo's own tree it
	// produced 32 false positives across 25 files (placeholder tokens, docs,
	// compose files, code reading env vars) vs the vendor rules' 0 outside the
	// fixture file -- a gate that noisy gets disabled, which protects nothing.
	{"assignment", regexp.MustCompile(`(?i)((?:api[_-]?key|secret|token|password|passwd|pwd|access[_-]?key|auth[_-]?token|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"'` + "`" + `]{8,})`), true, false},
}

// privateKeyLine matches the opening marker of a PEM private key on a single
// line -- the Scan-side stand-in for the multi-line private-key rule above
// (a line scanner never sees BEGIN and END together).
var privateKeyLine = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)

// ScanFinding is one likely credential located by Scan.
type ScanFinding struct {
	Line int    // 1-based line number
	Kind string // rule kind, e.g. "aws-access-key"
}

// Scan reports likely credentials in text, line by line, using only the
// high-precision scanner subset of the rules (see the rule.scan doc). It is
// the ENFORCEMENT sibling of the display-time Redact: Redact masks what is
// shown, Scan refuses what is about to be committed (`commandem redact
// --check`, the pre-commit secret-scan hook). Deterministic, no I/O.
func Scan(text string) []ScanFinding {
	var out []ScanFinding
	for i, line := range strings.Split(text, "\n") {
		if privateKeyLine.MatchString(line) {
			out = append(out, ScanFinding{Line: i + 1, Kind: "private-key"})
		}
		for _, r := range rules {
			if !r.scan {
				continue
			}
			if r.re.MatchString(line) {
				out = append(out, ScanFinding{Line: i + 1, Kind: r.kind})
			}
		}
	}
	return out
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

// ApplyTruncatedPrefix masks a captured prefix whose unseen suffix was dropped.
// A cut token may be too short for any detector, and a PEM block may lack its
// closing marker. Omit that incomplete tail before displaying the bounded
// result. The owner redaction opt-out remains effective.
func ApplyTruncatedPrefix(text string) string {
	if !Enabled() {
		return text
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	red := Apply(text)
	// Complete blocks have already been masked; any remaining opening marker
	// belongs to an incomplete block whose body must not leave the process.
	if marker := privateKeyLine.FindStringIndex(red); marker != nil {
		red = red[:marker[0]]
	}
	if !unicode.IsSpace(last) {
		if i := strings.LastIndexFunc(red, unicode.IsSpace); i >= 0 {
			red = red[:i]
		} else {
			red = ""
		}
	}
	return red
}

// LooksLikeCredential detects the credential shapes used by Scan and Redact,
// including an incomplete PEM opening marker. It returns no matched data and
// is independent of the display-only redaction setting.
func LooksLikeCredential(text string) bool {
	if privateKeyLine.MatchString(text) {
		return true
	}
	for _, rule := range rules {
		if rule.re.MatchString(text) {
			return true
		}
	}
	return false
}
