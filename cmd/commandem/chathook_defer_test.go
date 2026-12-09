package main

import (
	"bufio"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

// Under Claude Auto the proxy may answer "defer": the hook must then print no
// permissionDecision, so Claude's own classifier decides. Any other non-allow
// answer still fails closed to deny.
func TestChatHookRelaysDeferAsNoDecision(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "cmd-defer-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	replies := []string{`{"decision":"defer"}`, `{"decision":"maybe"}`}
	go func() {
		for _, r := range replies {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			bufio.NewReader(c).ReadBytes('\n')
			c.Write([]byte(r + "\n"))
			c.Close()
		}
	}()
	payload := []byte(`{"tool_name":"Bash","tool_input":{"command":"ls"}}`)
	if d, _ := askProxy(sock, payload); d != "defer" {
		t.Fatalf("defer reply relayed as %q", d)
	}
	if d, _ := askProxy(sock, payload); d != "deny" {
		t.Fatalf("unknown reply relayed as %q, want deny", d)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	emitHookDecision("defer", "")
	os.Stdout = old
	w.Close()
	out, _ := io.ReadAll(r)
	if len(out) != 0 {
		t.Fatalf("defer printed %q, want no output", out)
	}
}
