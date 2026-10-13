package agents

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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
