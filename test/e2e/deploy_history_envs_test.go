package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// `deploy --history --json` names a project's declared [[environment]]s so a
// client (the menubar Control pane) can say "deploy from the CLI with --env"
// for a project with environments but no top-level deploy_command, instead of
// silently hiding Deploy. Additive field; the rest of the shape is unchanged.
func TestDeployHistoryJSONNamesEnvironments(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("envonly")
	manifest := "name = \"envonly\"\n\n[[environment]]\nname = \"prod\"\ndeploy_command = \"echo ship\"\n"
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := c.run("add", dir); code != 0 {
		t.Fatalf("add: %d %s", code, errOut)
	}
	out, errOut, code := c.run("deploy", "envonly", "--history", "--env", "prod", "--json")
	if code != 0 {
		t.Fatalf("history: %d %s", code, errOut)
	}
	var got struct {
		Project      string   `json:"project"`
		Environments []string `json:"environments"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not json: %v\n%s", err, out)
	}
	if got.Project != "envonly" || len(got.Environments) != 1 || got.Environments[0] != "prod" {
		t.Fatalf("environments not named: %+v", got)
	}
}
