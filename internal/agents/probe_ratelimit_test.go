package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"sort"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/claudebin"
)

// TestProbeRateLimitEvent answers the empirical premise the ratelimit.go
// RunnerShouldPause comment defers on: does headless `claude -p` emit
// rate_limit_event when invoked with --output-format stream-json
// --verbose, the way runClaude would have to be rewritten to parse?
//
// Live, opt-in only: spends one short claude turn. Set
// COMMANDEM_PROBE_RATELIMIT=1 to enable; otherwise this test skips.
//
// The probe writes a full per-line transcript to a temp file (path
// reported in test output) so the answer can be inspected directly
// without re-running. It classifies every line by claude's `type`
// field, asserts NOTHING about whether rate_limit_event is present
// (this is a discovery probe, not a contract test) -- it just reports.
func TestProbeRateLimitEvent(t *testing.T) {
	if os.Getenv("COMMANDEM_PROBE_RATELIMIT") != "1" {
		t.Skip("set COMMANDEM_PROBE_RATELIMIT=1 to run the probe " +
			"(spends one short claude turn)")
	}

	claudeBin := claudebin.Path()
	if claudeBin == "" {
		t.Fatal(claudebin.NotFoundMsg)
	}

	// Faithful to runClaude's argv (claudeArgs) + the stream-json
	// flags chat.go uses. Plan mode = read-only, the floor for spend.
	// The task is the lightest no-op-shaped prompt that still forces
	// claude to think a turn through to "result".
	const probeTask = "Reply with exactly the single word OK."
	args := claudeArgs("", probeTask, "plan", "default", "", false, nil)
	// Splice in stream-json flags before the trailing positional task.
	// claudeArgs puts the task last; rebuild with the same property.
	prefix := args[:len(args)-1]
	prefix = append(prefix,
		"--output-format", "stream-json",
		"--verbose", // stream-json emits full events only with --verbose
	)
	args = append(prefix, probeTask)

	workingDir, err := os.MkdirTemp("", "polaris-probe-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(workingDir)

	artifact, err := os.CreateTemp("", "polaris-probe-ratelimit-*.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	artifactPath := artifact.Name()
	defer artifact.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, claudeBin, args...)
	cmd.Dir = workingDir
	cmd.Env = claudeEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start claude: %v", err)
	}

	typeCounts := map[string]int{}
	var rateSamples []json.RawMessage
	lineCount := 0
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		lineCount++
		if _, err := artifact.Write(append(append([]byte{}, line...), '\n')); err != nil {
			t.Logf("artifact write: %v", err)
		}
		// Classify by the "type" field; tolerate non-JSON / partials
		// by counting them under "_unparseable" instead of failing.
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			typeCounts["_unparseable"]++
			continue
		}
		if head.Type == "" {
			typeCounts["_no_type"]++
			continue
		}
		typeCounts[head.Type]++
		if head.Type == "rate_limit_event" {
			// Keep up to a few full samples for the report.
			if len(rateSamples) < 3 {
				rateSamples = append(rateSamples,
					json.RawMessage(append([]byte{}, line...)))
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Logf("scanner: %v (partial transcript still written)", err)
	}
	waitErr := cmd.Wait()

	// Report. The probe never fails on absence -- absence IS the answer.
	hasRateEvent := typeCounts["rate_limit_event"] > 0
	t.Logf("=== probe result ===")
	t.Logf("transcript:           %s", artifactPath)
	t.Logf("claude wait err:      %v", waitErr)
	t.Logf("total lines:          %d", lineCount)
	t.Logf("rate_limit_event seen: %v (count: %d)",
		hasRateEvent, typeCounts["rate_limit_event"])
	t.Logf("event-type breakdown:")
	for _, k := range sortedKeys(typeCounts) {
		t.Logf("  %-24s %d", k, typeCounts[k])
	}
	if hasRateEvent {
		t.Logf("first rate_limit_event sample(s):")
		for i, s := range rateSamples {
			t.Logf("  [%d] %s", i, string(s))
		}
		t.Logf("ANSWER: headless `claude -p` DOES emit rate_limit_event " +
			"with --output-format stream-json --verbose. The deferred " +
			"agent-side telemetry contribution is BUILDABLE: runClaude " +
			"can be rewritten to consume stream-json and feed " +
			"recordRateLimitEvent.")
	} else {
		t.Logf("ANSWER: headless `claude -p` did NOT emit " +
			"rate_limit_event in this run. The runner quota gate must " +
			"keep depending on the chat path's telemetry (or another " +
			"source) until claude's headless emit behavior changes.")
	}
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
