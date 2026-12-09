package agents

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Sandbox review 2026-12-09, finding 4: only coordinator and primary-checkout
// chats got the SwiftPM caches, so `swift build` in a worker slot failed.
func TestClaudeChatFloorWorkerSwiftPMCaches(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, _ := floorTestEnv(t)
	work := filepath.Join(home, "Code", "worktrees", "proj-w")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	p := prepareFloor(t, ChatOpts{WorkingDir: work, Mode: "default"})
	for _, path := range []string{
		filepath.Join(home, "Library", "Caches", "org.swift.swiftpm", "manifests", "x"),
		filepath.Join(home, "Library", "org.swift.swiftpm", "security", "x"),
	} {
		if err := floorCovers(p, path); err != nil {
			t.Errorf("worker floor refused a SwiftPM cache write %s: %v", path, err)
		}
	}
	// Control: the rest of ~/Library stays unwritable.
	if err := floorCovers(p, filepath.Join(home, "Library", "Preferences", "x.plist")); err == nil {
		t.Error("worker floor allowed ~/Library/Preferences")
	}
}

// Finding 5: a refused egress host only wrote an audit row, so the chat
// showed a bare connection error with no cause. Each refused host now gets
// one chat notice naming it (buffered until the chat attaches its emitter).
func TestClaudeChatNetworkDenialNotice(t *testing.T) {
	if runtime.GOOS != "darwin" || !sandbox.Available() {
		t.Skip("the Claude chat floor is macOS Seatbelt only")
	}
	home, _ := floorTestEnv(t)
	work := filepath.Join(home, "Code", "proj")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	p := prepareFloor(t, ChatOpts{WorkingDir: work, Mode: "default"})
	if p.proxyAddr == "" || p.netDenied == nil {
		t.Fatalf("floor has no egress proxy or denial sink: addr=%q", p.proxyAddr)
	}
	connect := func(host string) {
		conn, err := net.DialTimeout("tcp", p.proxyAddr, 5*time.Second)
		if err != nil {
			t.Fatalf("dial proxy: %v", err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		auth := base64.StdEncoding.EncodeToString([]byte("commandem:" + p.proxyCred))
		fmt.Fprintf(conn, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\nProxy-Authorization: Basic %s\r\n\r\n", host, host, auth)
		line, _ := bufio.NewReader(conn).ReadString('\n')
		if strings.Contains(line, " 200 ") {
			t.Fatalf("proxy admitted %s: %q", host, line)
		}
	}
	connect("refused.example")
	var got []string
	p.netDenied.attach(func(text string) { got = append(got, text) })
	connect("refused.example")
	connect("second.example")
	want := []string{
		"Network: the sandbox refused a connection to refused.example (not on this chat's allow list).",
		"Network: the sandbox refused a connection to second.example (not on this chat's allow list).",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("denial notices:\n got %q\nwant %q", got, want)
	}
}

// Finding 6: the spawn notice listed roots but not what the support folder
// grant exposes. Golden strings for a lane chat and a Plan chat.
func TestClaudeChatSupportNotice(t *testing.T) {
	lane := claudeChatSupportNotice(claudeChatSandbox{supportStores: []string{"announce", "board", "receipts.jsonl"}})
	if want := "Commandem support folder: writable only for the lane stores (announce, board, receipts.jsonl); " +
		"policy, settings, approvals, agent accounts and other accounts' homes stay unwritable."; lane != want {
		t.Errorf("lane support notice:\n got %q\nwant %q", lane, want)
	}
	plan := claudeChatSupportNotice(claudeChatSandbox{})
	if want := "Commandem support folder: not writable."; plan != want {
		t.Errorf("plan support notice:\n got %q\nwant %q", plan, want)
	}
}
