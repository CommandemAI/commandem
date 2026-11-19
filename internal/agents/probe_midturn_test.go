package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/CommandemAI/commandem/internal/policy"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/claudebin"
)

// TestProbeMidTurnStdin answers the empirical premise chat steering
// (roadmap phase 29) depends on: what does the claude CLI do when a
// SECOND stream-json user message is written to its stdin while a turn
// is still generating? Three candidate worlds:
//
//	(a) STEER      - claude incorporates B into the running turn
//	                 (one result event; the answer reflects B)
//	(b) AUTO-QUEUE - claude finishes turn A untouched, then runs B as
//	                 the next turn with no error (two result events)
//	(c) CORRUPT    - the stream errors / drops events / claude exits
//
// The proxy's hold-back queue (sendTurns waiting on `ready`) was built
// assuming (c) was possible; if the answer is (a) or (b) the hold-back
// can be replaced with immediate write-through.
//
// Live, opt-in only: spends one short claude session (two small turns).
// Set COMMANDEM_PROBE_MIDTURN=1 to enable; otherwise this test skips
// (same gating as TestProbeRateLimitEvent -- it must never spend quota
// in a plain `go test ./...`).
//
// The probe writes a full per-line transcript to a temp file (path
// reported in test output) so the answer can be inspected directly.
// It is a discovery probe, not a contract test: it asserts nothing
// beyond "claude ran"; the classification is reported via t.Logf.
func TestProbeMidTurnStdin(t *testing.T) {
	if os.Getenv("COMMANDEM_PROBE_MIDTURN") != "1" {
		t.Skip("set COMMANDEM_PROBE_MIDTURN=1 to run the probe " +
			"(spends one short claude session)")
	}

	claudeBin := claudebin.Path()
	if claudeBin == "" {
		t.Fatal(claudebin.NotFoundMsg)
	}

	workingDir, err := os.MkdirTemp("", "polaris-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(workingDir)

	artifact, err := os.CreateTemp("", "polaris-probe-midturn-*.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	artifactPath := artifact.Name()
	defer artifact.Close()
	var artMu sync.Mutex
	record := func(prefix string, line []byte) {
		artMu.Lock()
		defer artMu.Unlock()
		fmt.Fprintf(artifact, "%s %s\n", prefix, line)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// Faithful to the chat proxy's exact argv: chatArgs, mode default,
	// no resume, no interactive-approval settings.
	cmd := exec.CommandContext(ctx, claudeBin,
		chatArgs(policy.EffectiveFor(""), "default", "", false, "", "", "", false, false, AutonomyStandard)...)
	cmd.Dir = workingDir
	cmd.Env = claudeEnv()
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start claude: %v", err)
	}

	// Message A generates for several seconds; message B is written
	// mid-generation and demands an unmistakable token so the transcript
	// shows WHERE it took effect.
	const taskA = "Count slowly from 1 to 30, one number per line. " +
		"Do not use any tools. Do not stop early."
	const taskB = "STOP counting immediately. Reply with exactly the " +
		"single word STEERED and nothing else."

	// Stdout pump: classify events, timestamp them relative to the
	// B-write so the report shows ordering.
	type obs struct {
		mu            sync.Mutex
		typeCounts    map[string]int
		results       []string // raw result lines
		errors        []string // error-shaped lines
		assistantText strings.Builder
		firstDelta    chan struct{}
		firstDeltaSet bool
		deltaAfterB   int
		bWritten      bool // guarded by mu
	}
	o := &obs{typeCounts: map[string]int{}, firstDelta: make(chan struct{})}

	pumpDone := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			line := append([]byte{}, sc.Bytes()...)
			record("OUT", line)
			var head struct {
				Type    string `json:"type"`
				Subtype string `json:"subtype"`
				IsError bool   `json:"is_error"`
			}
			o.mu.Lock()
			if err := json.Unmarshal(line, &head); err != nil {
				o.typeCounts["_unparseable"]++
				o.mu.Unlock()
				continue
			}
			o.typeCounts[head.Type]++
			switch head.Type {
			case "stream_event":
				var se struct {
					Event struct {
						Type  string `json:"type"`
						Delta struct {
							Type string `json:"type"`
							Text string `json:"text"`
						} `json:"delta"`
					} `json:"event"`
				}
				if json.Unmarshal(line, &se) == nil &&
					se.Event.Type == "content_block_delta" &&
					se.Event.Delta.Type == "text_delta" {
					o.assistantText.WriteString(se.Event.Delta.Text)
					if !o.firstDeltaSet {
						o.firstDeltaSet = true
						close(o.firstDelta)
					}
					if o.bWritten {
						o.deltaAfterB++
					}
				}
			case "result":
				o.results = append(o.results, string(line))
				if head.IsError {
					o.errors = append(o.errors, string(line))
				}
			case "error":
				o.errors = append(o.errors, string(line))
			}
			o.mu.Unlock()
		}
		pumpDone <- sc.Err()
	}()

	writeTurn := func(text string) {
		msg, merr := claudeUserMessage(text, nil)
		if merr != nil {
			t.Fatalf("encode turn: %v", merr)
		}
		record("IN ", msg)
		if _, werr := stdin.Write(append(msg, '\n')); werr != nil {
			t.Fatalf("write stdin: %v", werr)
		}
	}

	writeTurn(taskA)

	// Wait for the turn to be genuinely generating (first text delta),
	// then a beat more, then inject B mid-turn.
	select {
	case <-o.firstDelta:
	case <-time.After(90 * time.Second):
		t.Fatal("no text delta from claude within 90s; cannot inject mid-turn")
	}
	time.Sleep(1500 * time.Millisecond)
	o.mu.Lock()
	o.bWritten = true
	textAtB := o.assistantText.String()
	o.mu.Unlock()
	writeTurn(taskB)
	bWriteAt := time.Now()

	// EOF: the proxy's own discipline (sendTurns closes stdin when the
	// client is done; claude drains what it has and exits).
	_ = stdin.Close()

	scanErr := <-pumpDone
	waitErr := cmd.Wait()
	_ = bWriteAt

	o.mu.Lock()
	defer o.mu.Unlock()
	fullText := o.assistantText.String()
	textAfterB := strings.TrimPrefix(fullText, textAtB)

	t.Logf("=== probe result (claude %s) ===", claudeVersionString(claudeBin))
	t.Logf("transcript:        %s", artifactPath)
	t.Logf("claude wait err:   %v", waitErr)
	t.Logf("scanner err:       %v", scanErr)
	t.Logf("event-type breakdown:")
	for _, k := range sortedKeys(o.typeCounts) {
		t.Logf("  %-24s %d", k, o.typeCounts[k])
	}
	t.Logf("result events:     %d", len(o.results))
	for i, r := range o.results {
		if len(r) > 600 {
			r = r[:600] + "..."
		}
		t.Logf("  result[%d]: %s", i, r)
	}
	t.Logf("error events:      %d", len(o.errors))
	for _, e := range o.errors {
		t.Logf("  error: %s", e)
	}
	t.Logf("assistant text before B (%d bytes): %q", len(textAtB), clip(textAtB, 200))
	t.Logf("assistant text after  B (%d bytes): %q", len(textAfterB), clip(textAfterB, 400))

	// Classification (reported, not asserted).
	steered := strings.Contains(textAfterB, "STEERED")
	switch {
	case scanErr != nil || waitErr != nil || len(o.errors) > 0:
		t.Logf("VERDICT: (c) ERROR/CORRUPT -- the stream or the process " +
			"failed after the mid-turn write. Keep the hold-back.")
	case len(o.results) >= 2 && steered:
		t.Logf("VERDICT: (b) AUTO-QUEUE -- claude finished turn A, then ran "+
			"B as the next turn (%d results, STEERED answered in a later "+
			"turn), no error. Write-through is safe; claude serializes "+
			"turns itself.", len(o.results))
	case len(o.results) == 1 && steered:
		t.Logf("VERDICT: (a) STEER -- claude incorporated B into the " +
			"running turn (one result; STEERED appeared mid-turn).")
	case len(o.results) >= 1 && !steered:
		t.Logf("VERDICT: (c')/DROPPED -- claude neither steered nor queued " +
			"B (no STEERED anywhere, no error). Mid-turn stdin is silently " +
			"lost; the hold-back must stay.")
	default:
		t.Logf("VERDICT: INCONCLUSIVE -- inspect the transcript.")
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func claudeVersionString(bin string) string {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
