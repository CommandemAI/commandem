package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDecideAntigravityHookNoSocketNoOps(t *testing.T) {
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	decision, reason := decideAntigravityHook([]byte(`{"toolCall":{"name":"run_command","args":{"CommandLine":"echo hi"}}}`))
	if decision != "allow" || reason != "" {
		t.Fatalf("decision=%q reason=%q, want a quiet no-op allow", decision, reason)
	}
}

func TestDecideAntigravityHookUnattendedMarkerDenies(t *testing.T) {
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", "/tmp/does-not-matter")
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	decision, reason := decideAntigravityHook([]byte(`{"toolCall":{"name":"run_command","args":{"CommandLine":"echo hi"}}}`))
	if decision != "deny" || reason == "" {
		t.Fatalf("decision=%q reason=%q, want a denial naming the unattended marker", decision, reason)
	}
}

func TestDecideAntigravityHookMalformedPayloadDenies(t *testing.T) {
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", "/tmp/does-not-matter")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	decision, _ := decideAntigravityHook([]byte(`not json`))
	if decision != "deny" {
		t.Fatalf("decision = %q, want deny for an unreadable payload", decision)
	}
}

// fakeGateSocket stands in for the Go-owned antigravityApprovalGate: it
// accepts one connection, decodes the forwarded hookPayload-shaped JSON (the
// SAME shape chatperm.go's askProxy writes), and replies with a scripted
// decision -- proving the real mapping (run_command -> Bash/command) reaches
// the socket, not just that SOME bytes were sent.
func fakeGateSocket(t *testing.T, decision, reason string, gotToolName, gotCommand *string) string {
	t.Helper()
	// A short, unrelated-to-the-test-name tempdir: t.TempDir() embeds the
	// full (verbose) test name in its path, which blows macOS's ~104-byte
	// unix socket path limit for these long, descriptive test names.
	dir, err := os.MkdirTemp("", "agyhook")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		line, _ := bufio.NewReader(conn).ReadBytes('\n')
		var p struct {
			ToolName  string `json:"tool_name"`
			ToolInput struct {
				Command string `json:"command"`
			} `json:"tool_input"`
		}
		_ = json.Unmarshal(line, &p)
		*gotToolName = p.ToolName
		*gotCommand = p.ToolInput.Command
		out := map[string]any{"decision": decision}
		if reason != "" {
			out["reason"] = reason
		}
		b, _ := json.Marshal(out)
		conn.Write(append(b, '\n'))
	}()
	return sock
}

func TestDecideAntigravityHookRoundTripsMappedPayloadToTheGate(t *testing.T) {
	var gotTool, gotCommand string
	sock := fakeGateSocket(t, "allow", "", &gotTool, &gotCommand)
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", sock)
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	native := `{"toolCall":{"name":"run_command","args":{"CommandLine":"npm test"}},"stepIdx":1,"conversationId":"c1","workspacePaths":["/tmp/proj"]}`
	decision, _ := decideAntigravityHook([]byte(native))
	if decision != "allow" {
		t.Fatalf("decision = %q, want allow", decision)
	}
	if gotTool != "Bash" {
		t.Fatalf("gate saw tool_name = %q, want Bash", gotTool)
	}
	if gotCommand != "npm test" {
		t.Fatalf("gate saw command = %q, want %q", gotCommand, "npm test")
	}
}

func TestDecideAntigravityHookRoundTripsDenyReason(t *testing.T) {
	var gotTool, gotCommand string
	sock := fakeGateSocket(t, "deny", "no thanks", &gotTool, &gotCommand)
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", sock)
	t.Setenv("COMMANDEM_AGENT_RUN", "")

	native := `{"toolCall":{"name":"run_command","args":{"CommandLine":"rm -rf /"}},"stepIdx":2,"conversationId":"c1","workspacePaths":["/tmp/proj"]}`
	decision, reason := decideAntigravityHook([]byte(native))
	if decision != "deny" || reason != "no thanks" {
		t.Fatalf("decision=%q reason=%q", decision, reason)
	}
}

func TestEmitAntigravityHookDecisionShape(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	emitAntigravityHookDecision("deny", "because")
	w.Close()
	os.Stdout = old
	var out map[string]any
	dec := json.NewDecoder(r)
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out["decision"] != "deny" || out["reason"] != "because" {
		t.Fatalf("unexpected decision json: %+v", out)
	}
}

func TestDecideAntigravityHookPlanGateConsultedEvenWhenUnattended(t *testing.T) {
	// The plan gate never prompts, so the unattended-marker refusal must not
	// pre-empt it (otherwise unattended plan turns could not read).
	t.Setenv("COMMANDEM_AGENT_RUN", "1")
	t.Setenv("COMMANDEM_ANTIGRAVITY_PLAN_GATE", "1")
	t.Setenv("COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK", "/nonexistent/sock")
	_, reason := decideAntigravityHook([]byte(`{"toolCall":{"name":"read_file","args":{}}}`))
	if reason == "commandem: unattended run has no live approver" {
		t.Fatalf("plan gate pre-empted by the unattended refusal: %q", reason)
	}
}
