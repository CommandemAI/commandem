package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/acpmodelcache"
	"github.com/CommandemAI/commandem/internal/agentaccount"
)

func captureModelAgent(t *testing.T, agent string, jsonOut bool) (int, string, string) {
	t.Helper()
	outR, outW, _ := os.Pipe()
	errR, errW, _ := os.Pipe()
	oo, oe := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	outDone, errDone := make(chan []byte, 1), make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(outR); outDone <- b }()
	go func() { b, _ := io.ReadAll(errR); errDone <- b }()
	code := cmdModelAgent(agent, jsonOut, agentaccount.Profile{}, false)
	os.Stdout, os.Stderr = oo, oe
	_ = outW.Close()
	_ = errW.Close()
	return code, string(<-outDone), string(<-errDone)
}

func withACPReader(t *testing.T, fn func(context.Context, acpagent.Profile) (acpModelCatalog, error)) {
	t.Helper()
	prev, prevProbe, prevCache := acpModelsReader, acpVersionProbe, acpModelCache
	acpModelsReader = func(ctx context.Context, profile acpagent.Profile, _ agentaccount.Profile) (acpModelCatalog, error) {
		return fn(ctx, profile)
	}
	// No real agent binary runs and nothing is cached unless a test opts in.
	acpVersionProbe = func(context.Context, string) string { return "" }
	acpModelCache = func() acpmodelcache.Cache { return acpmodelcache.Cache{Dir: t.TempDir()} }
	t.Cleanup(func() { acpModelsReader, acpVersionProbe, acpModelCache = prev, prevProbe, prevCache })
}

type acpModelTestWire struct {
	Agent  string            `json:"agent"`
	Text   string            `json:"catalog_text"`
	Models []string          `json:"models"`
	Labels map[string]string `json:"model_labels"`
	Status string            `json:"catalog_status"`
	Now    string            `json:"current_model"`
}

// Mission 1138: each ACP preset reports the models its own session/new lists.
func TestModelAgentACPPresetsReportTheirOwnCatalog(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, agent := range []string{"opencode", "copilot", "cursor"} {
		var seen acpagent.Profile
		withACPReader(t, func(_ context.Context, p acpagent.Profile) (acpModelCatalog, error) {
			seen = p
			return acpModelCatalog{Models: []string{"m-a", "m-b"}, ModelLabels: map[string]string{"m-a": "Model A"}, Current: "m-a"}, nil
		})
		code, out, stderr := captureModelAgent(t, agent, true)
		var w acpModelTestWire
		if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &w) != nil {
			t.Fatalf("%s: %d %q %q", agent, code, out, stderr)
		}
		if w.Agent != agent || w.Status != "available" || len(w.Models) != 2 || w.Now != "m-a" || w.Labels["m-a"] != "Model A" {
			t.Fatalf("%s wire %+v", agent, w)
		}
		// With no saved profile the reader gets the documented preset recipe,
		// confined, with no hosts guessed.
		if seen.Command == "" || seen.Sandbox != acpagent.SandboxConfined || len(seen.EgressHosts) != 0 {
			t.Fatalf("%s reader profile %+v", agent, seen)
		}
	}
}

func TestModelAgentACPKeepsEmptyAndUnavailableApart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	withACPReader(t, func(context.Context, acpagent.Profile) (acpModelCatalog, error) { return acpModelCatalog{}, nil })
	_, out, _ := captureModelAgent(t, "opencode", true)
	if !strings.Contains(out, `"catalog_status": "empty"`) {
		t.Fatalf("a successful empty list is its own state: %s", out)
	}
	withACPReader(t, func(context.Context, acpagent.Profile) (acpModelCatalog, error) {
		return acpModelCatalog{}, errors.New("sign-in needed")
	})
	code, out, _ := captureModelAgent(t, "opencode", true)
	if code != 0 || !strings.Contains(out, `"catalog_status": "unavailable"`) || !strings.Contains(out, "sign-in needed") || !strings.Contains(out, `"models": []`) {
		t.Fatalf("error must read as unavailable with the reason and exit 0: %d %s", code, out)
	}
	code, out, stderr := captureModelAgent(t, "opencode", false)
	if code != 1 || out != "" || !strings.Contains(stderr, "commandem: OpenCode models:") {
		t.Fatalf("plain must fail clean: %d %q %q", code, out, stderr)
	}
}

// A saved profile (the owner's posture) wins over the synthesized preset one.
func TestModelAgentACPUsesTheSavedProfile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := acpagent.Save(acpagent.Profile{Name: "copilot", Command: "copilot", Args: []string{"--acp"}, Sandbox: acpagent.SandboxNone}); err != nil {
		t.Fatal(err)
	}
	var seen acpagent.Profile
	withACPReader(t, func(_ context.Context, p acpagent.Profile) (acpModelCatalog, error) {
		seen = p
		return acpModelCatalog{Models: []string{"x"}}, nil
	})
	captureModelAgent(t, "copilot", true)
	if seen.Sandbox != acpagent.SandboxNone {
		t.Fatalf("saved profile ignored: %+v", seen)
	}
}

func TestCopilotModelCatalogDoesNotInventChoices(t *testing.T) {
	withACPReader(t, func(context.Context, acpagent.Profile) (acpModelCatalog, error) {
		return acpModelCatalog{}, nil
	})
	code, out, _ := captureModelAgent(t, "copilot", true)
	var wire acpModelTestWire
	if code != 0 || json.Unmarshal([]byte(out), &wire) != nil ||
		wire.Status != "unavailable" || len(wire.Models) != 0 ||
		wire.Text != "Copilot does not share its model list; type a model id" {
		t.Fatalf("no-list Copilot result = %d %s", code, out)
	}
}
