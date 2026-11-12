package clitracking_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/agentspec"
	"github.com/CommandemAI/commandem/internal/clitracking"
)

func TestRegistryCoversDispatchAndModelDeclarations(t *testing.T) {
	registry := clitracking.Registry()
	want := []string{"claude", "codex", "gemini", "grok", "copilot", "aider", "goose", "gh", "antigravity", "muse", "local"}
	var got []string
	seen := map[string]bool{}
	for _, target := range registry {
		got = append(got, target.ID)
		if seen[target.ID] || target.Label == "" {
			t.Fatalf("duplicate or unlabeled target: %q", target.ID)
		}
		seen[target.ID] = true
		if target.ID != "local" && (target.Binary == "" || len(target.VersionArgs) == 0 || !reflect.DeepEqual(target.HelpArgs, []string{"--help"})) {
			t.Fatalf("incomplete free syntax descriptor for %s", target.ID)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unstable registry order: %v", got)
	}
	for _, agent := range agentcli.Registry() {
		if !seen[agent.Name] {
			t.Errorf("interactive target omitted: %s", agent.Name)
		}
	}
	for _, spec := range agentspec.Registry() {
		if !seen[spec.Name] {
			t.Errorf("declared target omitted: %s", spec.Name)
		}
	}
}

func TestRegistryOfficialChannelsAndExplicitAbsence(t *testing.T) {
	want := map[string]string{
		"claude":      "https://registry.npmjs.org/@anthropic-ai/claude-code/latest",
		"codex":       "https://registry.npmjs.org/@openai/codex/latest",
		"gemini":      "https://registry.npmjs.org/@google/gemini-cli/latest",
		"grok":        "https://registry.npmjs.org/@xai-official/grok/latest",
		"copilot":     "https://registry.npmjs.org/@github/copilot/latest",
		"aider":       "https://pypi.org/pypi/aider-chat/json",
		"goose":       "https://api.github.com/repos/aaif-goose/goose/releases/latest",
		"gh":          "https://api.github.com/repos/cli/cli/releases/latest",
		"antigravity": "https://antigravity-cli-auto-updater-974169037036.us-central1.run.app/manifests/darwin_arm64.json",
	}
	for id, address := range want {
		target, ok := clitracking.LookupForPlatform(id, "darwin", "arm64")
		if !ok || target.LatestSource.URL != address || target.LatestSource.Channel == "" {
			t.Errorf("wrong official channel for %s: %+v", id, target.LatestSource)
		}
	}
	goose, _ := clitracking.Lookup("GOOSE")
	if !strings.Contains(goose.Label, "Block") || !reflect.DeepEqual(goose.Identity.HelpContainsAll, []string{"configure", "session", "recipe"}) {
		t.Fatal("Block Goose identity declaration missing")
	}
	grok, _ := clitracking.Lookup("grok")
	if !reflect.DeepEqual(grok.VersionArgs, []string{"version"}) {
		t.Fatal("Grok version subcommand lost")
	}
	local, _ := clitracking.Lookup("local")
	if local.Binary != "" || len(local.HelpArgs) != 0 || len(local.VersionArgs) != 0 || local.LatestSource.Kind != clitracking.SourceNone || local.LatestSource.Reason != "no_standalone_cli" {
		t.Fatal("local invented a standalone CLI")
	}
	agy, _ := clitracking.LookupForPlatform("antigravity", "unsupported", "unknown")
	if agy.LatestSource.URL != "" || agy.LatestSource.Reason != "unsupported_platform" {
		t.Fatal("unverified Antigravity platform URL invented")
	}
	if _, ok := clitracking.Lookup("not-a-cli"); ok {
		t.Fatal("unknown target accepted")
	}
}

func TestRegistryValuesCannotMutateLaterLookups(t *testing.T) {
	first := clitracking.Registry()
	first[0].VersionArgs[0] = "paid-turn"
	first[0].HelpArgs[0] = "write-config"
	first[6].Identity.HelpContainsAll[0] = "migration"
	first[0].LatestSource.URL = "https://invalid.example/"
	second := clitracking.Registry()
	if second[0].VersionArgs[0] != "--version" || second[0].HelpArgs[0] != "--help" || second[6].Identity.HelpContainsAll[0] != "configure" || second[0].LatestSource.URL == first[0].LatestSource.URL {
		t.Fatal("mutable shared registry storage")
	}
	goose, _ := clitracking.Lookup("goose")
	goose.Identity.HelpContainsAll[0] = "changed"
	again, _ := clitracking.Lookup("goose")
	if again.Identity.HelpContainsAll[0] != "configure" {
		t.Fatal("lookup leaked mutable storage")
	}
}
