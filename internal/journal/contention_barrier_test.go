package journal

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

type splitControlEvent struct {
	writer int
	phase  string
	err    error
}

// Only the deliberately unlocked harmful control uses this two-phase fixture.
// No writer can mutate the unchanged committed prefix until all helpers have
// actually entered splitTestFile.Write. No second half can complete a line until
// every helper has written its first half. Thus prefix refusal before delivery
// cannot be mistaken for evidence that this control corrupted a line.
func contentionWithSplitBarrier(t *testing.T, j *Journal, n int, ctx context.Context) ([]Event, int) {
	t.Helper()
	if n < 2 || n > 8 {
		t.Fatal("split barrier requires 2..8 owned helpers")
	}
	cmds := make([]*exec.Cmd, n)
	inputs := make([]io.WriteCloser, n)
	drained := make([]chan struct{}, n)
	stderr := make([]bytes.Buffer, n)
	witness := make(chan splitControlEvent, 4*n)
	// Cleanup runs even for an early ready/half admission failure. The existing
	// parent CommandContext and independent helper watchdog remain the hard bound.
	defer func() {
		for _, in := range inputs {
			if in != nil {
				_ = in.Close()
			}
		}
		for _, cmd := range cmds {
			if cmd != nil && cmd.Process != nil && cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
			}
		}
		for _, cmd := range cmds {
			if cmd != nil && cmd.Process != nil && cmd.ProcessState == nil {
				_ = cmd.Wait()
			}
		}
		for _, done := range drained {
			if done != nil {
				<-done
			}
		}
	}()
	for i := range cmds {
		name := "worker" + strconv.Itoa(i)
		cmd := child(ctx, "append", j, contentionAppendsPerWriter, "JOURNAL_TEST_WRITER="+name, "JOURNAL_TEST_SPLIT=1", "JOURNAL_TEST_NO_LOCK=1", "JOURNAL_TEST_SPLIT_BARRIER=1")
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			_ = input.Close()
			t.Fatal(err)
		}
		inputs[i] = input
		cmds[i] = cmd
		cmd.Stderr = &stderr[i]
		if err = cmd.Start(); err != nil {
			_ = output.Close()
			t.Fatal(err)
		}
		done := make(chan struct{})
		drained[i] = done
		go func(writer int, expected string, output io.ReadCloser) {
			defer close(done)
			defer output.Close()
			scan := bufio.NewScanner(output)
			seen := map[string]bool{}
			for scan.Scan() {
				line := scan.Text()
				if !strings.HasPrefix(line, "JOURNAL_SPLIT_BARRIER") {
					continue
				} // Ordinary ACK IDs are drained, never treated as witnesses.
				parts := strings.Fields(line)
				if len(parts) != 3 || parts[0] != "JOURNAL_SPLIT_BARRIER" || parts[1] != expected || (parts[2] != "ready" && parts[2] != "half") || seen[parts[2]] {
					witness <- splitControlEvent{writer: writer, err: fmt.Errorf("invalid or duplicate owned split witness")}
					return
				}
				seen[parts[2]] = true
				witness <- splitControlEvent{writer: writer, phase: parts[2]}
			}
			witness <- splitControlEvent{writer: writer, phase: "closed", err: scan.Err()}
		}(i, name, output)
	}
	await := func(phase string) {
		seen := make(map[int]bool, n)
		for len(seen) < n {
			select {
			case event := <-witness:
				if event.err != nil || event.phase != phase || event.writer < 0 || event.writer >= n || seen[event.writer] {
					t.Fatalf("split barrier %s not delivered: writer=%d phase=%s err=%v", phase, event.writer, event.phase, event.err)
				}
				seen[event.writer] = true
			case <-ctx.Done():
				t.Fatalf("split barrier %s incomplete: %d/%d: %v", phase, len(seen), n, ctx.Err())
			}
		}
	}
	release := func(token byte) {
		for i, in := range inputs {
			n, err := in.Write([]byte{token})
			if err != nil || n != 1 {
				t.Fatalf("split barrier release %c writer%d: n=%d err=%v", token, i, n, err)
			}
		}
	}
	await("ready")
	release('R')
	await("half")
	release('H')
	for _, in := range inputs {
		_ = in.Close()
	}
	for i, cmd := range cmds {
		<-drained[i]   // Drain every ACK/witness before Wait closes its pipe.
		_ = cmd.Wait() // Corrupt publication may refuse; refusal alone is not success.
	}
	if ctx.Err() != nil {
		t.Fatalf("split barrier parent bound elapsed; owned helpers reaped: %v", ctx.Err())
	}
	rows, bad, tail, err := rawEvents(j)
	if err != nil {
		t.Fatal(err)
	}
	if bad == 0 {
		t.Fatalf("all split phases delivered but no COMPLETE malformed raw line (tail=%d): harmful control is not validated", tail)
	}
	if tail > 0 {
		bad++
	}
	t.Logf("unlocked split delivery: %d/%d ready, %d/%d first halves, malformed=%d; child refusal is not corruption evidence", n, n, n, n, bad)
	return rows, bad
}
