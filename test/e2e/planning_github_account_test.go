package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
)

func TestPlanningGitHubDiscoveryAccountSelectionThroughRealBinary(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("Account Discovery")
	binDir := t.TempDir()
	logPath := filepath.Join(binDir, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_GH_CALLS"
if [ "$*" = 'auth token --hostname github.com --user fixture-bot' ]; then
  test -z "$GH_TOKEN" && test -z "$GITHUB_TOKEN" || exit 11
  printf 'fixture-credential\n'
  exit 0
fi
test "$1" = api && test "$2" = --hostname && test "$3" = github.com || exit 12
test "$GH_TOKEN" = fixture-credential || exit 13
shift 3
case "$1" in
  --method) test "$2" = GET && test "$3" = user || exit 14; printf '%s\n' "$FIXTURE_GH_LOGIN" ;;
  user) printf '%s\n' "$FIXTURE_GH_LOGIN" ;;
  graphql) printf '%s\n' '{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}' ;;
  'repos/owner/private/milestones?state=all&per_page=100') printf '[]\n' ;;
  *) exit 15 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	fixtureEnvironment := func(login string) []string {
		return []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"), "GH_TOKEN=ambient-fixture", "GITHUB_TOKEN=ambient-fixture", "FIXTURE_GH_CALLS=" + logPath, "FIXTURE_GH_LOGIN=" + login}
	}
	args := []string{"sync", "planning", "--discover-github", "Account Discovery", "--github-repository", "owner/private", "--connection-account", "work-account", "--connection-profile", "release", "--github-login", "fixture-bot", "--json"}
	out, stderr, code := c.runEnv(fixtureEnvironment("fixture-bot"), args...)
	if code != 0 {
		t.Fatalf("real binary exit=%d stderr=%s", code, stderr)
	}
	var response struct {
		Discovery githubadapter.Discovery `json:"discovery"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	d := response.Discovery
	if d.AuthenticationSource != "gh_cli_stored_account" || d.AuthenticatedLogin != "fixture-bot" || d.Account != "work-account" || d.Profile != "release" || d.Partial || d.EvidenceRevision == "" || len(d.CampaignDestinations) != 1 || d.CampaignDestinations[0].Kind != "local_only" {
		t.Fatalf("wrong binary discovery result: %+v", d)
	}
	if d.Issues.Update != githubadapter.Unknown || d.MilestoneOperations.Update != githubadapter.Unknown || d.ProjectV2Operations.Update != githubadapter.Unknown {
		t.Fatal("binary promoted write capabilities from read evidence")
	}
	if strings.Contains(out+stderr, "fixture-credential") {
		t.Fatal("credential escaped the real binary")
	}
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code = c.runEnv(fixtureEnvironment("other-login"), args...)
	if code != 1 || !strings.Contains(stderr, "reviewed account") || strings.Contains(out+stderr, "fixture-credential") || strings.Contains(out+stderr, "other-login") {
		t.Fatalf("mismatch exit=%d stdout=%s stderr=%s", code, out, stderr)
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	newCalls := strings.TrimPrefix(string(after), string(before))
	if strings.Contains(newCalls, "graphql") || strings.Contains(newCalls, "repos/") {
		t.Fatal("wrong identity reached private repository queries")
	}
}
