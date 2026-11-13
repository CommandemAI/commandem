package journal

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func child(ctx context.Context, mode string, j *Journal, count int, extra ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), "JOURNAL_TEST_HELPER="+mode, "JOURNAL_TEST_DIR="+j.Dir, "JOURNAL_TEST_COUNT="+strconv.Itoa(count), "JOURNAL_TEST_NOW="+j.clock().Format(time.RFC3339Nano))
	cmd.Env = append(cmd.Env, extra...)
	return cmd
}
func rawEvents(j *Journal) ([]Event, int, int, error) {
	b, err := os.ReadFile(j.segmentPath())
	if err != nil {
		return nil, 0, 0, err
	}
	parts := bytes.Split(b, []byte{'\n'})
	tail := len(parts[len(parts)-1])
	var out []Event
	var offsets []int64
	drop := map[int]bool{}
	invalid := 0
	var offset int64
	for _, line := range parts[:len(parts)-1] {
		var e Event
		if json.Unmarshal(line, &e) != nil {
			invalid++
			offset += int64(len(line) + 1)
			continue
		}
		if e.Type == TornTail {
			var p struct{ Offset, Bytes int64 }
			if json.Unmarshal(e.Payload, &p) == nil {
				for i, at := range offsets {
					if at == p.Offset {
						drop[i] = true
					}
				}
			}
		}
		out = append(out, e)
		offsets = append(offsets, offset)
		offset += int64(len(line) + 1)
	}
	filtered := out[:0]
	for i, e := range out {
		if !drop[i] {
			filtered = append(filtered, e)
		}
	}
	return filtered, invalid, tail, nil
}
func TestCrashMidAppend(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGKILL process-death check is Unix-only")
	}
	for _, cut := range []int{1, -2, -1} {
		t.Run(fmt.Sprint(cut), func(t *testing.T) {
			j := enabledFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := child(ctx, "crash", j, 50, "JOURNAL_TEST_CUT="+strconv.Itoa(cut))
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			if err == nil {
				t.Fatal("crash helper did not die")
			}
			if ctx.Err() != nil {
				t.Fatalf("crash helper timed out: %s", stderr.String())
			}
			acked := strings.Fields(string(stdout))
			if len(acked) != 50 {
				t.Fatalf("acked=%d, want50: %s", len(acked), stderr.String())
			}
			before, invalid, tail, err := rawEvents(j)
			if err != nil {
				t.Fatal(err)
			}
			if invalid != 0 || tail == 0 {
				t.Fatalf("crash seam failed to leave exactly one unterminated fragment: invalid=%d tail=%d", invalid, tail)
			}
			originalTail := int64(tail)
			rawBefore := contents(t, j.segmentPath())
			fragmentStart := int64(len(rawBefore)) - originalTail
			seen := map[string]bool{}
			for _, e := range before {
				seen[e.ID] = true
			}
			for _, id := range acked {
				if !seen[id] {
					t.Errorf("acknowledged id %s lost", id)
				}
			}
			checkpointBefore := contents(t, j.checkpointPath())
			if _, err = j.Append(context.Background(), event(t)); !errors.Is(err, ErrUnpublishedBatch) {
				t.Fatalf("unpublished suffix was accepted/discarded implicitly: %v", err)
			}
			if !bytes.Equal(rawBefore, contents(t, j.segmentPath())) || !bytes.Equal(checkpointBefore, contents(t, j.checkpointPath())) {
				t.Fatal("refused append changed source/publication")
			}
			scanned := map[string]bool{}
			_, st, scanErr := j.Scan(Cursor{}, func(_ Ref, e Event) bool {
				if e.Type == OwnerSeen {
					scanned[e.ID] = true
				}
				return true
			})
			if !errors.Is(scanErr, ErrUnpublishedBatch) || len(scanned) != 50 || st.UnpublishedBytes != originalTail {
				t.Fatalf("pre-repair actual Scan exposed unacknowledged bytes/lost ACKs: events=%d stats=%+v err=%v", len(scanned), st, scanErr)
			}
			for _, id := range acked {
				if !scanned[id] {
					t.Errorf("pre-repair Scan lost acknowledged id %s", id)
				}
			}
			// Explicit administrative treatment on this private fixture; never inferred
			// from a reader or silently performed by the next Append.
			t.Setenv("COMMANDEM_AGENT_RUN", "")
			t.Setenv("COMMANDEM_PLUGIN", "")
			repairCtx, repairCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer repairCancel()
			result, err := j.Repair(repairCtx, false)
			if err != nil || !result.Changed || len(result.Actions) != 1 {
				t.Fatalf("explicit repair failed: %+v %v", result, err)
			}
			action := result.Actions[0]
			if !action.Applied || action.Start != fragmentStart || action.End != int64(len(rawBefore)) {
				t.Fatalf("repair preserved wrong range: %+v", action)
			}
			digest := sha256.Sum256(rawBefore[fragmentStart:])
			if action.SHA256 != hex.EncodeToString(digest[:]) {
				t.Fatalf("quarantine receipt digest differs from exact suffix: %+v", action)
			}
			artifact := filepath.Join(filepath.Dir(j.Dir), filepath.Base(j.Dir)+".quarantine", action.Artifact)
			preserved, err := os.ReadFile(artifact)
			if err != nil || !bytes.Equal(preserved, rawBefore[fragmentStart:]) {
				t.Fatalf("quarantine lost/changed unacknowledged bytes: %q %v", preserved, err)
			}
			if fi, err := os.Stat(artifact); err != nil || fi.Mode().Perm() != 0600 {
				t.Fatalf("quarantine not private: %v %v", fi, err)
			}
			if !bytes.Equal(contents(t, j.segmentPath()), rawBefore[:fragmentStart]) {
				t.Fatal("repair changed the acknowledged prefix")
			}
			if _, err = j.Append(context.Background(), event(t)); err != nil {
				t.Fatal(err)
			}
			after, invalid, tail, err := rawEvents(j)
			if err != nil {
				t.Fatal(err)
			}
			business := 0
			seenAfter := map[string]bool{}
			for _, e := range after {
				seenAfter[e.ID] = true
				if e.Type == OwnerSeen {
					business++
				}
			}
			for _, id := range acked {
				if !seenAfter[id] {
					t.Errorf("repair suppressed acknowledged id %s", id)
				}
			}
			if business != 51 || invalid != 0 || tail != 0 {
				t.Fatalf("post-repair physical records: business=%d invalid=%d tail=%d", business, invalid, tail)
			}
			final := map[string]bool{}
			_, _, err = j.Scan(Cursor{}, func(_ Ref, e Event) bool {
				if e.Type == OwnerSeen {
					final[e.ID] = true
				}
				return true
			})
			if err != nil || len(final) != 51 {
				t.Fatalf("post-repair actual Scan: events=%d err=%v", len(final), err)
			}
			for _, id := range acked {
				if !final[id] {
					t.Errorf("post-repair Scan lost acknowledged id %s", id)
				}
			}
			if report := j.Verify(); report.HasSevere() || report.Count("invalid_unexplained") != 0 {
				t.Fatalf("post-repair Verify not intact: %+v", report)
			}

		})
	}
}
func killSample(t *testing.T, bad bool) (acked, missing int) {
	t.Helper()
	j := enabledFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	mode := "stream"
	if bad {
		mode = "ack-before"
	}
	cmd := child(ctx, mode, j, 10000)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	var ids []string
	var mu sync.Mutex
	ready := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s := bufio.NewScanner(pipe)
		for s.Scan() {
			mu.Lock()
			ids = append(ids, s.Text())
			mu.Unlock()
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatalf("no acknowledged event: %s", stderr.String())
	}
	time.Sleep(time.Duration(rand.IntN(4)) * time.Millisecond)
	_ = cmd.Process.Kill()
	<-done
	_ = cmd.Wait()
	events, _, _, err := rawEvents(j)
	if os.IsNotExist(err) && bad {
		events = nil
	} else if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, e := range events {
		found[e.ID] = true
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range ids {
		if !found[id] {
			missing++
		}
	}
	return len(ids), missing
}

// SIGKILL preserves the OS page cache. This checks process-death recovery only;
// it would pass with Sync removed. TestBatchIsOneWriteOneSync checks the Sync
// invocation separately. Neither control proves power-loss durability.
func TestKillNineLosesNoAcknowledgedEvent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix SIGKILL check")
	}
	lostControl := 0
	for i := 0; i < 20; i++ {
		n, lost := killSample(t, false)
		if n < 1 || lost != 0 {
			t.Fatalf("round%d acknowledged=%d missing=%d", i, n, lost)
		}
		_, lost = killSample(t, true)
		lostControl += lost
	}
	if lostControl == 0 {
		t.Fatal("before-append control never lost an acknowledgment: instrument cannot detect loss")
	}
	t.Logf("20 healthy rounds lost0; before-append control exposed %d missing acknowledgments", lostControl)
}
