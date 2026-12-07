package supportbundle

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The token is built at run time so the repository secret scan never sees a literal.
var testToken = "ghp_" + strings.Repeat("ab12", 9)

const testEmail = "tester.person@example.org"

func TestScrubMasksTokenEmailAndHomePath(t *testing.T) {
	home := "/Users/pat.smith"
	in := "token " + testToken + " mail " + testEmail + " file " + home + "/Code/app/x.go and /Users/other/y"
	out, n := Scrub(in, home)
	for _, leak := range []string{testToken, testEmail, home, "pat.smith", "/Users/other"} {
		if strings.Contains(out, leak) {
			t.Fatalf("scrubbed text still has %q: %s", leak, out)
		}
	}
	if !strings.Contains(out, "~/Code/app/x.go") || n < 3 {
		t.Fatalf("home must become ~ and counts must cover token, email and path (n=%d): %s", n, out)
	}
}

func TestLeaksFindsWhatScrubWouldRemove(t *testing.T) {
	home := "/Users/pat.smith"
	raw := "a " + testToken + " b " + testEmail + " c " + home + "/x"
	if got := Leaks(raw, home); len(got) < 3 {
		t.Fatalf("unscrubbed text must report token, email and home path: %v", got)
	}
	clean, _ := Scrub(raw, home)
	if got := Leaks(clean, home); len(got) != 0 {
		t.Fatalf("scrubbed text must scan clean: %v", got)
	}
}

func TestBuildTailsRecentLogsAndSkipsOldAndBinary(t *testing.T) {
	logs := t.TempDir()
	now := time.Now()
	write := func(name, body string, age time.Duration) {
		p := filepath.Join(logs, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
	}
	write("recent.log", strings.Repeat("old line\n", 5000)+"last line "+testEmail+"\n", time.Hour)
	write("ancient.log", "ancient\n", 90*24*time.Hour)
	write("binary.log", "ab\x00cd\n", time.Hour)
	files, err := Build(Options{Home: "/Users/pat.smith", LogsDir: logs, Since: 24 * time.Hour, Now: now,
		Version: "1.2.3", Projects: []string{"alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, f := range files {
		names[f.Name] = string(f.Data)
	}
	if !strings.Contains(names["versions.txt"], "1.2.3") || !strings.Contains(names["projects.txt"], "alpha") {
		t.Fatalf("versions and project names are included: %v", names)
	}
	var recent string
	for n, d := range names {
		if strings.HasPrefix(n, "logs/") && strings.Contains(n, "recent.log") {
			recent = d
		}
		if strings.Contains(n, "ancient.log") || strings.Contains(n, "binary.log") {
			t.Fatalf("old and binary logs are skipped: %s", n)
		}
	}
	if !strings.Contains(recent, "last line") || strings.Contains(recent, testEmail) {
		t.Fatalf("recent log kept its tail with the email scrubbed: %q", recent)
	}
	if strings.Count(recent, "\n") > MaxTailLines+2 {
		t.Fatalf("tail is bounded to %d lines: %d", MaxTailLines, strings.Count(recent, "\n"))
	}
}

func TestBuildRefusesWhenScrubbingIsOffAndSecretsRemain(t *testing.T) {
	logs := t.TempDir()
	_ = os.WriteFile(filepath.Join(logs, "a.log"), []byte("x "+testToken+" "+testEmail+" /Users/pat.smith/x\n"), 0o600)
	opts := Options{Home: "/Users/pat.smith", LogsDir: logs, Since: time.Hour, Now: time.Now()}

	// Control: with scrubbing on, the same input builds clean.
	if _, err := Build(opts); err != nil {
		t.Fatalf("scrubbed build must succeed: %v", err)
	}
	// With scrubbing off the post-scan must refuse and return no files, so the
	// caller has nothing to write.
	skipScrubForTest = true
	defer func() { skipScrubForTest = false }()
	files, err := Build(opts)
	if err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("the post-scan must refuse an unscrubbed bundle: %v", err)
	}
	if files != nil {
		t.Fatalf("a refused bundle returns no files, got %d", len(files))
	}
	// The refusal names kinds, never values.
	for _, leak := range []string{testToken, testEmail} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("the refusal must not echo %q", leak)
		}
	}
}

func TestWriteZipIs0600AndRefusesToOverwrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b.zip")
	files := []File{{Name: "versions.txt", Data: []byte("v1\n")}}
	if err := WriteZip(p, files); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}
	r, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	f, _ := r.File[0].Open()
	b, _ := io.ReadAll(f)
	if r.File[0].Name != "versions.txt" || string(b) != "v1\n" {
		t.Fatalf("zip content wrong: %s %q", r.File[0].Name, b)
	}
	if err := WriteZip(p, files); err == nil {
		t.Fatal("an existing bundle must not be overwritten")
	}
}
