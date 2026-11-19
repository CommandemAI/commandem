package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
)

func TestCmdApprovalsListExit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// Empty -> exit 0.
	if code, _ := execVerb(t, "approvals"); code != 0 {
		t.Errorf("cmdApprovals (empty) exit = %d", code)
	}
	// With an entry -> still exit 0; --json emits a parseable array.
	if err := approvals.Write(approvals.Entry{ID: "a1", Project: "p", Tool: "Bash",
		Preview: "go test", Socket: "/tmp/x.sock", OwnerPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	if code, _ := execVerb(t, "approvals", "--json"); code != 0 {
		t.Errorf("cmdApprovals --json exit = %d", code)
	}
}

func TestCmdApproveToolDeliversDecision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	// A fake proxy socket: accept one connection, capture the decision
	// message, ack it (mirrors the gate's socket protocol).
	sockDir, err := os.MkdirTemp("", "apprtest")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	sock := filepath.Join(sockDir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	got := make(chan map[string]string, 1)
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadBytes('\n')
		var m map[string]string
		_ = json.Unmarshal(line, &m)
		got <- m
		_, _ = c.Write([]byte(`{"decision":"ok"}` + "\n"))
	}()

	if err := approvals.Write(approvals.Entry{ID: "tu9", Project: "myproj", Tool: "Edit",
		Preview: "internal/x.go", Socket: sock, OwnerPID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}

	if code, _ := execVerb(t, "approve-tool", "--allow", "tu9"); code != 0 {
		t.Fatalf("cmdApproveTool exit = %d", code)
	}
	select {
	case m := <-got:
		if m["type"] != "decision" || m["id"] != "tu9" || m["decision"] != "allow" ||
			m["source"] != "cli" {
			t.Errorf("delivered message wrong: %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("decision never delivered to the socket")
	}

	// Unknown id -> error exit.
	if code, _ := execVerb(t, "approve-tool", "--deny", "nope"); code != 1 {
		t.Errorf("cmdApproveTool(unknown) exit = %d, want 1", code)
	}
	// Both/neither --allow/--deny -> usage error.
	if code, _ := execVerb(t, "approve-tool", "tu9"); code != 2 {
		t.Errorf("cmdApproveTool(no decision flag) exit = %d, want 2", code)
	}
}

// An agent run, and any descendant of the proxy that raised the card, must not
// answer it; an unrelated owner process still can (covered by
// TestCmdApproveToolDeliversDecision above, whose owner pid is this process).
func TestApprovalSelfAnswerRefusal(t *testing.T) {
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	if approvalSelfAnswerRefusal(999999) == "" {
		t.Error("agent run answered an approval")
	}
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "1")
	if approvalSelfAnswerRefusal(999999) == "" {
		t.Error("plugin answered an approval")
	}
	t.Setenv("COMMANDEM_PLUGIN", "")
	// The parent of this test process is an ancestor: refused. A pid outside
	// the chain: allowed.
	if approvalSelfAnswerRefusal(os.Getppid()) == "" {
		t.Error("descendant of the owning proxy answered its approval")
	}
	if r := approvalSelfAnswerRefusal(999999); r != "" {
		t.Errorf("unrelated owner refused: %s", r)
	}
}
