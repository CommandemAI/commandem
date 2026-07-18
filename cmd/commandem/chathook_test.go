package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// emitHookDecision's output is an EXTERNAL claude contract (PreToolUse): the
// exact key set + hookEventName. Guard it so a rename can't silently break the
// gate (a drift symptom from the contract-resilience doctrine).
func TestEmitHookDecisionContract(t *testing.T) {
	orig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	emitHookDecision("deny", "nope")
	w.Close()
	os.Stdout = orig

	var out struct {
		HSO struct {
			Name   string `json:"hookEventName"`
			Dec    string `json:"permissionDecision"`
			Reason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.NewDecoder(r).Decode(&out); err != nil {
		t.Fatalf("hook output is not valid JSON: %v", err)
	}
	if out.HSO.Name != "PreToolUse" {
		t.Errorf("hookEventName = %q, want PreToolUse", out.HSO.Name)
	}
	if out.HSO.Dec != "deny" || out.HSO.Reason != "nope" {
		t.Errorf("decision/reason = %q/%q, want deny/nope", out.HSO.Dec, out.HSO.Reason)
	}
}

// cmdChatPermissionHook must FAIL CLOSED and exit 0: no --sock -> deny, exit 0
// (claude reads the decision; a non-zero exit would be treated as a hook error).
func TestChatPermissionHookFailsClosed(t *testing.T) {
	origIn := os.Stdin
	rIn, wIn, _ := os.Pipe()
	wIn.Close() // empty stdin so the payload read returns immediately
	os.Stdin = rIn
	defer func() { os.Stdin = origIn }()

	orig := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := cmdChatPermissionHook(nil) // no --sock
	w.Close()
	os.Stdout = orig

	if code != 0 {
		t.Errorf("hook exit = %d, want 0 (always 0 so claude reads the decision)", code)
	}
	b, _ := io.ReadAll(r)
	if !strings.Contains(string(b), `"permissionDecision":"deny"`) {
		t.Errorf("no --sock must fail closed to deny; got: %s", b)
	}
}

// fakeProxy listens on a unix socket and replies with reply to the
// first line it receives, then closes. Returns the socket path.
func fakeProxy(t *testing.T, reply string) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		bufio.NewReader(conn).ReadBytes('\n') // consume the request
		conn.Write([]byte(reply + "\n"))
	}()
	t.Cleanup(func() { ln.Close() })
	return sock
}

func TestAskProxyFailClosed(t *testing.T) {
	payload := []byte(`{"tool_name":"Bash","tool_input":{"command":"x"},"tool_use_id":"t"}`)

	// No socket configured -> deny.
	if d, _ := askProxy("", payload); d != "deny" {
		t.Errorf("empty sock: decision = %q want deny", d)
	}
	// Socket path that nothing is listening on -> deny (proxy gone).
	if d, _ := askProxy(filepath.Join(t.TempDir(), "missing.sock"), payload); d != "deny" {
		t.Errorf("unreachable sock: decision = %q want deny", d)
	}
	// Proxy answers with junk -> deny (fail-closed).
	if d, _ := askProxy(fakeProxy(t, "not json"), payload); d != "deny" {
		t.Errorf("junk reply: decision = %q want deny", d)
	}
	// Proxy explicitly denies -> deny with its reason surfaced.
	if d, r := askProxy(fakeProxy(t, `{"decision":"deny","reason":"user said no"}`), payload); d != "deny" || r != "user said no" {
		t.Errorf("deny reply: got %q/%q want deny/\"user said no\"", d, r)
	}
}

func TestAskProxyAllow(t *testing.T) {
	payload := []byte(`{"tool_name":"Bash","tool_input":{"command":"echo ok"},"tool_use_id":"t9"}`)
	d, _ := askProxy(fakeProxy(t, `{"decision":"allow"}`), payload)
	if d != "allow" {
		t.Errorf("allow reply: decision = %q want allow", d)
	}
}

// A slow proxy must still be waited on (the whole point: a hook blocks
// claude's turn while a human decides). 300ms stands in for minutes.
func TestAskProxyWaitsForSlowDecision(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		bufio.NewReader(conn).ReadBytes('\n')
		time.Sleep(300 * time.Millisecond)
		conn.Write([]byte(`{"decision":"allow"}` + "\n"))
	}()
	start := time.Now()
	d, _ := askProxy(sock, []byte(`{"tool_name":"Bash","tool_input":{},"tool_use_id":"t"}`))
	if d != "allow" {
		t.Errorf("slow decision = %q want allow", d)
	}
	if time.Since(start) < 250*time.Millisecond {
		t.Error("askProxy returned before the proxy answered (did not wait)")
	}
}
