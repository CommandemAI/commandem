package main

import (
	"strings"
	"testing"
	"time"
)

func TestClaudeAuthStatus(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // isolate the support dir
	t.Setenv("ANTHROPIC_API_KEY", "")

	// No creds -> not configured.
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	if st := claudeAuthStatus(time.Now()); st.Configured || st.Kind != "none" {
		t.Fatalf("no-cred status = %+v, want configured=false kind=none", st)
	}

	// API key -> configured, no age tracking (only oauth has the expiry problem).
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-key")
	if st := claudeAuthStatus(time.Now()); !st.Configured || st.Kind != "api_key" || st.AgeDays != 0 {
		t.Fatalf("api-key status = %+v, want configured kind=api_key age=0", st)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")

	// OAuth: record at a base time, then read 340 days later -> stale (>= 330).
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sk-ant-oat01-abc")
	recordClaudeToken(base)
	later := base.Add(340 * 24 * time.Hour)
	st := claudeAuthStatus(later)
	if !st.Configured || st.Kind != "oauth" {
		t.Fatalf("oauth status = %+v, want configured oauth", st)
	}
	if st.AgeDays != 340 || !st.Stale {
		t.Fatalf("oauth age = %d stale = %v, want 340 + stale", st.AgeDays, st.Stale)
	}

	// A fresh read (10 days) is not stale.
	if st := claudeAuthStatus(base.Add(10 * 24 * time.Hour)); st.Stale || st.AgeDays != 10 {
		t.Fatalf("fresh oauth = %+v, want age=10 not stale", st)
	}

	// Renewing the token (different value) resets first-seen.
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sk-ant-oat01-NEW")
	renewAt := base.Add(300 * 24 * time.Hour)
	recordClaudeToken(renewAt)
	if st := claudeAuthStatus(renewAt.Add(5 * 24 * time.Hour)); st.AgeDays != 5 || st.Stale {
		t.Fatalf("post-renew age = %d stale = %v, want 5 + not stale", st.AgeDays, st.Stale)
	}
}

func TestTokenAgeThresholdOverride(t *testing.T) {
	t.Setenv("COMMANDEM_TOKEN_MAX_AGE_DAYS", "")
	if got := tokenAgeThresholdDays(); got != 330 {
		t.Errorf("default threshold = %d, want 330", got)
	}
	t.Setenv("COMMANDEM_TOKEN_MAX_AGE_DAYS", "90")
	if got := tokenAgeThresholdDays(); got != 90 {
		t.Errorf("override threshold = %d, want 90", got)
	}
	t.Setenv("COMMANDEM_TOKEN_MAX_AGE_DAYS", "garbage")
	if got := tokenAgeThresholdDays(); got != 330 {
		t.Errorf("garbage threshold = %d, want fallback 330", got)
	}
}

// TestClaudeTrainingPosture pins the honest semantics: an API key establishes
// commercial terms, while BOTH a subscription token AND the common "no env
// credential" case leave the provider-owned consumer setting unknown.
func TestClaudeTrainingPosture(t *testing.T) {
	current := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	// API key -> commercial terms, certain, no warning.
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-key")
	if st, detail, fix := claudeTrainingPostureAt(current); st != depOK ||
		!strings.Contains(strings.ToLower(detail), "not used to train") || fix != "" {
		t.Errorf("api_key posture = (%q,%q,%q), want ok/not-trained/no-fix", st, detail, fix)
	}

	// Subscription token -> consumer terms, warn, and it must ADMIT we can't verify.
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sk-ant-oat01-abc")
	st, detail, fix := claudeTrainingPostureAt(current)
	if st != depWarn || strings.Contains(detail, "BY DEFAULT") ||
		!strings.Contains(detail, "CANNOT verify") || !strings.Contains(fix, "data-privacy-controls") {
		t.Errorf("oauth posture = (%q,%q,%q), want warn + unknown setting + settings url", st, detail, fix)
	}

	// No env credential (interactive claude login) is STILL a subscription --
	// the common case -- so it must warn identically, not silently pass.
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "")
	st2, detail2, _ := claudeTrainingPostureAt(current)
	if st2 != depWarn || detail2 != detail {
		t.Errorf("no-credential posture = (%q,%q), want the same consumer warning as oauth", st2, detail2)
	}

	// Stale policy facts fail closed even for an otherwise verified credential family.
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-key")
	st3, detail3, fix3 := claudeTrainingPostureAt(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if st3 != depWarn || !strings.Contains(detail3, "evidence expired") || fix3 == "" {
		t.Errorf("expired posture = (%q,%q,%q), want warning + refresh action", st3, detail3, fix3)
	}
}
