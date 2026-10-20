package e2e

// Actual binary startup witness. Existing TestMain builds commandem; these
// fixtures use only private HOME/support roots and never create process or
// incognito cleanup markers. No server/listener/provider is involved.
import (
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

type announceLanesBinaryNode struct {
	Mode     fs.FileMode
	Modified int64
	Digest   [32]byte
	Link     string
}

func announceLanesBinaryTree(t *testing.T, root string) map[string]announceLanesBinaryNode {
	t.Helper()
	result := map[string]announceLanesBinaryNode{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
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
		node := announceLanesBinaryNode{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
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
	}); err != nil {
		t.Fatalf("INVALID private binary tree fixture: %v", err)
	}
	return result
}
func announceLanesBinaryWrite(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnnounceLanesBinaryStartupReadOnly(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, raw, status                string
		legacy, exists, invalid, guarded bool
	}{
		{name: "legacy-row-override", raw: `[{"pid":8101,"lstart":"Thu Oct 15 10:00:00 2026","project":"binary-private-legacy","agent":"claude"}]`, status: "available", exists: true},
		{name: "future-row-agent-plugin-read", raw: `[{"pid":8102,"lstart":"Thu Oct 15 10:01:00 2026","project":"binary-private-future","agent":"codex","address":"codex@44444444-4444-4444-8444-444444444444","session_id":"binary-provider-session","state":"idle","last_turn_end":"2026-10-15T12:03:00Z","preview":"private synthetic preview"}]`, status: "available", exists: true, guarded: true},
		{name: "missing-support-remains-absent", status: "missing"},
		{name: "invalid-source-no-repair", raw: `[{"PRIVATE_BINARY_BAD_LEDGER":`, exists: true, invalid: true},
		{name: "legacy-directory-no-migration", raw: `[{"pid":8103,"lstart":"Thu Oct 15 10:02:00 2026","project":"binary-private-legacy-directory","agent":"claude"}]`, status: "available", legacy: true, exists: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.legacy && runtime.GOOS != "darwin" {
				t.Skip("Polaris support migration is macOS-specific")
			}
			c := newCLI(t)
			supportDir := filepath.Join(c.home, "private-support")
			override := supportDir
			if tc.legacy {
				supportDir = filepath.Join(c.home, "Library", "Application Support", "polaris")
				override = ""
			}
			emptyBin := filepath.Join(c.home, "empty-bin")
			if err := os.Mkdir(emptyBin, 0o700); err != nil {
				t.Fatal(err)
			}
			ledger := filepath.Join(supportDir, "chat_processes.json")
			if tc.exists {
				announceLanesBinaryWrite(t, ledger, tc.raw)
				announceLanesBinaryWrite(t, filepath.Join(supportDir, "untouched.keep"), "synthetic unrelated canary")
			}
			agent, plugin := "", ""
			if tc.guarded {
				agent, plugin = "1", "1"
			}
			env := []string{"COMMANDEM_HOME=" + override, "POLARIS_HOME=", "USERPROFILE=" + c.home, "XDG_DATA_HOME=" + filepath.Join(c.home, "xdg-data"), "XDG_CONFIG_HOME=" + filepath.Join(c.home, "xdg-config"), "LOCALAPPDATA=" + filepath.Join(c.home, "local-app-data"), "APPDATA=" + filepath.Join(c.home, "app-data"), "PATH=" + emptyBin, "COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "NO_COLOR=1", "COMMANDEM_COLOR=never", "COMMANDEM_LANG=en", "COMMANDEM_AGENT_RUN=" + agent, "COMMANDEM_PLUGIN=" + plugin, "COMMANDEM_CHAT_AGENT=claude", "COMMANDEM_CHAT_ADDRESS=codex@aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "COMMANDEM_CHAT_PROJECT=must-not-infer"}
			before := announceLanesBinaryTree(t, c.home)
			defer func() {
				after := announceLanesBinaryTree(t, c.home)
				if !reflect.DeepEqual(before, after) {
					t.Error("actual binary main/execute read changed private HOME/support tree")
				}
			}()
			stdout, stderr, code := c.runEnv(env, "announce", "--lanes", "--json")
			t.Logf("CHAT_LANES_BINARY exit=%d stdout_bytes=%d stderr_bytes=%d source_fixture=%s", code, len(stdout), len(stderr), tc.name)
			if tc.invalid {
				if code == 0 || strings.TrimSpace(stdout) != "" || !strings.Contains(strings.ToLower(stderr), "lane") {
					t.Errorf("invalid source not refused cleanly: code=%d stdout=%q stderr=%q", code, stdout, stderr)
				}
				if strings.Contains(stdout+stderr, "PRIVATE_BINARY_BAD_LEDGER") {
					t.Error("binary source diagnostic exposed input")
				}
				return
			}
			if code != 0 {
				t.Fatalf("actual binary read failed (current unknown flag is semantic baseline RED): code=%d stderr=%s", code, stderr)
			}
			if strings.TrimSpace(stderr) != "" {
				t.Errorf("healthy binary inspection wrote stderr: %q", stderr)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal([]byte(stdout), &keys); err != nil || keys == nil {
				t.Fatalf("snapshot envelope: %v stdout=%q", err, stdout)
			}
			for _, key := range []string{"schema_version", "source_status", "lanes", "warnings", "limits"} {
				if _, ok := keys[key]; !ok {
					t.Errorf("snapshot key %q missing", key)
				}
			}
			var snapshot struct {
				SchemaVersion int                          `json:"schema_version"`
				SourceStatus  string                       `json:"source_status"`
				Lanes         []map[string]json.RawMessage `json:"lanes"`
				Warnings      []json.RawMessage            `json:"warnings"`
				Limits        []string                     `json:"limits"`
			}
			if err := json.Unmarshal([]byte(stdout), &snapshot); err != nil {
				t.Fatal(err)
			}
			if snapshot.SchemaVersion != 1 || snapshot.SourceStatus != tc.status || snapshot.Lanes == nil || snapshot.Warnings == nil || len(snapshot.Limits) == 0 {
				t.Errorf("binary envelope contract: schema=%d status=%q lanes_nil=%v warnings_nil=%v limits=%v", snapshot.SchemaVersion, snapshot.SourceStatus, snapshot.Lanes == nil, snapshot.Warnings == nil, snapshot.Limits)
			}
			wantRows := 0
			if tc.exists {
				wantRows = 1
			}
			if len(snapshot.Lanes) != wantRows {
				t.Fatalf("binary read private row count=%d want%d", len(snapshot.Lanes), wantRows)
			}
			if wantRows == 1 {
				var state string
				if err := json.Unmarshal(snapshot.Lanes[0]["state"], &state); err != nil {
					t.Fatal(err)
				}
				wantState := "unknown"
				if tc.guarded {
					wantState = "idle"
				}
				if state != wantState {
					t.Errorf("binary state=%q want%q", state, wantState)
				}
				if !tc.guarded && string(snapshot.Lanes[0]["address"]) != "null" {
					t.Error("legacy binary row inferred ambient lane address")
				}
				if tc.guarded && string(snapshot.Lanes[0]["address"]) != `"codex@44444444-4444-4444-8444-444444444444"` {
					t.Error("binary did not retain exact fixture address")
				}
			}
			for _, name := range []string{"announce", "announce_receipts", "logs"} {
				if _, err := os.Stat(filepath.Join(supportDir, name)); !os.IsNotExist(err) {
					t.Errorf("read created %s directory: %v", name, err)
				}
			}
			if !tc.exists {
				if _, err := os.Stat(supportDir); !os.IsNotExist(err) {
					t.Errorf("missing source created support directory: %v", err)
				}
			}
			if tc.legacy {
				if _, err := os.Stat(filepath.Join(c.home, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
					t.Errorf("main startup migrated legacy support before inspection: %v", err)
				}
			}
		})
	}
}
