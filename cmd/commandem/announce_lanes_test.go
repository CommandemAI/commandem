package main

// Current-API CLI baseline only. No future chatlanes symbol, real ledger,
// external command, process inspection, socket, or provider is used.
import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const chatLanesLegacyFixture = `[
 {"pid":4101,"lstart":"Mon Oct 12 10:00:00 2026","project":"legacy-main","agent":"claude","ownerPid":4201,"ownerLstart":"Mon Oct 12 09:00:00 2026","preferenceKey":"legacy-main\u0001secondary"},
 {"pid":4102,"lstart":"Mon Oct 12 10:01:00 2026","project":"legacy-tab","agent":"codex"}
]`
const chatLanesNewFixture = `[
 {"pid":5101,"lstart":"Thu Oct 15 10:00:00 2026","project":"explicit-busy","agent":"claude","ownerPid":5201,"ownerLstart":"Thu Oct 15 09:00:00 2026","preferenceKey":"tab-busy","address":"claude@11111111-1111-4111-8111-111111111111","session_id":"provider-session-busy","state":"busy","last_turn_end":"2026-10-15T12:00:00Z","preview":"busy preview","future_writer":{"ignored":true}},
 {"pid":5102,"lstart":"Thu Oct 15 10:01:00 2026","project":"explicit-idle","agent":"codex","ownerPid":5201,"ownerLstart":"Thu Oct 15 09:00:00 2026","preferenceKey":"tab-idle","address":"codex@22222222-2222-4222-8222-222222222222","session_id":"provider-session-idle","state":"idle","last_turn_end":"2026-10-15T12:01:00Z","preview":"idle preview"},
 {"pid":5103,"lstart":"Thu Oct 15 10:02:00 2026","project":"explicit-approval","agent":"api:TeamCase.v2","ownerPid":5201,"ownerLstart":"Thu Oct 15 09:00:00 2026","preferenceKey":"tab-approval","address":"api:TeamCase.v2@33333333-3333-4333-8333-333333333333","session_id":"provider-session-approval","state":"awaiting-approval","last_turn_end":"2026-10-15T12:02:00Z","preview":"approval preview"},
 {"pid":5101,"lstart":"Thu Oct 15 10:00:00 2026","project":"explicit-busy","agent":"claude","ownerPid":5201,"ownerLstart":"Thu Oct 15 09:00:00 2026","preferenceKey":"tab-busy","address":"claude@11111111-1111-4111-8111-111111111111","session_id":"provider-session-busy","state":"busy","last_turn_end":"2026-10-15T12:00:00Z","preview":"busy preview","future_writer":{"ignored":true}}
]`

type chatLanesFixture struct{ home, support, ledger string }

func chatLanesCLIIsolate(t *testing.T) chatLanesFixture {
	t.Helper()
	// Fixtures use made-up pids; liveness pruning is tested on its own.
	prevAlive := announceLaneAlive
	announceLaneAlive = func(int64, string) bool { return true }
	t.Cleanup(func() { announceLaneAlive = prevAlive })
	home := t.TempDir()
	f := chatLanesFixture{home: home, support: filepath.Join(home, "support")}
	f.ledger = filepath.Join(f.support, "chat_processes.json")
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": f.support, "POLARIS_HOME": "",
		"XDG_DATA_HOME": filepath.Join(home, "xdg-data"), "XDG_CONFIG_HOME": filepath.Join(home, "xdg-config"), "LOCALAPPDATA": filepath.Join(home, "local-app-data"), "APPDATA": filepath.Join(home, "app-data"),
		"COMMANDEM_NO_DOTENV": "1", "POLARIS_NO_DOTENV": "1", "COMMANDEM_AGENT_RUN": "", "COMMANDEM_PLUGIN": "",
		"COMMANDEM_CHAT_AGENT": "claude", "COMMANDEM_CHAT_ADDRESS": "codex@aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "COMMANDEM_CHAT_PROJECT": "ambient-must-not-be-inferred",
		"NO_COLOR": "1", "COMMANDEM_COLOR": "never", "COMMANDEM_LANG": "en",
	} {
		t.Setenv(key, value)
	}
	// Bare external command lookup cannot reach the operator's PATH.
	emptyBin := filepath.Join(home, "empty-bin")
	if err := os.Mkdir(emptyBin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", emptyBin)
	return f
}
func chatLanesWrite(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
func (f chatLanesFixture) seed(t *testing.T, raw string) {
	t.Helper()
	chatLanesWrite(t, f.ledger, []byte(raw))
	chatLanesWrite(t, filepath.Join(f.support, "announce", "untouched.json"), []byte("synthetic malformed announce canary"))
	chatLanesWrite(t, filepath.Join(f.support, "announce_receipts", "untouched.json"), []byte("synthetic malformed receipt canary"))
}

type chatLanesTreeNode struct {
	Mode     fs.FileMode
	Modified int64
	Digest   [32]byte
	Link     string
}

func chatLanesTree(t *testing.T, root string) map[string]chatLanesTreeNode {
	t.Helper()
	result := map[string]chatLanesTreeNode{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		node := chatLanesTreeNode{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			node.Digest = sha256.Sum256(raw)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			node.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		result[filepath.ToSlash(rel)] = node
		return nil
	})
	if err != nil {
		t.Fatalf("INVALID private tree fixture: %v", err)
	}
	return result
}
func chatLanesTreeUnchanged(t *testing.T, root string, before map[string]chatLanesTreeNode) {
	t.Helper()
	after := chatLanesTree(t, root)
	if !reflect.DeepEqual(before, after) {
		t.Error("read mode changed private HOME/support tree membership, bytes, mode, or modification time")
	}
}

type chatLanesCommandResult struct {
	code                         int
	stdout, stderr, commandError string
}

func chatLanesRun(t *testing.T, actualExecute bool, args ...string) chatLanesCommandResult {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errOut, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer errOut.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errOut
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	result := chatLanesCommandResult{}
	if actualExecute {
		result.code = execute(args)
	} else {
		root := newRootCmd()
		root.SetArgs(args)
		runErr := root.Execute()
		if runErr != nil {
			result.commandError = runErr.Error()
			result.code = 2
			var exit *exitErr
			if errors.As(runErr, &exit) {
				result.code = exit.code
			}
		}
	}
	read := func(file *os.File) string {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	result.stdout, result.stderr = read(out), read(errOut)
	t.Logf("CHAT_LANES_COMMAND actual_execute=%t exit=%d command_error=%q stdout_bytes=%d stderr_bytes=%d", actualExecute, result.code, result.commandError, len(result.stdout), len(result.stderr))
	return result
}

type chatLanesSnapshot struct {
	SchemaVersion int                          `json:"schema_version"`
	SourceStatus  string                       `json:"source_status"`
	Lanes         []map[string]json.RawMessage `json:"lanes"`
	Warnings      []json.RawMessage            `json:"warnings"`
	Limits        []string                     `json:"limits"`
}

func chatLanesDecode(t *testing.T, r chatLanesCommandResult, status string) chatLanesSnapshot {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("read mode did not reach success contract: exit=%d command_error=%q stderr=%s", r.code, r.commandError, r.stderr)
	}
	if strings.TrimSpace(r.stderr) != "" {
		t.Errorf("healthy read wrote stderr: %s", r.stderr)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(r.stdout), &keys); err != nil || keys == nil {
		t.Fatalf("named snapshot object missing: %v stdout=%q", err, r.stdout)
	}
	for _, key := range []string{"schema_version", "source_status", "lanes", "warnings", "limits"} {
		if _, ok := keys[key]; !ok {
			t.Errorf("snapshot key %q missing", key)
		}
	}
	var snapshot chatLanesSnapshot
	if err := json.Unmarshal([]byte(r.stdout), &snapshot); err != nil {
		t.Fatalf("snapshot decode: %v", err)
	}
	if snapshot.SchemaVersion != 1 || snapshot.SourceStatus != status || snapshot.Lanes == nil || snapshot.Warnings == nil || len(snapshot.Limits) == 0 {
		t.Errorf("snapshot metadata/array/null contract: schema=%d status=%q lanes_nil=%v warnings_nil=%v limits=%v", snapshot.SchemaVersion, snapshot.SourceStatus, snapshot.Lanes == nil, snapshot.Warnings == nil, snapshot.Limits)
	}
	return snapshot
}
func chatLanesString(t *testing.T, row map[string]json.RawMessage, key string) string {
	t.Helper()
	raw, ok := row[key]
	if !ok {
		t.Errorf("row key %q missing", key)
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Errorf("row %s is not string: %v", key, err)
	}
	return value
}
func chatLanesNull(t *testing.T, row map[string]json.RawMessage, key string) {
	t.Helper()
	raw, ok := row[key]
	if !ok || !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		t.Errorf("unknown %s must be explicit null, got %s", key, raw)
	}
}
func chatLanesInt(t *testing.T, row map[string]json.RawMessage, key string, want int64) {
	t.Helper()
	var got int64
	if err := json.Unmarshal(row[key], &got); err != nil || got != want {
		t.Errorf("legacy %s=%s want %d err=%v", key, row[key], want, err)
	}
}

func TestAnnounceLanesLegacyJSONReadOnly(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, chatLanesLegacyFixture)
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	snapshot := chatLanesDecode(t, chatLanesRun(t, false, "announce", "--lanes", "--json"), "available")
	if len(snapshot.Lanes) != 2 {
		t.Fatalf("legacy rows=%d want2", len(snapshot.Lanes))
	}
	first := snapshot.Lanes[0]
	chatLanesInt(t, first, "pid", 4101)
	chatLanesInt(t, first, "ownerPid", 4201)
	for key, want := range map[string]string{"lstart": "Mon Oct 12 10:00:00 2026", "project": "legacy-main", "agent": "claude", "ownerLstart": "Mon Oct 12 09:00:00 2026", "preferenceKey": "legacy-main\x01secondary"} {
		if got := chatLanesString(t, first, key); got != want {
			t.Errorf("legacy %s changed: got%q want%q", key, got, want)
		}
	}
	for _, row := range snapshot.Lanes {
		if chatLanesString(t, row, "state") != "unknown" {
			t.Error("legacy process identity inferred a turn state")
		}
		for _, key := range []string{"address", "session_id", "last_turn_end", "preview"} {
			chatLanesNull(t, row, key)
		}
	}
	for _, key := range []string{"ownerPid", "ownerLstart", "preferenceKey"} {
		chatLanesNull(t, snapshot.Lanes[1], key)
	}
	if strings.Contains(string(snapshot.Lanes[0]["address"]), "aaaaaaaa") {
		t.Error("ambient sender address leaked into ledger")
	}
}
func TestAnnounceLanesAdditiveJSONReadOnly(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, chatLanesNewFixture)
	before := chatLanesTree(t, f.home)
	defer chatLanesTreeUnchanged(t, f.home, before)
	snapshot := chatLanesDecode(t, chatLanesRun(t, false, "announce", "--lanes", "--json"), "available")
	if len(snapshot.Lanes) != 4 {
		t.Fatalf("additive/duplicate observations=%d want4", len(snapshot.Lanes))
	}
	var expected []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(chatLanesNewFixture), &expected); err != nil {
		t.Fatal(err)
	}
	for i, row := range snapshot.Lanes {
		for _, key := range []string{"pid", "lstart", "project", "agent", "ownerPid", "ownerLstart", "preferenceKey", "address", "session_id", "state", "last_turn_end", "preview"} {
			var got, want any
			if err := json.Unmarshal(row[key], &got); err != nil {
				t.Errorf("row%d missing/malformed %s: %v", i, key, err)
			}
			if err := json.Unmarshal(expected[i][key], &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("row%d %s changed: got=%v want=%v", i, key, got, want)
			}
		}
	}
	if len(snapshot.Warnings) != 0 {
		t.Errorf("future fields or valid explicit metadata generated warnings: %s", snapshot.Warnings)
	}
}
