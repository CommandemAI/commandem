package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fastReconnectEnv makes the retry loop's own waits negligible (base/max
// delay in milliseconds) and disables the network reachability probe, so
// these tests run in well under a second and never touch a real socket.
func fastReconnectEnv(t *testing.T, maxAttempts int) {
	t.Helper()
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_ATTEMPTS", strconv.Itoa(maxAttempts))
	t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "5")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "20")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_PROBE", "0")
}

// TestChatReconnectsAfterTransientFailureAndResumesWithContinuation is the
// trigger scenario itself, reproduced hermetically: a live turn dies with the
// exact ENOTFOUND wording the owner saw (2026-10-13 ~01:03 DNS outage), and
// the proxy must back off, respawn claude resuming the SAME session, and
// continue -- never resending the user's original message, never ending the
// chat.
func TestChatReconnectsAfterTransientFailureAndResumesWithContinuation(t *testing.T) {
	fastReconnectEnv(t, 5)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	argsDir := filepath.Join(workDir, "args")
	stdinDir := filepath.Join(workDir, "stdin")
	if err := os.MkdirAll(argsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stdinDir, 0o700); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(workDir, "claude")
	// Attempt 1 (fresh session, no --resume): announce session "sess-1",
	// consume the user's one real turn, then die exactly as claude's own
	// process did during the real outage -- a transport failure reaching the
	// API, not a declared is_error result.
	// Attempt 2+ (--resume sess-1): consume whatever turn arrives (expected:
	// the reconnect continuation, NEVER the user's original text) and answer
	// cleanly.
	script := `#!/bin/sh
set -e
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' "$@" > "` + argsDir + `/attempt-$N"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
IFS= read -r line
printf '%s\n' "$line" > "` + stdinDir + `/attempt-$N"
if [ "$N" = "1" ]; then
  echo "API Error: Can't reach the API server -- check your internet or DNS (ENOTFOUND)" 1>&2
  exit 1
fi
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-1","result":"done"}'
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() })
	go func() {
		_, _ = pw.Write([]byte("{\"text\":\"hello claude, are you there\"}\n"))
		// Keep pw open: classifyInput must survive across the reconnect
		// (see the ctx.Done()-not-senderDone fix), and closing it here would
		// end classifyInput before the second attempt's continuation is
		// even written, which is not what a real long-lived chat pipe does.
	}()

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "netresume-fixture", WorkingDir: repo}, pr, &out)
	if err != nil {
		t.Fatalf("Chat returned an error after a successful reconnect: %v\n--- stream ---\n%s", err, out.String())
	}

	stream := out.String()
	if !strings.Contains(stream, `"event":"reconnecting"`) {
		t.Fatalf("no reconnecting event emitted:\n%s", stream)
	}
	if !strings.Contains(stream, `"attempt":1`) {
		t.Fatalf("reconnecting event missing attempt=1:\n%s", stream)
	}
	if !strings.Contains(stream, "Connection restored") {
		t.Fatalf("no 'Connection restored' system message:\n%s", stream)
	}
	// The terminal-failure error event must never have appeared (the exact
	// shape the owner saw), since this run DID recover.
	if strings.Contains(stream, `"event":"error"`) {
		t.Fatalf("an error event leaked through a successful reconnect:\n%s", stream)
	}

	// Exactly two spawns: the original, and ONE reconnect respawn.
	n, rerr := os.ReadFile(countFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if got := strings.TrimSpace(string(n)); got != "2" {
		t.Fatalf("spawn count = %s, want 2", got)
	}

	// The second spawn's argv must resume the FIRST attempt's own session.
	args2, rerr := os.ReadFile(filepath.Join(argsDir, "attempt-2"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if !strings.Contains(string(args2), "--resume\nsess-1") {
		t.Fatalf("second spawn did not resume sess-1:\n%s", args2)
	}

	// THE idempotency assertion: the second spawn's stdin must carry the
	// CONTINUATION prompt, never the user's original text -- resending it
	// would be the exact silent duplicate this fix must avoid.
	stdin2, rerr := os.ReadFile(filepath.Join(stdinDir, "attempt-2"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.Contains(string(stdin2), "hello claude, are you there") {
		t.Fatalf("second spawn RESENT the user's original message (duplicate send):\n%s", stdin2)
	}
	if !strings.Contains(string(stdin2), reconnectContinuationPrompt) {
		t.Fatalf("second spawn's stdin did not carry the continuation prompt:\n%s", stdin2)
	}
}

// TestChatReconnectGivesUpAfterBoundedAttempts proves the other honest half:
// an outage that never clears must still end the chat with a clear terminal
// error, not spin forever. 3 total spawns (1 initial + 2 reconnects) for
// MaxAttempts=2.
func TestChatReconnectGivesUpAfterBoundedAttempts(t *testing.T) {
	fastReconnectEnv(t, 2)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	bin := filepath.Join(workDir, "claude")
	// Always fails the same transient way, no matter how many times it is
	// respawned or what it's asked to resume.
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-x"}'
echo "network error while making the request" 1>&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "netresume-giveup", WorkingDir: repo}, strings.NewReader(""), &out)
	if err == nil {
		t.Fatalf("Chat should give up and return an error once attempts are exhausted:\n%s", out.String())
	}

	stream := out.String()
	reconnectCount := strings.Count(stream, `"event":"reconnecting"`)
	if reconnectCount != 2 {
		t.Fatalf("reconnecting events = %d, want 2 (bounded by MaxAttempts):\n%s", reconnectCount, stream)
	}
	if !strings.Contains(stream, `"event":"error"`) {
		t.Fatalf("no terminal error event emitted:\n%s", stream)
	}
	if !strings.Contains(stream, `"transient":true`) {
		t.Fatalf("terminal error should still disclose Transient=true (it WAS a network failure, just an unrecoverable one):\n%s", stream)
	}
	if !strings.Contains(stream, "gave up after 2 reconnect attempts") {
		t.Fatalf("terminal error should name the attempt bound honestly:\n%s", stream)
	}

	n, rerr := os.ReadFile(countFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if got := strings.TrimSpace(string(n)); got != "3" {
		t.Fatalf("spawn count = %s, want 3 (1 initial + 2 reconnects)", got)
	}
}

// TestChatReconnectGivesUpOnCapacityNamesItTransientAndCapacity is unit G6's
// chat-surface acceptance test: a claude turn that always fails with HTTP
// 529 "Overloaded" must, once reconnect attempts are exhausted, end in a
// terminal error that is BOTH Transient (unit the DNS-resume fix already
// gives any infra failure) AND the narrower Capacity=true (unit G6) -- and
// the human-readable Message must say the failure is transient, not a quota
// limit, so the chat UI can render "try again in a moment" instead of a
// bare unexplained error.
func TestChatReconnectGivesUpOnCapacityNamesItTransientAndCapacity(t *testing.T) {
	fastReconnectEnv(t, 2)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	bin := filepath.Join(workDir, "claude")
	// Always refuses the same overloaded way, no matter how many times it is
	// respawned -- the real shape an Anthropic-side capacity wave produces.
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-cap"}'
echo "API Error: 529 overloaded" 1>&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "capacity-giveup", WorkingDir: repo}, strings.NewReader(""), &out)
	if err == nil {
		t.Fatalf("Chat should give up and return an error once attempts are exhausted:\n%s", out.String())
	}

	stream := out.String()
	if !strings.Contains(stream, `"event":"error"`) {
		t.Fatalf("no terminal error event emitted:\n%s", stream)
	}
	if !strings.Contains(stream, `"transient":true`) {
		t.Fatalf("terminal error should disclose transient=true (it IS an infrastructure-class failure):\n%s", stream)
	}
	if !strings.Contains(stream, `"capacity":true`) {
		t.Fatalf("terminal error should disclose capacity=true (unit G6, distinct from quota exhaustion):\n%s", stream)
	}
	if !strings.Contains(stream, "this is transient") {
		t.Fatalf("terminal error message should say the failure is transient:\n%s", stream)
	}
	if !strings.Contains(stream, "not a quota limit") {
		t.Fatalf("terminal error message should explicitly disclaim a quota limit:\n%s", stream)
	}
}

// TestChatReconnectNeverFiresOnATerminalError proves the OTHER discriminating
// control the validation directive requires: a non-transient failure (an
// invalid API key, here) must end the chat on the FIRST failure, with no
// reconnecting event and no retry spawn at all -- retrying an auth failure
// forever would be dishonest, not resilient.
func TestChatReconnectNeverFiresOnATerminalError(t *testing.T) {
	fastReconnectEnv(t, 5)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	bin := filepath.Join(workDir, "claude")
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-y"}'
echo "API Error: 401 Unauthorized. Invalid API key." 1>&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "netresume-terminal", WorkingDir: repo}, strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("Chat should return an error on a terminal (non-transient) failure")
	}
	stream := out.String()
	if strings.Contains(stream, `"event":"reconnecting"`) {
		t.Fatalf("a terminal (auth) error must never trigger a reconnect:\n%s", stream)
	}
	if strings.Contains(stream, `"transient":true`) {
		t.Fatalf("a terminal error must not be labelled transient:\n%s", stream)
	}
	n, rerr := os.ReadFile(countFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if got := strings.TrimSpace(string(n)); got != "1" {
		t.Fatalf("spawn count = %s, want 1 (no retry on a terminal error)", got)
	}
}

// chatHarness drives one Chat() call over io.Pipe()s so a test can react to
// streamed events by substring and inject further user turns at precise
// points, instead of guessing timing with a fixed sleep.
type chatHarness struct {
	t    *testing.T
	inW  *io.PipeWriter
	outR *io.PipeReader
	outW *io.PipeWriter
	done chan error
}

func startChatHarness(t *testing.T, ctx context.Context, opts ChatOpts) *chatHarness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &chatHarness{t: t, inW: inW, outR: outR, outW: outW, done: make(chan error, 1)}
	go func() {
		err := Chat(ctx, opts, inR, outW)
		_ = outW.Close()
		h.done <- err
	}()
	t.Cleanup(func() { _ = inW.Close() })
	return h
}

// send writes one raw NDJSON control/user line to Chat()'s input. Writing to
// an io.Pipe blocks until read, so this always runs off the calling
// goroutine.
func (h *chatHarness) send(line string) {
	h.t.Helper()
	go func() { _, _ = h.inW.Write([]byte(line + "\n")) }()
}

// drain collects every remaining line until the stream ends (Chat returned
// and closed outW) or timeout, whichever comes first. A timeout here is NOT
// itself a failure (the caller decides what the absence of completion
// means) -- it exists so a hung scenario (the audited silent-drop bug: the
// fake claude blocks forever on a `read` that never arrives) fails the test
// cleanly and quickly instead of hanging the whole suite.
func (h *chatHarness) drain(timeout time.Duration) []string {
	h.t.Helper()
	type result struct {
		lines []string
	}
	done := make(chan result, 1)
	go func() {
		sc := bufio.NewScanner(h.outR)
		sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
		var lines []string
		for sc.Scan() {
			lines = append(lines, sc.Text())
		}
		done <- result{lines: lines}
	}()
	select {
	case r := <-done:
		return r.lines
	case <-time.After(timeout):
		h.t.Fatalf("stream did not end within %v (a hung scenario reads as a timeout, not a hang)", timeout)
		return nil
	}
}

// TestChatReconnectDeliversPostReconnectUserMessage is the audit's explicitly
// named missing test (finding #1): the ORIGINAL version of this fix never
// stopped the dead process's sendTurns goroutine, so after a respawn TWO
// senders raced to read the single `turns` channel -- the loser either wrote
// to an already-closed stdin (silently dropping an untagged turn, exactly
// what this test sends) or left `pending` permanently inflated. The race was
// ~50% per the audit's own analysis, so a single pass could pass by luck even
// with the bug present; this fix is deterministic (the dead sender is
// cancelled synchronously, well before the backoff wait even starts), so
// every iteration should pass -- running several makes an accidental all-pass
// against a reverted fix astronomically unlikely rather than a coin flip.
func TestChatReconnectDeliversPostReconnectUserMessage(t *testing.T) {
	for i := 0; i < 8; i++ {
		t.Run(fmt.Sprintf("iteration-%d", i), func(t *testing.T) {
			fastReconnectEnv(t, 5)
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
			repo := t.TempDir()

			workDir := t.TempDir()
			countFile := filepath.Join(workDir, "count")
			stdinDir := filepath.Join(workDir, "stdin")
			if err := os.MkdirAll(stdinDir, 0o700); err != nil {
				t.Fatal(err)
			}

			bin := filepath.Join(workDir, "claude")
			// Attempt 1: fresh, consumes the original turn, dies transient.
			// Attempt 2 (--resume sess-1): consumes the continuation, answers
			// it, THEN blocks on a SECOND stdin line -- the post-reconnect
			// message this test sends. If that message is lost (the audited
			// bug), this `read` never returns and the script never exits,
			// which chatHarness.drain turns into a clean, bounded failure.
			script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
IFS= read -r line1
if [ "$N" = "1" ]; then
  echo "fetch failed" 1>&2
  exit 1
fi
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-1"}'
IFS= read -r line2
printf '%s\n' "$line2" > "` + stdinDir + `/attempt-$N-line2"
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-1"}'
exit 0
`
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			h := startChatHarness(t, ctx, ChatOpts{Project: "netresume-postmsg", WorkingDir: repo})
			h.send(`{"text":"hello claude"}`)

			marker := fmt.Sprintf("ping-%d-after-reconnect", i)
			sentMarker := false
			// Watch the stream for "Connection restored" (the reconnect
			// succeeded), then send the post-reconnect message; keep
			// draining to EOF (a clean exit) or the bounded timeout.
			var lines []string
			sc := bufio.NewScanner(h.outR)
			sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
			scanDone := make(chan struct{})
			go func() {
				for sc.Scan() {
					line := sc.Text()
					lines = append(lines, line)
					if !sentMarker && strings.Contains(line, "Connection restored") {
						sentMarker = true
						h.send(fmt.Sprintf(`{"text":%q}`, marker))
					}
				}
				close(scanDone)
			}()
			select {
			case <-scanDone:
			case <-time.After(10 * time.Second):
				t.Fatalf("stream never ended (the respawned claude is stuck waiting on a message that never arrived):\n%s", strings.Join(lines, "\n"))
			}
			if !sentMarker {
				t.Fatalf("never saw 'Connection restored':\n%s", strings.Join(lines, "\n"))
			}
			for _, l := range lines {
				if strings.Contains(l, `"event":"steer_failed"`) {
					t.Fatalf("post-reconnect message was steer_failed (sent to the dead old sender):\n%s", strings.Join(lines, "\n"))
				}
			}
			select {
			case err := <-h.done:
				if err != nil {
					t.Fatalf("Chat returned an error: %v\n%s", err, strings.Join(lines, "\n"))
				}
			case <-time.After(2 * time.Second):
				t.Fatal("Chat never returned after the stream ended")
			}
			got, rerr := os.ReadFile(filepath.Join(stdinDir, "attempt-2-line2"))
			if rerr != nil {
				t.Fatalf("the post-reconnect message never reached the respawned claude's stdin (silently dropped by the old sender): %v\nstream:\n%s", rerr, strings.Join(lines, "\n"))
			}
			if !strings.Contains(string(got), marker) {
				t.Fatalf("attempt-2-line2 = %q, want it to contain %q", got, marker)
			}
		})
	}
}

// TestChatReconnectRetriesSpawnFailureInsteadOfEndingOnOneConfusedAttempt is
// the audit's finding #2: the ORIGINAL fix, on a respawn that failed to even
// START, fell through to re-run pumpOutput/cmd.Wait() on the stale,
// already-waited cmd from the DEAD attempt -- which returns an opaque "file
// already closed" / "Wait was already called" error that no transient
// pattern matches, so the chat ended after exactly one confused attempt
// instead of retrying up to the bound. This simulates "the binary vanished"
// (the audit's own example) by having the fake claude delete itself right
// before failing transiently, so the NEXT exec of the same path genuinely
// cannot start.
func TestChatReconnectRetriesSpawnFailureInsteadOfEndingOnOneConfusedAttempt(t *testing.T) {
	fastReconnectEnv(t, 2)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	bin := filepath.Join(workDir, "claude")
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
rm -f -- "$0"
echo "fetch failed" 1>&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "netresume-spawnfail", WorkingDir: repo}, strings.NewReader(""), &out)
	if err == nil {
		t.Fatal("Chat should eventually give up and return an error (the binary never comes back)")
	}
	stream := out.String()
	reconnecting := strings.Count(stream, `"event":"reconnecting"`)
	if reconnecting != 2 {
		t.Fatalf("reconnecting events = %d, want 2 (one spawn attempt, one retry, bounded by MaxAttempts=2) -- "+
			"the unfixed bug ends after the FIRST attempt instead of retrying:\n%s", reconnecting, stream)
	}
	if strings.Contains(stream, "file already closed") || strings.Contains(stream, "Wait was already called") {
		t.Fatalf("the confusing stale-state error leaked through instead of a clean spawn-retry/give-up:\n%s", stream)
	}
	if !strings.Contains(stream, "gave up after 2 reconnect attempts") {
		t.Fatalf("the terminal error should name the attempt bound honestly:\n%s", stream)
	}
	n, rerr := os.ReadFile(countFile)
	if rerr != nil {
		t.Fatal(rerr)
	}
	// Exactly one REAL process ran (it deleted itself before exiting); every
	// retry after that is a spawn FAILURE (ENOENT), never a second process.
	if got := strings.TrimSpace(string(n)); got != "1" {
		t.Fatalf("spawn count = %s, want exactly 1 real process start", got)
	}
}

// TestChatReconnectPendingSettlesAfterContinuationCompletes is the audit's
// finding #3: `pending` (the in-flight-turn depth) was never decremented for
// a turn abandoned by a reconnect, so it stayed one too high forever after --
// every LATER user turn would wrongly read as "accepted mid-turn" with an
// inflated count. This sends one turn (interrupted by a transient failure),
// lets the reconnect's continuation complete cleanly, THEN sends a second,
// ordinary turn and asserts it does NOT report as mid-turn (which it would,
// falsely, if `pending` were still stuck at 1 from the abandoned original).
func TestChatReconnectPendingSettlesAfterContinuationCompletes(t *testing.T) {
	fastReconnectEnv(t, 5)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	bin := filepath.Join(workDir, "claude")
	// Attempt 1: fresh, consumes the original turn, dies transient.
	// Attempt 2 (resumed): consumes the continuation, answers it with a
	// result (settling `pending`), THEN consumes a genuinely NEW turn and
	// answers that too.
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
IFS= read -r line1
if [ "$N" = "1" ]; then
  echo "fetch failed" 1>&2
  exit 1
fi
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-1"}'
IFS= read -r line2
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-1"}'
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h := startChatHarness(t, ctx, ChatOpts{Project: "netresume-pending", WorkingDir: repo})
	h.send(`{"text":"hello claude"}`)

	var lines []string
	sc := bufio.NewScanner(h.outR)
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	// Wait for "Connection restored", THEN the continuation's own `result`
	// (settling pending back to 0) BEFORE sending the second turn -- sending
	// it any earlier would make a real, legitimate mid-turn race (two turns
	// genuinely in flight at once), which is not what this test is about.
	stage := 0
	scanDone := make(chan struct{})
	go func() {
		for sc.Scan() {
			line := sc.Text()
			lines = append(lines, line)
			switch stage {
			case 0:
				if strings.Contains(line, "Connection restored") {
					stage = 1
				}
			case 1:
				if strings.Contains(line, `"event":"result"`) {
					stage = 2
					h.send(`{"text":"are you there now"}`)
				}
			}
		}
		close(scanDone)
	}()
	select {
	case <-scanDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("stream never ended:\n%s", strings.Join(lines, "\n"))
	}
	if stage != 2 {
		t.Fatalf("never reached the post-continuation stage (saw restored=%v):\n%s", stage >= 1, strings.Join(lines, "\n"))
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("Chat returned an error: %v\n%s", err, strings.Join(lines, "\n"))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Chat never returned after the stream ended")
	}
	stream := strings.Join(lines, "\n")
	if strings.Contains(stream, `"event":"accepted_mid_turn"`) {
		t.Fatalf("a plain turn sent AFTER the continuation settled falsely reported as mid-turn -- pending is still inflated:\n%s", stream)
	}
}

// TestChatReconnectHonestlyReportsAFreshSessionInstead is the audit's
// plausible finding #5: when the resume target itself can't be reloaded
// during a reconnect (claude reports "No conversation found" -- most likely
// nothing was flushed to disk before the network dropped), spawnClaudeAttempt
// already falls back to a FRESH session, but the ORIGINAL fix discarded that
// signal and unconditionally said "Resuming where the last reply left off,"
// which is false for a session with no history. It also sent a "continue"
// turn into a conversation with nothing to continue.
func TestChatReconnectHonestlyReportsAFreshSessionInstead(t *testing.T) {
	fastReconnectEnv(t, 5)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	repo := t.TempDir()

	workDir := t.TempDir()
	countFile := filepath.Join(workDir, "count")
	stdinDir := filepath.Join(workDir, "stdin")
	if err := os.MkdirAll(stdinDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(workDir, "claude")
	// Attempt 1: fresh, consumes the original turn, dies transient.
	// Attempt 2 (asked to --resume sess-1): rejects the resume (as if
	// nothing was flushed before the crash), forcing spawnClaudeAttempt's
	// OWN fresh-session fallback. Attempt 3 is that fallback's fresh spawn.
	script := `#!/bin/sh
N=0
if [ -f "` + countFile + `" ]; then N=$(cat "` + countFile + `"); fi
N=$((N+1))
echo "$N" > "` + countFile + `"
case "$N" in
1)
  printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-1"}'
  IFS= read -r line1
  echo "fetch failed" 1>&2
  exit 1
  ;;
2)
  printf '%s\n' 'No conversation found with session ID: sess-1'
  exit 1
  ;;
*)
  printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-fresh"}'
  IFS= read -r line1
  printf '%s\n' "$line1" > "` + stdinDir + `/attempt-$N-line1"
  printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"sess-fresh"}'
  exit 0
  ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	var out bytes.Buffer
	err := Chat(context.Background(), ChatOpts{Project: "netresume-fellback", WorkingDir: repo}, strings.NewReader(`{"text":"hello claude"}`+"\n"), &out)
	if err != nil {
		t.Fatalf("Chat returned an error: %v\n%s", err, out.String())
	}
	stream := out.String()
	if strings.Contains(stream, "Resuming where the last reply left off") {
		t.Fatalf("claimed to resume a session that was actually a fresh fallback:\n%s", stream)
	}
	if !strings.Contains(stream, "could not be resumed") {
		t.Fatalf("missing the honest fresh-session notice:\n%s", stream)
	}
	// THE load-bearing assertion: no continuation prompt was sent into the
	// fresh, history-less session.
	got, rerr := os.ReadFile(filepath.Join(stdinDir, "attempt-3-line1"))
	if rerr == nil && strings.Contains(string(got), reconnectContinuationPrompt) {
		t.Fatalf("sent a 'continue where you left off' turn into a session with no history:\n%s", got)
	}
}

// Delay delivery of a click from an earlier reconnect until the new wait
// has begun. A channel drain before publishing the new event cannot catch it.
func TestChatReconnectDrainsAStaleRetryNowClickBeforeWaiting(t *testing.T) {
	fastReconnectEnv(t, 1)
	t.Setenv("COMMANDEM_CHAT_RECONNECT_BASE_MS", "10000")
	t.Setenv("COMMANDEM_CHAT_RECONNECT_MAX_MS", "10000")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	bin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
printf '%s\n' '{"type":"system","subtype":"init","session_id":"sess-x"}'
echo "network error while making the request" 1>&2
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := startChatHarness(t, ctx, ChatOpts{Project: "netresume-staleretry", WorkingDir: t.TempDir()})
	defer h.outR.Close()
	var reconnecting struct {
		Event      string `json:"event"`
		Generation string `json:"reconnect_generation"`
	}
	announced := make(chan struct{})
	streamEnded := make(chan struct{})
	go func() {
		defer close(streamEnded)
		scanner := bufio.NewScanner(h.outR)
		for scanner.Scan() {
			var event struct {
				Event      string `json:"event"`
				Generation string `json:"reconnect_generation"`
			}
			if json.Unmarshal(scanner.Bytes(), &event) == nil && event.Event == "reconnecting" {
				reconnecting = event
				close(announced)
				_, _ = io.Copy(io.Discard, h.outR)
				return
			}
		}
	}()
	// Observe the reconnect event before releasing the stale input line.
	// A separate acknowledgement lets the output reader keep draining.
	deadline := time.After(3 * time.Second)
	select {
	case <-announced:
	case <-streamEnded:
		t.Fatal("chat ended before the reconnect announcement")
	case <-deadline:
		t.Fatal("reconnect announcement did not become visible")
	}

	h.send(`{"retry_now":true,"reconnect_generation":"stale-generation"}`)
	select {
	case err := <-h.done:
		t.Fatalf("stale retry skipped the current reconnect delay: %v", err)
	case <-time.After(250 * time.Millisecond):
	}
	if reconnecting.Generation == "" {
		t.Fatal("reconnect event had no generation to bind the current retry")
	}
	h.send(fmt.Sprintf(`{"retry_now":true,"reconnect_generation":%q}`, reconnecting.Generation))
	select {
	case err := <-h.done:
		if err == nil {
			t.Fatal("fixture should give up after its one bounded retry")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("matching retry generation did not skip the reconnect delay")
	}
}
