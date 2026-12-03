package main

import (
	"encoding/json"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpserver"
)

type acpAutoRegisterFixture struct{}

func (acpAutoRegisterFixture) Load() acpserver.State      { return acpserver.State{AutoRegister: true} }
func (acpAutoRegisterFixture) Save(acpserver.State) error { return nil }

func TestACPRegisterChildFailureStaysPrivateOnRPC(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake add command")
	}
	const hint = "Run commandem add manually"
	const privateStderr = "fixture-private-add-stderr"
	const privateStdout = "fixture-private-add-stdout"
	serverSide, editorSide := net.Pipe()
	deadline := time.Now().Add(5 * time.Second)
	_ = serverSide.SetDeadline(deadline)
	_ = editorSide.SetDeadline(deadline)
	cwd := t.TempDir()
	server := acpserver.Server{
		In: serverSide, Out: serverSide, Prefs: acpAutoRegisterFixture{},
		Resolve: func(string) (acpserver.Plan, error) { return acpserver.Plan{}, acpserver.ErrNoProject },
		Register: func(cwd string) (acpserver.Plan, error) {
			cmd := exec.Command("/bin/sh", "-c", `printf '%s\n' "$1" >&2; printf '%s\n' "$2"; exit 17`, "fake-add", privateStderr, privateStdout)
			cmd.Dir = cwd
			return acpserver.Plan{}, registerACPFolder(cmd)
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(t.Context())
	}()
	t.Cleanup(func() {
		_ = editorSide.Close()
		_ = serverSide.Close()
		<-done
	})
	request := json.NewEncoder(editorSide)
	reply := json.NewDecoder(editorSide)
	if err := request.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "session/new",
		"params": map[string]any{"cwd": cwd}}); err != nil {
		t.Fatal(err)
	}
	var opened struct {
		ID     int
		Result struct {
			SessionID string `json:"sessionId"`
		}
	}
	if err := reply.Decode(&opened); err != nil || opened.ID != 1 || opened.Result.SessionID == "" {
		t.Fatal("unregistered folder must retain its initial session reply")
	}
	var update struct {
		Method string
		Params struct {
			Update struct {
				Content struct{ Text string }
			}
		}
	}
	if err := reply.Decode(&update); err != nil || update.Method != "session/update" {
		t.Fatal("registration failure omitted the session update")
	}
	if !safeACPFixtureDiagnostic(update.Params.Update.Content.Text, hint, privateStderr, privateStdout) {
		t.Error("registration update exposed child output or omitted its recovery command")
	}
	if err := request.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "session/prompt",
		"params": map[string]any{"sessionId": opened.Result.SessionID, "prompt": []any{}}}); err != nil {
		t.Fatal(err)
	}
	var response struct {
		ID     int
		Result json.RawMessage
		Error  map[string]json.RawMessage
	}
	if err := reply.Decode(&response); err != nil || response.ID != 2 || len(response.Error) != 2 ||
		string(response.Error["code"]) != "-32603" || len(response.Result) != 0 {
		t.Fatal("failed registration changed the RPC error code or response shape")
	}
	var text string
	if err := json.Unmarshal(response.Error["message"], &text); err != nil ||
		!safeACPFixtureDiagnostic(text, hint, privateStderr, privateStdout) {
		t.Error("RPC error exposed child output or omitted its recovery command")
	}
}

func TestACPChatBackendDoesNotForwardRawChildStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake chat command")
	}
	const privateStderr = "fixture-private-chat-stderr"
	stderr := captureStderr(t, func() {
		cmd := exec.Command("/bin/sh", "-c", `printf '%s\n' "$1" >&2; printf '%s\n' '{"event":"delta","text":"fixture event"}'`, "fake-chat", privateStderr)
		chat, err := startACPChatProc(cmd)
		if err != nil {
			t.Error("fake chat failed to start")
			return
		}
		seen := false
		for event := range chat.Events() {
			seen = seen || (event.Kind == "delta" && event.Text == "fixture event")
		}
		if err := cmd.Wait(); err != nil || !seen {
			t.Error("child stdout no longer delivers the structured chat event")
		}
		_ = chat.Close()
	})
	if strings.Contains(stderr, privateStderr) {
		t.Error("ACP Chat backend forwarded raw child stderr")
	}
}

func safeACPFixtureDiagnostic(message, hint string, private ...string) bool {
	for _, marker := range private {
		if strings.Contains(message, marker) {
			return false
		}
	}
	return strings.Contains(message, hint)
}
