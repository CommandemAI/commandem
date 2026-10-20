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
