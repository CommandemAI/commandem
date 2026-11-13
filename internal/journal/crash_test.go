package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func child(ctx context.Context, mode string, j *Journal, count int, extra ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), "JOURNAL_TEST_HELPER="+mode, "JOURNAL_TEST_DIR="+j.Dir, "JOURNAL_TEST_COUNT="+strconv.Itoa(count))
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
			j := fixture(t)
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
			fragmentStart := int64(len(contents(t, j.segmentPath()))) - originalTail
			seen := map[string]bool{}
			for _, e := range before {
				seen[e.ID] = true
			}
			for _, id := range acked {
				if !seen[id] {
					t.Errorf("acknowledged id %s lost", id)
				}
			}
			if _, err = j.Append(context.Background(), event(t)); err != nil {
				t.Fatal(err)
			}
			after, invalid, tail, err := rawEvents(j)
			if err != nil {
				t.Fatal(err)
			}
			business, torn := 0, 0
			for _, e := range after {
				if e.Type == OwnerSeen {
					business++
				}
				if e.Type == TornTail {
					torn++
					var p struct{ Offset, Bytes int64 }
					if json.Unmarshal(e.Payload, &p) != nil {
						t.Error("invalid torn-tail metadata")
					}
					if p.Bytes != originalTail || p.Offset != fragmentStart {
						t.Errorf("torn range offset=%d bytes=%d, want offset=%d bytes=%d", p.Offset, p.Bytes, fragmentStart, originalTail)
					}
				}
			}
			seenAfter := map[string]bool{}
			for _, e := range after {
				seenAfter[e.ID] = true
			}
			for _, id := range acked {
				if !seenAfter[id] {
					t.Errorf("repair suppressed acknowledged id %s", id)
				}
			}
			if business != 51 {
				t.Errorf("next complete event glued/lost: %d business events, want51", business)
			}
			if torn != 1 {
				t.Errorf("torn explanations=%d, want1", torn)
			}
			if tail != 0 {
				t.Errorf("next append left %d trailing bytes", tail)
			}
			wantInvalid := 1
			if cut == -1 {
				wantInvalid = 0
			}
			if invalid != wantInvalid {
				t.Errorf("raw invalid fragment count=%d want%d (valid unterminated JSON is suppressed by its explanation)", invalid, wantInvalid)
			}
		})
	}
}
func killSample(t *testing.T, bad bool) (acked, missing int) {
	t.Helper()
	j := fixture(t)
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
