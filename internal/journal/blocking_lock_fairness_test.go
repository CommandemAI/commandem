package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type blockingFairPoint struct {
	Writer    int   `json:"writer"`
	Index     int   `json:"index"`
	Requested int64 `json:"requested_ns"`
	Acquired  int64 `json:"acquired_ns"`
	Released  int64 `json:"released_ns"`
	Wait      int64 `json:"wait_ns"`
}
type blockingFairResult struct {
	Writer    int                 `json:"writer"`
	Completed int                 `json:"completed"`
	Error     string              `json:"error,omitempty"`
	Points    []blockingFairPoint `json:"points"`
}

func TestBlockingFairnessChild(t *testing.T) {
	if os.Getenv("JOURNAL_BLOCK_FAIR_CHILD") != "1" {
		return
	}
	timer := time.AfterFunc(90*time.Second, func() { os.Exit(29) })
	defer timer.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	writer, err := strconv.Atoi(os.Getenv("JOURNAL_BLOCK_FAIR_WRITER"))
	if err != nil || writer < 0 || writer > 7 {
		t.Fatal("invalid writer")
	}
	dir := os.Getenv("JOURNAL_BLOCK_FAIR_DIR")
	if !filepath.IsAbs(dir) || dir != filepath.Join(os.Getenv("COMMANDEM_HOME"), "journal") {
		t.Fatal("fairness child escaped parent fixture")
	}
	when, err := time.Parse(time.RFC3339Nano, os.Getenv("JOURNAL_BLOCK_FAIR_NOW"))
	if err != nil {
		t.Fatal(err)
	}
	resultPath := os.Getenv("JOURNAL_BLOCK_FAIR_RESULT")
	if !filepath.IsAbs(resultPath) {
		t.Fatal("missing owned result path")
	}
	var mu sync.Mutex
	result := blockingFairResult{Writer: writer, Points: make([]blockingFairPoint, 0, 50)}
	index := 0
	var requested time.Time
	record := func(start time.Time) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		result.Points = append(result.Points, blockingFairPoint{Writer: writer, Index: index, Requested: start.UnixNano(), Acquired: now.UnixNano(), Wait: now.Sub(start).Nanoseconds()})
		requested = time.Time{}
	}
	j := &Journal{Dir: dir, AdmitSubject: ownedSubjectAdmission, now: func() time.Time { return when }}
	// Same split-write delay and all real Sync/publication cost as contention.
	testFileRoute(j, 0, true, false)
	ops := j.fs()
	block, try, unlock := ops.blockLock, ops.tryLock, ops.unlock
	ops.blockLock = func(f *os.File) error {
		start := time.Now()
		err := block(f)
		if err == nil {
			record(start)
		}
		return err
	}
	// Also measures an admitted untreated nonblocking implementation honestly.
	ops.tryLock = func(f *os.File) (bool, error) {
		if requested.IsZero() {
			requested = time.Now()
		}
		ok, err := try(f)
		if ok && err == nil {
			record(requested)
		}
		return ok, err
	}
	ops.unlock = func(f *os.File) error {
		err := unlock(f)
		mu.Lock()
		if n := len(result.Points); n > 0 {
			result.Points[n-1].Released = time.Now().UnixNano()
		}
		mu.Unlock()
		return err
	}
	j.ops = &ops
	defer func() {
		mu.Lock()
		body, err := json.Marshal(result)
		mu.Unlock()
		if err != nil {
			t.Error(err)
			return
		}
		f, err := os.OpenFile(resultPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Error(err)
			return
		}
		_, err = f.Write(append(body, '\n'))
		ce := f.Close()
		if err != nil || ce != nil {
			t.Errorf("fairness result write: %v %v", err, ce)
		}
	}()
	fmt.Fprintln(os.Stdout, "ready")
	if _, err = io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
		t.Fatal("parent start barrier missing")
	}
	for i := 1; i <= 50; i++ {
		mu.Lock()
		index = i
		mu.Unlock()
		e := event(t)
		e.Subject = Subject{Project: "Harbor", Run: fmt.Sprintf("fair%d-%d", writer, i)}
		e.Payload = json.RawMessage(fmt.Sprintf(`{"reason":"fair%d:%d"}`, writer, i))
		if _, err = j.Append(ctx, e); err != nil {
			mu.Lock()
			result.Error = err.Error()
			mu.Unlock()
			t.Errorf("writer%d failed: %v", writer, err)
			return
		}
		result.Completed++
	}
}
func TestBlockingEightWriterWaitIsBoundedAndSpreadMeasured(t *testing.T) {
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	output := t.TempDir()
	cmds := make([]*exec.Cmd, 8)
	starts := make([]io.WriteCloser, 8)
	buffers := make([]bytes.Buffer, 8)
	started := 0
	defer func() {
		for _, pipe := range starts {
			if pipe != nil {
				_ = pipe.Close()
			}
		}
		for i := 0; i < started; i++ {
			if cmds[i].ProcessState == nil {
				_ = cmds[i].Process.Kill()
				_ = cmds[i].Wait()
			}
		}
	}()
	for i := range cmds {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBlockingFairnessChild$", "-test.count=1", "-test.timeout=95s")
		env := []string{}
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "JOURNAL_TEST_") && !strings.HasPrefix(v, "JOURNAL_BLOCK_FAIR_") {
				env = append(env, v)
			}
		}
		cmd.Env = append(env, "JOURNAL_BLOCK_FAIR_CHILD=1", fmt.Sprintf("JOURNAL_BLOCK_FAIR_WRITER=%d", i), "JOURNAL_BLOCK_FAIR_DIR="+j.Dir, "JOURNAL_BLOCK_FAIR_NOW="+j.clock().Format(time.RFC3339Nano), "JOURNAL_BLOCK_FAIR_RESULT="+filepath.Join(output, fmt.Sprintf("%d.json", i)))
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = &buffers[i]
		starts[i], err = cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		started++
		// Child independent90s deadline also bounds this scanner if parent disappears.
		scanner := bufio.NewScanner(pipe)
		if !scanner.Scan() || scanner.Text() != "ready" {
			t.Fatalf("writer%d did not reach actual start barrier: %s", i, buffers[i].String())
		}
		// Drain the finite testing output so the child cannot block on a full pipe.
		go func() { _, _ = io.Copy(io.Discard, pipe) }()
	}
	for _, pipe := range starts {
		if _, err := pipe.Write([]byte{1}); err != nil {
			t.Fatal(err)
		}
		_ = pipe.Close()
	}
	failed := 0
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			failed++
			t.Errorf("writer%d failed: %v %s", i, err, buffers[i].String())
		}
	}
	if ctx.Err() != nil {
		t.Fatal("fairness parent bound elapsed; direct children reaped")
	}
	all := []blockingFairPoint{}
	maxWait, minWait := int64(0), int64(1<<62)
	perWriter := []map[string]int64{}
	for i := 0; i < 8; i++ {
		raw, err := os.ReadFile(filepath.Join(output, fmt.Sprintf("%d.json", i)))
		if err != nil {
			t.Fatalf("missing actual writer%d result: %v", i, err)
		}
		var result blockingFairResult
		if err = json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		if result.Writer != i || result.Completed != 50 || len(result.Points) != 50 || result.Error != "" {
			t.Errorf("writer%d incomplete: completed%d locks%d error%s", i, result.Completed, len(result.Points), result.Error)
		}
		max := int64(0)
		for _, p := range result.Points {
			if p.Released < p.Acquired || p.Acquired < p.Requested {
				t.Fatal("invalid acquisition/release timing")
			}
			if p.Wait > max {
				max = p.Wait
			}
			if p.Wait > maxWait {
				maxWait = p.Wait
			}
			if p.Wait < minWait {
				minWait = p.Wait
			}
			all = append(all, p)
			if p.Wait >= defaultLockBudget.Nanoseconds() {
				t.Errorf("writer%d acquisition%d exceeded unchanged5s budget: %s", i, p.Index, time.Duration(p.Wait))
			}
		}
		perWriter = append(perWriter, map[string]int64{"writer": int64(i), "completed": int64(result.Completed), "max_wait_ns": max})
	}
	rows, bad, tail, err := rawEvents(j)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range rows {
		if e.Type == OwnerSeen {
			count++
		}
	}
	if bad != 0 || tail != 0 || count != 400 {
		t.Errorf("real8writer writes corrupted/lost: records%d invalid%d tail%d", count, bad, tail)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Acquired < all[j].Acquired })
	overtakes := 0
	for i, p := range all {
		for _, prior := range all[:i] {
			if prior.Requested > p.Requested {
				overtakes++
			}
		}
	}
	summary := map[string]any{"writers": 8, "turns_each": 50, "failed_children": failed, "max_wait_ns": maxWait, "spread_ns": maxWait - minWait, "per_writer": perWriter, "request_order_overtakes": overtakes, "acquisition_order": all, "interpretation": "request timestamps precede kernel enqueue; descriptive overtakes are not proof of strict kernel FIFO"}
	body, _ := json.Marshal(summary)
	t.Logf("FAIRNESS %s", body)
}
