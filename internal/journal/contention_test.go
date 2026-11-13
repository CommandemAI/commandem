package journal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func contention(t *testing.T, n int, noLock bool) (events []Event, invalid int) {
	t.Helper()
	j := fixture(t)
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	h, err := j.prepare(Event{Type: SegmentOpened, Payload: json.RawMessage(`{"prev":null}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(h)
	if err = os.WriteFile(j.segmentPath(), append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmds := make([]*exec.Cmd, n)
	errs := make([]bytes.Buffer, n)
	for i := range cmds {
		extra := []string{"JOURNAL_TEST_WRITER=worker" + strconv.Itoa(i), "JOURNAL_TEST_SPLIT=1"}
		if noLock {
			extra = append(extra, "JOURNAL_TEST_NO_LOCK=1")
		}
		cmd := child(ctx, "append", j, 1000, extra...)
		cmd.Stderr = &errs[i]
		cmd.Stdout = nil
		cmds[i] = cmd
		if err = cmd.Start(); err != nil {
			for _, c := range cmds {
				if c != nil && c.Process != nil {
					_ = c.Process.Kill()
					_ = c.Wait()
				}
			}
			t.Fatal(err)
		}
	}
	for i, cmd := range cmds {
		err := cmd.Wait()
		if err != nil && !noLock {
			t.Errorf("writer%d failed: %v %s", i, err, errs[i].String())
		}
	}
	if ctx.Err() != nil {
		t.Fatal("contention parent bound elapsed; children reaped")
	}
	rows, bad, tail, err := rawEvents(j)
	if err != nil {
		t.Fatal(err)
	}
	if tail > 0 {
		bad++
	}
	return rows, bad
}
func TestTwoProcessContention(t *testing.T) {
	for _, n := range []int{2, 8} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			rows, bad := contention(t, n, false)
			if bad != 0 {
				t.Fatalf("locked writers produced %d invalid records", bad)
			}
			ids := map[string]bool{}
			counter := map[string]int{}
			total := 0
			for _, e := range rows {
				if e.Type != OwnerSeen {
					continue
				}
				if ids[e.ID] {
					t.Errorf("duplicate event id %s", e.ID)
				}
				ids[e.ID] = true
				var p struct{ Reason string }
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatal(err)
				}
				who, num, ok := strings.Cut(p.Reason, ":")
				k, err := strconv.Atoi(num)
				if !ok || err != nil {
					t.Fatalf("counter metadata missing: %s", e.Payload)
				}
				if k != counter[who]+1 {
					t.Errorf("%s order%d after%d", who, k, counter[who])
				}
				counter[who] = k
				total++
			}
			if total != n*1000 || len(counter) != n {
				t.Errorf("got%d events/%d writers, want%d/%d", total, len(counter), n*1000, n)
			}
		})
	}
	_, invalid := contention(t, 8, true)
	if invalid == 0 {
		t.Fatal("no-lock split-write control did not expose an invalid line; instrument not validated")
	}
	t.Logf("deliberately unlocked split-write control produced%d invalid records", invalid)
}
