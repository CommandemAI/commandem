package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

// A paired device may answer allow once or deny only. A remembered scope
// (session, project, global) would let a phone write a standing rule into any
// chat's policy, so the server refuses it and delivers nothing.
func TestWebApprovalDecisionRefusesRememberedScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("commandem-web-hard-%d-%d.sock", os.Getpid(), time.Now().UnixNano()))
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close(); _ = os.Remove(sock) }()
	received := make(chan map[string]string, 4)
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadBytes('\n')
			var msg map[string]string
			_ = json.Unmarshal(line, &msg)
			received <- msg
			_, _ = conn.Write([]byte("{\"ok\":true}\n"))
			conn.Close()
		}
	}()
	if err := approvals.Write(approvals.Entry{
		ID: "hard-a1", Project: "commandem", Tool: "Bash", Preview: "go test ./...",
		Pattern: "go test", Kind: "ask", Socket: sock, Nonce: "n",
	}); err != nil {
		t.Fatal(err)
	}
	defer approvals.Remove("hard-a1")

	for _, scope := range []string{"session", "project", "global"} {
		w := webReq(t, s, "POST", "/api/approvals/decision", "test-web-token",
			fmt.Sprintf(`{"id":"hard-a1","decision":"allow","scope":%q}`, scope))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "one-time") {
			t.Fatalf("scope %s = %d %s, want 400 naming one-time", scope, w.Code, w.Body.String())
		}
	}
	select {
	case msg := <-received:
		t.Fatalf("refused scope still reached the gate: %#v", msg)
	case <-time.After(150 * time.Millisecond):
	}

	w := webReq(t, s, "POST", "/api/approvals/decision", "test-web-token",
		`{"id":"hard-a1","decision":"allow"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("one-time allow = %d: %s", w.Code, w.Body.String())
	}
	select {
	case msg := <-received:
		if msg["scope"] != "" || msg["pattern"] != "" || msg["decision"] != "allow" {
			t.Fatalf("one-time delivery carried a remembered rule: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("one-time allow did not reach the gate")
	}
}

// /api/chat/decision: the client-supplied pattern is never trusted. A
// remembered scope is refused, and a one-time answer is forwarded with the
// scope and pattern blanked so the gate binds it to the pending request's own
// tool and pattern (a stray pattern would also make the gate refuse the answer).
func TestWebChatDecisionIgnoresClientPattern(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	pr, pw := io.Pipe()
	chatDecisions.register("turn-hard", pw)
	defer chatDecisions.unregister("turn-hard")
	lineCh := make(chan string, 1)
	go func() {
		l, _ := bufio.NewReader(pr).ReadString('\n')
		lineCh <- l
	}()

	w := webReq(t, s, "POST", "/api/chat/decision", "test-web-token",
		`{"key":"turn-hard","confirm_id":"c1","decision":"allow","scope":"global","pattern":"*"}`)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "one-time") {
		t.Fatalf("remembered scope = %d %s, want 400 naming one-time", w.Code, w.Body.String())
	}
	w = webReq(t, s, "POST", "/api/chat/decision", "test-web-token",
		`{"key":"turn-hard","confirm_id":"c1","decision":"allow","pattern":"rm -rf *"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("one-time allow = %d: %s", w.Code, w.Body.String())
	}
	select {
	case l := <-lineCh:
		var msg map[string]string
		if err := json.Unmarshal([]byte(l), &msg); err != nil {
			t.Fatalf("decisionLine %q: %v", l, err)
		}
		if msg["pattern"] != "" || msg["scope"] != "" || msg["confirm_id"] != "c1" || msg["decision"] != "allow" {
			t.Fatalf("decisionLine kept client rule fields: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no decisionLine reached the turn")
	}
}
