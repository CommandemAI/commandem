package capbroker

import (
	"strings"
	"testing"
	"time"
)

func marsh(tokens ...string) string { return strings.Join(tokens, "\x00") }

// The whole-argv matcher is the enforcement core. These pin the design's
// scoping rules: exact-argv, no cross-token wildcard, no wildcard-conjured flag.
func TestMatchExactArgv(t *testing.T) {
	pat := marsh("aws", "s3", "sync", "./dist", "s3://scratch/x")
	if !Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://scratch/x"}) {
		t.Error("exact argv must match its own pattern")
	}
	// A different bucket is a different token -> deny.
	if Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://PROD/x"}) {
		t.Error("a different destination token must NOT match")
	}
	// Extra token (chained command attempt) -> deny (count mismatch).
	if Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://scratch/x", ";rm"}) {
		t.Error("extra token must not match (whole-argv)")
	}
}

func TestMatchWildcardWithinTokenOnly(t *testing.T) {
	pat := marsh("aws", "s3", "sync", "./dist", "s3://scratch/*")
	if !Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://scratch/deploy-42"}) {
		t.Error("in-token wildcard should match a prefix within the same token")
	}
	// The wildcard cannot cross into a NEW token.
	if Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://scratch/x", "extra"}) {
		t.Error("wildcard must not authorize an extra token")
	}
}

func TestMatchWildcardNeverConjuresAFlag(t *testing.T) {
	// A bare '*' pattern token must NOT match an argv token that is a flag --
	// a wildcard can't introduce a flag the human didn't type (design §2.4).
	pat := marsh("aws", "s3", "sync", "./dist", "*")
	if Match(pat, []string{"aws", "s3", "sync", "./dist", "--profile=evil"}) {
		t.Error("a bare wildcard must not match a flag token")
	}
	// But it matches an ordinary value token.
	if !Match(pat, []string{"aws", "s3", "sync", "./dist", "s3://any/thing"}) {
		t.Error("a bare wildcard should match an ordinary value token")
	}
}

// The dangerous-flag blocklist is refused even inside an approved pattern.
func TestBlockedFlag(t *testing.T) {
	if f := blockedFlag([]string{"aws", "s3", "sync", "--endpoint-url", "http://evil"}); f != "--endpoint-url" {
		t.Errorf("endpoint-url must be blocked, got %q", f)
	}
	if f := blockedFlag([]string{"aws", "s3", "sync", "--endpoint-url=http://evil"}); f != "--endpoint-url" {
		t.Errorf("endpoint-url=... form must be blocked, got %q", f)
	}
	if f := blockedFlag([]string{"git", "push", "origin", "main"}); f != "" {
		t.Errorf("a clean git push must have no blocked flag, got %q", f)
	}
	if f := blockedFlag([]string{"git", "push", "-c", "core.sshCommand=evil"}); f != "-c" {
		t.Errorf("git -c must be blocked, got %q", f)
	}
	// Forms an audit found bypassing the naive check (2026-09-11).
	if f := blockedFlag([]string{"ssh", "-oProxyCommand=/tmp/evil", "host"}); f != "-o" {
		t.Errorf("attached short-flag ssh -oProxyCommand= must be blocked, got %q", f)
	}
	if f := blockedFlag([]string{"ssh", "-i/tmp/key", "host"}); f != "-i" {
		t.Errorf("attached short-flag ssh -i/tmp/key must be blocked, got %q", f)
	}
	if f := blockedFlag([]string{"aws", "s3", "sync", "--endpoint", "http://evil"}); f != "--endpoint-url" {
		t.Errorf("abbreviated aws --endpoint must be blocked, got %q", f)
	}
	if f := blockedFlag([]string{"scp", "-F/tmp/cfg", "a", "b"}); f != "-F" {
		t.Errorf("attached scp -F/tmp/cfg must be blocked, got %q", f)
	}
	// A legit short flag that merely shares no prefix with a blocked one stays clean.
	if f := blockedFlag([]string{"aws", "s3", "sync", "--recursive"}); f != "" {
		t.Errorf("--recursive must not be blocked, got %q", f)
	}
}

// ValidatePattern is the MINT-time gate (design §2.6): a broad or non-floor
// argv[0] never becomes a grant, so a self-authored `* *` door is refused.
func TestValidatePattern(t *testing.T) {
	if err := ValidatePattern(marsh("aws", "s3", "sync", "a", "b")); err != nil {
		t.Errorf("a concrete aws pattern must validate, got %v", err)
	}
	if ValidatePattern(marsh("*", "anything")) == nil {
		t.Error("a wildcard argv[0] must be refused")
	}
	if ValidatePattern(marsh("/tmp/evil-wrapper", "x")) == nil {
		t.Error("a non-floor binary must be refused (nothing to broker)")
	}
	if ValidatePattern("") == nil {
		t.Error("an empty pattern must be refused")
	}
	if err := ValidatePattern(marsh("/usr/bin/git", "push")); err != nil {
		t.Errorf("an absolute-path floor binary must validate, got %v", err)
	}
}

func TestExpired(t *testing.T) {
	now := time.Now()
	if (&Grant{Uses: 1}).expired(now) {
		t.Error("a grant with uses left and no deadline is not expired")
	}
	if !(&Grant{Uses: 0}).expired(now) {
		t.Error("a grant with 0 uses is expired")
	}
	if !(&Grant{Uses: -1, Deadline: now.Add(-time.Minute)}).expired(now) {
		t.Error("a past-deadline grant is expired even with unlimited uses")
	}
	if (&Grant{Uses: -1, Deadline: now.Add(time.Minute)}).expired(now) {
		t.Error("unlimited uses within TTL is not expired")
	}
}
