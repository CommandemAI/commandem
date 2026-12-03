package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeTart writes a PATH shim for `tart` over a state dir; it never touches a
// real VM. `tart list` prints the VMs in running.txt as running; `tart stop`
// appends to stop.log and removes the VM from running.txt.
func fakeTart(t *testing.T, running ...string) (pathEnv, stopLog string) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "running.txt")
	stopLog = filepath.Join(dir, "stop.log")
	_ = os.WriteFile(state, []byte(strings.Join(running, "\n")+"\n"), 0o644)
	script := "#!/bin/sh\ncase \"$1\" in\nlist)\n  echo 'Source Name Disk Size State'\n" +
		"  while read -r n; do [ -n \"$n\" ] && echo \"local $n 50 20 running\"; done < \"" + state + "\"\n  ;;\n" +
		"stop)\n  echo \"$2\" >> \"" + stopLog + "\"\n  grep -v -x \"$2\" \"" + state + "\" > \"" + state + ".new\"; mv \"" + state + ".new\" \"" + state + "\"\n  ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "tart"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), stopLog
}

func TestVMLeaseTakeRefuseReapEndToEnd(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	tartPath, stopLog := fakeTart(t, "vm-a", "unleased-vm")
	run := func(args ...string) (string, string, int) {
		return c.runEnv([]string{tartPath}, append([]string{"vm", "lease"}, args...)...)
	}

	// A holder process that dies: the dead-holder case.
	holder := exec.Command("sleep", "30")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(holder.Process.Pid)
	if _, errb, code := run("take", "vm-a", "--owner", "lane-1", "--pid", pid, "--purpose", "qa", "--for-project", "Commandem"); code != 0 {
		t.Fatalf("take exited %d: %s", code, errb)
	}
	// Double take by another lane: refused, exit 3, clean stdout.
	out, errb, code := run("take", "vm-a", "--owner", "lane-2")
	if code != 3 || out != "" || !strings.Contains(errb, "commandem:") || !strings.Contains(errb, "lane-1") {
		t.Fatalf("double take: code %d stdout %q stderr %q", code, out, errb)
	}
	if _, _, code := run("take", "vm-a"); code != 2 {
		t.Errorf("take without owner exited %d, want 2", code)
	}

	// ls --json names the lease and the unleased running VM.
	out, _, code = run("ls", "--json")
	var ls struct {
		Leases []struct{ Name, State, Owner string } `json:"leases"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &ls) != nil || len(ls.Leases) != 2 {
		t.Fatalf("ls --json: code %d %s", code, out)
	}
	if ls.Leases[0].Name != "unleased-vm" || ls.Leases[0].State != "unleased" || ls.Leases[1].State != "live" {
		t.Fatalf("ls rows: %+v", ls.Leases)
	}

	// Holder alive: reap has nothing to do.
	out, _, _ = run("reap", "--json", "--apply")
	if !strings.Contains(out, `"reaped": []`) && !strings.Contains(out, `"reaped":[]`) {
		t.Fatalf("live holder reaped: %s", out)
	}

	// Kill the holder. Dry run reports would-stop and stops nothing.
	_ = holder.Process.Kill()
	_ = holder.Wait()
	out, _, code = run("reap")
	if code != 0 || !strings.Contains(out, "would-stop") || !strings.Contains(out, "dead-holder") {
		t.Fatalf("dry reap: code %d %s", code, out)
	}
	if b, _ := os.ReadFile(stopLog); len(b) != 0 {
		t.Fatalf("dry run stopped a VM: %s", b)
	}
	// --apply stops only the reaped VM; the unleased one is reported untouched.
	out, errb, code = run("reap", "--apply")
	if code != 0 || !strings.Contains(out, "stopped") || !strings.Contains(out, "not touched: unleased-vm") {
		t.Fatalf("apply reap: code %d %s %s", code, out, errb)
	}
	if b, _ := os.ReadFile(stopLog); strings.TrimSpace(string(b)) != "vm-a" {
		t.Fatalf("stop log = %q, want only vm-a", b)
	}
	if _, err := os.Stat(supportPath(c.home, "vm-leases", "vm-a.json")); !os.IsNotExist(err) {
		t.Errorf("lease file survived reap: %v", err)
	}
}
