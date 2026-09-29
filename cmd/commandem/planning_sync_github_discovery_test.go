package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/registry"
)

type discoveryRunner struct{}

func (discoveryRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if len(args) > 1 && args[1] == "user" {
		return []byte("authenticated-user\n"), nil
	}
	if len(args) > 1 && args[1] == "graphql" {
		return []byte(`{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`), nil
	}
	return []byte(`[{"number":9,"node_id":"MI_9","title":"Release","state":"open"}]`), nil
}

func TestGitHubPlanningDiscoveryCLIUsesReadOnlyGHQueries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	projectDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, registry.ManifestName), []byte("name = \"Discovery Fixture\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Discovery Fixture", WorkingDir: projectDir}); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
case "$2" in
  user) printf '%s\n' 'authenticated-user' ;;
  graphql) printf '%s\n' '{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}' ;;
  *) printf '%s\n' '[{"number":9,"node_id":"MI_9","title":"Release","state":"open"}]' ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	code, out := execVerb(t, "sync", "planning", "--discover-github", "Discovery Fixture", "--github-repository", "owner/private", "--connection-account", "acct", "--connection-profile", "work", "--json")
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response githubDiscoveryResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Action != "discover" || response.Discovery.AuthenticatedLogin != "authenticated-user" || len(response.Discovery.Milestones) != 1 || response.Discovery.Partial {
		t.Fatalf("response=%#v err=%v output=%s", response, err, out)
	}
}

func TestGitHubPlanningDiscoveryResponseIsProviderTruthful(t *testing.T) {
	response, err := runGitHubPlanningDiscovery(context.Background(), discoveryRunner{}, "Commandem", "owner/private", "acct", "work")
	if err != nil {
		t.Fatal(err)
	}
	if response.Project != "Commandem" || response.Discovery.MilestoneOperations.Read != githubadapter.Supported || response.Discovery.ProjectV2Operations.Read != githubadapter.Supported || len(response.Discovery.ProjectsV2) != 0 || len(response.Discovery.CampaignDestinations) != 2 {
		t.Fatalf("response=%#v", response)
	}
	raw, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "token") || strings.Contains(string(raw), "credential") {
		t.Fatalf("discovery response leaked credential vocabulary: %s", raw)
	}
}

func TestGitHubPlanningDiscoveryRejectsCredentialValuesAtTheReadBoundary(t *testing.T) {
	code, out := execVerb(t, "sync", "planning", "--discover-github", "Commandem", "--github-repository", "owner/private", "--credential-ref", "GITHUB_TOKEN")
	if code != 2 || !strings.Contains(out, "without receiving a credential") {
		t.Fatalf("code=%d output=%s", code, out)
	}
}
