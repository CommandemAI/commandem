package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/cliupdate"
)

func TestSetupHealthDoctorSharesOneReadOnlyReport(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX free-status fixtures; Windows-native status commands not qualified")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "commandem")
	binDir := filepath.Join(c.home, "fake-bin")
	delivery := filepath.Join(c.home, "delivery")
	defaultHome := filepath.Join(c.home, "default-codex")
	workHome := filepath.Join(c.home, "named-codex")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(supportDir, 0700); err != nil {
		t.Fatal(err)
	}
	registry, err := json.Marshal(map[string]any{"profiles": []map[string]any{{"name": "work", "home": workHome, "managed": true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(supportDir, "codex_accounts.json"), registry, 0600); err != nil {
		t.Fatal(err)
	}
	receipt := `{"agent":"codex","account":"work","account_source":"flag","reason":"invalid api key synthetic-private-detail","finished_at":"` + time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(supportDir, "receipts.jsonl"), []byte(receipt), 0600); err != nil {
		t.Fatal(err)
	}
	codex := `#!/bin/sh
printf 'codex:%s\n' "$CODEX_HOME" >> "$HEALTH_DELIVERY"
[ "$1 $2" = 'login status' ] || exit 91
printf 'Logged in using ChatGPT\n'
`
	claude := `#!/bin/sh
printf 'claude:%s\n' "$*" >> "$HEALTH_DELIVERY"
[ "$1 $2 $3" = 'auth status --json' ] || exit 92
printf '{"loggedIn":true,"subscriptionType":"max","email":"synthetic-private@example.invalid"}'
`
	for name, body := range map[string]string{"codex": codex, "claude": claude, "gh": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	before := setupReadTree777(t, c.home, delivery)
	out, stderr, code := c.runEnv([]string{"COMMANDEM_HOME=" + supportDir, "COMMANDEM_CODEX_BIN=" + filepath.Join(binDir, "codex"), "COMMANDEM_CLAUDE_BIN=" + filepath.Join(binDir, "claude"), "CODEX_HOME=" + defaultHome, "PATH=" + binDir + ":/usr/bin:/bin", "HEALTH_DELIVERY=" + delivery, "COMMANDEM_NO_STASH_GUARD=", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1"}, "doctor", "--deps", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("doctor failed code=%d stderr=%s", code, stderr)
	}
	var report struct {
		Deps []struct {
			Name, Status, Detail string
			Required             bool
		} `json:"deps"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	var accounts, openai bool
	for _, row := range report.Deps {
		if row.Name == "agent-accounts" {
			accounts = true
			if row.Required || row.Status != "warn" {
				t.Fatal("optional profile attention became a hard requirement")
			}
		}
		if row.Name == "openai" {
			openai = true
			if row.Status != "ok" || !strings.Contains(row.Detail, "OPENAI_API_KEY") {
				t.Fatal("default healthy profile or independent HTTP disclosure lost")
			}
		}
	}
	if !accounts || !openai {
		t.Fatal("required additive account/default-Codex projections absent")
	}
	got, err := os.ReadFile(delivery)
	if err != nil {
		t.Fatal("INVALID free status commands not delivered")
	}
	calls := strings.Split(strings.TrimSpace(string(got)), "\n")
	sort.Strings(calls)
	want := []string{"claude:auth status --json", "codex:" + defaultHome, "codex:" + workHome}
	sort.Strings(want)
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("free probes were duplicated, misrouted or spent: call_count=%d", len(calls))
	}
	after := setupReadTree777(t, c.home, delivery)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("doctor wrote outside declared delivery receipt")
	}
	if strings.Contains(out+stderr, "synthetic-private-detail") || strings.Contains(out+stderr, "synthetic-private@example.invalid") {
		t.Fatal("private native/receipt detail escaped")
	}
}

// TestSetupHealthClisSharesGeminiEvidence is the clis-side half of Mission
// 777 G5 (t-62a89c22; reconciliation finding "clis not routed through
// setupstate"). Codex's clis note already reused the shared setupstate
// collector; gemini's canary did not, so `clis` stayed silent about a gemini
// account whose last REAL run failed authentication while `setup --json`
// and doctor's aggregate "agent-accounts" row both already surfaced it from
// the SAME receipts.jsonl evidence -- the three surfaces disagreeing on one
// fact. This drives the real compiled binary (`clis --json`) end to end on a
// hermetic HOME: a fixed gemini auth-failure receipt, no gemini binary at
// all, and an outbound-HTTP tripwire (an unroutable proxy) that fails fast
// instead of silently reaching the real npm registry, so the run stays
// hermetic AND proves no agent CLI is probed more than once.
func TestSetupHealthClisSharesGeminiEvidence(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake native-status executables; Windows-native fixtures not qualified")
	}
	c := newCLI(t)
	supportDir := filepath.Join(c.home, "commandem")
	binDir := filepath.Join(c.home, "fake-bin")
	delivery := filepath.Join(c.home, "delivery")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(supportDir, 0700); err != nil {
		t.Fatal(err)
	}
	receipt := `{"agent":"gemini","account":"default","account_source":"flag","reason":"invalid api key synthetic-private-detail","finished_at":"` +
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339) + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(supportDir, "receipts.jsonl"), []byte(receipt), 0600); err != nil {
		t.Fatal(err)
	}
	// Each fake records every call; only documented free probes are accepted.
	// A paid Claude prompt is an explicit fixture failure, never a canary.
	codex := `#!/bin/sh
printf 'codex %s\n' "$*" >> "$HEALTH_DELIVERY"
case "$1" in
--version) printf 'codex-cli 0.1.0\n' ;;
login) printf 'Logged in using ChatGPT\n' ;;
esac
`
	claude := `#!/bin/sh
printf 'claude %s\n' "$*" >> "$HEALTH_DELIVERY"
case "$1" in
--version) printf '2.1.0 (Claude Code)\n' ;;
-p) exit 93 ;;
*) exit 94 ;;
esac
`
	for name, body := range map[string]string{"codex": codex, "claude": claude, "gh": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	// Maintenance leases now belong to the tracking read path. Establish all
	// unfiltered declared-target lock bookkeeping before the exact tree snapshot;
	// the command itself must still leave every snapshotted entry unchanged.
	maintenanceRoot, err := cliupdate.PrepareMaintenanceRoot(supportDir)
	if err != nil {
		t.Fatalf("INVALID private maintenance root: %v", err)
	}
	for _, target := range clitracking.Registry() {
		if target.Binary == "" {
			continue
		}
		lease, err := cliupdate.AcquireLaunch(maintenanceRoot, target.ID)
		if err != nil {
			t.Fatalf("INVALID declared-target private bookkeeping: %v", err)
		}
		if err := lease.Close(); err != nil {
			t.Fatalf("INVALID private bookkeeping close: %v", err)
		}
	}
	before := setupReadTree777(t, c.home, delivery)
	out, stderr, code := c.runEnv([]string{
		"COMMANDEM_HOME=" + supportDir,
		"COMMANDEM_CODEX_BIN=" + filepath.Join(binDir, "codex"),
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(binDir, "claude"),
		// Explicit invalid overrides fail closed instead of searching system
		// fallback prefixes, so this missing-Gemini fixture cannot probe a
		// real Gemini/Grok/Antigravity installation outside the private HOME.
		"COMMANDEM_GEMINI_BIN=" + filepath.Join(binDir, "missing-gemini"),
		"COMMANDEM_GROK_BIN=" + filepath.Join(binDir, "missing-grok"),
		"COMMANDEM_ANTIGRAVITY_BIN=" + filepath.Join(binDir, "missing-agy"),
		"GEMINI_API_KEY=fixture-key-not-sent-anywhere",
		"PATH=" + binDir + ":/usr/bin:/bin",
		"HEALTH_DELIVERY=" + delivery,
		// Keep the existing explicit guard override; only free probes are
		// accepted above, and the complete tree assertion remains unchanged.
		"COMMANDEM_NO_STASH_GUARD=1",
		"COMMANDEM_NO_ROADMAP_AUTOSYNC=1",
		// Outbound-HTTP tripwire: an unroutable proxy makes clis's npm
		// latest-version lookup fail FAST (connection refused) instead of
		// reaching the real registry, keeping this test hermetic without
		// disabling the version check the production code actually runs.
		"HTTPS_PROXY=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1",
		"HTTP_PROXY=http://127.0.0.1:1", "http_proxy=http://127.0.0.1:1",
	}, "clis", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("clis failed code=%d stderr=%s out=%s", code, stderr, out)
	}
	var report struct {
		CLIs []struct {
			Name, Installed, Latest, Note string
			Behind                        bool
		} `json:"clis"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	var gemini, codexRow, claudeRow bool
	for _, row := range report.CLIs {
		switch row.Name {
		case "gemini":
			gemini = true
			if !strings.Contains(row.Note, "default") || !strings.Contains(row.Note, "last real use failed authentication") {
				t.Fatalf("gemini note=%q, want the receipt-backed auth-failure evidence surfaced", row.Note)
			}
			if strings.Contains(row.Note, "synthetic-private-detail") {
				t.Fatal("private receipt detail escaped into clis output")
			}
		case "codex":
			codexRow = true
		case "claude":
			claudeRow = true
		}
		if row.Behind || row.Latest != "" {
			t.Fatalf("%s: latest=%q behind=%v, want the proxy tripwire to have blocked the npm lookup", row.Name, row.Latest, row.Behind)
		}
	}
	if !gemini || !codexRow || !claudeRow {
		t.Fatal("expected claude/codex/gemini rows all present")
	}
	got, err := os.ReadFile(delivery)
	if err != nil {
		t.Fatal("INVALID fake native commands never received treatment")
	}
	calls := strings.Split(strings.TrimSpace(string(got)), "\n")
	sort.Strings(calls)
	want := []string{
		"claude --version",
		"codex --version", "codex login status",
	}
	sort.Strings(want)
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("native calls = %v, want each exactly once (no duplicate probes): %v", calls, want)
	}
	after := setupReadTree777(t, c.home, delivery)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("clis wrote outside declared delivery receipt")
	}
	if strings.Contains(out+stderr, "synthetic-private-detail") {
		t.Fatal("private receipt detail escaped")
	}
}
