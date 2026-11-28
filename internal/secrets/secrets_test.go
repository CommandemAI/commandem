package secrets

import (
	"strings"
	"testing"
)

func TestRedactCatchesKnownSecrets(t *testing.T) {
	cases := []struct {
		name, in, mustMask string
	}{
		{"aws", "key AKIAIOSFODNN7EXAMPLE here", "AKIAIOSFODNN7EXAMPLE"},
		{"github", "token ghp_1234567890abcdefghijklmnopqrstuvwxyz done", "ghp_1234567890abcdefghijklmnopqrstuvwxyz"},
		{"openai", "OPENAI=sk-abcdefghijklmnopqrstuvwxyz012345", "sk-abcdefghijklmnopqrstuvwxyz012345"},
		{"anthropic", "sk-ant-api03-abcdefghijklmnop_qrstuvwxyz", "sk-ant-api03-abcdefghijklmnop_qrstuvwxyz"},
		{"google", "AIzaSyA1234567890abcdefghijklmnopqrstuv", "AIzaSyA1234567890abcdefghijklmnopqrstuv"},
		{"slack", "xoxb-1234567890-abcdefghijkl", "xoxb-1234567890-abcdefghijkl"},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36", "eyJhbGciOiJIUzI1NiJ9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, n := Redact(c.in)
			if n == 0 {
				t.Fatalf("no redaction for %q", c.in)
			}
			if strings.Contains(out, c.mustMask) {
				t.Errorf("secret survived: %q -> %q", c.in, out)
			}
			if !strings.Contains(out, "[redacted") {
				t.Errorf("no mask token in %q", out)
			}
		})
	}
}

func TestRedactAssignmentKeepsKey(t *testing.T) {
	out, n := Redact(`api_key = "s3cr3t-value-here-long"`)
	if n != 1 {
		t.Fatalf("want 1 redaction, got %d: %q", n, out)
	}
	if !strings.Contains(out, "api_key") {
		t.Errorf("key name should be preserved: %q", out)
	}
	if strings.Contains(out, "s3cr3t-value-here-long") {
		t.Errorf("value not masked: %q", out)
	}
}

func TestRedactNoFalsePositives(t *testing.T) {
	// Ordinary content that must NOT be masked.
	safe := []string{
		"commit a1b2c3d4e5f6 fixed the bug",
		"func Redact(text string) (string, int)",
		"the quick brown fox jumps over 12345678",
		"uuid 550e8400-e29b-41d4-a716-446655440000",
		"password prompt shown to user", // no assignment, no value
		"token: null",                   // too short to be a secret
	}
	for _, s := range safe {
		out, n := Redact(s)
		if n != 0 {
			t.Errorf("false positive on %q -> %q (%d)", s, out, n)
		}
	}
}

func TestRedactIdempotent(t *testing.T) {
	in := "OPENAI=sk-abcdefghijklmnopqrstuvwxyz012345"
	once, _ := Redact(in)
	twice, n := Redact(once)
	if once != twice || n != 0 {
		t.Errorf("not idempotent: %q -> %q (n=%d)", once, twice, n)
	}
}

func TestApplyRespectsEnvGate(t *testing.T) {
	in := "ghp_1234567890abcdefghijklmnopqrstuvwxyz"
	t.Setenv("COMMANDEM_NO_REDACT", "1")
	if Enabled() {
		t.Fatal("Enabled() should be false with COMMANDEM_NO_REDACT=1")
	}
	if Apply(in) != in {
		t.Error("Apply should be a no-op when disabled")
	}
	t.Setenv("COMMANDEM_NO_REDACT", "")
	if !Enabled() {
		t.Fatal("Enabled() should default true")
	}
	if Apply(in) == in {
		t.Error("Apply should mask when enabled")
	}
}

func TestRedactMultilinePrivateKey(t *testing.T) {
	in := "-----BEGIN RSA PRIVATE KEY-----\nMIIEabc123\nDEF456\n-----END RSA PRIVATE KEY-----"
	out, n := Redact(in)
	if n != 1 || strings.Contains(out, "MIIEabc123") {
		t.Errorf("private key block not masked: %q (n=%d)", out, n)
	}
}

// Scan is the ENFORCEMENT sibling of Redact (the pre-commit secret-scan
// gate): vendor-anchored rules only, per-line findings. The assignment /
// jwt / bearer / openai-generic rules are display-only by measurement
// (32 false positives across this repo's tree) -- Scan must NOT fire on
// them, or the gate gets disabled and protects nothing.
func TestScanFindsVendorAnchoredSecrets(t *testing.T) {
	text := "clean line\n" +
		"key AKIAIOSFODNN7EXAMPLE here\n" +
		"also clean\n" +
		"-----BEGIN RSA PRIVATE KEY-----\n"
	got := Scan(text)
	if len(got) != 2 {
		t.Fatalf("want 2 findings, got %d: %+v", len(got), got)
	}
	if got[0].Line != 2 || got[0].Kind != "aws-access-key" {
		t.Errorf("finding 0: %+v, want line 2 aws-access-key", got[0])
	}
	if got[1].Line != 4 || got[1].Kind != "private-key" {
		t.Errorf("finding 1: %+v, want line 4 private-key", got[1])
	}
}

func TestScanSkipsDisplayOnlyRules(t *testing.T) {
	for _, in := range []string{
		`api_key = "s3cr3t-value-here-long"`,                                           // assignment: 32 measured FPs
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36", // jwt
		"Authorization: Bearer abcdefghijklmnopqrstuvwx",                               // bearer
	} {
		if got := Scan(in); len(got) != 0 {
			t.Errorf("Scan fired on display-only pattern %q: %+v", in, got)
		}
	}
}

func TestScanCleanTextIsNil(t *testing.T) {
	if got := Scan("package main\n// the agent single-flight lock serializes concurrent runs\nfunc main() {}\n"); got != nil {
		t.Errorf("clean text produced findings: %+v", got)
	}
}

// The bearer rule keeps "Bearer " and masks the token. It shipped with a
// single capture group, so Redact's keep-prefix path (which needs group 2)
// returned every bearer match unchanged (smart terminals G privacy review H1).
func TestRedactMasksBearerTokens(t *testing.T) {
	in := "Authorization: Bearer abcdefghijklmnopqrstuvwx and more"
	got, n := Redact(in)
	if n != 1 || got != "Authorization: Bearer [redacted:bearer] and more" {
		t.Fatalf("bearer not masked: n=%d got=%q", n, got)
	}
}

// tokBody builds n alphanumeric characters at runtime so no secret-shaped
// literal sits in the source.
func tokBody(n int) string {
	const alpha = "aB3dE5gH7jK9mN1pQ2sT4vW6yZ8"
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		b.WriteByte(alpha[(i*7+3)%len(alpha)])
	}
	return b.String()
}

// TestRedactTokenLengthRanges pins that vendor tokens are masked across
// realistic length ranges, not only the one length a vendor happened to use
// when the pattern was written (a 38-char GitHub token once passed through).
func TestRedactTokenLengthRanges(t *testing.T) {
	cases := []struct {
		name, prefix string
		bodyLen      int
		kind         string // expected mask kind; "" means must NOT be masked
	}{
		{"ghp-36", "ghp_", 36, "github-token"},
		{"ghp-38", "ghp_", 38, "github-token"},
		{"ghp-40", "ghp_", 40, "github-token"},
		{"ghp-255", "ghp_", 255, "github-token"},
		{"gho-38", "gho_", 38, "github-token"},
		{"ghs-38", "ghs_", 38, "github-token"},
		{"ghu-38", "ghu_", 38, "github-token"},
		{"ghr-38", "ghr_", 38, "github-token"},
		{"ghp-32", "ghp_", 32, "github-token"},
		{"ghp-short", "ghp_", 8, ""},
		{"ghx-38", "ghx_", 38, ""},
		{"pat-82", "github_pat_", 82, "github-pat"},
		{"pat-59", "github_pat_", 59, "github-pat"},
		{"pat-120", "github_pat_", 120, "github-pat"},
		{"pat-short", "github_pat_", 10, ""},
		{"aws-20", "AKIA", 16, "aws-access-key"},
		{"aws-21", "AKIA", 17, "aws-access-key"},
		{"aws-24", "ASIA", 20, "aws-access-key"},
		{"aws-short", "AKIA", 6, ""},
		{"google-39", "AIza", 35, "google-key"},
		{"google-45", "AIza", 41, "google-key"},
		{"google-short", "AIza", 12, ""},
		{"anthropic-20", "sk-ant-", 20, "anthropic-key"},
		{"anthropic-108", "sk-ant-", 108, "anthropic-key"},
		{"openai-48", "sk-", 48, "openai-key"},
		{"openai-proj-164", "sk-proj-", 164, "openai-key"},
		{"openai-short", "sk-", 8, ""},
		{"stripe-24", "sk_live_", 24, "stripe-key"},
		{"stripe-99", "sk_live_", 99, "stripe-key"},
		{"slack-long", "xoxb-", 60, "slack-token"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := tokBody(c.bodyLen)
			if c.kind == "aws-access-key" {
				body = strings.ToUpper(body) // AWS key ids are upper-case only
			}
			tok := c.prefix + body
			in := "log: value " + tok + " end"
			out := Apply(in)
			if c.kind == "" {
				if out != in {
					t.Fatalf("non-secret was masked: %q -> %q", in, out)
				}
				return
			}
			if !strings.Contains(out, "[redacted:"+c.kind+"]") {
				t.Fatalf("want mask kind %s, got %q", c.kind, out)
			}
			if strings.Contains(out, tok[:len(c.prefix)+8]) {
				t.Errorf("token body survived: %q", out)
			}
		})
	}
}

func TestRedactBearerLengthRanges(t *testing.T) {
	for _, n := range []int{16, 20, 38, 120, 400} {
		in := "Authorization: Bearer " + tokBody(n)
		out := Apply(in)
		if strings.Contains(out, tokBody(n)[:12]) {
			t.Errorf("bearer len %d survived: %q", n, out)
		}
	}
	if in := "bearer of the news"; Apply(in) != in {
		t.Errorf("ordinary words masked: %q", Apply(in))
	}
}

func TestRedactOrdinaryWordsUntouched(t *testing.T) {
	for _, in := range []string{
		"the ghost_writer function", "github_patch_notes and sk-learn", "AKIAs are a thing",
		"ghp_ is the prefix", "see risk_management_overview_document",
	} {
		if out := Apply(in); out != in {
			t.Errorf("masked ordinary text: %q -> %q", in, out)
		}
	}
}
