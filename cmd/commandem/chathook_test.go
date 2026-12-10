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
	return fakeProxyAt(t, filepath.Join(t.TempDir(), "s.sock"), reply)
}

func fakeProxyAt(t *testing.T, sock, reply string) string {
	t.Helper()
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

// --- Mission 839: codescan advisory on the PreToolUse tier hook ---

func TestCodescanTargetContent(t *testing.T) {
	cases := []struct {
		name          string
		tool          string
		input         map[string]any
		wantOK        bool
		wantWholeFile bool
		wantContent   string
	}{
		{
			name: "write", tool: "Write",
			input:         map[string]any{"file_path": "a.py", "content": "import os\nos.system(x)\n"},
			wantOK:        true,
			wantWholeFile: true,
			wantContent:   "import os\nos.system(x)\n",
		},
		{
			name: "edit", tool: "Edit",
			input:         map[string]any{"file_path": "a.py", "old_string": "x", "new_string": "os.system(y)"},
			wantOK:        true,
			wantWholeFile: false,
			wantContent:   "os.system(y)",
		},
		{
			name: "multiedit", tool: "MultiEdit",
			input: map[string]any{"file_path": "a.py", "edits": []any{
				map[string]any{"old_string": "x", "new_string": "os.system(y)"},
				map[string]any{"old_string": "p", "new_string": "os.system(q)"},
			}},
			wantOK:        true,
			wantWholeFile: false,
			wantContent:   "os.system(y)\nos.system(q)",
		},
		{name: "no file_path", tool: "Write", input: map[string]any{"content": "x"}, wantOK: false},
		{name: "unsupported tool", tool: "Bash", input: map[string]any{"file_path": "a.py", "command": "x"}, wantOK: false},
		{name: "notebook edit (unsupported)", tool: "NotebookEdit", input: map[string]any{"notebook_path": "a.ipynb"}, wantOK: false},
		{name: "malformed multiedit", tool: "MultiEdit", input: map[string]any{"file_path": "a.py", "edits": "not-a-list"}, wantOK: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path, content, wholeFile, ok := codescanTargetContent(c.tool, c.input)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v (path=%q content=%q)", ok, c.wantOK, path, content)
			}
			if !ok {
				return
			}
			if content != c.wantContent {
				t.Errorf("content = %q, want %q", content, c.wantContent)
			}
			if wholeFile != c.wantWholeFile {
				t.Errorf("wholeFile = %v, want %v", wholeFile, c.wantWholeFile)
			}
		})
	}
}

// codescanAdvisory must name a HIGH/CRITICAL finding and must NEVER
// fabricate a misleading line number for a snippet-only tool (Edit).
func TestCodescanAdvisory(t *testing.T) {
	msg := codescanAdvisory("Write", map[string]any{
		"file_path": "app/notify.py",
		"content":   "import os\n\ndef notify(msg):\n    os.system(msg)\n",
	})
	if msg == "" {
		t.Fatal("expected an advisory for a Write containing os.system(...)")
	}
	for _, want := range []string{"commandem codescan", "py-os-system", "app/notify.py:4", "advisory only"} {
		if !strings.Contains(msg, want) {
			t.Errorf("advisory missing %q: %s", want, msg)
		}
	}

	editMsg := codescanAdvisory("Edit", map[string]any{
		"file_path":  "app/notify.py",
		"old_string": "pass",
		"new_string": "os.system(msg)",
	})
	if editMsg == "" {
		t.Fatal("expected an advisory for an Edit introducing os.system(...)")
	}
	if strings.Contains(editMsg, "app/notify.py:") {
		t.Errorf("Edit advisory must not claim a real-file line number (new_string is a snippet, not the file): %s", editMsg)
	}
	if !strings.Contains(editMsg, "in the new text") {
		t.Errorf("Edit advisory should be scoped to the new text: %s", editMsg)
	}
}

// Medium/low severity findings never produce an advisory -- only
// critical/high rank into attention/warnings (CLAUDE.md's burst-vs-storm
// discipline, mirrored here).
func TestCodescanAdvisoryIgnoresLowSeverity(t *testing.T) {
	msg := codescanAdvisory("Write", map[string]any{
		"file_path": "app/crypto.py",
		"content":   "from Crypto.Cipher import AES\n\ncipher = AES.new(key, AES.MODE_ECB)\n", // medium
	})
	if msg != "" {
		t.Errorf("expected no advisory for a medium-severity-only finding, got: %s", msg)
	}
}

func TestCodescanAdvisoryCleanContent(t *testing.T) {
	msg := codescanAdvisory("Write", map[string]any{
		"file_path": "app/safe.py",
		"content":   "def add(a, b):\n    return a + b\n",
	})
	if msg != "" {
		t.Errorf("expected no advisory for clean content, got: %s", msg)
	}
}

// TestChatPermissionHookTierOnlyAdvisoryNeverDenies drives the REAL
// `__chat-permission-hook --tier-only` path end to end with a dangerous
// Write, and asserts the codescan advisory is surfaced via
// additionalContext while permissionDecision is ABSENT -- i.e. it is
// genuinely advisory and never blocks the tool call, matching the owner's
// instruction ("advisory, never blocking by default").
func TestChatPermissionHookTierOnlyAdvisoryNeverDenies(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_TIER_PROJECT", t.TempDir()) // empty dir: no commandem.toml -> default "off" tier mode, never denies

	run := func(payload string) string {
		t.Helper()
		origIn, origOut := os.Stdin, os.Stdout
		rIn, wIn, _ := os.Pipe()
		rOut, wOut, _ := os.Pipe()
		os.Stdin, os.Stdout = rIn, wOut
		go func() { wIn.WriteString(payload); wIn.Close() }()
		code := cmdChatPermissionHook([]string{"--tier-only"})
		wOut.Close()
		os.Stdin, os.Stdout = origIn, origOut
		if code != 0 {
			t.Fatalf("hook exit = %d, want 0", code)
		}
		b, _ := io.ReadAll(rOut)
		return string(b)
	}

	out := run(`{"tool_name":"Write","tool_input":{"file_path":"app/notify.py","content":"import os\ndef f(x):\n    os.system(x)\n"},"session_id":"s1"}`)
	if out == "" {
		t.Fatal("expected advisory output for a dangerous Write, got none")
	}
	if strings.Contains(out, "permissionDecision") {
		t.Errorf("advisory must never carry a permissionDecision (would block the tool call): %s", out)
	}
	if !strings.Contains(out, "py-os-system") || !strings.Contains(out, "additionalContext") {
		t.Errorf("expected the codescan finding in additionalContext: %s", out)
	}

	// A clean Write produces no hook output at all (claude's documented
	// "no output = proceed" default), same as the pre-existing TierReadWarning
	// empty-warning path.
	clean := run(`{"tool_name":"Write","tool_input":{"file_path":"app/safe.py","content":"def add(a, b):\n    return a + b\n"},"session_id":"s1"}`)
	if clean != "" {
		t.Errorf("expected no hook output for clean content, got: %s", clean)
	}

	// The named, logged opt-out (COMMANDEM_HOOKS_NO_CODESCAN) silences the
	// advisory entirely -- the SAME dangerous Write now produces no output.
	t.Setenv("COMMANDEM_HOOKS_NO_CODESCAN", "1")
	optedOut := run(`{"tool_name":"Write","tool_input":{"file_path":"app/notify.py","content":"import os\ndef f(x):\n    os.system(x)\n"},"session_id":"s1"}`)
	if optedOut != "" {
		t.Errorf("COMMANDEM_HOOKS_NO_CODESCAN=1 should silence the advisory entirely, got: %s", optedOut)
	}
}

func TestChatHookOwnerlessPosture(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("COMMANDEM_SUPPORT_DIR", dir)
	for _, tc := range []struct{ posture, tool, command, decision string }{
		{"bypass", "Bash", "git status", "deny"},
		{"default", "Edit", "", "deny"},
		{"default", "Bash", "git status", "deny"},
		{"", "Bash", "git status", "deny"},
		{"full", "Bash", "echo x > pending.txt", "deny"},
	} {
		t.Run(tc.posture+"/"+tc.tool+"/"+tc.decision, func(t *testing.T) {
			args := []string{"--sock", ownerlessMissingSocket(t)}
			if tc.posture != "" {
				args = append(args, "--posture", tc.posture, "--dir", dir)
			}
			decision, reason := runOwnerlessHookFixture(t, args, tc.tool, tc.command)
			if decision != tc.decision {
				t.Fatalf("decision %q with reason %q, want %q", decision, reason, tc.decision)
			}
		})
	}
}

func runOwnerlessHookFixture(t *testing.T, args []string, tool, command string) (string, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := json.NewEncoder(w).Encode(map[string]any{"tool_name": tool, "tool_input": map[string]string{"command": command}, "tool_use_id": "ownerless-fixture"}); err != nil {
		t.Fatal(err)
	}
	w.Close()
	payloadReader, payloadWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer payloadReader.Close()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = r, payloadWriter
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	_ = cmdChatPermissionHook(args)
	payloadWriter.Close()
	var response struct {
		Hook struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.NewDecoder(payloadReader).Decode(&response); err != nil {
		t.Fatal(err)
	}
	return response.Hook.Decision, response.Hook.Reason
}

func TestChatHookOwnerlessPolicyPrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	for _, tc := range []struct{ name, manifest, tool, command, want string }{
		{"explicit deny", "[policy]\ndeny=['Bash(git status:*)']\n", "Bash", "git status", "Explicit project/global deny"},
		{"explicit ask", "[policy]\nask=['Bash(git status:*)']\n", "Bash", "git status", "This needs your approval later"},
		{"invalid policy", "[policy\n", "Bash", "git status", "could not be verified"},
		{"floor", "", "Bash", "claude -p hi", "hard-floor"},
		{"elevated", "", "Bash", "git push", "elevated"},
		{"edit", "", "Edit", "", "This needs your approval later"},
		{"redirect", "", "Bash", "git status > output", "This needs your approval later"},
		{"external option", "", "Bash", "git diff --output=fixture", "This needs your approval later"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"--sock", ownerlessMissingSocket(t), "--posture", "full", "--dir", dir}
			decision, reason := runOwnerlessHookFixture(t, args, tc.tool, tc.command)
			if decision != "deny" || !strings.Contains(reason, tc.want) ||
				!strings.HasPrefix(reason, "Approval socket path missing.") {
				t.Fatalf("decision %q, reason %q, want missing-socket deny with %q", decision, reason, tc.want)
			}
		})
	}
}

func TestChatHookOwnerlessDoesNotOverrideLiveProxy(t *testing.T) {
	for _, reply := range []string{`{"decision":"deny","reason":"owner denied"}`, `not JSON`} {
		sock := fakeProxyAt(t, ownerlessMissingSocket(t), reply)
		decision, _ := runOwnerlessHookFixture(t, []string{"--sock", sock, "--posture", "full", "--dir", t.TempDir()}, "Bash", "git status")
		if decision != "deny" {
			t.Fatalf("ownerless fallback overrode a connected proxy: %s", decision)
		}
	}
}

func ownerlessMissingSocket(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "cm-hook-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	return filepath.Join(root, "missing.sock")
}

func TestChatHookWaitsForSlowConnectedProxy(t *testing.T) {
	sock := ownerlessMissingSocket(t)
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	type reply struct{ decision, reason string }
	done := make(chan reply, 1)
	go func() {
		decision, reason := askProxyWithFallback(sock, []byte("{}"), func(error) (string, string) {
			return "deny", "unexpected disconnected fallback"
		})
		done <- reply{decision, reason}
	}()

	_ = listener.(*net.UnixListener).SetDeadline(time.Now().Add(5 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	// Withhold the proxy response until the request is consumed. The hook
	// must remain pending while the connected peer has not answered.
	select {
	case got := <-done:
		t.Fatalf("hook resolved before the live proxy answered: %+v", got)
	case <-time.After(150 * time.Millisecond):
	}
	if _, err := io.WriteString(conn, "{\"decision\":\"deny\",\"reason\":\"owner declined\"}\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got != (reply{decision: "deny", reason: "owner declined"}) {
			t.Fatalf("hook did not preserve the live proxy decision: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hook did not deliver the proxy decision")
	}
}

func TestChatHookOwnerlessIdentifiesRefusedSocket(t *testing.T) {
	sock := ownerlessMissingSocket(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	decision, reason := askProxyWithFallback(sock, []byte("{}"), func(error) (string, string) {
		return "deny", "This needs your approval later."
	})
	if decision != "deny" || reason != "Approval socket connection refused. This needs your approval later." {
		t.Fatalf("unexpected refused-socket result: %s, %q", decision, reason)
	}
}
