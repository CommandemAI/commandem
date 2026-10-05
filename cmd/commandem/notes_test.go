package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/CommandemAI/commandem/internal/registry"
)

func privateNotesFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("COMMANDEM_HOME", dir)
	if _, err := registry.Register(registry.ProjectConfig{Name: "Private Notes", WorkingDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "notes", "private-notes.md")
}

func TestNotesPrivateAppendPermissions(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "legacy"}[existing], func(t *testing.T) {
			path := privateNotesFixture(t)
			prefix := ""
			if existing {
				prefix = "- [2026-10-04 10:00] original note\n"
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(prefix), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if code, out := execVerb(t, "notes", "Private Notes", "new private note"); code != 0 {
				t.Fatalf("append exit=%d output=%s", code, out)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("private scratchpad permissions: info=%v err=%v", info, err)
			}
			body, err := os.ReadFile(path)
			if err != nil || !strings.HasPrefix(string(body), prefix) || !strings.HasSuffix(string(body), "] new private note\n") {
				t.Fatalf("append lost or changed prior content: %q err=%v", body, err)
			}
		})
	}
}

func TestNotesPrivateAppendRejectsFileAliases(t *testing.T) {
	for _, alias := range []string{"symlink", "hardlink"} {
		t.Run(alias, func(t *testing.T) {
			path := privateNotesFixture(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(t.TempDir(), "outside.md")
			want := "external original\n"
			if err := os.WriteFile(outside, []byte(want), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(outside, 0o644); err != nil {
				t.Fatal(err)
			}
			link := os.Symlink
			if alias == "hardlink" {
				link = os.Link
			}
			if err := link(outside, path); err != nil {
				t.Fatal(err)
			}
			if code, out := execVerb(t, "notes", "Private Notes", "must not append"); code == 0 {
				t.Errorf("append accepted %s: %s", alias, out)
			}
			body, err := os.ReadFile(outside)
			info, statErr := os.Stat(outside)
			if err != nil || statErr != nil || string(body) != want || info.Mode().Perm() != 0o644 {
				t.Errorf("refused alias changed external bytes/mode: body=%q info=%v err=%v/%v", body, info, err, statErr)
			}
		})
	}
}

func TestNotesPrivateReadsLeaveLegacyFileUnchanged(t *testing.T) {
	path := privateNotesFixture(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	want := "- [2026-10-04 10:00] legacy note\n"
	if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"notes", "Private Notes"}, {"notes", "Private Notes", "--json"}, {"notes"}} {
		code, out := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("read %v exit=%d output=%s", args, code, out)
		}
		if len(args) == 3 {
			var response struct {
				SchemaVersion int    `json:"schema_version"`
				Project       string `json:"project"`
				Notes         []struct {
					TS   string `json:"ts"`
					Text string `json:"text"`
				} `json:"notes"`
			}
			if err := json.Unmarshal([]byte(out), &response); err != nil || response.SchemaVersion != 1 || response.Project != "Private Notes" || len(response.Notes) != 1 || response.Notes[0].Text != "legacy note" || response.Notes[0].TS != "2026-10-04 10:00" {
				t.Fatalf("read JSON contract changed: %s err=%v", out, err)
			}
		}
		body, err := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if err != nil || statErr != nil || string(body) != want || info.Mode().Perm() != 0o644 {
			t.Fatalf("read mutated scratchpad: body=%q info=%v err=%v/%v", body, info, err, statErr)
		}
	}
}

func TestNotesPrivateAppendRejectsUnsupportedTargets(t *testing.T) {
	for _, kind := range []string{"directory", "fifo", "directory_alias", "writable_directory"} {
		t.Run(kind, func(t *testing.T) {
			path := privateNotesFixture(t)
			dir := filepath.Dir(path)
			if kind == "directory_alias" {
				outside := t.TempDir()
				if err := os.Symlink(outside, dir); err != nil {
					t.Fatal(err)
				}
				if code, out := execVerb(t, "notes", "Private Notes", "must not append"); code == 0 {
					t.Fatalf("directory alias accepted: %s", out)
				}
				entries, err := os.ReadDir(outside)
				if err != nil || len(entries) != 0 {
					t.Fatalf("directory alias modified: entries=%d err=%v", len(entries), err)
				}
				return
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "directory":
				if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := unix.Mkfifo(path, 0o600); err != nil {
					t.Fatal(err)
				}
			case "writable_directory":
				if err := os.Chmod(dir, 0o770); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("existing private body\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if code, out := execVerb(t, "notes", "Private Notes", "must not append"); code == 0 {
				t.Fatalf("unsupported %s accepted: %s", kind, out)
			}
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "directory" && !info.IsDir() {
				t.Fatal("directory replaced")
			}
			if kind == "fifo" && info.Mode()&os.ModeNamedPipe == 0 {
				t.Fatal("FIFO replaced")
			}
			if kind == "writable_directory" {
				body, err := os.ReadFile(path)
				if err != nil || string(body) != "existing private body\n" {
					t.Fatalf("failed append changed existing bytes: %q err=%v", body, err)
				}
			}
		})
	}
}

func TestNotesPrivateDescriptorMetadataRefusal(t *testing.T) {
	owner := os.Geteuid()
	valid := unix.Stat_t{Mode: unix.S_IFREG | 0o644, Uid: uint32(owner), Nlink: 1}
	if err := validatePrivateScratchpadTarget(valid, owner); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"foreign_owner", "hard_link", "unlinked", "non_regular", "char_device", "block_device"} {
		t.Run(kind, func(t *testing.T) {
			info := valid
			switch kind {
			case "foreign_owner":
				info.Uid++
			case "hard_link":
				info.Nlink = 2
			case "unlinked":
				info.Nlink = 0
			case "non_regular":
				info.Mode = unix.S_IFIFO | 0o600
			case "char_device":
				info.Mode = unix.S_IFCHR | 0o600
			case "block_device":
				info.Mode = unix.S_IFBLK | 0o600
			}
			if err := validatePrivateScratchpadTarget(info, owner); err == nil {
				t.Fatal("unsupported opened metadata accepted")
			}
		})
	}
}

func TestNotesAppendAndRead(t *testing.T) {
	dir := t.TempDir()
	slug := "test-project"
	path := filepath.Join(dir, slug+".md")

	// Append two notes.
	line1 := "- [2026-05-29 14:30] first note"
	line2 := "- [2026-05-29 14:31] second note"

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(line1+"\n"+line2+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Read back and verify.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := strings.TrimSpace(string(data))
	lines := strings.Split(content, "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), content)
	}
	if !strings.Contains(lines[0], "first note") {
		t.Errorf("line[0] = %q, expected 'first note'", lines[0])
	}
	if !strings.Contains(lines[1], "second note") {
		t.Errorf("line[1] = %q, expected 'second note'", lines[1])
	}
}

func TestNotesClearNonexistent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nonexistent.md")

	// Removing a nonexistent file should yield ErrNotExist (not crash).
	err := os.Remove(path)
	if err == nil {
		t.Error("expected error removing nonexistent file")
	}
	if !os.IsNotExist(err) {
		t.Errorf("expected IsNotExist, got: %v", err)
	}
}

func TestNotesClearExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proj.md")

	if err := os.WriteFile(path, []byte("- [2026-05-29 14:30] a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove should succeed: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file should not exist after clear")
	}
}

func TestListAllNotesEmpty(t *testing.T) {
	dir := t.TempDir()
	// An empty notes dir should not error.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			count++
		}
	}
	if count != 0 {
		t.Errorf("expected 0 .md files, got %d", count)
	}
}

func TestListAllNotesWithFiles(t *testing.T) {
	dir := t.TempDir()

	// Create two note files.
	if err := os.WriteFile(filepath.Join(dir, "alpha.md"),
		[]byte("- [2026-05-29 14:30] note one\n- [2026-05-29 14:31] note two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.md"),
		[]byte("- [2026-05-29 15:00] beta note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A non-.md file should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "ignored.txt"),
		[]byte("not a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	mdCount := 0
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			mdCount++
		}
	}
	if mdCount != 2 {
		t.Errorf("expected 2 .md files, got %d", mdCount)
	}
}
