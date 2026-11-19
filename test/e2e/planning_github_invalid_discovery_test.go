package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
)

func TestPlanningGitHubCLIRejectsPartialProjectEvidenceWithoutLosingMilestones(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("Invalid Discovery")
	binDir := t.TempDir()
	log := filepath.Join(binDir, "calls")
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$FIXTURE_GH_CALLS"
test "$1" = api || exit 10
case "$2" in
  user) printf 'fixture-bot\n' ;;
  graphql) printf '%s\n' "$FIXTURE_GH_PAYLOAD" ;;
  'repos/owner/private/milestones?state=all&per_page=100') printf '%s\n' '[{"number":1,"node_id":"MI_1","title":"Release","state":"open"}]' ;;
  *) exit 11 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{
		`{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[{"id":"PVT_1","number":1,"title":"Good","public":false,"owner":{"login":"owner"}},{"id":"PVT_bad","number":0,"title":"Bad","public":false,"owner":{"login":"owner"}}],"pageInfo":{"hasNextPage":false}}}}}`,
		`{"errors":[{"message":"must-not-escape"}],"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`,
	} {
		out, stderr, code := c.runEnv([]string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
			"FIXTURE_GH_CALLS=" + log, "FIXTURE_GH_PAYLOAD=" + payload},
			"sync", "planning", "--discover-github", "Invalid Discovery", "--github-repository", "owner/private", "--json")
		var response struct {
			Discovery githubadapter.Discovery `json:"discovery"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &response) != nil {
			t.Fatalf("exit=%d stdout=%s stderr=%s", code, out, stderr)
		}
		d := response.Discovery
		if !d.Partial || d.ProjectV2Operations.Read != githubadapter.Unavailable || len(d.ProjectsV2) != 0 || d.MilestoneOperations.Read != githubadapter.Supported || len(d.CampaignDestinations) != 2 {
			t.Fatalf("invalid evidence escaped CLI: %+v", d)
		}
		for _, option := range d.CampaignDestinations {
			if option.Kind == "project_v2" {
				t.Fatal("CLI offered an invalid Project destination")
			}
		}
		if strings.Contains(out+stderr, "must-not-escape") {
			t.Fatal("provider error entered output")
		}
	}
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "--method") || strings.Contains(string(calls), "mutation") {
		t.Fatal("discovery attempted mutation")
	}
	if err := filepath.WalkDir(c.home, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() == "collaboration-operations.json" {
			t.Fatal("discovery created operations state")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
