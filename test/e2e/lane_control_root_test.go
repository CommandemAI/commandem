package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The lane-control ledger must come from the test's private support root, never
// the owner's real one. A marker lane for this test process is planted in the
// private ledger: if the command reads it, the caller is a lane with no
// registered Admiral binding, which has its own refusal. Reading the real
// ledger (or none) gives the owner/terminal refusal instead.
func TestLaneControlReadsThePrivateLedger(t *testing.T) {
	const lane = "claude@11111111-1111-4111-8111-111111111111"
	c := newCLI(t)
	if _, stderr, code := c.run("add", c.gitRepo("cmd-proj")); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Skipf("ps lstart unavailable: %v", err)
	}
	lstart := strings.Join(strings.Fields(string(out)), " ")
	root := filepath.Join(c.home, ".local", "share", "commandem")
	if runtime.GOOS == "darwin" {
		root = filepath.Join(c.home, "Library", "Application Support", "commandem")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	ledger := `[{"pid":` + strconv.Itoa(os.Getpid()) + `,"lstart":"` + lstart + `","project":"cmd-proj","agent":"claude","state":"idle"}]`
	if err := os.WriteFile(filepath.Join(root, "chat_processes.json"), []byte(ledger), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := c.runEnv([]string{"COMMANDEM_SUPPORT_DIR=" + root}, "announce", "--command", "compact", "--to", lane, "cmd-proj")
	if code == 0 || !strings.Contains(stderr, "current registered Admiral") {
		t.Fatalf("exit=%d stderr=%q: want the marker lane from the private ledger (registered-Admiral refusal)", code, stderr)
	}
}

// The harness binary is the test-support build; make install and release
// builds never pass the tag.
func TestE2EBuildUsesTestSupportTagOnly(t *testing.T) {
	mk, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mk), "commandem_testsupport") {
		t.Fatal("Makefile builds must not use the commandem_testsupport tag")
	}
	for _, f := range []string{"../../menubar/build.sh", "../../scripts/release.sh"} {
		if raw, err := os.ReadFile(f); err == nil && strings.Contains(string(raw), "commandem_testsupport") {
			t.Fatalf("%s must not use the commandem_testsupport tag", f)
		}
	}
}
