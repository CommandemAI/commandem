package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// operatorNoteBody is the exact wire text the menubar writes for a delivered
// operator note (ChatAutomaticReason.envelope + AnnounceWatch.composed).
const operatorNoteBody = "⟳ commandem automatic v1: operator_note\n\n[operator from @sender] NOTEBODY-7f3a please read this"

// TestCodexOperatorNoteProviderFixture is the fake codex app-server. It records
// the text of every turn/start and turn/steer input to COMMANDEM_NOTE_TRACE:
// that file is "what the model would have seen".
func TestCodexOperatorNoteProviderFixture(t *testing.T) {
	if os.Getenv("COMMANDEM_E2E_NOTE_PROVIDER") != "1" {
		return
	}
	enc, dec := json.NewEncoder(os.Stdout), json.NewDecoder(os.Stdin)
	trace := func(kind, text string) {
		f, err := os.OpenFile(os.Getenv("COMMANDEM_NOTE_TRACE"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(3)
		}
		_ = json.NewEncoder(f).Encode(map[string]string{"kind": kind, "text": text})
		_ = f.Close()
	}
	turns := 0
	for {
		var request struct {
			ID     json.RawMessage
			Method string
			Params json.RawMessage
		}
		if dec.Decode(&request) != nil {
			os.Exit(0)
		}
		response := func(result any) { _ = enc.Encode(map[string]any{"id": request.ID, "result": result}) }
		note := func(method string, params any) { _ = enc.Encode(map[string]any{"method": method, "params": params}) }
		finish := func(turn string) {
			note("item/completed", map[string]any{"threadId": "note-thread", "turnId": turn, "item": map[string]string{"type": "agentMessage", "id": "a", "text": "ok"}})
			note("turn/completed", map[string]any{"threadId": "note-thread", "turn": map[string]string{"id": turn, "status": "completed"}})
		}
		switch request.Method {
		case "initialize":
			response(map[string]string{"userAgent": "note-fixture"})
		case "initialized":
		case "thread/start", "thread/resume":
			response(map[string]any{"thread": map[string]string{"id": "note-thread"}})
		case "turn/start":
			turns++
			var p struct{ Input []struct{ Text string } }
			_ = json.Unmarshal(request.Params, &p)
			text := ""
			for _, in := range p.Input {
				text += in.Text
			}
			trace("turn/start", text)
			turn := "turn-" + string(rune('0'+turns))
			response(map[string]any{"turn": map[string]string{"id": turn}})
			if text == "BUSY" {
				note("item/agentMessage/delta", map[string]string{"threadId": "note-thread", "turnId": turn, "itemId": "a", "delta": "READY"})
				continue
			}
			finish(turn)
		case "turn/steer":
			var p struct {
				ExpectedTurnID string `json:"expectedTurnId"`
				Input          []struct{ Text string }
			}
			_ = json.Unmarshal(request.Params, &p)
			text := ""
			for _, in := range p.Input {
				text += in.Text
			}
			trace("turn/steer", text)
			response(map[string]string{"turnId": p.ExpectedTurnID})
			finish(p.ExpectedTurnID)
		}
	}
}

// runNoteLane drives `commandem chat --agent codex` exactly as the app does and
// returns the provider-side trace. busy => the note is sent as a steer while a
// turn is in flight; otherwise as a plain next-turn line on an idle lane.
func runNoteLane(t *testing.T, busy bool, extra ...string) []map[string]string {
	return runNoteLaneMode(t, busy, false, extra...)
}

// plainAhead sends a plain next-turn line BEFORE the steer, the shape a named
// note used to take on a busy lane. The turn never ends, so the run is cut by
// an explicit interrupt after a grace period.
func runNoteLaneMode(t *testing.T, busy, plainAhead bool, extra ...string) []map[string]string {
	t.Helper()
	c := newCLI(t)
	c.gitRepo("note-demo")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(c.home, "note-trace.jsonl")
	provider := filepath.Join(c.home, "codex-note-fixture")
	writeF(t, provider, "#!/bin/sh\nCOMMANDEM_E2E_NOTE_PROVIDER=1 COMMANDEM_NOTE_TRACE='"+trace+"' exec '"+strings.ReplaceAll(exe, "'", "'\\''")+"' -test.run=^TestCodexOperatorNoteProviderFixture$\n")
	if err := os.Chmod(provider, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	args := append([]string{"chat", "note-demo", "--agent", "codex", "--approve"}, extra...)
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_CODEX_BIN=" + provider}
	input, _ := cmd.StdinPipe()
	output, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); input.Close() })
	line := func(m map[string]any) {
		b, _ := json.Marshal(m)
		_, _ = io.WriteString(input, string(b)+"\n")
	}
	results := 0
	want := 1
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		var e struct{ Event, Text string }
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			continue
		}
		switch e.Event {
		case "ready":
			if busy {
				line(map[string]any{"text": "BUSY"})
			} else {
				line(map[string]any{"text": operatorNoteBody, "privacy_origin": "automatic", "privacy_message_id": "11111111-1111-1111-1111-111111111111"})
			}
		case "delta":
			if busy && e.Text == "READY" {
				if plainAhead {
					line(map[string]any{"text": "PLAIN-AHEAD"})
					// Cut the never-ending BUSY turn with an explicit interrupt.
					// Closing stdin no longer cancels a turn that has no
					// approval card pending (575bdf4de: a one-shot message
					// then EOF must run to its result), so EOF cannot be the cut.
					time.AfterFunc(3*time.Second, func() {
						line(map[string]any{"interrupt": true})
						time.AfterFunc(500*time.Millisecond, func() { input.Close() })
					})
				}
				line(map[string]any{"type": "steer", "id": "22222222-2222-2222-2222-222222222222", "text": operatorNoteBody,
					"privacy_origin": "automatic", "privacy_message_id": "22222222-2222-2222-2222-222222222222"})
			}
		case "result":
			results++
			if results >= want {
				input.Close()
			}
		}
	}
	_ = cmd.Wait()
	data, _ := os.ReadFile(trace)
	var rows []map[string]string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var r map[string]string
		if json.Unmarshal([]byte(l), &r) == nil {
			rows = append(rows, r)
		}
	}
	t.Logf("provider trace: %v stderr=%q", rows, stderr.String())
	return rows
}

func assertBodyReached(t *testing.T, rows []map[string]string) {
	t.Helper()
	for _, r := range rows {
		if r["text"] == operatorNoteBody {
			return
		}
	}
	t.Fatalf("operator note body never reached the provider input: %v", rows)
}

func TestCodexOperatorNoteIdleLaneBodyReachesProvider(t *testing.T) {
	t.Parallel()
	assertBodyReached(t, runNoteLane(t, false))
}

func TestCodexOperatorNoteBusyLaneBodyReachesProvider(t *testing.T) {
	t.Parallel()
	assertBodyReached(t, runNoteLane(t, true))
}

func TestCodexOperatorNoteWatchedFullLaneBodyReachesProvider(t *testing.T) {
	t.Parallel()
	assertBodyReached(t, runNoteLane(t, true, "--mode", "bypassPermissions", "--autonomy", "full"))
}

// Mechanism characterization (the 2026-11-03 body loss): the proxy keeps FIFO
// order, so one plain line queued behind a running Codex turn holds every
// later steer too. This is why named mail must be sent as a steer on a busy
// steering-capable lane (CommandemChat.sendNamedAnnounce) rather than as a
// plain line: after a plain line, even a correctly formed steer never reaches
// the model until the turn ends.
func TestCodexPlainLineAheadHoldsLaterSteerForTheRestOfTheTurn(t *testing.T) {
	t.Parallel()
	rows := runNoteLaneMode(t, true, true)
	// During BUSY (3s, steer fully eligible) nothing but BUSY reaches the
	// provider; the note arrives only after the turn was cut, behind the plain
	// line: never mid-turn.
	if len(rows) != 3 || rows[0]["text"] != "BUSY" || rows[1]["text"] != "PLAIN-AHEAD" ||
		rows[2]["text"] != operatorNoteBody {
		t.Fatalf("expected BUSY, then PLAIN-AHEAD, then the note: %v", rows)
	}
}
