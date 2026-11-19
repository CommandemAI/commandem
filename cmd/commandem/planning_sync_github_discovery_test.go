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

func TestGitHubPlanningDiscoverySelectsStoredAccountWithoutAmbientCredentials(t *testing.T) {
	home := t.TempDir()
	supportDir := filepath.Join(home, "support")
	t.Setenv("COMMANDEM_HOME", supportDir)
	projectDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, registry.ManifestName), []byte("name = \"Account Discovery Fixture\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Account Discovery Fixture", WorkingDir: projectDir}); err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(home, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(home, "queries")
	fake := `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_GH_QUERIES"
if [ "$1" = auth ]; then
  test "$*" = 'auth token --hostname github.com --user fixture-bot' || exit 11
  test -z "$GH_TOKEN" && test -z "$GITHUB_TOKEN" || exit 12
  printf 'fixture-credential\n'
  exit 0
fi
test "$1" = api && test "$2" = --hostname && test "$3" = github.com || exit 13
test "$GH_TOKEN" = fixture-credential && test "$GH_HOST" = github.com || exit 14
shift 3
case "$1" in
  --method) test "$2" = GET && test "$3" = user || exit 15; printf '%s\n' "$FIXTURE_GH_IDENTITY" ;;
  user) printf '%s\n' "$FIXTURE_GH_IDENTITY" ;;
  graphql) printf '%s\n' '{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}' ;;
  'repos/owner/private/milestones?state=all&per_page=100') printf '%s\n' '[{"number":9,"node_id":"MI_9","title":"Release","state":"open"}]' ;;
  *) exit 16 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	t.Setenv("GH_TOKEN", "ambient-fixture")
	t.Setenv("GITHUB_TOKEN", "ambient-fixture")
	t.Setenv("FIXTURE_GH_QUERIES", logPath)
	t.Setenv("FIXTURE_GH_IDENTITY", "fixture-bot")
	args := []string{"sync", "planning", "--discover-github", "Account Discovery Fixture", "--github-repository", "owner/private", "--connection-account", "work-account", "--connection-profile", "work", "--github-login", "fixture-bot", "--json"}
	code, out := execVerb(t, args...)
	if code != 0 {
		t.Fatalf("exit=%d output=%s", code, out)
	}
	var response githubDiscoveryResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	d := response.Discovery
	if d.AuthenticationSource != "gh_cli_stored_account" || d.AuthenticatedLogin != "fixture-bot" || d.Account != "work-account" || d.Profile != "work" || len(d.Milestones) != 1 || d.Partial {
		t.Fatalf("incorrect account-bound discovery: %+v", d)
	}
	if d.Issues.Update != githubadapter.Unknown || d.MilestoneOperations.Update != githubadapter.Unknown || d.ProjectV2Operations.Update != githubadapter.Unknown {
		t.Fatal("read-only account selection promoted write capabilities")
	}
	if strings.Contains(out, "fixture-credential") {
		t.Fatal("credential escaped into discovery output")
	}
	if _, err := os.Stat(filepath.Join(supportDir, "collaboration-operations.json")); !os.IsNotExist(err) {
		t.Fatal("read discovery created durable sync operations")
	}
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_GH_IDENTITY", "other-login")
	code, out = execVerb(t, args...)
	if code != 1 || !strings.Contains(out, "reviewed account") || strings.Contains(out, "fixture-credential") || strings.Contains(out, "other-login") {
		t.Fatalf("wrong-account failure exit=%d output=%s", code, out)
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	newCalls := strings.TrimPrefix(string(after), string(before))
	if strings.Contains(newCalls, "graphql") || strings.Contains(newCalls, "repos/") {
		t.Fatal("wrong-account credential reached repository discovery")
	}
}

func TestGitHubPlanningLoginFlagNeverFallsBackOutsideDiscovery(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "planning", "--github-login", "fixture-bot"},
		{"sync", "planning", "--migrate-github", "Unknown", "--github-login", "fixture-bot"},
		{"sync", "planning", "--discover-github", "Unknown", "--github-login", ""},
		{"sync", "collaboration", "--github-login", "fixture-bot"},
		{"sync", "notion", "--github-login", "fixture-bot"},
		{"sync", "linear", "--github-login", "fixture-bot"},
	} {
		code, out := execVerb(t, args...)
		if code != 2 || !strings.Contains(out, "--github-login") {
			t.Fatalf("flag was ignored: args=%v exit=%d output=%s", args, code, out)
		}
	}
}
