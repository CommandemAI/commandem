package health

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// These fixtures keep health's disk discovery and subprocesses away from the
// developer's registry, git configuration, and backup configuration.
func hardeningEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "absent-gitconfig"))
	bin := t.TempDir()
	hardeningWrite(t, filepath.Join(bin, "tmutil"), "#!/bin/sh\nexit 1\n", 0755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return home
}

func hardeningWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func hardeningGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestHardeningLargeFiles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		repo    bool
		files   int
		size    int64
		attrs   string
		status  Status
		message string
	}{
		{"not repo", false, 0, 0, "", StatusSkip, "not a git repo"},
		{"empty", true, 0, 0, "", StatusPass, "no large files"},
		{"binary extension", true, 2, 1, "", StatusFail, "*.bin"},
		{"oversize", true, 6, largeFileThreshold + 1, "", StatusFail, "(+1 more)"},
		{"tracked", true, 1, largeFileThreshold + 1, "*.bin filter=lfs diff=lfs merge=lfs -text\n", StatusPass, "LFS configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hardeningEnv(t)
			dir := t.TempDir()
			if tc.repo {
				hardeningGit(t, dir, "init", "-q")
			}
			for i := 0; i < tc.files; i++ {
				path := filepath.Join(dir, fmt.Sprintf("asset%d.bin", i))
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				err = f.Truncate(tc.size)
				closeErr := f.Close()
				if err != nil {
					t.Fatal(err)
				}
				if closeErr != nil {
					t.Fatal(closeErr)
				}
				hardeningGit(t, dir, "add", filepath.Base(path))
			}
			if tc.attrs != "" {
				hardeningWrite(t, filepath.Join(dir, ".gitattributes"), tc.attrs, 0644)
			}
			got := checkLargeFiles(dir)
			if got.Status != tc.status || !strings.Contains(got.Message, tc.message) {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestHardeningLFSPatterns(t *testing.T) {
	hardeningEnv(t)
	dir := t.TempDir()
	if got := parseLFSPatterns(dir); got != nil {
		t.Fatalf("missing attributes: %v", got)
	}
	hardeningWrite(t, filepath.Join(dir, ".gitattributes"), "\n# *.ignored filter=lfs\n*.bin filter=lfs\nassets/model.* filter=lfs\n*.txt text\n", 0644)
	patterns := parseLFSPatterns(dir)
	if !reflect.DeepEqual(patterns, []string{"*.bin", "assets/model.*"}) {
		t.Fatal(patterns)
	}
	for _, tc := range []struct {
		file string
		want bool
	}{{"nested/a.bin", true}, {"assets/model.onnx", true}, {"other/model.onnx", false}, {"a.txt", false}} {
		if got := isLFSTracked(tc.file, patterns); got != tc.want {
			t.Errorf("%s: %v", tc.file, got)
		}
	}
	if isLFSTracked("file", []string{"["}) {
		t.Fatal("invalid glob matched")
	}
}

func TestHardeningBackupStatus(t *testing.T) {
	for _, tc := range []struct {
		name, rel, provider string
		remote, tm          bool
	}{
		{name: "uncovered"},
		{name: "remote", remote: true},
		{name: "time machine", tm: true},
		{name: "documents", rel: "Documents/repo", provider: "iCloud Drive"},
		{name: "mobile", rel: "Library/Mobile Documents/repo", provider: "iCloud Drive"},
		{name: "legacy", rel: "Dropbox/repo", provider: "Dropbox"},
		{name: "dropbox", rel: "Library/CloudStorage/Dropbox-test/repo", provider: "Dropbox"},
		{name: "box", rel: "Library/CloudStorage/Box-test/repo", provider: "Box"},
		{name: "google", rel: "Library/CloudStorage/GoogleDrive-test/repo", provider: "Google Drive"},
		{name: "onedrive", rel: "Library/CloudStorage/OneDrive-test/repo", provider: "OneDrive"},
		{name: "icloud", rel: "Library/CloudStorage/iCloudDrive-test/repo", provider: "iCloud Drive"},
		{name: "other", rel: "Library/CloudStorage/Other-test/repo", provider: "Other-test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := hardeningEnv(t)
			dir := t.TempDir()
			if tc.rel != "" {
				dir = filepath.Join(home, tc.rel)
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
			}
			hardeningGit(t, dir, "init", "-q")
			if tc.remote {
				hardeningGit(t, dir, "remote", "add", "origin", "https://example.invalid/repo.git")
			}
			if tc.tm {
				bin := t.TempDir()
				hardeningWrite(t, filepath.Join(bin, "tmutil"), "#!/bin/sh\nprintf '[Included] test\\n'\n", 0755)
				t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			}
			got := checkBackupStatus(dir)
			want := StatusPass
			message := tc.provider
			if tc.remote {
				message = "git remote"
			}
			if tc.tm {
				message = "Time Machine"
			}
			if tc.name == "uncovered" {
				want = StatusFail
				message = "no backup coverage"
			}
			if got.Status != want || !strings.Contains(got.Message, message) {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestHardeningLinterFix(t *testing.T) {
	for _, tc := range []struct{ marker, target, content string }{
		{"pyproject.toml", "ruff.toml", "[lint]\nselect = [\"E\", \"F\", \"W\"]\n"},
		{"package.json", ".eslintrc.json", "{\"extends\": [\"eslint:recommended\"]}\n"},
		{"go.mod", "", ""},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			hardeningEnv(t)
			dir := t.TempDir()
			hardeningWrite(t, filepath.Join(dir, tc.marker), "", 0644)
			before := checkLinterConfigured(dir)
			if tc.target == "" {
				if before.Status != StatusSkip || before.StatusReason != ReasonNotConfigured || before.Fixable {
					t.Fatal(before)
				}
				if ApplyFix("fixture", dir, &before) {
					t.Fatal("Go should not need scaffolding")
				}
				return
			}
			if before.Status != StatusSkip || before.StatusReason != ReasonNotConfigured {
				t.Fatal(before)
			}
			if !ApplyFix("fixture", dir, &before) || before.Status != StatusPass {
				t.Fatal(before)
			}
			path := filepath.Join(dir, tc.target)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != tc.content {
				t.Fatalf("content: %q", data)
			}
			if check := checkLinterConfigured(dir); check.Status != StatusPass {
				t.Fatal(check)
			}
			again := Result{Name: "linter_configured", Status: StatusFail}
			if ApplyFix("fixture", dir, &again) {
				t.Fatal("second apply wrote existing configuration")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(data) {
				t.Fatalf("second apply changed file: %q, %v", after, err)
			}
		})
	}
}

func TestHardeningGitignoreFix(t *testing.T) {
	for _, existing := range []string{"", "# keep this", "# keep this\n", "# keep this\n\n"} {
		t.Run(fmt.Sprintf("existing-%q", existing), func(t *testing.T) {
			hardeningEnv(t)
			dir := t.TempDir()
			hardeningWrite(t, filepath.Join(dir, "package.json"), "{}", 0644)
			path := filepath.Join(dir, ".gitignore")
			if existing != "" {
				hardeningWrite(t, path, existing, 0644)
			}
			check := checkGitignore(dir)
			if check.Status != StatusFail {
				t.Fatal(check)
			}
			if !ApplyFix("fixture", dir, &check) {
				t.Fatal("fix failed")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(data), existing) || !gitignoreCovers(string(data), "node_modules/") || !gitignoreCovers(string(data), ".env") {
				t.Fatalf("content: %q", data)
			}
			check = checkGitignore(dir)
			if check.Status != StatusPass {
				t.Fatal(check)
			}
			if ApplyFix("fixture", dir, &check) {
				t.Fatal("second apply changed adequate ignore")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(data) {
				t.Fatalf("second apply changed file: %q, %v", after, err)
			}
		})
	}
	t.Run("nothing relevant", func(t *testing.T) {
		hardeningEnv(t)
		dir := t.TempDir()
		c := checkGitignore(dir)
		if ApplyFix("fixture", dir, &c) {
			t.Fatal("unexpected fix")
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		hardeningEnv(t)
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".gitignore"), 0755); err != nil {
			t.Fatal(err)
		}
		c := Result{Name: "gitignore", Message: "missing pattern(s): .env"}
		if ApplyFix("fixture", dir, &c) {
			t.Fatal("directory replaced")
		}
	})
}

func TestHardeningRunProjectChecks(t *testing.T) {
	for _, present := range []bool{false, true} {
		t.Run(fmt.Sprint(present), func(t *testing.T) {
			hardeningEnv(t)
			dir := t.TempDir()
			if present {
				hardeningGit(t, dir, "init", "-q")
			} else {
				dir = filepath.Join(dir, "missing")
			}
			got := RunProjectChecks(registry.ProjectConfig{Name: "fixture", WorkingDir: dir})
			if got.ProjectName != "fixture" || got.WorkingDir != dir || got.Total != len(got.Checks) {
				t.Fatalf("project: %+v", got)
			}
			passed := 0
			for _, c := range got.Checks {
				if c.Status == StatusPass {
					passed++
				}
			}
			if got.Passed != passed {
				t.Fatalf("passed = %d, counted %d", got.Passed, passed)
			}
			if !present && (got.Total != 1 || got.Checks[0].Name != "working_dir" || got.Checks[0].Status != StatusSkip) {
				t.Fatal(got)
			}
			if present && got.Total < 15 {
				t.Fatalf("missing checks: %+v", got)
			}
		})
	}
}

func TestHardeningLoadPosture(t *testing.T) {
	for _, tc := range []struct {
		name, global, manifest, forge string
		enabled                       bool
	}{
		{"defaults", "", "", "github", true},
		{"global", "forge = 'none'\n[hooks]\nmemory_capture_hook = false\n", "", "none", false},
		{"override", "forge = 'none'\n[hooks]\nmemory_capture_hook = false\n", "forge = 'github'\n[hooks]\nmemory_capture_hook = true\n", "github", true},
		{"malformed", "[broken", "[broken", "github", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hardeningEnv(t)
			dir := t.TempDir()
			if tc.global != "" {
				hardeningWrite(t, support.SettingsPath(), tc.global, 0600)
			}
			if tc.manifest != "" {
				hardeningWrite(t, filepath.Join(dir, "commandem.toml"), "name = 'fixture'\n"+tc.manifest, 0644)
			}
			p := LoadPosture(dir)
			if p.Forge != tc.forge || p.HookEnabled("memory_capture_hook") != tc.enabled || !p.HookEnabled("unknown") {
				t.Fatalf("posture: %+v", p)
			}
		})
	}
}
