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

// TestScanOnlyJSON_ExitCodeReflectsPerItemFailures is a reviewer-flagged
// bug hunt: `scan --only ... --json` can register SOME paths and fail
// others (a per-item registerDiscoveredProject error -- here, a read-only
// directory a manifest write cannot land in), and the JSON body correctly
// lists the failure, but the process EXIT CODE must also reflect it. A
// caller that checks only the exit code (the common case) must never read
// "0" as "every selection was registered."
func TestScanOnlyJSON_ExitCodeReflectsPerItemFailures(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRootFail")

	ok := filepath.Join(root, "repo-ok")
	mustMkGitRepo(t, ok)

	// A real candidate directory, but read-only: registerDiscoveredProject's
	// manifest write (os.WriteFile into this directory) fails deterministically,
	// independent of the slug-collision class covered below.
	unwritable := filepath.Join(root, "repo-readonly")
	mustMkGitRepo(t, unwritable)
	if err := os.Chmod(unwritable, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unwritable, 0o755) })

	out, stderr, code := c.run("scan", "--only", ok, "--only", unwritable, "--json")

	var resp struct {
		Registered []string `json:"registered"`
		Failed     []string `json:"failed"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode scan --only --json: %v\nstdout=%s\nstderr=%s", err, out, stderr)
	}
	if len(resp.Failed) == 0 {
		t.Fatalf("expected the read-only directory's registration to fail, got no failures: %+v (stderr=%s)", resp, stderr)
	}
	if code == 0 {
		t.Fatalf("exit code 0 but the JSON body reports a failed registration (%+v) -- "+
			"a caller trusting only the exit code would wrongly conclude full success", resp)
	}
}

// TestScanOnly_DistinctFoldersSameBasenameDoNotCollide is a reviewer-flagged
// bug hunt: two different folders that happen to share a basename (e.g.
// teamA/widget and teamB/widget) resolve to the SAME registry slug
// ("widget.toml"). Registering both must never let the second SILENTLY
// overwrite the first's registry entry -- that is data loss with no error
// surfaced anywhere. The correct behavior (matching this codebase's existing
// import.go collision convention: refuse, don't auto-rename) is that the
// second one is REFUSED with a visible, named error -- not that both somehow
// end up registered. This test pins "never silent data loss", not
// "auto-disambiguate".
func TestScanOnly_DistinctFoldersSameBasenameDoNotCollide(t *testing.T) {
	c := newCLI(t)
	root := filepath.Join(c.home, "ScanRootCollide")

	a := filepath.Join(root, "teamA", "widget")
	b := filepath.Join(root, "teamB", "widget")
	mustMkGitRepo(t, a)
	mustMkGitRepo(t, b)

	out, stderr, code := c.run("scan", "--only", a, "--only", b, "--json")

	var resp struct {
		Registered []string `json:"registered"`
		Failed     []string `json:"failed"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode scan --only --json: %v\n%s", err, out)
	}
	if len(resp.Registered) != 1 || len(resp.Failed) != 1 {
		t.Fatalf("expected exactly one registered + one refused-as-collision, got registered=%v failed=%v (stderr=%s)",
			resp.Registered, resp.Failed, stderr)
	}
	if code == 0 {
		t.Fatalf("exit code 0 despite a refused collision in the JSON body: %+v", resp)
	}
	if !strings.Contains(stderr, "collision") {
		t.Fatalf("expected a named collision error on stderr, got: %s", stderr)
	}

	// The critical invariant: the registry entry for whichever ONE of the
	// two succeeded must point at ITS OWN working_dir, never the other's --
	// i.e. no cross-contamination from a partial/overwritten write.
	projOut, _, pcode := c.run("projects", "--json")
	if pcode != 0 {
		t.Fatalf("projects --json exited %d", pcode)
	}
	var proj struct {
		Projects []struct {
			Name       string `json:"Name"`
			WorkingDir string `json:"WorkingDir"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(projOut), &proj); err != nil {
		t.Fatalf("decode projects --json: %v\n%s", err, projOut)
	}
	var widgetEntries []string
	for _, p := range proj.Projects {
		if p.Name == "widget" {
			widgetEntries = append(widgetEntries, p.WorkingDir)
		}
	}
	if len(widgetEntries) != 1 {
		t.Fatalf("expected exactly one registered \"widget\" project, got %v", widgetEntries)
	}
	if widgetEntries[0] != resp.Registered[0] {
		t.Fatalf("registered working_dir %q does not match the registry's %q -- possible cross-contamination",
			resp.Registered[0], widgetEntries[0])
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
