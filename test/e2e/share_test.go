package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const shareE2ETemplate = "name='shared-team'\ndescription='Two reviewers'\n[caps]\nmax_turns=2\nfanout=1\nmax_budget_usd=1\nverify='true'\n[[worker]]\nproject='Fixture'\naccount='my-work-account'\ntask='Read /Users/fixture/Code/private/notes.md then review.'\n"

const shareE2ELoadouts = `{"schema_version":1,"loadouts":[{"id":"lo-9","name":"deep-review","agent":"claude","model":"opus","account":"my-work-account","permission_mode":"plan","ask":{"when":"audits and second opinions","never_ask":["write code"]}}]}`

func shareE2EOK(t *testing.T, c *cli, env []string, args ...string) string {
	t.Helper()
	out, se, code := c.runEnv(env, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstdout: %s\nstderr: %s", args, code, out, se)
	}
	return out
}

func TestShareExportImportRoundTrip(t *testing.T) {
	t.Parallel()
	a, aenv, asupport, _ := swarmTemplateE2EFixture(t)
	swarmTemplateE2EWrite(t, filepath.Join(asupport, "loadouts.json"), shareE2ELoadouts)
	src := filepath.Join(a.home, "t.toml")
	swarmTemplateE2EWrite(t, src, shareE2ETemplate)
	shareE2EOK(t, a, aenv, "swarm", "template", "save", "shared-team", "--file", src)
	swarmTemplateE2EWrite(t, filepath.Join(a.home, "project", ".commandem", "agents", "auditor.toml"), swarmDefE2EAuditor+"\n[delegation]\nwhen = \"audits only\"\nnever_ask = [\"write code\"]\n")

	file := filepath.Join(a.home, "out", "team.toml")
	out := shareE2EOK(t, a, aenv, "share", "export", "--out", file, "--in", "Fixture", "--json")
	var exp struct {
		E struct {
			Counts   map[string]int `json:"counts"`
			Stripped []struct {
				Kind    string   `json:"kind"`
				Name    string   `json:"name"`
				Changes []string `json:"changes"`
			} `json:"stripped"`
		} `json:"share_export"`
	}
	if err := json.Unmarshal([]byte(out), &exp); err != nil {
		t.Fatal(err, out)
	}
	if exp.E.Counts["templates"] != 1 || exp.E.Counts["definitions"] != 1 || exp.E.Counts["loadouts"] != 1 || len(exp.E.Stripped) < 2 {
		t.Fatalf("export summary: %s", out)
	}
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"my-work-account", "/Users/fixture"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("%q survived export:\n%s", leak, body)
		}
	}
	if !strings.Contains(string(body), "schema = \"commandem.share\"") {
		t.Fatalf("header missing:\n%s", body)
	}

	// A second machine: dry run writes nothing, --apply writes.
	b, benv, bsupport, _ := swarmTemplateE2EFixture(t)
	swarmTemplateE2EWrite(t, filepath.Join(bsupport, "loadouts.json"), `{"schema_version":1,"loadouts":[]}`)
	before := swarmTemplateE2ETree(t, b.home)
	text := shareE2EOK(t, b, benv, "share", "import", file, "--into", "Fixture")
	if !strings.Contains(text, "dry run") || !strings.Contains(text, "would import") {
		t.Fatalf("dry run output: %s", text)
	}
	if after := swarmTemplateE2ETree(t, b.home); !reflect.DeepEqual(before, after) {
		t.Fatal("dry run changed the tree")
	}
	shareE2EOK(t, b, benv, "share", "import", file, "--into", "Fixture", "--apply")
	ls := shareE2EOK(t, b, benv, "swarm", "template", "ls", "--json")
	if !strings.Contains(ls, "shared-team") {
		t.Fatalf("template not imported: %s", ls)
	}
	if _, err := os.Stat(filepath.Join(b.home, "project", ".commandem", "agents", "auditor.toml")); err != nil {
		t.Fatalf("definition not written: %v", err)
	}
	inbox, err := os.ReadFile(filepath.Join(bsupport, "loadouts_inbox.json"))
	if err != nil || !strings.Contains(string(inbox), "deep-review") || strings.Contains(string(inbox), "my-work-account") {
		t.Fatalf("inbox: %v %s", err, inbox)
	}
	if loadouts, _ := os.ReadFile(filepath.Join(bsupport, "loadouts.json")); strings.Contains(string(loadouts), "deep-review") {
		t.Fatal("Go wrote the app's loadouts file")
	}

	// Collisions: definition and waiting Loadout are refused, nothing written.
	_, se, code := b.runEnv(benv, "share", "import", file, "--into", "Fixture", "--apply")
	if code == 0 || !strings.Contains(se, "already exists") {
		t.Fatalf("collision not refused: %d %s", code, se)
	}
	shareE2EOK(t, b, benv, "share", "import", file, "--into", "Fixture", "--apply", "--rename", "auditor=auditor-copy", "--rename", "deep-review=deep-review-2")
	if _, err := os.Stat(filepath.Join(b.home, "project", ".commandem", "agents", "auditor-copy.toml")); err != nil {
		t.Fatalf("renamed definition missing: %v", err)
	}
}

func TestShareExportRefusesPlantedToken(t *testing.T) {
	t.Parallel()
	a, aenv, _, _ := swarmTemplateE2EFixture(t)
	token := "ghp_" + strings.Repeat("a1B2", 9)
	src := filepath.Join(a.home, "t.toml")
	swarmTemplateE2EWrite(t, src, strings.Replace(shareE2ETemplate, "then review.", "then push with "+token+".", 1))
	shareE2EOK(t, a, aenv, "swarm", "template", "save", "shared-team", "--file", src)
	file := filepath.Join(a.home, "x.json")
	out, se, code := a.runEnv(aenv, "share", "export", "--out", file)
	if code == 0 || out != "" || !strings.Contains(se, "secret scan") || strings.Contains(se, token) {
		t.Fatalf("want a refusal that does not echo the token: %d %q %q", code, out, se)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("a refused export wrote a file")
	}
}

func TestShareImportRefusesInvalidItemByName(t *testing.T) {
	t.Parallel()
	a, aenv, _, _ := swarmTemplateE2EFixture(t)
	file := filepath.Join(a.home, "bad.json")
	// body is not a valid template (max_turns is a string); sha is right for it.
	bad := "name = \"broken-one\"\n[caps]\nmax_turns = \"lots\"\n"
	doc := map[string]any{"schema": "commandem.share", "version": 1, "templates": []any{map[string]any{"name": "broken-one", "body": bad, "sha256": shareE2ESum(bad)}}}
	raw, _ := json.Marshal(doc)
	swarmTemplateE2EWrite(t, file, string(raw))
	before := swarmTemplateE2ETree(t, a.home)
	_, se, code := a.runEnv(aenv, "share", "import", file, "--apply")
	if code == 0 || !strings.Contains(se, `template "broken-one"`) || !strings.Contains(se, "nothing was written") {
		t.Fatalf("want a refusal naming the item: %d %s", code, se)
	}
	if after := swarmTemplateE2ETree(t, a.home); !reflect.DeepEqual(before, after) {
		t.Fatal("refused import changed the tree")
	}
	// A newer file version is refused too.
	swarmTemplateE2EWrite(t, file, `{"schema":"commandem.share","version":2}`)
	if _, se, code := a.runEnv(aenv, "share", "import", file); code == 0 || !strings.Contains(se, "version 2") {
		t.Fatalf("newer version not refused: %d %s", code, se)
	}
}

func TestShareImportApplyRefusedWhenUnattended(t *testing.T) {
	t.Parallel()
	a, aenv, _, _ := swarmTemplateE2EFixture(t)
	file := filepath.Join(a.home, "any.json")
	swarmTemplateE2EWrite(t, file, `{"schema":"commandem.share","version":1}`)
	_, se, code := a.runEnv(append(aenv, "COMMANDEM_AGENT_RUN=1"), "share", "import", file, "--apply")
	if code == 0 || !strings.Contains(se, "unattended") {
		t.Fatalf("got %d %s", code, se)
	}
}

func shareE2ESum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
