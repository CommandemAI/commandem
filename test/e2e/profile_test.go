package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type profileView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	TagLine string `json:"tag_line"`
	Ring    string `json:"ring"`
	Picture struct {
		Kind string `json:"kind"`
		Seed string `json:"seed"`
		Path string `json:"path"`
	} `json:"picture"`
	Tags struct {
		Agent    string `json:"agent"`
		Role     string `json:"role"`
		Squadron string `json:"squadron"`
	} `json:"tags"`
}

func profileList(t *testing.T, c *cli, args ...string) []profileView {
	t.Helper()
	out, stderr, code := c.run(append([]string{"profile", "ls", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("profile ls: %d %s", code, stderr)
	}
	var r struct {
		Profiles []profileView `json:"profiles"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Profiles == nil {
		t.Fatalf("profile ls --json must carry the key profiles: %v\n%s", err, out)
	}
	return r.Profiles
}

func TestProfileVerb(t *testing.T) {
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	_ = dir
	id := squadronNew(t, c, "alpha")
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "claude-4", "--role", "builder", "--agent", "claude", "--model", "sonnet", "--in-process"); code != 0 {
		t.Fatalf("join: %s", e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "codex-1", "--role", "reviewer", "--agent", "codex", "--in-process"); code != 0 {
		t.Fatalf("join: %s", e)
	}

	// First sight names every member and the name is stable on the next call.
	first := profileList(t, c)
	if len(first) < 2 {
		t.Fatalf("want at least 2 agents, got %+v", first)
	}
	var claude profileView
	for _, p := range first {
		if p.Name == "" || p.Name == p.ID {
			t.Fatalf("agent %s was not auto-named: %+v", p.ID, p)
		}
		if p.ID == "claude-4" {
			claude = p
		}
	}
	if claude.Tags.Agent != "claude" || claude.Tags.Role != "builder" || !strings.HasPrefix(claude.TagLine, "claude · builder · sonnet") {
		t.Fatalf("tags: %+v", claude)
	}
	again := profileList(t, c)
	if len(again) != len(first) {
		t.Fatalf("agent count changed: %+v vs %+v", first, again)
	}
	for i := range first {
		if again[i].ID != first[i].ID || again[i].Name != first[i].Name {
			t.Fatalf("names changed between calls: %+v vs %+v", first, again)
		}
	}

	// Search by tag.
	if got := profileList(t, c, "role:reviewer"); len(got) != 1 || got[0].ID != "codex-1" {
		t.Fatalf("role:reviewer: %+v", got)
	}

	// Rename by id, then show by the new name.
	if _, e, code := c.run("profile", "rename", "claude-4", "Skipper"); code != 0 {
		t.Fatalf("rename: %s", e)
	}
	out, e, code := c.run("profile", "show", "skipper", "--json")
	if code != 0 {
		t.Fatalf("show: %s", e)
	}
	var shown struct {
		Profile profileView `json:"profile"`
	}
	if err := json.Unmarshal([]byte(out), &shown); err != nil || shown.Profile.ID != "claude-4" || shown.Profile.Name != "Skipper" {
		t.Fatalf("show by new name: %v %s", err, out)
	}
	if _, e, code := c.run("profile", "rename", "codex-1", "SKIPPER"); code == 0 || !strings.HasPrefix(e, "commandem: ") {
		t.Fatalf("duplicate rename must fail on stderr, got code %d %q", code, e)
	}

	// Picture.
	img := filepath.Join(t.TempDir(), "face.png")
	if err := os.WriteFile(img, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, e, code := c.run("profile", "set-picture", "claude-4", img); code != 0 {
		t.Fatalf("set-picture: %s", e)
	}
	if got := profileList(t, c, "claude-4"); got[0].Picture.Kind != "image" || got[0].Picture.Path != img {
		t.Fatalf("picture not stored: %+v", got[0])
	}
	if _, _, code := c.run("profile", "set-picture", "claude-4", "face.png"); code == 0 {
		t.Fatal("a relative image path was accepted")
	}

	// Name list: set from a file, auto-name a new agent from it, then reset.
	list := filepath.Join(t.TempDir(), "names.txt")
	if err := os.WriteFile(list, []byte("# mine\nOnlyName\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, e, code := c.run("profile", "names", "--set-file", list); code != 0 {
		t.Fatalf("names --set-file: %s", e)
	}
	if _, e, code := c.run("squadron", "join", "--squadron", id, "--as", "gemini-9", "--in-process"); code != 0 {
		t.Fatalf("join: %s", e)
	}
	for _, p := range profileList(t, c, "gemini-9") {
		if p.Name != "OnlyName" {
			t.Fatalf("new agent ignored the owner's name list: %+v", p)
		}
	}
	out, _, code = c.run("profile", "names", "--reset", "--json")
	var names struct {
		NameList struct {
			Custom bool `json:"custom"`
		} `json:"name_list"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &names) != nil || names.NameList.Custom {
		t.Fatalf("names --reset: %d %s", code, out)
	}
}
