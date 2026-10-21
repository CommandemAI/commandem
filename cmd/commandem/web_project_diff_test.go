package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
)

// --- HTTP-level tests: GET /api/project/diff ----------------------------

func TestHandleProjectDiffCleanTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := initTestRepo(t)
	if _, err := registry.Register(registry.ProjectConfig{Name: "clean-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=clean-proj", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var resp contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Dirty {
		t.Errorf("clean repo should not be dirty: %+v", resp)
	}
	if len(resp.Files) != 0 {
		t.Errorf("clean repo should have no files: %+v", resp.Files)
	}
	if resp.Error != "" {
		t.Errorf("clean repo should have no error: %q", resp.Error)
	}
	if resp.Project != "clean-proj" || resp.WorkingDir != dir {
		t.Errorf("project/working_dir = %q/%q", resp.Project, resp.WorkingDir)
	}
}

func TestHandleProjectDiffUnstagedAndStaged(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := initTestRepo(t) // seeds a.txt, committed
	// Unstaged change to the tracked file.
	writeFile(t, filepath.Join(dir, "a.txt"), "hello\nunstaged change\n")
	// A new, staged file.
	writeFile(t, filepath.Join(dir, "b.txt"), "brand new\n")
	gitRun(t, dir, "add", "b.txt")

	if _, err := registry.Register(registry.ProjectConfig{Name: "dirty-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=dirty-proj", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Dirty {
		t.Fatalf("expected dirty: %+v", resp)
	}
	if len(resp.Files) != 2 {
		t.Fatalf("expected 2 file entries, got %d: %+v", len(resp.Files), resp.Files)
	}
	var unstaged, staged *contract.ProjectDiffFile
	for i := range resp.Files {
		f := &resp.Files[i]
		if f.Path == "a.txt" && !f.Staged {
			unstaged = f
		}
		if f.Path == "b.txt" && f.Staged {
			staged = f
		}
	}
	if unstaged == nil {
		t.Fatalf("missing unstaged a.txt entry: %+v", resp.Files)
	}
	if unstaged.Status != "modified" || !strings.Contains(unstaged.Patch, "+unstaged change") {
		t.Errorf("unstaged entry wrong: %+v", unstaged)
	}
	if unstaged.Additions != 1 {
		t.Errorf("unstaged additions = %d, want 1", unstaged.Additions)
	}
	if staged == nil {
		t.Fatalf("missing staged b.txt entry: %+v", resp.Files)
	}
	if staged.Status != "added" || !strings.Contains(staged.Patch, "+brand new") {
		t.Errorf("staged entry wrong: %+v", staged)
	}
}

func TestHandleProjectDiffDeletedAndRenamed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := initTestRepo(t)
	// Delete the seeded tracked file (unstaged delete).
	if err := os.Remove(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
	// Add + commit a second file, then rename it (staged, via git mv).
	writeFile(t, filepath.Join(dir, "c.txt"), strings.Repeat("line\n", 20))
	gitRun(t, dir, "add", "c.txt")
	gitRun(t, dir, "commit", "-q", "-m", "add c")
	gitRun(t, dir, "mv", "c.txt", "renamed.txt")

	if _, err := registry.Register(registry.ProjectConfig{Name: "rename-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=rename-proj", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var resp contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var deleted, renamed *contract.ProjectDiffFile
	for i := range resp.Files {
		f := &resp.Files[i]
		if f.Status == "deleted" {
			deleted = f
		}
		if f.Status == "renamed" {
			renamed = f
		}
	}
	if deleted == nil || deleted.Path != "a.txt" {
		t.Errorf("deleted entry wrong: %+v (files=%+v)", deleted, resp.Files)
	}
	if renamed == nil || renamed.Path != "renamed.txt" || renamed.OldPath != "c.txt" {
		t.Errorf("renamed entry wrong: %+v (files=%+v)", renamed, resp.Files)
	}
}

func TestHandleProjectDiffNonGitRepo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "no-git-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=no-git-proj", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (non-git is informational, not an error): %s", w.Code, w.Body.String())
	}
	var resp contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error == "" {
		t.Errorf("expected a disclosed non-git error, got %+v", resp)
	}
	if resp.Dirty || len(resp.Files) != 0 {
		t.Errorf("non-git must never masquerade as a dirty repo: %+v", resp)
	}
}

func TestHandleProjectDiffUnknownProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=does-not-exist", "test-web-token", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", w.Code, w.Body.String())
	}
}

func TestHandleProjectDiffMissingName(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff", "test-web-token", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", w.Code, w.Body.String())
	}
}

// TestHandleProjectDiffRedactsSecrets is the acceptance case the task names
// explicitly: a fixture diff containing a fake credential must come back
// masked, never raw, over the real HTTP handler (not just the internal
// secrets.Redact unit itself).
func TestHandleProjectDiffRedactsSecrets(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	dir := initTestRepo(t)
	const fakeKey = "AKIAABCDEFGHIJKL1234" // shape-matches internal/secrets' aws-access-key rule
	writeFile(t, filepath.Join(dir, "a.txt"), "hello\nconst key = \""+fakeKey+"\"\n")

	if _, err := registry.Register(registry.ProjectConfig{Name: "secret-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/project/diff?name=secret-proj", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), fakeKey) {
		t.Fatalf("raw secret reached the wire: %s", w.Body.String())
	}
	var resp contract.ProjectDiffResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Files) != 1 {
		t.Fatalf("expected 1 file, got %+v", resp.Files)
	}
	if !strings.Contains(resp.Files[0].Patch, "[redacted") {
		t.Errorf("patch missing redaction marker: %q", resp.Files[0].Patch)
	}
}

// TestHandleProjectDiffPathConfinement proves there is no path parameter a
// caller can use to point this endpoint outside the resolved project's own
// registered working_dir: the project name resolves ONLY through the
// registry, and a name that doesn't exactly match a registered project
// (including one built to look like a traversal attempt) is refused with
// 404 rather than falling back to any directory.
func TestHandleProjectDiffPathConfinement(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	// A real registered project, so an unrelated existing path is in play,
	// but it must never be reachable through a crafted name for a DIFFERENT
	// (unregistered) project.
	dir := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "real-proj", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	s := newTestWebServer(t)
	for _, name := range []string{
		"../real-proj",
		"real-proj/../../etc",
		"/etc/passwd",
		"../../../../etc/passwd",
	} {
		w := webReq(t, s, http.MethodGet, "/api/project/diff?name="+url.QueryEscape(name), "test-web-token", "")
		if w.Code != http.StatusNotFound {
			t.Errorf("name=%q: status = %d, want 404 (no fuzzy/path resolution): %s", name, w.Code, w.Body.String())
		}
	}
}

// --- Unit tests: the diff-splitting + capping helpers --------------------

func TestSplitDiffFilesAddedModifiedDeleted(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)
	writeFile(t, filepath.Join(dir, "a.txt"), "hello\nmodified\n")
	writeFile(t, filepath.Join(dir, "new.txt"), "new content\n")
	gitRun(t, dir, "add", "new.txt")

	unstaged, err := runGit(dir, "diff")
	if err != nil {
		t.Fatal(err)
	}
	files := splitDiffFiles(unstaged, false)
	if len(files) != 1 || files[0].Path != "a.txt" || files[0].Status != "modified" {
		t.Fatalf("unstaged split = %+v", files)
	}
	// Regression: an ordinary modified file's "--- a/x"/"+++ b/x" lines
	// must never leave a spurious OldPath equal to its own Path (that
	// rendered as a bogus "a.txt -> a.txt" in the client before this was
	// fixed).
	if files[0].OldPath != "" {
		t.Errorf("modified file should have no OldPath, got %q", files[0].OldPath)
	}
	staged, err := runGit(dir, "diff", "--cached")
	if err != nil {
		t.Fatal(err)
	}
	sfiles := splitDiffFiles(staged, true)
	if len(sfiles) != 1 || sfiles[0].Path != "new.txt" || sfiles[0].Status != "added" || !sfiles[0].Staged {
		t.Fatalf("staged split = %+v", sfiles)
	}
}

func TestSplitDiffFilesEmpty(t *testing.T) {
	if files := splitDiffFiles("", false); files != nil {
		t.Errorf("empty diff text should yield no files, got %+v", files)
	}
}

func TestCapAndRedactPatchByteCap(t *testing.T) {
	big := strings.Repeat("x", projectDiffFileCap+500)
	out, truncated := capAndRedactPatch(big)
	if !truncated {
		t.Fatal("expected truncation")
	}
	if len(out) >= len(big) {
		t.Errorf("output not shortened: %d vs %d", len(out), len(big))
	}
	if !strings.Contains(out, "truncated") {
		t.Errorf("missing truncation note: %q", out[:200])
	}
}

func TestCapAndRedactPatchLineCap(t *testing.T) {
	var b strings.Builder
	for i := 0; i < projectDiffFileLineCap+50; i++ {
		b.WriteString("line\n")
	}
	out, truncated := capAndRedactPatch(b.String())
	if !truncated {
		t.Fatal("expected truncation from the line cap")
	}
	if strings.Count(out, "line\n") > projectDiffFileLineCap {
		t.Errorf("line cap not enforced: %d lines kept", strings.Count(out, "line\n"))
	}
}

func TestCapAndRedactPatchNoTruncationUnderCap(t *testing.T) {
	small := "diff --git a/x b/x\n+hello\n"
	out, truncated := capAndRedactPatch(small)
	if truncated {
		t.Error("small patch should not be truncated")
	}
	if out != small {
		t.Errorf("small patch should pass through unchanged (no secrets): got %q", out)
	}
}

func TestBuildCappedDiffFilesDropsBeyondMaxFiles(t *testing.T) {
	var raw []contract.ProjectDiffFile
	for i := 0; i < projectDiffMaxFiles+5; i++ {
		raw = append(raw, contract.ProjectDiffFile{Path: "f.txt", Status: "modified", Patch: "diff\n"})
	}
	out, truncated, total := buildCappedDiffFiles(raw)
	if !truncated {
		t.Fatal("expected truncated=true")
	}
	if total != len(raw) {
		t.Errorf("total = %d, want %d", total, len(raw))
	}
	if len(out) != projectDiffMaxFiles {
		t.Errorf("out = %d files, want %d", len(out), projectDiffMaxFiles)
	}
}

func TestBuildCappedDiffFilesAlwaysKeepsFirstFile(t *testing.T) {
	// A single file whose patch alone would exceed the (hypothetical) total
	// budget must still be returned -- the per-file cap already bounds it
	// well under the total, and an empty file list would be a worse lie
	// than one big (but still capped) file.
	huge := contract.ProjectDiffFile{Path: "huge.txt", Status: "modified", Patch: strings.Repeat("y", projectDiffFileCap+1000)}
	out, truncated, total := buildCappedDiffFiles([]contract.ProjectDiffFile{huge})
	if len(out) != 1 {
		t.Fatalf("expected the single file to be kept, got %d", len(out))
	}
	if total != 1 {
		t.Errorf("total = %d, want 1", total)
	}
	if !out[0].Truncated {
		t.Error("the oversized file itself should be marked truncated")
	}
	_ = truncated // list-level truncation is irrelevant here; only one file existed
}

func TestBuildCappedDiffFilesStopsAtTotalByteBudget(t *testing.T) {
	// Each file sits just under the per-file cap, so several of them
	// together exceed the aggregate total budget well before the
	// max-file-count cap would kick in.
	perFile := strings.Repeat("z", projectDiffFileCap-10)
	var raw []contract.ProjectDiffFile
	n := projectDiffTotalCap/(projectDiffFileCap-10) + 3
	for i := 0; i < n; i++ {
		raw = append(raw, contract.ProjectDiffFile{Path: "f.txt", Status: "modified", Patch: perFile})
	}
	out, truncated, total := buildCappedDiffFiles(raw)
	if !truncated {
		t.Fatal("expected truncated=true from the aggregate byte budget")
	}
	if total != n {
		t.Errorf("total = %d, want %d", total, n)
	}
	if len(out) >= n {
		t.Errorf("expected fewer than %d files kept, got %d", n, len(out))
	}
}
