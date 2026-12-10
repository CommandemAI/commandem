package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApprovalSocketLifecycleTrace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", home)
	gate, err := newPermGate(func(ChatEvent) {}, "fixture", false)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.close()
	if _, err := os.Lstat(gate.sock); err != nil {
		t.Fatal(err)
	}
	gate.close()
	gate.close()
	TraceApprovalSocketDialFailure(gate.sock, false, os.ErrNotExist)
	if _, err := os.Lstat(gate.sock); !os.IsNotExist(err) {
		t.Fatalf("socket survived close: %v", err)
	}
	private, err := newPermGate(func(ChatEvent) {}, "fixture", true)
	if err != nil {
		t.Fatal(err)
	}
	private.close()
	TraceApprovalSocketDialFailure(private.sock, true, os.ErrNotExist)
	body, err := os.ReadFile(filepath.Join(home, "approval_socket_events.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 3 {
		t.Fatalf("want one create, one unlink, and one failed dial, got %q", body)
	}
	for i, stage := range []string{"create", "unlink", "dial_failed"} {
		line := lines[i]
		if !strings.Contains(line, "stage="+stage) || !strings.Contains(line, "chat_approval_socket_trace_test.go:") ||
			strings.Contains(line, gate.sock) || strings.Contains(line, "fixture") {
			t.Fatalf("unexpected %s trace: %s", stage, line)
		}
	}
	fingerprint := strings.Fields(lines[0])[2]
	for _, line := range lines[1:] {
		if strings.Fields(line)[2] != fingerprint || !strings.HasPrefix(fingerprint, "socket=") {
			t.Fatalf("socket fingerprint did not match: %q", body)
		}
	}
	if !strings.Contains(lines[1], "state=removed") ||
		!strings.Contains(lines[2], "state=path_missing") {
		t.Fatalf("trace did not describe removal and the failed dial: %q", body)
	}
}
