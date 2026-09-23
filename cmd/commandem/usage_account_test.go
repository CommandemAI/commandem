package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
)

// TestUsageAccountClaude pins the per-identity subscription meter. Claude
// writes one statusline cache PER PROFILE, so a work account and the default
// account do not share a rate-limit window; `usage --account` previously
// refused for claude outright, which left "whose quota paid for this" an
// unanswerable question for the provider most runs use.
func TestUsageAccountClaude(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("HOME", home)
	if _, err := agentaccount.Add("claude", "work"); err != nil {
		t.Fatal(err)
	}

	writeCache := func(account string, pct int) {
		path := agents.ClaudeRealUsagePath(account)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		limits, _ := json.Marshal(map[string]any{
			"five_hour": map[string]any{"used_percentage": pct},
		})
		b, _ := json.Marshal(claudeUsageCache{
			SchemaVersion: claudeUsageCacheVersion,
			CapturedAt:    "2026-09-23T00:00:00Z",
			Model:         "claude-opus-5",
			RateLimits:    limits,
		})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeCache(agentaccount.DefaultName, 10)
	writeCache("work", 90)

	// An unknown Profile is refused before any report is built.
	if code, out := execVerb(t, "usage", "--account", "nope", "--json"); code != 2 {
		t.Fatalf("unknown account = exit %d, want 2: %s", code, out)
	}

	read := func(args ...string) usageReport {
		t.Helper()
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v = exit %d: %s", args, code, out)
		}
		i := strings.Index(out, "{")
		if i < 0 {
			t.Fatalf("%v produced no JSON: %s", args, out)
		}
		var rep usageReport
		if err := json.Unmarshal([]byte(out[i:]), &rep); err != nil {
			t.Fatalf("%v: %v (%s)", args, err, out[i:])
		}
		return rep
	}

	def := read("usage", "--json")
	if def.Account != "" || def.Real == nil || def.Real.FiveHour == nil || def.Real.FiveHour.UsedPercentage != 10 {
		t.Fatalf("default report = account %q, real %+v", def.Account, def.Real)
	}

	work := read("usage", "--account", "work", "--json")
	if work.Account != "work" {
		t.Fatalf("account = %q, want work", work.Account)
	}
	if work.Real == nil || work.Real.FiveHour == nil || work.Real.FiveHour.UsedPercentage != 90 {
		t.Fatalf("work report read the wrong profile's cache: %+v", work.Real)
	}
}
