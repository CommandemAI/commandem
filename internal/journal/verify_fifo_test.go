//go:build unix

package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// The vulnerable Verify would hang opening a write-only FIFO with no reader.
// Only this re-executed helper ever calls it; the parent independently kills and
// reaps that exact child after three seconds, regardless of the outer Go timeout.
// The child also exits itself after four seconds if its parent has disappeared.
func TestVerifyFIFOChildHelper(t *testing.T) {
	if os.Getenv("JOURNAL_VERIFY_FIFO_CHILD") != "1" {
		return
	}
	dir := os.Getenv("JOURNAL_VERIFY_FIFO_DIR")
	if dir == "" || !filepath.IsAbs(dir) {
		t.Fatal("missing owned FIFO fixture")
	}
	// Independent of the parent's CommandContext: if the parent is killed,
	// a vulnerable FIFO open must not leave this helper orphaned indefinitely.
	watchdog := time.AfterFunc(4*time.Second, func() { os.Exit(29) })
	defer watchdog.Stop()
	j := &Journal{Dir: dir}
	r := j.Verify()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("JOURNAL_FIFO_RESULT:" + string(raw))
}
func TestVerifyFIFOIsRefusedWithoutBlockingParent(t *testing.T) {
	j := fixture(t)
	enableFixture(t, j)
	addEvent(t, j)
	lock := filepath.Join(j.Dir, "journal.lck")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(lock, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVerifyFIFOChildHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), "JOURNAL_TEST_HELPER=", "JOURNAL_VERIFY_FIFO_CHILD=1", "JOURNAL_VERIFY_FIFO_DIR="+j.Dir)
	cmd.WaitDelay = 200 * time.Millisecond
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("Verify blocked on owned FIFO; independent parent killed and reaped helper: %v", ctx.Err())
	}
	if err != nil {
		t.Fatalf("Verify helper failed: %v\n%s", err, output.String())
	}
	var report Report
	found := false
	for _, line := range strings.Split(output.String(), "\n") {
		if strings.HasPrefix(line, "JOURNAL_FIFO_RESULT:") {
			if found {
				t.Fatal("duplicate helper result")
			}
			found = true
			if err = json.Unmarshal([]byte(strings.TrimPrefix(line, "JOURNAL_FIFO_RESULT:")), &report); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !found {
		t.Fatalf("Verify helper did not report closure: %s", output.String())
	}
	if !report.HasSevere() || report.Count("source_busy_or_unavailable") != 1 || report.Writable {
		t.Fatalf("unsafe FIFO reported intact or writable: %+v", report)
	}
	if fi, err := os.Lstat(lock); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("read-only Verify replaced FIFO: %v %v", fi, err)
	}
}
