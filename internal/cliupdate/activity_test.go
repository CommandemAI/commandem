package cliupdate

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func activityFixture(phase, agent string) string {
	return `{"schema_version":2,"agents":{},"runs":[{"agent":"` + agent + `","phase":"` + phase + `"}]}`
}

func TestAgentsActivityEveryPhaseOpposite(t *testing.T) {
	// Exact current agents.Phase values, including legacy states. Only the
	// runtime's three explicit terminal phases release updater admission.
	for _, phase := range []string{"running", "planned", "executed", "queued", "planning", "awaiting-approval", "awaiting_context_review", "executing", "waiting_quota", "done", "failed", "killed"} {
		t.Run(phase, func(t *testing.T) {
			want := Busy
			if phase == "done" || phase == "failed" || phase == "killed" {
				want = ObservedIdle
			}
			got := DecodeAgentsActivity(strings.NewReader(activityFixture(phase, "codex")), "codex")
			if got.State != want || !got.Coverage.AgentsStore || got.Coverage.Processes {
				t.Fatalf("phase %s: %+v", phase, got)
			}
		})
	}
	if got := DecodeAgentsActivity(strings.NewReader(activityFixture("running", "claude")), "codex"); got.State != ObservedIdle {
		t.Fatalf("attributed other provider: %+v", got)
	}
	if got := DecodeAgentsActivity(strings.NewReader(activityFixture("running", "")), "claude"); got.State != Busy {
		t.Fatalf("legacy default provider: %+v", got)
	}
}

func TestAgentsActivityWaitingSessionStillBlocks(t *testing.T) {
	for _, raw := range []string{
		`{"agents":{"p":{"phase":"done","agent":"codex","chat_waiting_input":true,"chat_waiting_agent":"codex"}}}`,
		`{"agents":{"p":{"chat_waiting_input":true,"chat_waiting_owners":{"a":"codex","b":"claude"}}}}`,
		`{"agents":{"p":{"phase":"failed","chat_waiting_owners":{"a":"codex"}}}}`,
	} {
		if got := DecodeAgentsActivity(strings.NewReader(raw), "codex"); got.State != Busy {
			t.Fatalf("connected waiting session became idle: %+v", got)
		}
	}
	if got := DecodeAgentsActivity(strings.NewReader(`{"agents":{"p":{"waiting_input":true}}}`), "claude"); got.State != Busy {
		t.Fatalf("legacy Claude wait: %+v", got)
	}
}

func TestAgentsActivityUnknownOpposites(t *testing.T) {
	for name, raw := range map[string]string{
		"corrupt": `{`, "empty": `{}`, "null": `null`, "array": `[]`, "trailing": `{"agents":{}}{}`,
		"future schema": `{"schema_version":3,"agents":{}}`, "negative schema": `{"schema_version":-1,"agents":{}}`,
		"string schema": `{"schema_version":"2","agents":{}}`, "null schema": `{"schema_version":null,"agents":{}}`,
		"agents null": `{"agents":null}`, "agents array": `{"agents":[]}`, "runs null": `{"agents":{},"runs":null}`,
		"null state": `{"agents":{"p":null}}`, "null run": `{"agents":{},"runs":[null]}`,
		"phase future": activityFixture("future-phase", "codex"), "missing phase": `{"agents":{"p":{"agent":"codex"}}}`,
		"null phase": `{"agents":{"p":{"agent":"codex","phase":null}}}`, "null agent": `{"agents":{"p":{"agent":null,"phase":"done"}}}`,
		"wrong bool":            `{"agents":{"p":{"phase":"done","waiting_input":"false"}}}`,
		"unknown wait identity": `{"agents":{"p":{"phase":"done","chat_waiting_input":true}}}`,
		"empty waiting owner":   `{"agents":{"p":{"phase":"done","chat_waiting_owners":{"":"codex"}}}}`,
		"null waiting provider": `{"agents":{"p":{"phase":"done","chat_waiting_owners":{"a":null}}}}`,
		"duplicate top":         `{"agents":{"p":{"phase":"running"}},"agents":{}}`,
		"duplicate phase":       `{"agents":{"p":{"phase":"running","phase":"done"}}}`,
		"duplicate owner":       `{"agents":{"p":{"phase":"done","chat_waiting_owners":{"a":"codex","a":"claude"}}}}`,
		"invalid utf8":          "{\"agents\":{},\"future\":\"\xff\"}",
	} {
		t.Run(name, func(t *testing.T) {
			if got := DecodeAgentsActivity(strings.NewReader(raw), "codex"); got.State != Unknown || got.Coverage.AgentsStore {
				t.Fatalf("invalid state became confirmed: %+v", got)
			}
		})
	}
	if got := DecodeAgentsActivity(strings.NewReader(strings.Repeat(" ", MaxAgentsActivityBytes+1)), "codex"); got.State != Unknown || got.Reason != "agents_store_oversize" {
		t.Fatalf("oversize: %+v", got)
	}
	if got := DecodeAgentsActivity(errorActivityReader{}, "codex"); got.State != Unknown || got.Reason != "agents_store_read_failed" {
		t.Fatalf("read failure: %+v", got)
	}
	if got := DecodeAgentsActivity(strings.NewReader(`{"agents":{}}`), "acp:private"); got.State != Unknown {
		t.Fatalf("unsupported update target: %+v", got)
	}
}

type errorActivityReader struct{}

func (errorActivityReader) Read([]byte) (int, error) { return 0, errors.New("private fixture error") }

func TestAgentsActivityReadOnlyFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agents.json")
	if got := ReadAgentsActivity(path, "codex"); got.State != Unknown || !got.Coverage.NoRecord {
		t.Fatalf("missing record invented idle: %+v", got)
	}
	original := []byte(`{"private":"fixture text",`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if got := ReadAgentsActivity(path, "codex"); got.State != Unknown {
		t.Fatalf("corrupt input: %+v", got)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(original) {
		t.Fatal("read-only projection rewrote or quarantined corrupt bytes")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "agents.json" {
		t.Fatal("read-only projection added artifacts")
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":2,"agents":{},"runs":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	got := ReadAgentsActivity(path, "codex")
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if got.State != ObservedIdle || !got.Coverage.AgentsStore || got.Coverage.Processes {
			t.Fatalf("valid store coverage: %+v", got)
		}
	} else if got.State != Unknown {
		t.Fatalf("unsupported platform invented coverage: %+v", got)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if got := ReadAgentsActivity(link, "codex"); got.State != Unknown {
		t.Fatalf("symlink admitted: %+v", got)
	}
	if got := ReadAgentsActivity(dir, "codex"); got.State != Unknown {
		t.Fatalf("directory admitted: %+v", got)
	}
	if err := os.Chmod(path, 0000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0600) })
	if got := ReadAgentsActivity(path, "codex"); got.State != Unknown {
		t.Fatalf("denied input admitted: %+v", got)
	}
}

func TestProcessActivityObservedOpposites(t *testing.T) {
	for name, tc := range map[string]struct {
		rows     []ProcessRow
		complete bool
		want     Activity
	}{
		"empty complete census":   {nil, true, ObservedIdle},
		"empty incomplete census": {nil, false, Unknown},
		"other process":           {[]ProcessRow{{PID: 10, Executable: "/usr/bin/git", Args: []string{"git", "status"}}}, true, ObservedIdle},
		"exact executable":        {[]ProcessRow{{PID: 11, Executable: "/owned/codex"}}, true, Busy},
		"other install same name": {[]ProcessRow{{PID: 11, Executable: "/other/codex"}}, true, Busy},
		"attributed script":       {[]ProcessRow{{PID: 12, Executable: "/usr/bin/node", Args: []string{"node", "/owned/codex"}}}, true, Busy},
		"unattributed node":       {[]ProcessRow{{PID: 12, Executable: "/usr/bin/node", Args: []string{"node", "/some/script.js"}}}, true, Unknown},
		"unattributed python":     {[]ProcessRow{{PID: 12, Executable: "/usr/bin/python3.13"}}, true, Unknown},
		"missing identity":        {[]ProcessRow{{PID: 12}}, true, Unknown},
		"bad pid":                 {[]ProcessRow{{PID: 0, Executable: "/usr/bin/git"}}, true, Unknown},
		"argument cap":            {[]ProcessRow{{PID: 12, Executable: "/usr/bin/git", Args: []string{strings.Repeat("x", maxProcessArgBytes+1)}}}, true, Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			got := AssessProcessRows("codex", "/owned/codex", tc.rows, tc.complete)
			if got.State != tc.want || got.Coverage.AgentsStore {
				t.Fatalf("census: %+v", got)
			}
			if tc.want == ObservedIdle && !got.Coverage.Processes {
				t.Fatal("idle did not identify its source coverage")
			}
		})
	}
	if got := AssessProcessRows("unknown", "/owned/codex", nil, true); got.State != Unknown {
		t.Fatalf("unknown target: %+v", got)
	}
	if got := AssessProcessRows("codex", "codex", nil, true); got.State != Unknown {
		t.Fatalf("unresolved selected executable: %+v", got)
	}
}

func TestActivityEvidenceDoesNotExposePrivateInputs(t *testing.T) {
	row := ProcessRow{PID: 41, Executable: "/owned/codex", Args: []string{"private-prompt-or-credential"}}
	encoded, err := json.Marshal(struct {
		Evidence ActivityEvidence
		Row      ProcessRow
	}{AssessProcessRows("codex", "/owned/codex", []ProcessRow{row}, true), row})
	if err != nil || strings.Contains(string(encoded), "private-prompt-or-credential") || strings.Contains(string(encoded), "/owned") {
		t.Fatal("activity projection exported private input")
	}
	// io.Reader errors are fixed reason codes, not the underlying private text.
	got := DecodeAgentsActivity(io.LimitReader(errorActivityReader{}, 1), "codex")
	encoded, _ = json.Marshal(got)
	if strings.Contains(string(encoded), "private fixture") {
		t.Fatal("activity projection exported private error")
	}
}
