package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type briefSectionsJSON struct {
	Sections []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"sections"`
	Hash string `json:"hash"`
}

func seedSectionDirectives(t *testing.T, c *cli, text string) string {
	t.Helper()
	p := supportPath(c.home, "directives.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readSections(t *testing.T, c *cli) briefSectionsJSON {
	t.Helper()
	out, errb, code := c.run("brief", "--sections", "--json")
	if code != 0 {
		t.Fatalf("brief --sections --json exit %d\n%s\n%s", code, out, errb)
	}
	var doc briefSectionsJSON
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return doc
}

func TestBriefSectionsListAndWrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	p := seedSectionDirectives(t, c, "## Alpha rule\n\nKeep alpha.\n\n## Beta rule\n\nKeep beta.\n")
	doc := readSections(t, c)
	if len(doc.Sections) != 2 || doc.Sections[0].ID != "alpha-rule" || doc.Hash == "" {
		t.Fatalf("doc = %+v", doc)
	}

	out, errb, code := c.runStdin("New alpha.\n", "brief", "--section-set", "alpha-rule", "--expect-hash", doc.Hash, "--body-file", "-", "--json")
	if code != 0 {
		t.Fatalf("set exit %d\n%s\n%s", code, out, errb)
	}
	var w struct {
		Written struct {
			Hash   string `json:"hash"`
			Backup string `json:"backup"`
		} `json:"written"`
	}
	if err := json.Unmarshal([]byte(out), &w); err != nil || w.Written.Hash == "" {
		t.Fatalf("write JSON: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "## Alpha rule\n\nNew alpha.\n\n## Beta rule\n\nKeep beta.\n" {
		t.Errorf("file = %q", got)
	}
	if bk, err := os.ReadFile(w.Written.Backup); err != nil || !strings.Contains(string(bk), "Keep alpha.") {
		t.Errorf("backup missing the previous text: %v", err)
	}

	// Add, then delete (delete needs --yes).
	if _, errb, code = c.runStdin("Gamma body", "brief", "--section-add", "Gamma rule", "--expect-hash", w.Written.Hash, "--body-file", "-"); code != 0 {
		t.Fatalf("add exit %d %s", code, errb)
	}
	doc = readSections(t, c)
	if len(doc.Sections) != 3 {
		t.Fatalf("after add: %+v", doc)
	}
	if _, errb, code = c.run("brief", "--section-delete", "gamma-rule", "--expect-hash", doc.Hash); code == 0 || !strings.Contains(errb, "--yes") {
		t.Errorf("delete without --yes: code %d %s", code, errb)
	}
	if _, errb, code = c.run("brief", "--section-delete", "gamma-rule", "--expect-hash", doc.Hash, "--yes"); code != 0 {
		t.Fatalf("delete exit %d %s", code, errb)
	}
	if doc = readSections(t, c); len(doc.Sections) != 2 {
		t.Errorf("after delete: %+v", doc)
	}
}

// A stale hash is refused, the file is untouched, and stdout stays clean.
func TestBriefSectionWriteRefusesStaleHash(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	p := seedSectionDirectives(t, c, "## Alpha rule\n\nKeep alpha.\n")
	doc := readSections(t, c)
	edited := "## Alpha rule\n\nEdited elsewhere.\n"
	if err := os.WriteFile(p, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	out, errb, code := c.runStdin("Mine", "brief", "--section-set", "alpha-rule", "--expect-hash", doc.Hash, "--body-file", "-", "--json")
	if code != 3 {
		t.Errorf("exit = %d, want 3 (conflict)", code)
	}
	if out != "" || !strings.HasPrefix(errb, "commandem: ") || !strings.Contains(errb, "changed since") {
		t.Errorf("stdout %q stderr %q", out, errb)
	}
	if got, _ := os.ReadFile(p); string(got) != edited {
		t.Errorf("a refused write changed the file: %q", got)
	}
}

func TestBriefSectionWriteRefusedWhenUnattended(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		c := newCLI(t)
		p := seedSectionDirectives(t, c, "## Alpha rule\n\nKeep alpha.\n")
		doc := readSections(t, c)
		out, errb, code := c.runEnvStdin("Mine", []string{env}, "brief", "--section-set", "alpha-rule", "--expect-hash", doc.Hash, "--body-file", "-")
		if code == 0 || out != "" || !strings.Contains(errb, "owner-only") {
			t.Errorf("%s: code %d out %q err %q", env, code, out, errb)
		}
		if got, _ := os.ReadFile(p); !strings.Contains(string(got), "Keep alpha.") {
			t.Errorf("%s: file changed", env)
		}
	}
}
