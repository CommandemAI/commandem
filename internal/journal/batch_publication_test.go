//go:build unix

package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func publicationAdmission(ctx context.Context, s Subject) (SubjectPrivacy, error) {
	if err := ctx.Err(); err != nil {
		return SubjectPrivacyUnknown, err
	}
	if s.Project != "Harbor Desk" || (!strings.HasPrefix(s.Run, "batch-") && !strings.HasPrefix(s.Run, "healthy-")) {
		return SubjectPrivacyUnknown, nil
	}
	return SubjectPersistent, nil
}
func publicationEvents(prefix string, n int) []Event {
	out := make([]Event, 0, n)
	for i := 0; i < n; i++ {
		id, _ := newID()
		out = append(out, Event{ID: id, Type: OwnerSeen, Subject: Subject{Project: "Harbor Desk", Run: fmt.Sprintf("%s-%d", prefix, i)}, Idem: fmt.Sprintf("%s-%d", prefix, i), Payload: json.RawMessage(`{"reason":"synthetic publication control"}`)})
	}
	return out
}
func TestBatchPublicationProcessHelper(t *testing.T) {
	if os.Getenv("JOURNAL_BATCH_PUBLICATION_CHILD") != "1" {
		return
	}
	// Independent of the parent CommandContext; no orphaned helper can await the
	// test host forever. This child starts no grandchildren/providers/processes.
	timer := time.AfterFunc(5*time.Second, func() { os.Exit(29) })
	defer timer.Stop()
	dir := os.Getenv("JOURNAL_BATCH_PUBLICATION_DIR")
	if !filepath.IsAbs(dir) {
		os.Exit(20)
	}
	j := &Journal{Dir: dir, AdmitSubject: publicationAdmission}
	mode := os.Getenv("JOURNAL_BATCH_PUBLICATION_MODE")
	witness := filepath.Join(dir, "batch-phase-witness")
	if mode == "after-sync" || mode == "after-checkpoint" {
		ops := j.fs()
		publish := ops.writeCheckpoint
		ops.writeCheckpoint = func(path string, raw []byte) error {
			if mode == "after-checkpoint" {
				if err := publish(path, raw); err != nil {
					os.Exit(27)
				}
			}
			phase := "after-data-sync-before-checkpoint\n"
			if mode == "after-checkpoint" {
				phase = "after-checkpoint-before-ack\n"
			}
			if err := os.WriteFile(witness, []byte(phase), 0600); err != nil {
				os.Exit(21)
			}
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
			select {}
		}
		j.ops = &ops
	} else if mode != "healthy" {
		cut, err := strconv.Atoi(mode)
		if err != nil {
			os.Exit(22)
		}
		ops := j.fs()
		open := ops.openFile
		ops.openFile = func(path string, flags int, perm os.FileMode) (appendFile, error) {
			f, err := open(path, flags, perm)
			if err != nil {
				return nil, err
			}
			if filepath.Ext(path) != ".jsonl" {
				return f, nil
			}
			return &splitTestFile{appendFile: f, cut: cut, beforeCrash: func() {
				if err := os.WriteFile(witness, []byte("mid-data-write\n"), 0600); err != nil {
					os.Exit(23)
				}
			}}, nil
		}
		j.ops = &ops
	}
	refs, err := j.AppendBatch(context.Background(), publicationEvents("batch", 32))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(24)
	}
	if err = json.NewEncoder(os.Stdout).Encode(map[string]int{"acknowledged": len(refs)}); err != nil {
		os.Exit(25)
	}
}
func publicationFixture(t *testing.T) *Journal {
	t.Helper()
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_CHAT_INCOGNITO", "")
	t.Setenv("COMMANDEM_PRIVACY_MODE", "")
	j := &Journal{Dir: filepath.Join(root, "journal"), AdmitSubject: publicationAdmission}
	if _, err := j.Enable(context.Background()); err != nil {
		t.Fatal(err)
	}
	return j
}
func publicationChild(t *testing.T, j *Journal, mode string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBatchPublicationProcessHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), "JOURNAL_TEST_HELPER=", "JOURNAL_BATCH_PUBLICATION_CHILD=1", "JOURNAL_BATCH_PUBLICATION_DIR="+j.Dir, "JOURNAL_BATCH_PUBLICATION_MODE="+mode)
	cmd.WaitDelay = 250 * time.Millisecond
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		t.Fatalf("child exceeded independent parent bound; killed/reaped: %v %s", ctx.Err(), stderr.String())
	}
	if err != nil {
		t.Logf("child retained stderr: %s", stderr.String())
	}
	return out, err
}
func publicationIDs(t *testing.T, j *Journal) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	_, _, err := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
		if e.Type == OwnerSeen {
			seen[e.ID] = true
		}
		return true
	})
	if err != nil && !errors.Is(err, ErrUnpublishedBatch) {
		t.Fatal(err)
	}
	return seen
}
func TestBatchPublicationSIGKILLNeverPublishesPartialBatch(t *testing.T) {
	for _, mode := range []string{"1", "-2", "-1", "after-sync"} {
		t.Run(mode, func(t *testing.T) {
			j := publicationFixture(t)
			healthy := publicationEvents("healthy", 5)
			if _, err := j.AppendBatch(context.Background(), healthy); err != nil {
				t.Fatal(err)
			}
			checkpointBefore, err := os.ReadFile(j.checkpointPath())
			if err != nil {
				t.Fatal(err)
			}
			out, err := publicationChild(t, j, mode)
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("fault not delivered: expected SIGKILL, got err=%v output=%s", err, out)
			}
			status, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
				t.Fatalf("child stopped for a different cause: %v", err)
			}
			if bytes.Contains(out, []byte("acknowledged")) {
				t.Fatal("killed batch was acknowledged")
			}
			witness, err := os.ReadFile(filepath.Join(j.Dir, "batch-phase-witness"))
			if err != nil || len(witness) == 0 {
				t.Fatalf("crash prerequisite not received: %q %v", witness, err)
			}
			c, err := j.readCheckpoint()
			if err != nil {
				t.Fatal(err)
			}
			bytesBefore, err := os.ReadFile(filepath.Join(j.Dir, c.Segment))
			if err != nil {
				t.Fatal(err)
			}
			// The instrument must observe the physical uncommitted bytes; otherwise a
			// zero-count assertion could pass without ever hitting the fault condition.
			if int64(len(bytesBefore)) <= c.Bytes {
				t.Fatal("crash did not leave an unpublished suffix")
			}
			seen := publicationIDs(t, j)
			if len(seen) != len(healthy) {
				t.Fatalf("partial unacknowledged batch visible: got%d want%d", len(seen), len(healthy))
			}
			for _, e := range healthy {
				if !seen[e.ID] {
					t.Errorf("previously acknowledged id lost: %s", e.ID)
				}
			}
			checkpointAfter, _ := os.ReadFile(j.checkpointPath())
			if !bytes.Equal(checkpointBefore, checkpointAfter) {
				t.Fatal("killed append advanced checkpoint")
			}
			if _, err = j.Append(context.Background(), publicationEvents("healthy-later", 1)[0]); !errors.Is(err, ErrUnpublishedBatch) {
				t.Fatalf("pending batch silently followed/discarded: %v", err)
			}
			bytesAfter, _ := os.ReadFile(filepath.Join(j.Dir, c.Segment))
			if !bytes.Equal(bytesBefore, bytesAfter) {
				t.Fatal("read/refused append changed pending source bytes")
			}
		})
	}
}
func TestBatchPublicationHealthyWholeBatchRemainsVisible(t *testing.T) {
	j := publicationFixture(t)
	out, err := publicationChild(t, j, "healthy")
	if err != nil {
		t.Fatalf("healthy child failed: %v %s", err, out)
	}
	var ack struct {
		Acknowledged int `json:"acknowledged"`
	}
	if json.Unmarshal(bytes.TrimSpace(bytes.Split(out, []byte("\nPASS"))[0]), &ack) != nil || ack.Acknowledged != 32 {
		t.Fatalf("healthy actual acknowledgment missing: %s", out)
	}
	if n := len(publicationIDs(t, j)); n != 32 {
		t.Fatalf("healthy actual receiver saw%d want32", n)
	}
}

// Publication can finish before the caller receives an acknowledgment. Preserve
// that uncertainty; this is all-or-none publication, not exactly-once delivery.
func TestBatchPublicationAfterCheckpointBeforeAckIsWholeAndUncertain(t *testing.T) {
	j := publicationFixture(t)
	out, err := publicationChild(t, j, "after-checkpoint")
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("after-checkpoint fault not delivered: %v %s", err, out)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatalf("different child exit: %v", err)
	}
	if bytes.Contains(out, []byte("acknowledged")) {
		t.Fatal("crashed caller unexpectedly acknowledged")
	}
	if n := len(publicationIDs(t, j)); n != 32 {
		t.Fatalf("published batch must be wholly visible despite unknown ACK: %d", n)
	}
}
