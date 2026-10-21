package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestStatusJSONSurfacesAccountsNeedYouFromConfirmedAuthFailures is Mission
// 777 (m-29151c24) task t-00ff8435 (G7)'s remaining scope per the
// 2026-10-21 reconciliation: the live auth-failure alert runtime
// (internal/agents/authfail*.go) and its profile-aware SignInFix already
// ship for claude/codex/gemini; `commandem status`'s own "N accounts need
// you" banner/--json field did not exist at all. This drives the REAL
// compiled binary end to end on a hermetic HOME:
//
//   - codex "work" and claude "default" and gemini "default" each get a
//     receipts.jsonl entry recording a real auth failure -- the ONLY
//     confirmed-negative signal this projection may use.
//   - codex "stable" records a HEALTHY last use (must never appear).
//   - codex "untouched" has no receipt evidence at all (unknown; must
//     never appear -- the projection may only ever fire from a confirmed
//     negative, never from "unknown").
//   - fake claude/codex executables record every invocation to a shared
//     delivery file and refuse (nonzero exit) if ever run, proving
//     `status --json` never spawns a native status probe (free probes
//     only; never trigger sign-in or spend) even though the exact same
//     receipts would flip setup/doctor/clis's own live-probing collector
//     to needs_attention too.
//   - an outbound-HTTP tripwire (an unroutable proxy) keeps the run
//     hermetic if anything ever tried reaching a real network endpoint.
func TestStatusJSONSurfacesAccountsNeedYouFromConfirmedAuthFailures(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake native-status executables; Windows-native fixtures not qualified")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "commandem")
	binDir := filepath.Join(c.home, "fake-bin")
	delivery := filepath.Join(c.home, "delivery")
	codexWork := filepath.Join(c.home, "codex-work")
	codexStable := filepath.Join(c.home, "codex-stable")
	codexUntouched := filepath.Join(c.home, "codex-untouched")
	for _, dir := range []string{binDir, supportDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	codexRegistry, err := json.Marshal(map[string]any{"profiles": []map[string]any{
		{"name": "work", "home": codexWork, "managed": true},
		{"name": "stable", "home": codexStable, "managed": true},
		{"name": "untouched", "home": codexUntouched, "managed": true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(supportDir, "codex_accounts.json"), codexRegistry, 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	lines := []string{
		`{"agent":"codex","account":"work","account_source":"flag","reason":"invalid api key synthetic-private-detail","finished_at":"` + now.Add(-time.Minute).Format(time.RFC3339) + `"}`,
		`{"agent":"claude","account":"default","account_source":"default","reason":"not logged in synthetic-private-detail","finished_at":"` + now.Add(-time.Minute).Format(time.RFC3339) + `"}`,
		`{"agent":"gemini","account":"default","account_source":"flag","reason":"invalid api key synthetic-private-detail","finished_at":"` + now.Add(-time.Minute).Format(time.RFC3339) + `"}`,
		`{"agent":"codex","account":"stable","account_source":"flag","reason":"done","finished_at":"` + now.Add(-time.Minute).Format(time.RFC3339) + `"}`,
	}
	if err := os.WriteFile(filepath.Join(supportDir, "receipts.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	refuse := `#!/bin/sh
printf '%s %s\n' "$0" "$*" >> "$HEALTH_DELIVERY"
exit 97
`
	for _, name := range []string{"codex", "claude"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(refuse), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	extra := []string{
		"COMMANDEM_HOME=" + supportDir,
		"COMMANDEM_CODEX_BIN=" + filepath.Join(binDir, "codex"),
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(binDir, "claude"),
		"PATH=" + binDir + ":/usr/bin:/bin",
		"HEALTH_DELIVERY=" + delivery,
		"COMMANDEM_NO_STASH_GUARD=1",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		// Outbound-HTTP tripwire: fail fast on any real network reach.
		"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1",
		"HTTP_PROXY=http://127.0.0.1:1", "http_proxy=http://127.0.0.1:1",
	}
	// `status` needs at least one registered project source; an empty
	// registry errors outright rather than taking the empty-projects path.
	projectDir := filepath.Join(c.home, "Code", "accounts-fixture")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "commandem.toml"), []byte(`name = "accounts-fixture"`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := c.runEnv(extra, "add", projectDir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	before := setupReadTree777(t, c.home, delivery)
	out, stderr, code := c.runEnv(extra, "status", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("status --json failed code=%d stderr=%s out=%s", code, stderr, out)
	}

	var report struct {
		AccountsNeedYou []struct {
			Agent, Profile, Fix string
		} `json:"accounts_need_you"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.AccountsNeedYou) != 3 {
		t.Fatalf("accounts_need_you = %+v, want exactly the 3 confirmed negatives", report.AccountsNeedYou)
	}
	byAgent := map[string]struct{ Profile, Fix string }{}
	for _, item := range report.AccountsNeedYou {
		byAgent[item.Agent] = struct{ Profile, Fix string }{item.Profile, item.Fix}
	}
	for _, agent := range []string{"claude", "codex", "gemini"} {
		row, ok := byAgent[agent]
		if !ok {
			t.Fatalf("agent %s missing from accounts_need_you: %+v", agent, report.AccountsNeedYou)
		}
		if row.Profile == "" {
			t.Fatalf("agent %s has no profile attribution: %+v", agent, row)
		}
		// Goal (2): the fix is profile-aware -- it names --account <profile>.
		if !strings.Contains(row.Fix, "--account "+row.Profile) || !strings.Contains(row.Fix, "--sign-in") {
			t.Fatalf("agent %s fix not profile-aware: %q", agent, row.Fix)
		}
	}
	if byAgent["codex"].Profile != "work" {
		t.Fatalf("codex profile = %q, want work (stable/untouched must never appear)", byAgent["codex"].Profile)
	}

	if strings.Contains(out+stderr, "synthetic-private-detail") {
		t.Fatal("private receipt detail escaped into status output")
	}

	got, readErr := os.ReadFile(delivery)
	if readErr == nil && len(got) > 0 {
		t.Fatalf("status spawned a native status probe it must never spawn: %s", string(got))
	}
	// `status` legitimately writes its own snapshot cache + board state (not
	// read-only like setup/doctor/clis); scope the no-side-effect assertion
	// to exactly what this projection must never touch: the account
	// registries and the receipts journal it reads evidence from.
	after := setupReadTree777(t, c.home, delivery)
	for _, rel := range []string{
		filepath.Join("commandem", "codex_accounts.json"),
		filepath.Join("commandem", "receipts.jsonl"),
	} {
		if before[rel] != after[rel] {
			t.Fatalf("status mutated %s (before=%q after=%q)", rel, before[rel], after[rel])
		}
	}
}
