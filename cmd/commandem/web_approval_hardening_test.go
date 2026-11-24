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
	"github.com/CommandemAI/commandem/internal/support"
)

// deviceGrantLog reads the owner-visible record of device-originated
// remembered approvals.
func deviceGrantLog(t *testing.T) []map[string]string {
	t.Helper()
	b, err := os.ReadFile(support.Path("device-grants.jsonl"))
	if err != nil {
		return nil
	}
	var out []map[string]string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l == "" {
			continue
		}
		var m map[string]string
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("grant log line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func hardeningFixture(t *testing.T) (*webServer, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	if err := os.MkdirAll(filepath.Join(home, "support"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	tok, _, err := mintDeviceTokenWithScope("phone-a", deviceScopeDispatch)
	if err != nil {
		t.Fatal(err)
	}
	return s, tok
}

// A paired device may remember an approval with any scope the Mac offers
// (owner decision: same as the Mac). The server rebinds the decision to the
// pending entry's own pattern, never a client-supplied one, and records the
// grant with the device name and scope so the owner can see it on the Mac.
func TestWebApprovalDecisionRemembersScopeAndRecordsDevice(t *testing.T) {
	s, tok := hardeningFixture(t)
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

	// Invalid vocabulary and deny-with-scope stay refused.
	for _, body := range []string{
		`{"id":"hard-a1","decision":"allow","scope":"forever"}`,
		`{"id":"hard-a1","decision":"deny","scope":"project"}`,
	} {
		if w := webReq(t, s, "POST", "/api/approvals/decision", tok, body); w.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400", body, w.Code)
		}
	}
	if len(deviceGrantLog(t)) != 0 {
		t.Fatal("a refused request was recorded as a grant")
	}

	// Global from a device is accepted; a client-supplied pattern is ignored.
	w := webReq(t, s, "POST", "/api/approvals/decision", tok,
		`{"id":"hard-a1","decision":"allow","scope":"global","pattern":"*","source":"mobile"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("global from device = %d: %s", w.Code, w.Body.String())
	}
	select {
	case msg := <-received:
		if msg["scope"] != "global" || msg["pattern"] != "go test" || msg["decision"] != "allow" {
			t.Fatalf("delivery must carry the entry's own pattern: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("decision did not reach the gate")
	}
	log := deviceGrantLog(t)
	if len(log) != 1 || log[0]["device"] != "phone-a" || log[0]["scope"] != "global" ||
		log[0]["pattern"] != "go test" || log[0]["project"] != "commandem" || log[0]["tool"] != "Bash" || log[0]["ts"] == "" {
		t.Fatalf("grant log = %#v", log)
	}

	// A one-time allow is not a remembered grant and is not logged.
	if w := webReq(t, s, "POST", "/api/approvals/decision", tok,
		`{"id":"hard-a1","decision":"allow"}`); w.Code != http.StatusOK {
		t.Fatalf("one-time allow = %d: %s", w.Code, w.Body.String())
	}
	<-received
	if got := len(deviceGrantLog(t)); got != 1 {
		t.Fatalf("one-time allow changed the grant log (%d lines)", got)
	}
}

// /api/chat/decision: scope is accepted, but the pattern is the pending
// request's own (looked up by confirm_id), never the client's.
func TestWebChatDecisionRebindsPatternAndRecordsDevice(t *testing.T) {
	s, tok := hardeningFixture(t)
	if err := approvals.Write(approvals.Entry{
		ID: "c1", Project: "commandem", Tool: "Bash", Preview: "go test ./...",
		Pattern: "go test", Kind: "ask", Socket: "/nonexistent", Nonce: "n",
	}); err != nil {
		t.Fatal(err)
	}
	defer approvals.Remove("c1")
	pr, pw := io.Pipe()
	chatDecisions.register("turn-hard", pw)
	defer chatDecisions.unregister("turn-hard")
	lines := make(chan string, 4)
	go func() {
		r := bufio.NewReader(pr)
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			lines <- l
		}
	}()
	post := func(body string) *http.Response {
		w := webReq(t, s, "POST", "/api/chat/decision", tok, body)
		return w.Result()
	}

	if r := post(`{"key":"turn-hard","confirm_id":"c1","decision":"allow","scope":"forever"}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad scope = %d", r.StatusCode)
	}
	if r := post(`{"key":"turn-hard","confirm_id":"unknown","decision":"allow","scope":"project"}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("scope without a pending request = %d, want 400", r.StatusCode)
	}

	if r := post(`{"key":"turn-hard","confirm_id":"c1","decision":"allow","scope":"global","pattern":"rm -rf *"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("global from device = %d", r.StatusCode)
	}
	select {
	case l := <-lines:
		var msg map[string]string
		_ = json.Unmarshal([]byte(l), &msg)
		if msg["scope"] != "global" || msg["pattern"] != "go test" {
			t.Fatalf("decisionLine must carry the pending pattern, got %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no decisionLine")
	}
	log := deviceGrantLog(t)
	if len(log) != 1 || log[0]["device"] != "phone-a" || log[0]["scope"] != "global" || log[0]["pattern"] != "go test" {
		t.Fatalf("grant log = %#v", log)
	}

	// One-time allow with a stray client pattern: pattern is blanked.
	if r := post(`{"key":"turn-hard","confirm_id":"c1","decision":"allow","pattern":"rm -rf *"}`); r.StatusCode != http.StatusOK {
		t.Fatalf("one-time = %d", r.StatusCode)
	}
	select {
	case l := <-lines:
		var msg map[string]string
		_ = json.Unmarshal([]byte(l), &msg)
		if msg["scope"] != "" || msg["pattern"] != "" {
			t.Fatalf("one-time line kept rule fields: %#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no decisionLine")
	}
	if got := len(deviceGrantLog(t)); got != 1 {
		t.Fatalf("one-time allow was logged as a grant (%d)", got)
	}
}
