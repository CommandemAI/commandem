package vmowner

import (
	"os"
	"path/filepath"
	"testing"
)

func writeRecord(t *testing.T, support, name, body string) {
	t.Helper()
	dir := filepath.Join(support, "vm-owners")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// startOf is a fake process table: pid -> start time, absent = not running.
func startOf(table map[int]string) func(int) (string, bool) {
	return func(pid int) (string, bool) { s, ok := table[pid]; return s, ok }
}

func TestDeadOwnerVMIsReportedDead(t *testing.T) {
	support := t.TempDir()
	writeRecord(t, support, "commandem-qa.4242.json",
		`{"vm":"commandem-qa","pid":4242,"started":"Sun Nov 29 10:00:00 2026","label":"live-snapshots","session":"s-1"}`)
	got := Report(support, []string{"commandem-qa"}, startOf(map[int]string{}))
	if len(got) != 1 || got[0].VM != "commandem-qa" || got[0].Owner != OwnerDead {
		t.Fatalf("dead owner not reported dead: %+v", got)
	}
	if dead := DeadOwnerVMs(got); len(dead) != 1 || dead[0] != "commandem-qa" {
		t.Fatalf("DeadOwnerVMs = %v", dead)
	}
	if got[0].Label != "live-snapshots" || got[0].Session != "s-1" {
		t.Fatalf("owner detail lost: %+v", got[0])
	}
}

func TestLiveOwnerAndPidReuseAndUnowned(t *testing.T) {
	support := t.TempDir()
	writeRecord(t, support, "vm-a.10.json", `{"vm":"vm-a","pid":10,"started":"T1","label":"x"}`)
	// pid 20 is alive but is a different process now (reused pid): dead.
	writeRecord(t, support, "vm-b.20.json", `{"vm":"vm-b","pid":20,"started":"T1","label":"y"}`)
	// a record for a VM that is not running is ignored.
	writeRecord(t, support, "vm-gone.30.json", `{"vm":"vm-gone","pid":30,"started":"T1"}`)
	writeRecord(t, support, "garbage.json", `not json`)
	got := Report(support, []string{"vm-a", "vm-b", "vm-c"}, startOf(map[int]string{10: "T1", 20: "T2", 30: "T1"}))
	want := map[string]string{"vm-a": OwnerAlive, "vm-b": OwnerDead, "vm-c": OwnerUnknown}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, v := range got {
		if want[v.VM] != v.Owner {
			t.Errorf("%s owner = %s, want %s", v.VM, v.Owner, want[v.VM])
		}
	}
	dead := DeadOwnerVMs(got)
	if len(dead) != 1 || dead[0] != "vm-b" {
		t.Fatalf("DeadOwnerVMs = %v (unknown owners are not declared dead)", dead)
	}
}

// A VM kept on purpose (COMMANDEM_VM_KEEP=1) outlives its runner. Its record
// says so, and it must not read as a dead owner.
func TestKeptVMIsNotDead(t *testing.T) {
	support := t.TempDir()
	writeRecord(t, support, "vm-k.9.json", `{"vm":"vm-k","pid":9,"started":"T1","kept":true}`)
	got := Report(support, []string{"vm-k"}, startOf(map[int]string{}))
	if len(got) != 1 || got[0].Owner != OwnerAlive {
		t.Fatalf("kept VM must not be dead: %+v", got)
	}
	if dead := DeadOwnerVMs(got); len(dead) != 0 {
		t.Fatalf("kept VM listed dead: %v", dead)
	}
}
