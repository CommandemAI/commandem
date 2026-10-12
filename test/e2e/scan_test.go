package e2e

// Covers the `commandem scan` review-screen contract: --json discovery
// (git repos + conservatively-detected non-git "workspace" folders, already-
// registered rows marked rather than hidden, a node_modules-nested repo
// never surfaced), and --only applying exactly a caller's selection through
// the real registration path. This is the data source behind the menubar's
// "Import projects from a folder" sheet.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanJSON_DiscoversAndClassifiesCandidates(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRoot")

	// Two new git repos.
	alpha := filepath.Join(root, "repo-alpha")
	mustMkGitRepo(t, alpha)
	beta := filepath.Join(root, "repo-beta")
	mustMkGitRepo(t, beta)

	// A git repo that is ALREADY registered.
	gamma := filepath.Join(root, "repo-gamma")
	mustMkGitRepo(t, gamma)
	writeF(t, filepath.Join(gamma, "commandem.toml"), "name = \"repo-gamma\"\n")
	if _, stderr, code := c.run("add", gamma); code != 0 {
		t.Fatalf("add repo-gamma exited %d: %s", code, stderr)
	}

	// A non-git folder with a go.mod -- a "workspace" candidate.
	wsDir := filepath.Join(root, "go-workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(wsDir, "go.mod"), "module example\n")

	// A git repo nested inside node_modules -- must NEVER surface, at any
	// depth, as a candidate of the user's own.
	nested := filepath.Join(root, "node_modules", "some-dep")
	mustMkGitRepo(t, nested)

	out, stderr, code := c.run("scan", "--json", "--path", root, "--depth", "4")
	if code != 0 {
		t.Fatalf("scan --json exited %d: %s", code, stderr)
	}

	var resp struct {
		SchemaVersion int    `json:"schema_version"`
		Root          string `json:"root"`
		Candidates    []struct {
			Path              string `json:"path"`
			Name              string `json:"name"`
			Kind              string `json:"kind"`
			AlreadyRegistered bool   `json:"already_registered"`
			Detected          struct {
				CheckCommand string `json:"check_command"`
				Language     string `json:"language"`
			} `json:"detected"`
			DefaultSelected bool   `json:"default_selected"`
			Reason          string `json:"reason"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode scan --json: %v\n%s", err, out)
	}
	if resp.SchemaVersion != 1 {
		t.Errorf("schema_version = %d, want 1", resp.SchemaVersion)
	}
	if resp.Root != root {
		t.Errorf("root = %q, want %q", resp.Root, root)
	}

	byPath := map[string]int{}
	for i, cand := range resp.Candidates {
		if strings.Contains(cand.Path, "node_modules") {
			t.Fatalf("a node_modules-nested repo must never be a candidate: %+v", cand)
		}
		byPath[cand.Path] = i
	}
	if len(resp.Candidates) != 4 {
		t.Fatalf("got %d candidates, want 4 (alpha, beta, gamma, go-workspace): %+v", len(resp.Candidates), resp.Candidates)
	}

	a := resp.Candidates[byPath[alpha]]
	if a.Kind != "git" || a.AlreadyRegistered || !a.DefaultSelected {
		t.Errorf("alpha: kind=%s already_registered=%v default_selected=%v, want git/false/true", a.Kind, a.AlreadyRegistered, a.DefaultSelected)
	}

	g := resp.Candidates[byPath[gamma]]
	if g.Kind != "git" || !g.AlreadyRegistered || g.DefaultSelected {
		t.Errorf("gamma: kind=%s already_registered=%v default_selected=%v, want git/true/false", g.Kind, g.AlreadyRegistered, g.DefaultSelected)
	}

	w := resp.Candidates[byPath[wsDir]]
	if w.Kind != "workspace" || w.AlreadyRegistered || w.DefaultSelected {
		t.Errorf("go-workspace: kind=%s already_registered=%v default_selected=%v, want workspace/false/false", w.Kind, w.AlreadyRegistered, w.DefaultSelected)
	}
	if w.Detected.Language != "go" {
		t.Errorf("go-workspace: detected.language = %q, want go", w.Detected.Language)
	}
	if w.Reason == "" {
		t.Error("go-workspace: reason must be non-empty")
	}

	// --json never writes: nothing beyond repo-gamma should be registered yet.
	projOut, _, pcode := c.run("projects", "--json")
	if pcode != 0 {
		t.Fatalf("projects --json exited %d", pcode)
	}
	if strings.Contains(projOut, "repo-alpha") || strings.Contains(projOut, "repo-beta") {
		t.Fatalf("scan --json must not register anything, but the registry already shows a new project:\n%s", projOut)
	}
}

func TestScanOnly_RegistersExactlyTheSelection(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRoot2")

	alpha := filepath.Join(root, "repo-alpha")
	mustMkGitRepo(t, alpha)
	beta := filepath.Join(root, "repo-beta")
	mustMkGitRepo(t, beta)
	gammaUnselected := filepath.Join(root, "repo-gamma")
	mustMkGitRepo(t, gammaUnselected)

	out, stderr, code := c.run("scan", "--only", alpha, "--only", beta, "--json")
	if code != 0 {
		t.Fatalf("scan --only exited %d: %s", code, stderr)
	}

	var resp struct {
		SchemaVersion    int      `json:"schema_version"`
		Registered       []string `json:"registered"`
		WithCheckCommand int      `json:"with_check_command"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode scan --only --json: %v\n%s", err, out)
	}
	if len(resp.Registered) != 2 {
		t.Fatalf("registered = %v, want exactly 2", resp.Registered)
	}

	projOut, _, pcode := c.run("projects", "--json")
	if pcode != 0 {
		t.Fatalf("projects --json exited %d", pcode)
	}
	if !strings.Contains(projOut, "repo-alpha") || !strings.Contains(projOut, "repo-beta") {
		t.Fatalf("expected repo-alpha and repo-beta registered:\n%s", projOut)
	}
	if strings.Contains(projOut, "repo-gamma") {
		t.Fatalf("repo-gamma was not selected and must not be registered:\n%s", projOut)
	}
}

func TestScanSelectFile_ReadsPathsFromStdin(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRoot3")
	alpha := filepath.Join(root, "repo-alpha")
	mustMkGitRepo(t, alpha)

	stdin := alpha + "\n"
	out, stderr, code := c.runStdin(stdin, "scan", "--select-file", "--json")
	if code != 0 {
		t.Fatalf("scan --select-file exited %d: %s", code, stderr)
	}
	var resp struct {
		Registered []string `json:"registered"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if len(resp.Registered) != 1 || resp.Registered[0] != alpha {
		t.Fatalf("registered = %v, want [%s]", resp.Registered, alpha)
	}
}

// mustMkGitRepo creates a minimal directory that LOOKS like a git repo to
// commandem's strict detector (a .git subdirectory) without shelling out to
// `git` -- discovery only cares about the marker, not a real repo.
func mustMkGitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
}
