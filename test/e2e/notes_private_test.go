package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNotesPrivatePermissionLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("private-notes")
	supportDir := filepath.Join(c.home, "support")
	env := []string{"COMMANDEM_HOME=" + supportDir}
	// Register through the same isolated support directory used for Notes.
	if _, stderr, code := c.runEnv(env, "add", filepath.Join(c.home, "Code", "private-notes")); code != 0 {
		t.Fatalf("register exit=%d stderr=%s", code, stderr)
	}
	path := filepath.Join(supportDir, "notes", "private-notes.md")
	if _, stderr, code := c.runEnv(env, "notes", "private-notes", "first private note"); code != 0 {
		t.Fatalf("append exit=%d stderr=%s", code, stderr)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("new scratchpad not owner-only: info=%v err=%v", info, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runEnv(env, "notes", "private-notes", "--json")
	var response struct {
		SchemaVersion int    `json:"schema_version"`
		Project       string `json:"project"`
		Notes         []struct {
			Text string `json:"text"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &response); code != 0 || err != nil || response.SchemaVersion != 1 || response.Project != "private-notes" || len(response.Notes) != 1 || response.Notes[0].Text != "first private note" {
		t.Fatalf("read JSON exit=%d err=%v output=%s stderr=%s", code, err, out, stderr)
	}
	info, err = os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatal("read changed legacy permissions")
	}
	if _, stderr, code := c.runEnv(env, "notes", "private-notes", "second private note"); code != 0 {
		t.Fatalf("legacy append exit=%d stderr=%s", code, stderr)
	}
	after, err := os.ReadFile(path)
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || !strings.HasPrefix(string(after), string(before)) || !strings.HasSuffix(string(after), "] second private note\n") || info.Mode().Perm() != 0o600 {
		t.Errorf("legacy append lost content/private mode: bytes=%q info=%v err=%v/%v", after, info, err, statErr)
	}
	if _, stderr, code := c.runEnv(env, "notes", "private-notes", "--clear"); code != 0 {
		t.Fatalf("clear exit=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("clear did not remove exact scratchpad: %v", err)
	}
}

func TestNotesPrivateAliasesRefused(t *testing.T) {
	t.Parallel()
	for _, alias := range []string{"symlink", "hardlink"} {
		t.Run(alias, func(t *testing.T) {
			c := newCLI(t)
			projectDir := c.gitRepo("private-notes")
			supportDir := filepath.Join(c.home, "support")
			env := []string{"COMMANDEM_HOME=" + supportDir}
			if _, stderr, code := c.runEnv(env, "add", projectDir); code != 0 {
				t.Fatalf("register exit=%d stderr=%s", code, stderr)
			}
			path := filepath.Join(supportDir, "notes", "private-notes.md")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(c.home, "outside.md")
			want := "outside original\n"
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
			out, stderr, code := c.runEnv(env, "notes", "private-notes", "must not write")
			if code == 0 || strings.Contains(out, "Note added") {
				t.Errorf("alias append accepted: exit=%d out=%s stderr=%s", code, out, stderr)
			}
			body, err := os.ReadFile(outside)
			info, statErr := os.Stat(outside)
			if err != nil || statErr != nil || string(body) != want || info.Mode().Perm() != 0o644 {
				t.Errorf("external bytes/mode changed: bytes=%q info=%v err=%v/%v", body, info, err, statErr)
			}
		})
	}
}
