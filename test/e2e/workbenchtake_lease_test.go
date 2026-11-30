package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

type leaseTakeOutput struct {
	Take struct {
		Agent   string `json:"agent"`
		Created bool   `json:"created"`
	} `json:"take"`
}

type takeLeaseFixture struct {
	cli   *cli
	state string
	repo  string
}

func newTakeLeaseFixture(t *testing.T) takeLeaseFixture {
	t.Helper()
	c := newCLI(t)
	// Implicit project lookup compares the process cwd with the registered
	// path. Use the same physical path on systems with a symlinked temp root.
	repo, err := filepath.EvalSymlinks(c.gitRepo("lease-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	f := takeLeaseFixture{cli: c, state: filepath.Join(c.home, "lease-state"), repo: repo}
	if out, stderr, code := f.run(t, "", nil, "add", f.repo); code != 0 {
		t.Fatalf("register fixture: %d %s %s", code, out, stderr)
	}
	return f
}

func (f takeLeaseFixture) run(t *testing.T, dir string, extra []string, args ...string) (string, string, int) {
	t.Helper()
	return f.runBinary(t, binPath, dir, extra, args...)
}

func (f takeLeaseFixture) runBinary(t *testing.T, binary, dir string, extra []string, args ...string) (string, string, int) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = append(append(baseEnv(f.cli.home), "COMMANDEM_SUPPORT_DIR="+f.state), extra...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if status, ok := err.(*exec.ExitError); ok {
		return out.String(), stderr.String(), status.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.String(), stderr.String(), 0
}

func (f takeLeaseFixture) take(t *testing.T, dir string, extra []string, args ...string) (leaseTakeOutput, wblease.Lease) {
	t.Helper()
	in := append([]string{"workbench", "take", "codex", "--json"}, args...)
	out, stderr, code := f.run(t, dir, extra, in...)
	if code != 0 {
		t.Fatalf("take: %d %s", code, stderr)
	}
	var take leaseTakeOutput
	if err := json.Unmarshal([]byte(out), &take); err != nil || take.Take.Agent != "codex-1" {
		t.Fatalf("take result: %v %s", err, out)
	}
	file := filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read lease: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lease is not owner-only: %v %v", info, err)
	}
	var lease wblease.Lease
	if err := json.Unmarshal(data, &lease); err != nil {
		t.Fatal(err)
	}
	if err := lease.Validate(); err != nil {
		t.Fatal(err)
	}
	if lease.Slot != "codex-1" || lease.BaseProject != "lease-fixture" || lease.Owner.Agent != "codex" || lease.UpdatedAt != lease.TakenAt {
		t.Fatalf("invalid lease identity or timestamps: %+v", lease)
	}
	return take, lease
}

func (f takeLeaseFixture) reservations() workbench.Reservations {
	return workbench.Reservations{Path: filepath.Join(f.state, "workbench-reservations", "lease-fixture.json")}
}

func (f takeLeaseFixture) ledger(t *testing.T, rows ...map[string]any) {
	t.Helper()
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(f.state, "chat_processes.json"), string(data))
}

func TestWorkbenchTakeLeaseRealBinary(t *testing.T) {
	const current = "codex@11111111-1111-4111-8111-111111111111"
	const other = "codex@22222222-2222-4222-8222-222222222222"
	pid := os.Getpid()
	birth := workbench.ProcessStart(pid)
	if birth == "" {
		t.Skip("process birth required by the workbench owner fixture")
	}
	ownerPID := fmt.Sprintf("COMMANDEM_TAKE_OWNER_PID=%d", pid)

	t.Run("reported owner and retake", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		extra := []string{ownerPID, "COMMANDEM_SESSION_ID=session-first",
			"COMMANDEM_SQUADRON=sq-fixture", "COMMANDEM_SQUADRON_TASK=inherited task"}
		_, first := f.take(t, "", extra, "lease-fixture", "--task", "first task",
			"--mission", "m-dba62cfd", "--member", "worker-one", "--parent-session", "parent-one")
		if first.Owner.PID != pid || first.Owner.PIDStart != birth || first.Owner.SessionID != "session-first" ||
			first.Owner.MemberID != "worker-one" || first.Owner.ParentSession != "parent-one" ||
			first.Task != "first task" || first.Mission != "m-dba62cfd" || first.Squadron != "sq-fixture" {
			t.Fatalf("explicit take metadata: %+v", first)
		}

		// Age only the reservation. Leave the lease in place to prove
		// replacement of an existing lease instead of release and recreate.
		store := f.reservations()
		held, _, err := store.Load()
		if err != nil || len(held) != 1 {
			t.Fatalf("expected one reservation: %+v %v", held, err)
		}
		held[0].At = time.Now().UTC().Add(-workbench.ReservationTTL - time.Minute)
		if err := store.Save(held); err != nil {
			t.Fatal(err)
		}
		take, second := f.take(t, "", []string{ownerPID, "COMMANDEM_SESSION_ID=session-second",
			"COMMANDEM_SQUADRON_TASK=inherited second task", "COMMANDEM_SQUADRON_MISSION=m-dba62cfd"},
			"lease-fixture", "--member", "worker-two", "--parent-session", "parent-one")
		if take.Take.Created || second.Owner.SessionID != "session-second" || second.Owner.MemberID != "worker-two" ||
			second.Owner.ParentSession != "parent-one" || second.Task != "inherited second task" ||
			second.Mission != "m-dba62cfd" || second.Squadron != "" || second.TakenAt == first.TakenAt {
			t.Fatalf("retake did not replace ownership: first=%+v second=%+v", first, second)
		}

		_, stderr, code := f.run(t, "", nil, "workbench", "take", "--release", "codex-1", "lease-fixture")
		if code != 0 {
			t.Fatalf("release: %d %s", code, stderr)
		}
		if _, err := os.Stat(filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json")); !os.IsNotExist(err) {
			t.Fatalf("release left the lease: %v", err)
		}
		if held, _, err := store.Load(); err != nil || len(held) != 0 {
			t.Fatalf("release left reservations: %+v %v", held, err)
		}
	})

	t.Run("agent session env is recorded and shown by ls", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		_, lease := f.take(t, "", []string{ownerPID, "CLAUDE_CODE_SESSION_ID=session-claude-env"}, "lease-fixture")
		if lease.Owner.SessionID != "session-claude-env" {
			t.Fatalf("take ignored the agent session env: %+v", lease.Owner)
		}
		out, stderr, code := f.run(t, "", nil, "workbench", "ls", "lease-fixture")
		if code != 0 || strings.Contains(out, "owner: unknown") || !strings.Contains(out, "session-claude-env") {
			t.Fatalf("ls must show the holder session (%d):\n%s\n%s", code, out, stderr)
		}
	})

	t.Run("exhausted pool names each slot, why, and who holds it", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		if _, stderr, code := f.run(t, "", nil, "prefs", "--set", "workbench_pool_size", "1"); code != 0 {
			t.Fatalf("prefs: %d %s", code, stderr)
		}
		f.take(t, "", []string{ownerPID, "CLAUDE_CODE_SESSION_ID=session-holder"}, "lease-fixture")
		// Reserved by another session: refused, names slot and holder.
		_, stderr, code := f.run(t, "", []string{ownerPID, "CLAUDE_CODE_SESSION_ID=session-other"},
			"workbench", "take", "codex", "lease-fixture")
		if code == 0 || !strings.Contains(stderr, "codex-1") || !strings.Contains(stderr, "session-holder") {
			t.Fatalf("reserved slot refusal must name slot and holder: %d %s", code, stderr)
		}
		// Reservation lapsed but the holder left uncommitted changes: still refused.
		store := f.reservations()
		held, _, err := store.Load()
		if err != nil || len(held) != 1 {
			t.Fatalf("expected one reservation: %+v %v", held, err)
		}
		held[0].At = time.Now().UTC().Add(-workbench.ReservationTTL - time.Minute)
		if err := store.Save(held); err != nil {
			t.Fatal(err)
		}
		list, _, lcode := f.run(t, "", nil, "workbench", "ls", "lease-fixture", "--json")
		if lcode != 0 {
			t.Fatalf("ls json: %d", lcode)
		}
		var rows struct {
			Workbenches []struct{ Dir string } `json:"workbenches"`
		}
		if err := json.Unmarshal([]byte(list), &rows); err != nil || len(rows.Workbenches) != 1 {
			t.Fatalf("ls rows: %v %s", err, list)
		}
		writeF(t, filepath.Join(rows.Workbenches[0].Dir, "wip.txt"), "someone else's work")
		_, stderr, code = f.run(t, "", []string{ownerPID, "CLAUDE_CODE_SESSION_ID=session-other"},
			"workbench", "take", "codex", "lease-fixture")
		if code == 0 || !strings.Contains(stderr, "codex-1") || !strings.Contains(stderr, "uncommitted") ||
			!strings.Contains(stderr, "session-holder") {
			t.Fatalf("dirty slot refusal must name slot, reason and holder: %d %s", code, stderr)
		}
	})

	t.Run("exact watched app identity", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		row := func(address, session, account, start string) map[string]any {
			return map[string]any{"pid": pid, "lstart": start, "project": "lease-fixture",
				"agent": "codex", "address": address, "session_id": session, "account": account, "state": "idle"}
		}
		f.ledger(t, row(other, "session-other", "other-profile", birth),
			row(current, "session-stale", "stale-profile", "wrong process birth"),
			row(current, "session-app", "fixture-profile", birth))
		_, lease := f.take(t, "", []string{"COMMANDEM_CHAT_ADDRESS=" + current}, "lease-fixture")
		if lease.Owner.SessionID != "session-app" || lease.Owner.Account != "fixture-profile" {
			t.Fatalf("exact app lane: %+v", lease.Owner)
		}
	})

	t.Run("exact process fallback", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		f.ledger(t,
			map[string]any{"pid": pid, "lstart": "wrong birth", "project": "lease-fixture", "session_id": "stale"},
			map[string]any{"pid": pid, "lstart": birth, "project": "lease-fixture", "session_id": "session-by-pid", "account": "fixture-profile", "agent": "codex"})
		_, lease := f.take(t, "", []string{ownerPID}, "lease-fixture")
		if lease.Owner.SessionID != "session-by-pid" || lease.Owner.Account != "fixture-profile" {
			t.Fatalf("exact process identity: %+v", lease.Owner)
		}
	})

	t.Run("cwd does not supply a session", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		f.ledger(t, map[string]any{"pid": pid, "lstart": "wrong birth", "project": "lease-fixture",
			"cwd": f.repo, "agent": "codex", "address": current, "session_id": "unrelated"})
		_, lease := f.take(t, f.repo, nil)
		if lease.Owner.SessionID != "" || lease.Owner.Account != "" {
			t.Fatalf("cwd-only take guessed session or account: %+v", lease.Owner)
		}
	})

	t.Run("invalid task creates neither reservation nor slot", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		out, stderr, code := f.run(t, "", nil, "workbench", "take", "codex", "lease-fixture",
			"--json", "--task", strings.Repeat("x", 201))
		if code != 2 || out != "" || !strings.Contains(stderr, "workbench lease task must be one line") {
			t.Fatalf("invalid task: %d %q %q", code, out, stderr)
		}
		if held, _, err := f.reservations().Load(); err != nil || len(held) != 0 {
			t.Fatalf("invalid metadata reserved a slot: %+v %v", held, err)
		}
		take, _ := f.take(t, "", nil, "lease-fixture")
		if !take.Take.Created {
			t.Fatal("invalid metadata created a workbench before validation")
		}
	})

	t.Run("failed write does not strand the slot", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		out, stderr, code := f.run(t, "", []string{"COMMANDEM_TEST_FAIL_ATOMIC_WRITE=codex-1.json"},
			"workbench", "take", "codex", "lease-fixture", "--json")
		if code == 0 || out != "" || !strings.Contains(stderr, "cannot record the slot lease") {
			t.Fatalf("failed lease write handed out slot: %d %q %q", code, out, stderr)
		}
		take, _ := f.take(t, "", nil, "lease-fixture")
		if take.Take.Created {
			t.Fatal("retry replaced the clean slot instead of reusing it")
		}
	})

	t.Run("release preserves a newer lease and reservation", func(t *testing.T) {
		f := newTakeLeaseFixture(t)
		f.take(t, "", nil, "lease-fixture")
		const newer = `{"schema_version":99,"future":true}`
		path := filepath.Join(f.state, "workbenches", "lease-fixture", "codex-1.json")
		if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
			t.Fatal(err)
		}
		// Age the reservation so a normal take reaches the newer lease.
		r := f.reservations()
		held, _, err := r.Load()
		if err != nil || len(held) != 1 {
			t.Fatalf("expected one reservation: %+v %v", held, err)
		}
		held[0].At = time.Now().UTC().Add(-workbench.ReservationTTL - time.Minute)
		if err := r.Save(held); err != nil {
			t.Fatal(err)
		}
		reservation := r.Path
		original, err := os.ReadFile(reservation)
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"codex", "lease-fixture", "--json"}, {"--release", "codex-1", "lease-fixture"}} {
			out, stderr, code := f.run(t, "", nil, append([]string{"workbench", "take"}, args...)...)
			if code == 0 || out != "" || !strings.Contains(stderr, "newer schema") {
				t.Fatalf("operation ignored newer schema: %d %q %q", code, out, stderr)
			}
			lease, err := os.ReadFile(path)
			if err != nil || string(lease) != newer {
				t.Fatalf("operation rewrote newer lease: %q %v", lease, err)
			}
			durable, err := os.ReadFile(reservation)
			if err != nil || !bytes.Equal(durable, original) {
				t.Fatalf("operation changed reservation: %q %v", durable, err)
			}
		}
	})
}
