package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandsWriteRefusedForAgents(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("app")
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, flags := range [][]string{nil, {"--to-project", "--apply"}} {
			args := append([]string{"terminal", "commands", "app", "--add", "status"}, flags...)
			out, stderr, code := c.runEnv([]string{env}, append(args, "--", "git status")...)
			if code != 1 || out != "" || !strings.Contains(stderr, "owner action") {
				t.Fatalf("write guard: %d %q %q", code, out, stderr)
			}
		}
	}
}

func TestRepoScriptsArePasteOnly(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("app")
	path := filepath.Join(repo, "commandem.toml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"terminal", "commands", "app", "--add", "status", "--to-project"}
	preview, stderr, code := c.runDetached(nil, append(append([]string{}, args...), "--", "git status")...)
	if code != 0 || !strings.Contains(preview, "[[script]]") {
		t.Fatalf("preview: %d %q %q", code, preview, stderr)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("preview wrote the manifest")
	}
	out, stderr, code := c.runDetached(nil, append(append([]string{}, args...), "--apply", "--", "git status")...)
	if code != 0 || out != preview {
		t.Fatalf("apply: %d %q %q", code, out, stderr)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before)+preview {
		t.Fatal("apply changed bytes outside the preview")
	}
	out, stderr, code = c.run("terminal", "commands", "app", "--json")
	var listing struct {
		Commands []struct{ Command, Source string } `json:"terminal_commands"`
	}
	decodeErr := json.Unmarshal([]byte(out), &listing)
	if code != 0 || decodeErr != nil || len(listing.Commands) != 1 || listing.Commands[0].Source != "repo" || listing.Commands[0].Command != "git status" {
		t.Fatalf("repo list: %d %q %q", code, out, stderr)
	}
	token := "ghp_" + "012345678901234567890123456789012345"
	out, stderr, code = c.runDetached(nil, "terminal", "commands", "app", "--add", "secret", "--to-project", "--apply", "--", "echo "+token)
	if code != 1 || out != "" || !strings.Contains(stderr, "contain a secret") || strings.Contains(stderr, token) {
		t.Fatal("secret-like command was not refused without disclosure")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before)+preview {
		t.Fatal("secret refusal changed the manifest")
	}
	out, stderr, code = c.run("terminal", "check", "app", "--source", "repo", "--", "git status")
	if code != 0 || !strings.HasPrefix(out, "paste") {
		t.Fatalf("repo verdict: %d %q %q", code, out, stderr)
	}
}

func TestTerminalCommandsSeparatePrivateAndRepoListings(t *testing.T) {
	c := newCLI(t)
	repo := c.gitRepo("app")
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"app\"\n[[script]]\nname = \"Repo fixture\"\ncommand = \"git status\"\n")
	const personal = "Owner fixture"
	if _, stderr, code := c.runDetached(nil, "terminal", "commands", "app", "--add", personal, "--", "git diff"); code != 0 {
		t.Fatalf("seed owner command: %d %s", code, stderr)
	}
	for _, tc := range []struct {
		env          []string
		wantPersonal bool
	}{
		{nil, true},
		{[]string{"COMMANDEM_AGENT_RUN=1"}, false},
		{[]string{"COMMANDEM_PLUGIN=1"}, false},
	} {
		out, stderr, code := c.runDetached(tc.env, "terminal", "commands", "app", "--json")
		if code != 0 || !strings.Contains(out, "Repo fixture") || strings.Contains(out, personal) != tc.wantPersonal {
			t.Errorf("listing scope for %v: exit=%d, personal present=%t, stderr=%q", tc.env, code, strings.Contains(out, personal), stderr)
		}
	}
}
