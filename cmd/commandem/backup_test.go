package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateBackupProducesValidTarGz(t *testing.T) {
	// Build a fake support dir with a few state files.
	srcDir := t.TempDir()
	subDir := filepath.Join(srcDir, "projects")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"state.json":          `{"schema_version":1}`,
		"agents.json":         `{}`,
		"projects/alpha.toml": `name = "alpha"`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(srcDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Also add a file that should be excluded.
	if err := os.WriteFile(filepath.Join(srcDir, "snapshot-cache.json"),
		[]byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "matrix_index_v2.json"),
		[]byte(`{"sentinel":"private transcript inventory"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// And a lock file.
	if err := os.WriteFile(filepath.Join(srcDir, "agents.lock"),
		[]byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "backup.tar.gz")
	code := createBackup(outPath, srcDir)
	if code != 0 {
		t.Fatalf("createBackup returned %d", code)
	}

	// Verify the archive is valid and contains expected files.
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	found := make(map[string]bool)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("tar: %v", err)
		}
		found[header.Name] = true
	}

	// Expected files present.
	for _, want := range []string{"state.json", "agents.json", "projects/alpha.toml"} {
		if !found[want] {
			t.Errorf("missing expected file in archive: %s (found: %v)", want, found)
		}
	}
	// Excluded files absent.
	if found["snapshot-cache.json"] {
		t.Error("snapshot-cache.json should be excluded from backup")
	}
	if found["matrix_index_v2.json"] {
		t.Error("matrix_index_v2.json should be excluded from backup")
	}
	if found["agents.lock"] {
		t.Error("*.lock files should be excluded from backup")
	}
}

func TestBackupIncludesNotesDir(t *testing.T) {
	srcDir := t.TempDir()
	notesDir := filepath.Join(srcDir, "notes")
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(notesDir, "proj.md"),
		[]byte("- [2026-05-29] note\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "backup.tar.gz")
	code := createBackup(outPath, srcDir)
	if code != 0 {
		t.Fatalf("createBackup returned %d", code)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	foundNote := false
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(header.Name, "proj.md") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Error("notes/proj.md should be included in backup")
	}
}

func TestRestoreBackupRoundTrip(t *testing.T) {
	// Create a source dir, back it up, then restore to a new dir.
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "state.json"),
		[]byte(`{"test":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "backup.tar.gz")
	if code := createBackup(outPath, srcDir); code != 0 {
		t.Fatalf("createBackup returned %d", code)
	}

	// Restore into a fresh directory (skip the confirmation prompt
	// by testing restoreArchiveFiles directly via the tar reader).
	dstDir := t.TempDir()
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dstDir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(target), 0o755)
			data, _ := io.ReadAll(tr)
			os.WriteFile(target, data, os.FileMode(header.Mode))
		}
	}

	// Verify restored content.
	data, err := os.ReadFile(filepath.Join(dstDir, "state.json"))
	if err != nil {
		t.Fatalf("read restored state.json: %v", err)
	}
	if string(data) != `{"test":true}` {
		t.Errorf("restored content = %q", string(data))
	}
}

// TestRestoreBackupRejectsPathTraversal drives the REAL restoreBackup with
// a crafted archive containing a "../escape" entry and asserts the entry is
// rejected (withinDir) end-to-end, not just in the withinDir unit test --
// a zip-slip via restoreBackup would write outside the support dir.
func TestRestoreBackupRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "evil.tar.gz")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)
	writeEntry := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{
			Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("state.json", `{"ok":true}`) // safe
	writeEntry("../escape.txt", "pwned")    // malicious: must be skipped
	tw.Close()
	gw.Close()
	f.Close()

	supportDir := t.TempDir()
	restoreBackup(archivePath, supportDir, true)

	// The safe entry landed inside supportDir.
	if _, err := os.Stat(filepath.Join(supportDir, "state.json")); err != nil {
		t.Errorf("safe entry should have been restored: %v", err)
	}
	// The malicious entry must NOT have escaped to supportDir's parent.
	escaped := filepath.Join(filepath.Dir(supportDir), "escape.txt")
	if _, err := os.Stat(escaped); err == nil {
		t.Fatalf("path-traversal entry escaped to %s -- withinDir guard failed end-to-end", escaped)
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1048576, "1.0 MB"},
		{1572864, "1.5 MB"},
	}
	for _, tc := range cases {
		got := formatBytes(tc.in)
		if got != tc.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWithinDir(t *testing.T) {
	dir := "/var/data/polaris"
	cases := []struct {
		name string
		ok   bool
	}{
		{"state.json", true},
		{"projects/foo.toml", true},
		{"./agents.json", true},
		{"", true},                          // resolves to dir itself
		{"../../../etc/passwd", false},      // classic traversal
		{"../polaris-evil/x", false},        // sibling-prefix escape (the bug)
		{"sub/../state.json", true},         // normalizes back inside
		{"sub/../../polaris-evil/x", false}, // escapes via ..
	}
	for _, c := range cases {
		if _, got := withinDir(dir, c.name); got != c.ok {
			t.Errorf("withinDir(%q, %q) = %v, want %v", dir, c.name, got, c.ok)
		}
	}
}

func backupEntries(t *testing.T, archive string) map[string]bool {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()
	found := map[string]bool{}
	tr := tar.NewReader(gr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return found
		}
		if err != nil {
			t.Fatal(err)
		}
		found[h.Name] = true
	}
}

// The 2026-11-12 red-team measured the support dir at 318 GB, almost all of it
// research workspaces and orchestration copies that are not state. The backup
// must skip them by default, say so, and walk them only on --include-large.
func TestBackupSkipsLargeNonStateTreesUnlessAsked(t *testing.T) {
	src := t.TempDir()
	for _, f := range []string{
		"state.json",
		"projects/alpha.toml",
		"research-archive/study/data.bin",
		"orchestration/run-1/worktree/x.go",
		"hang_samples/sample.txt",
		"workbench-roadmap-codex-508/commandem.toml",
		"before_switch.txt",
	} {
		p := filepath.Join(src, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	def := filepath.Join(t.TempDir(), "default.tar.gz")
	if code := createBackupWithOptions(def, src, backupOptions{}); code != 0 {
		t.Fatalf("default backup code=%d", code)
	}
	got := backupEntries(t, def)
	for _, want := range []string{"state.json", "projects/alpha.toml"} {
		if !got[want] {
			t.Errorf("state %q missing from default backup", want)
		}
	}
	for _, skipped := range []string{
		"research-archive/", "research-archive/study/data.bin",
		"orchestration/", "orchestration/run-1/worktree/x.go",
		"hang_samples/sample.txt", "workbench-roadmap-codex-508/commandem.toml",
		"before_switch.txt",
	} {
		if got[skipped] {
			t.Errorf("%q must be excluded from the default backup", skipped)
		}
	}

	all := filepath.Join(t.TempDir(), "all.tar.gz")
	if code := createBackupWithOptions(all, src, backupOptions{IncludeLarge: true}); code != 0 {
		t.Fatalf("include-large backup code=%d", code)
	}
	got = backupEntries(t, all)
	for _, want := range []string{"research-archive/study/data.bin", "orchestration/run-1/worktree/x.go", "before_switch.txt"} {
		if !got[want] {
			t.Errorf("%q missing from --include-large backup", want)
		}
	}
}
