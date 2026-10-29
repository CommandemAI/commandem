//go:build darwin || linux

package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type automaticReconnectEOFReader struct {
	reader io.Reader
	eof    chan struct{}
	once   sync.Once
}

func (r *automaticReconnectEOFReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if err == io.EOF {
		r.once.Do(func() { close(r.eof) })
	}
	return n, err
}

type automaticReconnectEventOutput struct {
	bytes.Buffer
	reconnecting func()
}

func (w *automaticReconnectEventOutput) Write(p []byte) (int, error) {
	n, err := w.Buffer.Write(p)
	var event ChatEvent
	if w.reconnecting != nil && json.Unmarshal(bytes.TrimSpace(p), &event) == nil && event.Event == "reconnecting" {
		w.reconnecting()
	}
	return n, err
}

// Actual Chat reconnect/writer baseline. No pending counter or provider seam.
func automaticReconnectPipeline(t *testing.T, kind string, observeSystem ...func(string)) [][]string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"home", "support", "tmp", "project", "profile"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal("INSTRUMENT_INVALID: owned reconnect directory:", err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("POLARIS_HOME", filepath.Join(root, "support"))
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, filepath.Join(root, "tmp"))
	}
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_CODEX_BIN", "/usr/bin/false")
	t.Setenv("COMMANDEM_GEMINI_BIN", "/usr/bin/false")
	fastReconnectEnv(t, 1) // existing finite backoff and disabled network probe
	const session = "synthetic-reconnect-owned"
	const original = "Finish the synthetic reconnect step."
	const queuedInput = "Send only this new queued synthetic instruction."
	fakeKind := kind
	if kind == "queued" {
		fakeKind = "completed"
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	script := `#!/bin/bash
umask 077
root=ROOT
if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
  printf '%s\n' "$$" >> "$root/version-pids"
  printf '%s\n' '2.1.165 (Claude Code)'
  exit 0
fi
kind=KIND
input_format=0; output_format=0; print_mode=0
previous=''
for arg in "$@"; do
  [ "$arg" != --version ] || { printf '%s\n' 'INSTRUMENT_INVALID: mixed version probe' >&2; exit 41; }
  [ "$arg" != -p ] || print_mode=1
  [ "$previous:$arg" != --input-format:stream-json ] || input_format=1
  [ "$previous:$arg" != --output-format:stream-json ] || output_format=1
  previous="$arg"
done
[ "$print_mode:$input_format:$output_format" = 1:1:1 ] || { printf '%s\n' 'INSTRUMENT_INVALID: unexpected fake argv' >&2; exit 42; }
n=0
[ ! -f "$root/count" ] || n=$(cat "$root/count")
n=$((n + 1))
[ "$n" -le 2 ] || { printf '%s\n' 'INSTRUMENT_INVALID: third receiver' >&2; exit 43; }
printf '%s\n' "$n" > "$root/count"
run="$root/run-$n"
mkdir -m 700 "$run" || exit 44
printf '%s\n' "$@" > "$run/argv"
printf '%s\n' "$$" > "$run/pid"
: > "$run/frames"
printf '%s\n' '{"type":"system","subtype":"init","session_id":"synthetic-reconnect-owned"}'
count=0
if [ "$n" -eq 1 ] && [ "$kind" != idle ]; then
  line=''
  IFS= read -r -t 2 line || { printf '%s\n' 'INSTRUMENT_INVALID: initial input absent/partial' >&2; exit 45; }
  printf '%s\n' "$line" >> "$run/frames"
  count=1
  if [ "$kind" = completed ]; then
    printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"synthetic-reconnect-owned","result":"Synthetic task finished."}'
  fi
fi
if [ "$n" -eq 1 ] && [ "$kind" = inflight ]; then
  printf '%s\n' "transient:$count" > "$run/termination"
  printf '%s\n' 'API Error: network ENOTFOUND while making the request' >&2
  exit 1
fi
seconds=1
[ "$n" -eq 1 ] || seconds=2
SECONDS=0
while [ "$SECONDS" -lt "$seconds" ]; do
  remaining=$((seconds - SECONDS)); line=''
  if IFS= read -r -t "$remaining" line; then
    printf '%s\n' "$line" >> "$run/frames"
    count=$((count + 1))
    [ "$count" -le 4 ] || { printf '%s\n' 'INSTRUMENT_INVALID: excess frames' >&2; exit 46; }
    if [ "$n" -eq 2 ]; then
      printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"synthetic-reconnect-owned","result":"Synthetic retry finished."}'
    fi
  else
    [ -z "$line" ] && [ "$SECONDS" -ge "$seconds" ] || { printf '%s\n' 'INSTRUMENT_INVALID: early EOF/partial' >&2; exit 47; }
    break
  fi
done
if [ "$n" -eq 1 ]; then
  printf '%s\n' "transient:$count" > "$run/termination"
  printf '%s\n' 'API Error: network ENOTFOUND while making the request' >&2
  exit 1
fi
printf '%s\n' "natural:$count" > "$run/termination"
exit 0
`
	script = strings.ReplaceAll(strings.ReplaceAll(script, "root=ROOT", "root="+quote(root)), "kind=KIND", "kind="+quote(fakeKind))
	bin := filepath.Join(root, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal("INSTRUMENT_INVALID: write fake reconnect receiver:", err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	version, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil || string(version) != "2.1.165 (Claude Code)\n" {
		t.Fatal("INSTRUMENT_INVALID: exact owned fake version probe")
	}
	inR, inW := io.Pipe()
	input := &automaticReconnectEOFReader{reader: inR, eof: make(chan struct{})}
	defer inR.Close()
	defer inW.Close()
	written := make(chan error, 1)
	if kind != "idle" {
		line, err := json.Marshal(userTurn{Text: original})
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: encode synthetic input:", err)
		}
		go func() { _, err := inW.Write(append(line, '\n')); written <- err }()
	}
	var out automaticReconnectEventOutput
	queuedCalls := 0
	var queuedError error
	if kind == "queued" {
		out.reconnecting = func() {
			queuedCalls++
			if queuedCalls != 1 {
				return
			}
			line, err := json.Marshal(userTurn{Text: queuedInput})
			if err != nil {
				queuedError = err
				return
			}
			completed := make(chan error, 1)
			go func() { _, err := inW.Write(append(line, '\n')); completed <- err }()
			select {
			case queuedError = <-completed:
			case <-ctx.Done():
				queuedError = ctx.Err()
			}
		}
	}
	err = Chat(ctx, ChatOpts{Project: "synthetic-reconnect", WorkingDir: filepath.Join(root, "project"), AgentHome: filepath.Join(root, "profile")}, input, &out)
	_ = inW.Close()
	select {
	case <-input.eof:
	case <-ctx.Done():
		t.Fatal("INSTRUMENT_INVALID: classifier did not observe actual input EOF")
	}
	_ = inR.Close()
	if kind != "idle" {
		select {
		case err := <-written:
			if err != nil {
				t.Fatal("INSTRUMENT_INVALID: genuine input writer:", err)
			}
		case <-time.After(time.Second):
			t.Fatal("INSTRUMENT_INVALID: input writer not joined")
		}
	}
	if kind == "queued" && (queuedCalls != 1 || queuedError != nil) {
		t.Fatal("INSTRUMENT_INVALID: actual reconnect-event to real input producer handshake")
	}
	if err != nil || ctx.Err() != nil || strings.Contains(out.String(), "INSTRUMENT_INVALID") {
		t.Fatal("INSTRUMENT_INVALID: actual Chat did not return naturally")
	}
	var all [][]string
	for i := 1; i <= 2; i++ {
		run := filepath.Join(root, "run-"+strconv.Itoa(i))
		pidBytes, err := os.ReadFile(filepath.Join(run, "pid"))
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: receiver receipt missing")
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
		if err != nil || pid <= 1 || syscall.Kill(pid, 0) != syscall.ESRCH {
			t.Fatal("INSTRUMENT_INVALID: actual receiver not joined")
		}
		argv, err := os.ReadFile(filepath.Join(run, "argv"))
		if err != nil || (i == 2 && !strings.Contains(string(argv), "--resume\n"+session+"\n")) {
			t.Fatal("INSTRUMENT_INVALID: exact owned resume argv absent")
		}
		data, err := os.ReadFile(filepath.Join(run, "frames"))
		if err != nil || (len(data) > 0 && data[len(data)-1] != '\n') {
			t.Fatal("INSTRUMENT_INVALID: whole actual stdin frames unavailable")
		}
		var frames []string
		for _, row := range bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'}) {
			if len(row) == 0 {
				continue
			}
			var wire struct {
				Type    string `json:"type"`
				Message struct {
					Role    string                        `json:"role"`
					Content []struct{ Type, Text string } `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(row, &wire) != nil || wire.Type != "user" || wire.Message.Role != "user" || len(wire.Message.Content) != 1 || wire.Message.Content[0].Type != "text" {
				t.Fatal("INSTRUMENT_INVALID: actual SDK user/text envelope")
			}
			frames = append(frames, wire.Message.Content[0].Text)
		}
		termination, err := os.ReadFile(filepath.Join(run, "termination"))
		want := "transient:"
		if i == 2 {
			want = "natural:"
		}
		if err != nil || string(termination) != want+strconv.Itoa(len(frames))+"\n" {
			t.Fatal("INSTRUMENT_INVALID: actual finite receiver termination receipt")
		}
		all = append(all, frames)
	}
	count, err := os.ReadFile(filepath.Join(root, "count"))
	if err != nil || string(count) != "2\n" {
		t.Fatal("INSTRUMENT_INVALID: exact two process generations")
	}
	versionPIDs, err := os.ReadFile(filepath.Join(root, "version-pids"))
	if err != nil || len(strings.Fields(string(versionPIDs))) == 0 || len(strings.Fields(string(versionPIDs))) > 8 {
		t.Fatal("INSTRUMENT_INVALID: owned version probe receipts")
	}
	for _, rawPID := range strings.Fields(string(versionPIDs)) {
		pid, err := strconv.Atoi(rawPID)
		if err != nil || pid <= 1 || syscall.Kill(pid, 0) != syscall.ESRCH {
			t.Fatal("INSTRUMENT_INVALID: owned version probe not joined")
		}
	}
	ready, hello, sessionSeen, reconnects, resultsBeforeReconnect := false, false, false, 0, 0
	for _, row := range bytes.Split(out.Bytes(), []byte{'\n'}) {
		if len(row) == 0 {
			continue
		}
		var event ChatEvent
		if json.Unmarshal(row, &event) != nil {
			t.Fatal("INSTRUMENT_INVALID: actual Chat output JSON")
		}
		switch event.Event {
		case "hello":
			hello = true
		case "ready":
			ready = true
		case "session":
			sessionSeen = sessionSeen || event.Session == session
		case "reconnecting":
			reconnects++
		case "result":
			if reconnects == 0 {
				resultsBeforeReconnect++
			}
		case "message":
			if event.Role == "system" {
				for _, observe := range observeSystem {
					observe(event.Text)
				}
			}
		case "error":
			privacyKind, privacyPhase := "none", "none"
			if event.Privacy != nil {
				privacyKind, privacyPhase = event.Privacy.Kind, event.Privacy.Phase
			}
			t.Logf("AUTOMATIC_RECONNECT_ERROR event=%s privacy_kind=%s privacy_phase=%s message=%q", event.Event, privacyKind, privacyPhase, event.Message)
			t.Fatal("INSTRUMENT_INVALID: unhandled error in actual Chat")
		}
	}
	wantResults, wantFirst := 0, 0
	if kind != "idle" {
		wantFirst = 1
	}
	if kind == "completed" || kind == "queued" {
		wantResults = 1
	}
	if !ready || !hello || !sessionSeen || reconnects != 1 || resultsBeforeReconnect != wantResults || len(all[0]) != wantFirst || (wantFirst == 1 && all[0][0] != original) {
		t.Fatal("INSTRUMENT_INVALID: actual init/ready/first input/completion/reconnect admission")
	}
	if kind == "queued" {
		for _, text := range all[1] {
			if text != queuedInput && text != "⟳ commandem automatic v1: reconnect\n\n"+reconnectContinuationPrompt {
				t.Fatal("INSTRUMENT_INVALID: unknown queued/recovery payload")
			}
		}
	} else if len(all[1]) > 0 && (len(all[1]) != 1 || all[1][0] != "⟳ commandem automatic v1: reconnect\n\n"+reconnectContinuationPrompt) {
		t.Fatal("INSTRUMENT_INVALID: unexpected automatic payload, not the exact known continuation")
	}
	if kind == "queued" {
		t.Log("AUTOMATIC_RECONNECT_QUEUED admitted=true source=reconnecting_event input_producer_joined=true first_completed=true")
	}
	t.Logf("AUTOMATIC_RECONNECT_BASELINE admitted=true kind=%s generations=2 first_frames=%d results_before_reconnect=%d resumed_frames=%d receivers_joined=true", kind, len(all[0]), resultsBeforeReconnect, len(all[1]))
	return all
}

func TestChatAutomaticReconnectIdleBaseline(t *testing.T) {
	frames := automaticReconnectPipeline(t, "idle")
	if len(frames[1]) != 0 {
		t.Error("AUTOMATIC_RECONNECT_IDLE_WITHOUT_PENDING_MUST_NOT_SEND")
	}
}

func TestChatAutomaticReconnectCompletedBaseline(t *testing.T) {
	frames := automaticReconnectPipeline(t, "completed")
	if len(frames[1]) != 0 {
		t.Error("AUTOMATIC_RECONNECT_COMPLETED_WITHOUT_PENDING_MUST_NOT_SEND")
	}
}

func TestChatAutomaticReconnectInFlightBaseline(t *testing.T) {
	frames := automaticReconnectPipeline(t, "inflight")
	if len(frames[1]) != 1 || frames[1][0] != "⟳ commandem automatic v1: reconnect\n\n"+reconnectContinuationPrompt {
		t.Fatal("INSTRUMENT_INVALID: actual unfinished request must receive its exact continuation once")
	}
}

func TestChatAutomaticReconnectEOFReaderDiscriminatesClosedPipe(t *testing.T) {
	for _, closedReader := range []bool{false, true} {
		r, w := io.Pipe()
		observed := &automaticReconnectEOFReader{reader: r, eof: make(chan struct{})}
		if closedReader {
			_ = r.Close()
		} else {
			_ = w.Close()
		}
		var b [1]byte
		_, err := observed.Read(b[:])
		if closedReader && err != io.ErrClosedPipe || !closedReader && err != io.EOF {
			t.Fatal("INSTRUMENT_INVALID: actual pipe close discriminator")
		}
		select {
		case <-observed.eof:
			if closedReader {
				t.Fatal("closed reader was falsely admitted as natural EOF")
			}
		default:
			if !closedReader {
				t.Fatal("natural writer EOF observation missing")
			}
		}
		_ = r.Close()
		_ = w.Close()
	}
}

func TestChatAutomaticReconnectQueuedDuringBackoff(t *testing.T) {
	frames := automaticReconnectPipeline(t, "queued")
	if len(frames[1]) != 1 || frames[1][0] != "Send only this new queued synthetic instruction." {
		t.Error("QUEUED_BACKOFF_INPUT_MUST_DELIVER_ONCE_WITHOUT_GENERATED_CONTINUATION")
	}
}

func TestAutomaticProducerReconnectWireAndNotice(t *testing.T) {
	var notices []string
	frames := automaticReconnectPipeline(t, "inflight", func(text string) { notices = append(notices, text) })
	want := "⟳ commandem automatic v1: reconnect\n\n" + reconnectContinuationPrompt
	notice := "Connection restored. Resuming the unfinished turn automatically after the connection failed."
	if len(frames[1]) != 1 || frames[1][0] != want || !strings.Contains(strings.Join(notices, "\n"), notice) {
		t.Error("GO_RECONNECT_REASON_MUST_BIND_ACTUAL_WIRE_AND_NOTICE")
	}
}
