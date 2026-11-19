package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func fakeGeminiModels(t *testing.T, result string, seenHome *string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "peer.py")
	body := "import sys, json\n" +
		"def send(o): sys.stdout.write(json.dumps(o)+'\\n'); sys.stdout.flush()\n" +
		"i = json.loads(sys.stdin.readline()); send({'jsonrpc':'2.0','id':i['id'],'result':{'protocolVersion':1}})\n" +
		"n = json.loads(sys.stdin.readline()); send({'jsonrpc':'2.0','id':n['id'],'result':" + result + "})\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	prev := geminiModelsCommand
	geminiModelsCommand = func(ctx context.Context, home, scratch string) (*exec.Cmd, func(), error) {
		if seenHome != nil {
			*seenHome = home
		}
		return exec.CommandContext(ctx, "python3", "-I", script), func() {}, nil
	}
	t.Cleanup(func() { geminiModelsCommand = prev })
}

func TestModelAgentGeminiReportsTheCLIsOwnCatalog(t *testing.T) {
	var home string
	fakeGeminiModels(t, `{'models':{'currentModelId':'gemini-synth-pro','availableModels':[{'modelId':'gemini-synth-pro','name':'Synth Pro'},{'modelId':'gemini-synth-flash','name':'gemini-synth-flash'}]}}`, &home)
	code, out, stderr := runModelAgentNamed(t, "gemini", true, agentaccount.Profile{})
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	var wire struct {
		Agent  string            `json:"agent"`
		Models []string          `json:"models"`
		Labels map[string]string `json:"model_labels"`
		Status string            `json:"catalog_status"`
		Now    string            `json:"current_model"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Agent != "gemini" || wire.Status != "available" || len(wire.Models) != 2 || wire.Now != "gemini-synth-pro" ||
		wire.Labels["gemini-synth-pro"] != "Synth Pro" {
		t.Fatalf("wire %+v", wire)
	}
	if _, has := wire.Labels["gemini-synth-flash"]; has {
		t.Error("a label that only repeats the id must be omitted")
	}
}

func TestModelAgentGeminiIsAnHonestUnknown(t *testing.T) {
	fakeGeminiModels(t, `{'sessionId':'s'}`, nil)
	code, out, _ := runModelAgentNamed(t, "gemini", true, agentaccount.Profile{})
	if code != 0 || !strings.Contains(out, `"catalog_status": "unavailable"`) || !strings.Contains(out, `"models": []`) {
		t.Fatalf("json must say unavailable with no models: %d %s", code, out)
	}
	code, out, stderr := runModelAgentNamed(t, "gemini", false, agentaccount.Profile{})
	if code != 1 || out != "" || !strings.Contains(stderr, "commandem: Gemini models:") {
		t.Fatalf("plain must fail clean: %d %q %q", code, out, stderr)
	}
}
