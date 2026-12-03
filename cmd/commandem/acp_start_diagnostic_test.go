package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpserver"
)

type acpStartFixture func(context.Context, acpserver.Plan) (acpserver.Chat, error)

func (f acpStartFixture) Start(ctx context.Context, plan acpserver.Plan) (acpserver.Chat, error) {
	return f(ctx, plan)
}

func TestACPChatStartFailureStaysPrivateOnRPC(t *testing.T) {
	const private = "fixture-private-acp-executable"
	const request = `{"jsonrpc":"2.0","id":1,"method":"session/new","params":{"cwd":"fixture"}}`
	var output bytes.Buffer
	executable := filepath.Join(t.TempDir(), private)
	server := acpserver.Server{
		In: strings.NewReader(request), Out: &output,
		Resolve: func(string) (acpserver.Plan, error) { return acpserver.Plan{}, nil },
		Backend: acpStartFixture(func(ctx context.Context, _ acpserver.Plan) (acpserver.Chat, error) {
			return startACPChatProc(exec.CommandContext(ctx, executable))
		}),
	}
	if err := server.Serve(t.Context()); err != nil {
		t.Fatal("serve fake ACP session")
	}
	var response struct {
		ID     int
		Result json.RawMessage
		Error  map[string]json.RawMessage
	}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil || response.ID != 1 ||
		len(response.Error) != 2 || string(response.Error["code"]) != "-32603" || len(response.Result) != 0 {
		t.Fatal("start failure changed the RPC error shape or code")
	}
	var message string
	if err := json.Unmarshal(response.Error["message"], &message); err != nil {
		t.Fatal("RPC error message is missing")
	}
	if strings.Contains(message, private) {
		t.Error("RPC start failure exposed the executable path")
	}
	if !strings.Contains(message, "Check the Commandem installation") {
		t.Error("RPC start failure omitted the recovery step")
	}
}
