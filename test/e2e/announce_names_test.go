package e2e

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
)

func liveNamedFixtureRow(t *testing.T, project, key, address string) map[string]any {
	t.Helper()
	pid := os.Getpid()
	ps := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	ps.Env = []string{"LC_ALL=C"}
	birth, err := ps.Output()
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"pid": pid, "lstart": strings.TrimSpace(string(birth)),
		"project": project, "agent": "codex", "preferenceKey": key, "address": address, "state": "idle"}
}

func writeLiveNamedFixture(t *testing.T, support, project, key, address string) {
	t.Helper()
	rows := []map[string]any{liveNamedFixtureRow(t, project, key, address)}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), string(raw))
}

// This exercises real CLI processes and private files. Replacing a synthetic
// ledger witnesses stable tab projection, not actual App restart or delivery.
func TestAnnounceNamedLifecycleRealBinary(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "named-fixture"
	const key = project + "\x01tab:two"
	const addressA = "codex@11111111-1111-4111-8111-111111111111"
	const addressB = "codex@22222222-2222-4222-8222-222222222222"
	const message = "SYNTHETIC_NAMED_BINARY_PRIVATE_BODY"
	support := filepath.Join(c.home, "named-support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1"}
	run := func(args ...string) string {
		t.Helper()
		out, errb, code := c.runEnv(env, args...)
		if code != 0 || strings.TrimSpace(errb) != "" {
			t.Fatalf("%v: exit=%d stderr=%q", args, code, errb)
		}
		return out
	}
	repo := c.gitRepo(project)
	run("add", repo)
	ledger := func(address, preference string) {
		t.Helper()
		rows := []map[string]any{}
		if address != "" {
			rows = append(rows, liveNamedFixtureRow(t, project, preference, address))
		}
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), string(raw))
	}
	ledger(addressA, key)
	run("announce", "name", "set", "alpha", addressA, "--json")
	bindingPath := filepath.Join(support, "announce_names.json")
	binding, err := os.ReadFile(bindingPath)
	if err != nil {
		t.Fatal(err)
	}
	ledger("", "")
	if _, stderr, code := c.runEnv(env, "announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", project, message); code != 1 || !strings.Contains(stderr, "is offline") {
		t.Fatalf("offline send: exit=%d stderr=%q", code, stderr)
	}
	ledger(addressB, key)
	var staged struct {
		Staged int      `json:"staged"`
		IDs    []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(run("announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", project, message)), &staged); err != nil {
		t.Fatal(err)
	}
	if staged.Staged != 1 || len(staged.IDs) != 1 || filepath.Base(staged.IDs[0]) != staged.IDs[0] {
		t.Fatalf("one safe pending ID required: %+v", staged)
	}
	pendingPath := filepath.Join(support, "announce_named", staged.IDs[0]+".json")
	pending, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatal(err)
	}
	var note map[string]any
	if err := json.Unmarshal(pending, &note); err != nil {
		t.Fatal(err)
	}
	created, err := time.Parse(time.RFC3339Nano, note["created_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	expires, err := time.Parse(time.RFC3339Nano, note["expires_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if note["outcome"] != "stored" || note["preference_key"] != key || note["project"] != project || note["message"] != message || expires.Sub(created) != 7*24*time.Hour || note["recipient_address"] != nil {
		t.Fatalf("durable exact-tab record invalid: %s", pending)
	}
	history := func(outcome, reason string) {
		t.Helper()
		out := run("announce", "--history", "--json")
		if strings.Contains(out, message) || strings.Contains(out, `"message"`) || strings.Contains(out, `"options"`) {
			t.Fatal("history exposed payload fields")
		}
		var response struct {
			Receipts []struct {
				ID      string `json:"id"`
				Outcome string `json:"outcome"`
				Reason  string `json:"reason"`
			} `json:"receipts"`
		}
		if err := json.Unmarshal([]byte(out), &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Receipts) != 1 || response.Receipts[0].ID != staged.IDs[0] || response.Receipts[0].Outcome != outcome || response.Receipts[0].Reason != reason {
			t.Fatalf("unexpected named history: %s", out)
		}
	}
	history("stored", "named_mailbox_stored")
	ledger(addressB, key)
	var projection struct {
		Lanes []struct {
			Address       string   `json:"address"`
			PreferenceKey string   `json:"preferenceKey"`
			Names         []string `json:"names"`
		} `json:"lanes"`
	}
	if err := json.Unmarshal([]byte(run("announce", "--lanes", "--json")), &projection); err != nil {
		t.Fatal(err)
	}
	if len(projection.Lanes) != 1 || projection.Lanes[0].Address != addressB || projection.Lanes[0].PreferenceKey != key || len(projection.Lanes[0].Names) != 1 || projection.Lanes[0].Names[0] != "alpha" {
		t.Fatalf("name did not follow exact tab projection: %+v", projection)
	}
	for path, expected := range map[string][]byte{bindingPath: binding, pendingPath: pending} {
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(after, expected) {
			t.Fatalf("inspection changed %s", filepath.Base(path))
		}
	}
	ledger(addressB, key+"-different")
	_, _, code := c.runEnv(env, "announce", "name", "set", "alpha", addressB, "--json")
	if code == 0 {
		t.Fatal("existing alias silently rebound to another tab")
	}
	after, err := os.ReadFile(bindingPath)
	if err != nil || !bytes.Equal(after, binding) {
		t.Fatal("refused rebind changed name binding")
	}
	// A synthetic content-free uncertain record tests the CLI wire reader only.
	// It is not evidence that a transport was attempted or completed.
	note["outcome"] = "uncertain"
	note["recipient_address"] = addressB
	note["resolved_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	delete(note, "message")
	delete(note, "options")
	uncertain, err := json.Marshal(note)
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, pendingPath, string(uncertain))
	history("uncertain", "named_delivery_uncertain")
	after, err = os.ReadFile(pendingPath)
	if err != nil || !bytes.Equal(after, uncertain) {
		t.Fatal("history rewrote uncertain durable claim")
	}
	// Legacy exact A stays exact A even though B was observed for the tab.
	run("announce", "--to", addressA, "--from", "claude", "--yes", "--json", project, "SYNTHETIC_LEGACY_EXACT")
	entries, err := os.ReadDir(filepath.Join(support, "announce"))
	if err != nil {
		t.Fatal(err)
	}
	var legacy []map[string]any
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(support, "announce", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var record map[string]any
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatal(err)
		}
		legacy = append(legacy, record)
	}
	if len(legacy) != 1 || legacy[0]["to"] != addressA || legacy[0]["draft"] == true {
		t.Fatalf("legacy exact staging was redirected: %+v", legacy)
	}
}

// An old registry bound the primary tab to the bare pane key. The name must
// keep resolving after the ledger moves to "<pane>\x01tab:0", and two live
// tabs on that key must be named in the refusal instead of "offline or
// ambiguous".
func TestAnnounceNamedPrimaryTabKeyCompatAndAmbiguity(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("private nofollow named storage supports only macOS and Linux")
	}
	t.Parallel()
	c := newCLI(t)
	const project = "primary-fixture"
	const addressA = "claude@11111111-1111-4111-8111-111111111111"
	const addressB = "claude@22222222-2222-4222-8222-222222222222"
	support := filepath.Join(c.home, "primary-support")
	emptyBin := filepath.Join(c.home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_HOME=" + support, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "PATH=" + emptyBin, "NO_COLOR=1"}
	if err := os.MkdirAll(support, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, errb, code := c.runEnv(env, "add", c.gitRepo(project)); code != 0 {
		t.Fatalf("add: %d %s", code, errb)
	}
	registry := `{"schema_version":2,"bindings":[{"name":"alpha","project":"` + project + `","preference_key":"` + project + `","lane_key":"` + project + `","created_at":"2026-10-24T12:00:00Z"}]}`
	announceLanesBinaryWrite(t, filepath.Join(support, "announce_names.json"), registry)
	ledger := func(rows ...map[string]any) {
		t.Helper()
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		announceLanesBinaryWrite(t, filepath.Join(support, "chat_processes.json"), string(raw))
	}
	// One live tab under the new key reaches the old bare-key name.
	ledger(liveNamedFixtureRow(t, project, project+"\x01tab:0", addressA))
	if out, errb, code := c.runEnv(env, "announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", project, "SYNTHETIC_PRIMARY"); code != 0 {
		t.Fatalf("tab:0 row did not resolve the bare-key name: exit=%d out=%q stderr=%q", code, out, errb)
	}
	// An old-form row and a new-form row are two tabs on one key.
	rowB := liveNamedFixtureRow(t, project, project, addressB)
	rowB["state"] = ""
	ledger(liveNamedFixtureRow(t, project, project+"\x01tab:0", addressA), rowB)
	_, stderr, code := c.runEnv(env, "announce", "--to", "@alpha", "--from", "claude", "--yes", "--json", project, "SYNTHETIC_PRIMARY_2")
	want := `lane key "` + project + `|tab:0" is ambiguous: matches 2 tabs (` + addressA + ` idle, ` + addressB + ` unknown); no note was stored.`
	if code != 1 || !strings.Contains(stderr, want) {
		t.Fatalf("ambiguity must name both tabs: exit=%d stderr=%q want substring %q", code, stderr, want)
	}
}
