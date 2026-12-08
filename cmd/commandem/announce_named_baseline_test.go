package main

// These controls drive only the existing Cobra entrypoint and private files.
// They compile on the pre-name source: no future named-store API is referenced.
// Stored notes prove durable tab targeting, not delivery to a provider process.
import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
)

const namedBaselineProject = "mailbox-fixture"
const namedBaselineKey = namedBaselineProject + "\x01tab-one"
const namedBaselineAddressA = "codex@11111111-1111-4111-8111-111111111111"
const namedBaselineAddressB = "codex@22222222-2222-4222-8222-222222222222"

func namedBaselineFixture(t *testing.T) chatLanesFixture {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	f := chatLanesCLIIsolate(t)
	// Explicit sender avoids importing the enclosing agent's session identity.
	t.Setenv("COMMANDEM_CHAT_AGENT", "")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
	t.Setenv("COMMANDEM_CHAT_PROJECT", "")
	registerForTest(t, namedBaselineProject, f.home)
	registry := map[string]any{
		"schema_version": 1,
		"bindings": []map[string]any{{
			"name": "alpha", "project": namedBaselineProject,
			"preference_key": namedBaselineKey,
			"created_at":     "2026-10-25T00:00:00Z",
		}},
	}
	raw, err := json.Marshal(registry)
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, filepath.Join(f.support, "announce_names.json"), raw)
	return f
}

func namedBaselineLedger(t *testing.T, f chatLanesFixture, address string) {
	t.Helper()
	rows := []map[string]any{}
	if address != "" {
		rows = append(rows, map[string]any{
			"pid": os.Getpid(), "lstart": namedBaselineBirth(t, os.Getpid()),
			"project": namedBaselineProject, "agent": "codex",
			"preferenceKey": namedBaselineKey, "address": address,
			"state": "idle",
		})
	}
	if address == namedBaselineAddressB {
		rows = append(rows, map[string]any{
			"pid": os.Getppid(), "lstart": namedBaselineBirth(t, os.Getppid()),
			"project": namedBaselineProject, "agent": "codex",
			"preferenceKey": namedBaselineProject + "\x01other-tab", "address": namedBaselineAddressA,
			"state": "idle",
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, f.ledger, raw)
}

func namedBaselineBirth(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func namedBaselineStage(t *testing.T, message string, wantAddress ...string) string {
	t.Helper()
	r := chatLanesRun(t, false, "announce", "--to", "@alpha", "--from", "claude",
		"--yes", "--json", namedBaselineProject, message)
	if r.code != 0 {
		t.Fatalf("MISSING_DURABLE_NAMED_LANE: real announce rejected a registered durable tab name: exit=%d stderr=%q", r.code, r.stderr)
	}
	var output struct {
		Staged      int      `json:"staged"`
		IDs         []string `json:"ids"`
		LiveAddress string   `json:"live_address"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &output); err != nil {
		t.Fatalf("named announce did not return clean JSON: %v", err)
	}
	if output.Staged != 1 || len(output.IDs) != 1 || filepath.Base(output.IDs[0]) != output.IDs[0] || output.IDs[0] == "." {
		t.Fatalf("named announce must stage exactly one safe pending id: %+v", output)
	}
	if len(wantAddress) == 1 && output.LiveAddress != wantAddress[0] {
		t.Fatalf("resolved live address = %q, want %q", output.LiveAddress, wantAddress[0])
	}
	return output.IDs[0]
}

func namedBaselineStored(t *testing.T, f chatLanesFixture, id, message string) {
	t.Helper()
	path := filepath.Join(f.support, "announce_named", id+".json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("named note must be a private regular pending file: info=%v error=%v", info, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		SchemaVersion    int       `json:"schema_version"`
		ID               string    `json:"id"`
		Name             string    `json:"name"`
		Project          string    `json:"project"`
		PreferenceKey    string    `json:"preference_key"`
		Message          string    `json:"message"`
		Outcome          string    `json:"outcome"`
		CreatedAt        time.Time `json:"created_at"`
		ExpiresAt        time.Time `json:"expires_at"`
		RecipientAddress string    `json:"recipient_address"`
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if record.SchemaVersion != 1 || record.ID != id || record.Name != "alpha" || record.Project != namedBaselineProject || record.PreferenceKey != namedBaselineKey || record.Message != message || record.Outcome != "stored" {
		t.Fatalf("durable record lost its exact named tab/message/stored contract: %+v", record)
	}
	if record.CreatedAt.IsZero() || record.ExpiresAt.Sub(record.CreatedAt) != 7*24*time.Hour || record.RecipientAddress != "" || strings.Contains(string(raw), namedBaselineAddressA) || strings.Contains(string(raw), namedBaselineAddressB) {
		t.Fatal("stored note must have a seven-day lifetime and must not bind an observed session address")
	}
	legacy, err := announce.List()
	if err != nil || len(legacy) != 0 {
		t.Fatalf("named note leaked into the legacy skip-and-delete queue: count=%d error=%v", len(legacy), err)
	}
}

func TestAnnounceNamedOfflineRefusesStaging(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, "")
	r := chatLanesRun(t, false, "announce", "--to", "@alpha", "--from", "claude",
		"--yes", "--json", namedBaselineProject, "SYNTHETIC_OFFLINE_NOTE")
	if r.code == 0 || !strings.Contains(r.stderr, "offline or ambiguous") {
		t.Fatalf("offline named send must fail explicitly: exit=%d stderr=%q", r.code, r.stderr)
	}
	if records, err := announce.ListNamed(); err != nil || len(records) != 0 {
		t.Fatalf("offline named send staged a note: records=%d err=%v", len(records), err)
	}
}

func TestAnnounceNamedRestartKeepsStableTabBaseline(t *testing.T) {
	f := namedBaselineFixture(t)
	registryPath := filepath.Join(f.support, "announce_names.json")
	before, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	namedBaselineLedger(t, f, namedBaselineAddressA)
	first := namedBaselineStage(t, "SYNTHETIC_BEFORE_RESTART", namedBaselineAddressA)
	namedBaselineLedger(t, f, namedBaselineAddressB)
	second := namedBaselineStage(t, "SYNTHETIC_AFTER_RESTART", namedBaselineAddressB)
	if first == second {
		t.Fatal("distinct messages must have distinct durable pending ids")
	}
	namedBaselineStored(t, f, first, "SYNTHETIC_BEFORE_RESTART")
	namedBaselineStored(t, f, second, "SYNTHETIC_AFTER_RESTART")
	after, err := os.ReadFile(registryPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("staging through a restarted ledger must not rewrite a durable name binding")
	}
}

func TestAnnounceNamedExactSessionLegacyHealthyBaseline(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressB)
	r := chatLanesRun(t, false, "announce", "--to", namedBaselineAddressA, "--from", "claude",
		"--yes", "--json", namedBaselineProject, "SYNTHETIC_EXACT_NOTE")
	if r.code != 0 {
		t.Fatalf("healthy exact-session staging refused: exit=%d stderr=%q", r.code, r.stderr)
	}
	legacy, err := announce.List()
	if err != nil || len(legacy) != 1 || legacy[0].To != namedBaselineAddressA || legacy[0].Draft || legacy[0].Message != "SYNTHETIC_EXACT_NOTE" {
		t.Fatalf("exact UUID must retain legacy staging without redirecting to replacement: records=%+v error=%v", legacy, err)
	}
	entries, err := os.ReadDir(filepath.Join(f.support, "announce_named"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("exact-session staging must not enter the durable named mailbox")
	}
}
