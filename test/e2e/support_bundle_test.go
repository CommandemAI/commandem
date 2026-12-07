package e2e

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// support bundle: a local, redacted, 0600 archive of versions, project names and
// recent logs for a tester's bug report. Dry-run by default; --apply writes.
func TestSupportBundle(t *testing.T) {
	c := newCLI(t)
	// Built at run time so the repository secret scan never sees a token literal.
	token := "ghp_" + strings.Repeat("ab12", 9)
	const email = "tester.person@example.org"
	logs := filepath.Join(c.home, "Library", "Logs", "Commandem")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	line := "failed for " + email + " at " + c.home + "/Code/app token=" + token + "\n"
	if err := os.WriteFile(filepath.Join(logs, "nightly.log"), []byte("start\n"+line+"end marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()

	// Dry run: lists, writes nothing.
	stdout, stderr, code := c.run("support", "bundle", "--out", out, "--json")
	if code != 0 {
		t.Fatalf("dry run: %d %s", code, stderr)
	}
	var dry struct {
		Bundle struct {
			Written bool `json:"written"`
			Files   []struct {
				Name string `json:"name"`
			} `json:"files"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal([]byte(stdout), &dry); err != nil || dry.Bundle.Written || len(dry.Bundle.Files) == 0 {
		t.Fatalf("dry run must list files and write nothing: %v %s", err, stdout)
	}
	if ents, _ := os.ReadDir(out); len(ents) != 0 {
		t.Fatalf("dry run wrote %d entries", len(ents))
	}

	// Control: with scrubbing off the post-scan must refuse and write nothing.
	_, stderr, code = c.runEnv([]string{"COMMANDEM_SUPPORT_BUNDLE_NO_SCRUB=1"}, "support", "bundle", "--out", out, "--apply")
	if code == 0 || !strings.Contains(stderr, "refused") {
		t.Fatalf("unscrubbed bundle must be refused: exit %d %s", code, stderr)
	}
	if ents, _ := os.ReadDir(out); len(ents) != 0 {
		t.Fatalf("a refused bundle wrote %d entries", len(ents))
	}

	// Apply: one 0600 zip, with the token, email and home path gone.
	stdout, stderr, code = c.run("support", "bundle", "--out", out, "--apply", "--json")
	if code != 0 {
		t.Fatalf("apply: %d %s", code, stderr)
	}
	var res struct {
		Bundle struct {
			Path    string `json:"path"`
			Written bool   `json:"written"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || !res.Bundle.Written || res.Bundle.Path == "" {
		t.Fatalf("apply result: %v %s", err, stdout)
	}
	st, err := os.Stat(res.Bundle.Path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("bundle must exist with mode 0600: %v %v", err, st)
	}
	r, err := zip.OpenReader(res.Bundle.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var all strings.Builder
	var sawLog bool
	for _, f := range r.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		all.Write(b)
		if strings.HasPrefix(f.Name, "logs/") && strings.Contains(string(b), "end marker") {
			sawLog = true
		}
	}
	if !sawLog {
		t.Fatalf("the recent log tail must be in the bundle: %d files", len(r.File))
	}
	for _, leak := range []string{token, email, c.home} {
		if strings.Contains(all.String(), leak) {
			t.Fatalf("bundle still contains %q", leak)
		}
	}
	if !strings.Contains(all.String(), "[redacted:email]") {
		t.Fatal("the email must be replaced by its mask")
	}
}
