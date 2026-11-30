package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const frozenWorkbenchListRow = `{
  "agent": "codex-1",
  "branch": "agent/codex-1",
  "dir": "<workbench>",
  "trunk": "main",
  "dirty": false,
  "ahead": 0,
  "behind": 0,
  "summary": "in sync with main"
}`

func TestWorkbenchListLegacyLeaseContract(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	got := f.listRow(t)
	out, stderr, code := f.run(t, "", nil, "workbench", "ls", "lease-fixture")
	if code != 0 {
		t.Fatalf("text ls = %d: %s", code, stderr)
	}
	t.Run("prior JSON fields and text are frozen", func(t *testing.T) {
		var reportedDir string
		if err := json.Unmarshal(got["dir"], &reportedDir); err != nil {
			t.Fatal(err)
		}
		expectedDir, err := filepath.EvalSymlinks(wt)
		if err != nil {
			t.Fatal(err)
		}
		actualDir, err := filepath.EvalSymlinks(reportedDir)
		if err != nil || actualDir != expectedDir {
			t.Fatalf("reported directory = %q, %v; want %q", actualDir, err, expectedDir)
		}
		prior := make(map[string]json.RawMessage)
		for k, v := range got {
			switch k {
			case "lease", "owner", "task", "state", "age_seconds", "slot", "in_use", "owner_known":
			default:
				prior[k] = v
			}
		}
		prior["dir"] = json.RawMessage(`"<workbench>"`)
		var golden map[string]json.RawMessage
		if err := json.Unmarshal([]byte(frozenWorkbenchListRow), &golden); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(prior, golden) {
			raw, _ := json.Marshal(prior)
			t.Fatalf("previous list keys or values changed: %s", raw)
		}
		lines := strings.Split(out, "\n")
		if len(lines) < 2 || lines[0] != "codex-1        agent/codex-1    in sync with main" ||
			strings.TrimSpace(lines[1]) != reportedDir {
			t.Fatalf("previous Git/path lines changed:\n%s", out)
		}
	})
	// Owner decision 2026-11-30: a clean lease-less slot (from `workbench new`)
	// is free, so it reads landed. The owner and age stay unknown.
	t.Run("clean legacy is free with no invented owner or age", func(t *testing.T) {
		for key, value := range map[string]string{
			"owner": "null", "task": `""`, "state": `"landed"`, "age_seconds": "null",
		} {
			if string(got[key]) != value {
				t.Errorf("legacy %s = %s; want %s", key, got[key], value)
			}
		}
		if _, exists := got["lease"]; exists {
			t.Error("legacy row gained an invented lease")
		}
		if !strings.Contains(out, "owner: unknown") || !strings.Contains(out, "state: landed") {
			t.Errorf("legacy text omitted unknown owner or landed state:\n%s", out)
		}
	})
}

func TestWorkbenchListDirtyLegacyStaysHeld(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	writeF(t, filepath.Join(wt, "wip.txt"), "unfinished")
	row := f.listRow(t)
	if string(row["state"]) != `"unknown"` || string(row["reason"]) != `"uncommitted changes"` {
		t.Fatalf("dirty legacy slot must stay held with a reason: state=%s reason=%s", row["state"], row["reason"])
	}
	out, _, code := f.run(t, "", nil, "workbench", "ls", "lease-fixture")
	if code != 0 || !strings.Contains(out, "state: unknown") || !strings.Contains(out, "held: uncommitted changes") {
		t.Fatalf("text ls (%d) must show the held reason:\n%s", code, out)
	}
}

func TestWorkbenchListDerivesExactLeaseActivity(t *testing.T) {
	f, wt := newWorkbenchListFixture(t)
	pid := os.Getpid()
	birth := workbench.ProcessStart(pid)
	if birth == "" {
		t.Skip("cannot observe test process identity")
	}
	now := time.Now().UTC()
	taken := now.Add(-2 * time.Hour).Format(time.RFC3339)
	lease := wblease.Lease{
		SchemaVersion: wblease.SchemaVersion, Slot: "codex-1", BaseProject: "lease-fixture",
		Owner: wblease.Owner{Agent: "codex", Account: "fixture-account", ParentSession: "parent", SessionID: "child", MemberID: "builder"},
		Task:  "Qualify the list view", TakenAt: taken, UpdatedAt: taken,
	}
	if err := wblease.New(filepath.Join(f.state, "workbenches")).Write("lease-fixture", lease); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(wt, "new-work.txt"), "private fixture")
	t.Run("busy exact parent drives active state", func(t *testing.T) {
		f.ledger(t, map[string]any{"session_id": "parent", "pid": pid, "lstart": birth, "state": "busy"})
		row := f.listRow(t)
		for key, value := range map[string]string{
			"dirty": "true", "summary": `"uncommitted"`,
			"task": `"Qualify the list view"`, "state": `"active"`,
		} {
			if string(row[key]) != value {
				t.Errorf("leased %s = %s; want %s", key, row[key], value)
			}
		}
		var owner struct{ Agent, Account string }
		if err := json.Unmarshal(row["owner"], &owner); err != nil || owner.Agent != "codex" || owner.Account != "fixture-account" {
			t.Errorf("owner = %+v, %v", owner, err)
		}
		var reported wblease.Lease
		if err := json.Unmarshal(row["lease"], &reported); err != nil || reported != lease {
			t.Errorf("lease = %+v, %v", reported, err)
		}
		var age int64
		if err := json.Unmarshal(row["age_seconds"], &age); err != nil || age < 7200 || age > 10800 {
			t.Errorf("age_seconds = %d, %v; want elapsed seconds from taken_at", age, err)
		}
		out, stderr, code := f.run(t, "", nil, "workbench", "ls", "lease-fixture")
		for _, want := range []string{"uncommitted", "owner: codex (fixture-account)", "task: Qualify the list view", "state: active", "age:"} {
			if code != 0 || !strings.Contains(out, want) {
				t.Errorf("text ls (%d) omitted %q:\n%s\n%s", code, want, out, stderr)
			}
		}
	})
	t.Run("busy child and reused parent PID do not count", func(t *testing.T) {
		f.ledger(t,
			map[string]any{"session_id": "child", "pid": pid, "lstart": birth, "state": "busy"},
			map[string]any{"session_id": "parent", "pid": pid, "lstart": "wrong birth", "state": "busy"},
		)
		if got := string(f.listRow(t)["state"]); got != `"stale"` {
			t.Fatalf("state = %s; want stale", got)
		}
	})
	t.Run("verified positive survives unrelated invalid row", func(t *testing.T) {
		f.ledger(t,
			map[string]any{"session_id": "parent", "pid": pid, "lstart": birth, "state": "busy"},
			map[string]any{"session_id": "unrelated", "pid": "bad pid", "state": "idle"},
		)
		if got := string(f.listRow(t)["state"]); got != `"active"` {
			t.Fatalf("state = %s; want active from the verified parent", got)
		}
	})
	t.Run("incomplete session inventory leaves activity unknown", func(t *testing.T) {
		f.ledger(t, map[string]any{"session_id": "parent", "pid": "bad pid", "lstart": birth, "state": "busy"})
		if got := string(f.listRow(t)["state"]); got != `"unknown"` {
			t.Fatalf("state = %s; want unknown", got)
		}
	})
}

func TestWorkbenchListPreservesGitWhenLeaseIsNewer(t *testing.T) {
	f, _ := newWorkbenchListFixture(t)
	path := filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json")
	const future = `{"schema_version":99,"future":"keep"}`
	announceLanesBinaryWrite(t, path, future)
	out, stderr, code := f.run(t, "", nil, "workbench", "ls", "--json", "lease-fixture")
	if code != 0 || !strings.Contains(stderr, "newer schema") || !strings.Contains(out, `"state": "unknown"`) ||
		!strings.Contains(out, `"summary": "in sync with main"`) {
		t.Fatalf("ls with future lease = %d:\n%s\n%s", code, out, stderr)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != future {
		t.Fatalf("future lease changed: %q, %v", after, err)
	}
}

func newWorkbenchListFixture(t *testing.T) (takeLeaseFixture, string) {
	t.Helper()
	f := newTakeLeaseFixture(t)
	gitIn(t, f.repo, "branch", "-M", "main")
	if out, stderr, code := f.run(t, "", nil, "workbench", "new", "codex-1", "lease-fixture"); code != 0 {
		t.Fatalf("new workbench = %d: %s%s", code, out, stderr)
	}
	// `new` now writes a lease; these tests model a legacy lease-less slot.
	if out, stderr, code := f.run(t, "", nil, "workbench", "take", "--release", "codex-1", "lease-fixture"); code != 0 {
		t.Fatalf("release = %d: %s%s", code, out, stderr)
	}
	return f, workbench.DirFor(f.repo, "lease-fixture", "codex-1")
}

func (f takeLeaseFixture) listRow(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	out, stderr, code := f.run(t, "", nil, "workbench", "ls", "--json", "lease-fixture")
	if code != 0 {
		t.Fatalf("ls = %d: %s%s", code, out, stderr)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &root); err != nil || len(root) != 2 || string(root["project"]) != `"lease-fixture"` {
		t.Fatalf("frozen list envelope: %v: %s", err, out)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(root["workbenches"], &rows); err != nil || len(rows) != 1 {
		t.Fatalf("list rows: %v: %s", err, out)
	}
	return rows[0]
}
