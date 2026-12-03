package vmlease

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shim installs a fake `tart` on PATH. State lives in files: running.txt (one
// VM per line) and stop.log. It never touches a real VM.
func shim(t *testing.T, running ...string) (stopLog string) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "running.txt")
	stopLog = filepath.Join(dir, "stop.log")
	os.WriteFile(state, []byte(strings.Join(running, "\n")+"\n"), 0o644)
	script := `#!/bin/sh
case "$1" in
list)
  echo "Source Name Disk Size State"
  echo "local idle-vm 50 20 stopped"
  while read -r n; do [ -n "$n" ] && echo "local $n 50 20 running"; done < "` + state + `"
  ;;
stop)
  echo "$2" >> "` + stopLog + `"
  grep -v -x "$2" "` + state + `" > "` + state + `.new"; mv "` + state + `.new" "` + state + `"
  ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "tart"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return stopLog
}

func stops(t *testing.T, log string) string {
	b, _ := os.ReadFile(log)
	return strings.TrimSpace(string(b))
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// env: fake process table (pid -> start), fixed clock, real tart shim.
func newEnv(t *testing.T, procs map[int]string) (Env, *clock) {
	t.Helper()
	c := &clock{time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	e := NewEnv(t.TempDir())
	e.Now = c.now
	e.ProcStart = func(pid int) (string, bool) { s, ok := procs[pid]; return s, ok }
	return e, c
}

func take(e Env, name, owner string, pid int) (*Lease, error) {
	return e.Take(TakeInput{Name: name, Owner: owner, Purpose: "qa", PID: pid, TTL: time.Hour})
}

func TestDoubleTakeRefusedAndOwnerRetakeRenews(t *testing.T) {
	shim(t)
	e, c := newEnv(t, map[int]string{10: "T1"})
	if _, err := take(e, "vm-a", "lane-1", 10); err != nil {
		t.Fatal(err)
	}
	if _, err := take(e, "vm-a", "lane-2", 0); err == nil || !strings.Contains(err.Error(), "held") {
		t.Fatalf("other owner must be refused, got %v", err)
	}
	c.t = c.t.Add(30 * time.Minute)
	l, err := take(e, "vm-a", "lane-1", 10)
	if err != nil || !l.Expires.Equal(c.t.Add(time.Hour)) || !l.Started.Equal(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("owner retake should renew and keep started: %+v %v", l, err)
	}
}

func TestTakeAfterDeadHolderOrExpiryIsGranted(t *testing.T) {
	shim(t)
	procs := map[int]string{10: "T1"}
	e, c := newEnv(t, procs)
	take(e, "vm-a", "lane-1", 10)
	delete(procs, 10)
	if _, err := take(e, "vm-a", "lane-2", 0); err != nil {
		t.Fatalf("dead holder lease should not block: %v", err)
	}
	c.t = c.t.Add(2 * time.Hour)
	if _, err := take(e, "vm-a", "lane-3", 0); err != nil {
		t.Fatalf("expired lease should not block: %v", err)
	}
}

func TestReapDeadHolderStopsRunningLeasedVM(t *testing.T) {
	log := shim(t, "vm-a")
	procs := map[int]string{10: "T1"}
	e, _ := newEnv(t, procs)
	take(e, "vm-a", "lane-1", 10)
	delete(procs, 10)
	dry, err := e.Reap(false)
	if err != nil || len(dry.Reaped) != 1 || dry.Reaped[0].Action != "would-stop" || dry.Reaped[0].Reason != StateDead {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if stops(t, log) != "" {
		t.Fatal("dry run stopped a VM")
	}
	if _, err := os.Stat(path(e.Support, "vm-a")); err != nil {
		t.Fatal("dry run removed the lease")
	}
	res, err := e.Reap(true)
	if err != nil || res.Reaped[0].Action != "stopped" || stops(t, log) != "vm-a" {
		t.Fatalf("apply: %+v %v stops=%q", res, err, stops(t, log))
	}
	if _, err := os.Stat(path(e.Support, "vm-a")); !os.IsNotExist(err) {
		t.Fatal("lease not cleared")
	}
}

func TestReapExpiredClearsStoppedVMWithoutStopCall(t *testing.T) {
	log := shim(t) // vm-a not running
	e, c := newEnv(t, nil)
	take(e, "vm-a", "lane-1", 0)
	c.t = c.t.Add(3 * time.Hour)
	res, err := e.Reap(true)
	if err != nil || len(res.Reaped) != 1 || res.Reaped[0].Reason != StateExpired || res.Reaped[0].Action != "cleared" {
		t.Fatalf("%+v %v", res, err)
	}
	if stops(t, log) != "" {
		t.Fatal("stopped a VM that was not running")
	}
}

func TestTwoRunningLeasedVMsCapThirdTake(t *testing.T) {
	shim(t, "vm-a", "vm-b")
	e, _ := newEnv(t, nil)
	take(e, "vm-a", "lane-1", 0)
	take(e, "vm-b", "lane-2", 0)
	if _, err := take(e, "vm-c", "lane-3", 0); err == nil || !strings.Contains(err.Error(), "running cap") {
		t.Fatalf("third running VM must be refused, got %v", err)
	}
	// Leasing a VM that is already running adds none, so it is allowed.
	shim(t, "vm-a", "vm-b", "vm-c")
	if _, err := take(e, "vm-c", "lane-3", 0); err != nil {
		t.Fatalf("already-running VM should be leasable: %v", err)
	}
}

// The planted bug this guards: reap stopping a VM nobody leased.
func TestReapNeverStopsUnleasedOrRunnerOwnedVM(t *testing.T) {
	log := shim(t, "vm-a", "unleased-vm", "runner-vm")
	procs := map[int]string{10: "T1", 99: "T9"}
	e, c := newEnv(t, procs)
	take(e, "vm-a", "lane-1", 10)
	take(e, "runner-vm", "lane-1", 10)
	// runner-vm also has a live vm-run.sh owner record.
	dir := filepath.Join(e.Support, "vm-owners")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "runner-vm.99.json"),
		[]byte(`{"vm":"runner-vm","pid":99,"started":"T9","label":"live-snapshots"}`), 0o600)
	// A dead-owner record on an unleased VM is reported, never stopped.
	os.WriteFile(filepath.Join(dir, "unleased-vm.77.json"),
		[]byte(`{"vm":"unleased-vm","pid":77,"started":"T7"}`), 0o600)
	delete(procs, 10)
	c.t = c.t.Add(3 * time.Hour)
	res, err := e.Reap(true)
	if err != nil {
		t.Fatal(err)
	}
	if got := stops(t, log); got != "vm-a" {
		t.Fatalf("only the reaped, unclaimed leased VM may be stopped; stopped %q", got)
	}
	if len(res.Untouched) != 1 || res.Untouched[0].Name != "unleased-vm" || res.Untouched[0].RunnerOwner != "dead" {
		t.Fatalf("unleased VM should be reported untouched with owner verdict: %+v", res.Untouched)
	}
	for _, it := range res.Reaped {
		if it.Name == "runner-vm" && it.Action != "kept-running" {
			t.Fatalf("runner-owned VM must be kept running: %+v", it)
		}
	}
}

func TestTakeRefusedWhileLiveRunnerRecordClaimsRunningVM(t *testing.T) {
	shim(t, "vm-a")
	e, _ := newEnv(t, map[int]string{99: "T9"})
	dir := filepath.Join(e.Support, "vm-owners")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "vm-a.99.json"), []byte(`{"vm":"vm-a","pid":99,"started":"T9","label":"soak"}`), 0o600)
	if _, err := take(e, "vm-a", "lane-1", 0); err == nil || !strings.Contains(err.Error(), "runner") {
		t.Fatalf("got %v", err)
	}
}

func TestRenewReleaseAndList(t *testing.T) {
	shim(t, "vm-a", "stray")
	e, c := newEnv(t, nil)
	take(e, "vm-a", "lane-1", 0)
	if _, err := e.Renew("vm-a", "lane-2", time.Hour); err == nil {
		t.Fatal("renew by non-owner must be refused")
	}
	c.t = c.t.Add(10 * time.Minute)
	if l, err := e.Renew("vm-a", "lane-1", time.Hour); err != nil || !l.Expires.Equal(c.t.Add(time.Hour)) {
		t.Fatalf("%+v %v", l, err)
	}
	rows, _ := e.List()
	if len(rows) != 2 || rows[0].Name != "stray" || rows[0].State != "unleased" || rows[1].State != StateLive || !rows[1].Running {
		t.Fatalf("%+v", rows)
	}
	if err := e.Release("vm-a", "lane-2", false); err == nil {
		t.Fatal("release by non-owner must be refused")
	}
	if err := e.Release("vm-a", "lane-1", false); err != nil {
		t.Fatal(err)
	}
}

func TestNewerSchemaIsRefusedAndCorruptQuarantined(t *testing.T) {
	shim(t)
	e, _ := newEnv(t, nil)
	os.MkdirAll(Dir(e.Support), 0o755)
	os.WriteFile(path(e.Support, "vm-a"), []byte(`{"schema":99,"name":"vm-a","owner":"x"}`), 0o600)
	if _, err := take(e, "vm-a", "lane-1", 0); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("got %v", err)
	}
	os.WriteFile(path(e.Support, "vm-b"), []byte(`garbage`), 0o600)
	if _, err := take(e, "vm-b", "lane-1", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path(e.Support, "vm-b") + ".corrupt"); err != nil {
		t.Fatal("corrupt lease not quarantined")
	}
}
