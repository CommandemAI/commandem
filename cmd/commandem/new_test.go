package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestNewBareCreatesExpectedFiles(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "testproj")

	code, _ := execVerb(t, "new", "--template=bare", projDir)
	if code != 0 {
		t.Fatalf("cmdNew returned %d, want 0", code)
	}

	// commandem.toml must exist and contain the project name.
	tomlData, err := os.ReadFile(filepath.Join(projDir, "commandem.toml"))
	if err != nil {
		t.Fatalf("commandem.toml not created: %v", err)
	}
	if !strings.Contains(string(tomlData), `name = "testproj"`) {
		t.Errorf("commandem.toml missing project name; got:\n%s", tomlData)
	}

	// .gitignore must exist.
	if _, err := os.Stat(filepath.Join(projDir, ".gitignore")); err != nil {
		t.Errorf(".gitignore not created: %v", err)
	}

	// .git/ must exist (git init ran).
	if _, err := os.Stat(filepath.Join(projDir, ".git")); err != nil {
		t.Errorf(".git not created (git init failed?): %v", err)
	}

	// CLAUDE.md must exist.
	if _, err := os.Stat(filepath.Join(projDir, "CLAUDE.md")); err != nil {
		t.Errorf("CLAUDE.md not created: %v", err)
	}
}

func TestNewGoTemplateHasGoPatterns(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "goproj")

	code, _ := execVerb(t, "new", "--template=go", projDir)
	if code != 0 {
		t.Fatalf("cmdNew returned %d, want 0", code)
	}

	gi, err := os.ReadFile(filepath.Join(projDir, ".gitignore"))
	if err != nil {
		t.Fatalf(".gitignore not created: %v", err)
	}
	if !strings.Contains(string(gi), "vendor/") {
		t.Errorf(".gitignore missing Go patterns; got:\n%s", gi)
	}

	// go.mod must exist.
	if _, err := os.Stat(filepath.Join(projDir, "go.mod")); err != nil {
		t.Errorf("go.mod not created: %v", err)
	}

	// .pre-commit-config.yaml must exist with gofmt.
	pc, err := os.ReadFile(filepath.Join(projDir, ".pre-commit-config.yaml"))
	if err != nil {
		t.Fatalf(".pre-commit-config.yaml not created: %v", err)
	}
	if !strings.Contains(string(pc), "gofmt") {
		t.Errorf(".pre-commit-config.yaml missing gofmt hook")
	}
}

func TestNewListIncludesAllTemplates(t *testing.T) {
	// Just verify the list is complete and matches templateNames.
	expected := map[string]bool{
		"documents": true, "simple": true, "blank": true,
		"bare": true, "go": true, "python": true,
		"node": true, "swift": true, "rust": true,
	}
	// Every template must actually SCAFFOLD something -- a name in the list
	// with no builder produces an empty directory, which is the failure the
	// guided wizard was just fixed for.
	for _, n := range templateNames {
		if n == "bare" {
			continue // bare is deliberately minimal
		}
		if templates[n] == nil {
			t.Errorf("template %q has no scaffold function", n)
		}
	}
	for _, n := range templateNames {
		if !expected[n] {
			t.Errorf("unexpected template in templateNames: %s", n)
		}
		delete(expected, n)
	}
	for n := range expected {
		t.Errorf("missing template in templateNames: %s", n)
	}
	// Also verify each has an entry in the templates map.
	for _, n := range templateNames {
		if _, ok := templates[n]; !ok {
			t.Errorf("template %q in templateNames but not in templates map", n)
		}
	}
}

func isolateWorkspaceRegistry(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

func workspaceFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

func TestNewWorkspaceTemplatesCreateOnly(t *testing.T) {
	for _, template := range []string{"documents", "simple", "blank"} {
		t.Run(template, func(t *testing.T) {
			isolateWorkspaceRegistry(t)
			dir := filepath.Join(t.TempDir(), "Workspace \"quotes\" and notes")
			code, output := execVerb(t, "new", "--template="+template, dir)
			if code != 0 {
				t.Fatalf("new = %d:\n%s", code, output)
			}
			want := []string{"commandem.toml"}
			if template != "blank" {
				want = append(want, "README.md", "AGENTS.md", "CLAUDE.md", "GEMINI.md", "notes/README.md")
			}
			if template == "documents" {
				want = append(want, "documents/README.md", "references/README.md")
			}
			slices.Sort(want)
			if got := workspaceFiles(t, dir); !slices.Equal(got, want) {
				t.Fatalf("file footprint = %v, want %v", got, want)
			}
			manifest, err := registry.LoadManifest(dir)
			if err != nil {
				t.Fatalf("manifest does not load: %v", err)
			}
			if manifest.Name != filepath.Base(dir) || manifest.WorkingDir != dir || manifest.CheckCommand != "" || manifest.ProcessPattern != "" {
				t.Errorf("workspace manifest = %+v", manifest)
			}
			manifestBytes, err := os.ReadFile(filepath.Join(dir, "commandem.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(manifestBytes), dir) || strings.Contains(string(manifestBytes), "check_command") {
				t.Errorf("manifest embeds a personal path or check boilerplate: %s", manifestBytes)
			}
			projects, err := registry.Load()
			if err != nil || len(projects) != 1 || projects[0].Name != manifest.Name || projects[0].WorkingDir != dir {
				t.Fatalf("registered projects = %+v, err %v", projects, err)
			}
			if !strings.Contains(output, "No build setup or automated agent task was started") || strings.Contains(output, "set a mode") {
				t.Errorf("create-only summary = %s", output)
			}
			if template != "blank" {
				instructions, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
				if err != nil {
					t.Fatal(err)
				}
				for _, banned := range []string{"Build & Run", "Code style", "Conventional Commits", "go test", "npm", "pytest", "swift build", "health --apply"} {
					if strings.Contains(string(instructions), banned) {
						t.Errorf("workspace instructions include coding boilerplate %q", banned)
					}
				}
				for _, provider := range []string{"CLAUDE.md", "GEMINI.md"} {
					pointer, err := os.ReadFile(filepath.Join(dir, provider))
					if err != nil || !strings.Contains(string(pointer), "[AGENTS.md](AGENTS.md)") {
						t.Errorf("%s does not delegate shared neutral instructions", provider)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
				t.Fatalf("local git init missing: %v", err)
			}
			if err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD").Run(); err == nil {
				t.Error("create-only workspace unexpectedly has a commit")
			}
			if remotes, err := exec.Command("git", "-C", dir, "remote").Output(); err != nil || len(remotes) != 0 {
				t.Errorf("unexpected git remotes: %s (%v)", remotes, err)
			}
		})
	}
}

func TestNewWorkspaceListAndHelp(t *testing.T) {
	for _, args := range [][]string{{"new", "--list"}, {"new", "--help"}} {
		code, output := execVerb(t, args...)
		if code != 0 {
			t.Fatalf("%v: %d: %s", args, code, output)
		}
		for _, template := range []string{"documents", "simple", "blank", "bare", "rust"} {
			if !strings.Contains(output, template) {
				t.Errorf("%v output missing %q", args, template)
			}
		}
	}
}

func TestNewWorkspaceForcePreservesExistingFiles(t *testing.T) {
	for _, template := range []string{"documents", "simple", "blank"} {
		t.Run(template, func(t *testing.T) {
			isolateWorkspaceRegistry(t)
			dir := t.TempDir()
			owned := map[string]string{
				"commandem.toml": "name = \"Owner workspace\"\n# preserved owner metadata\n",
				"README.md":      "My existing draft\n", "AGENTS.md": "My instructions\n",
				"CLAUDE.md": "Existing provider instructions\n", "GEMINI.md": "Existing Gemini instructions\n",
				"notes/README.md": "Existing notes\n", "documents/README.md": "Existing documents\n",
				"references/README.md": "Existing references\n",
			}
			for name, body := range owned {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, output := execVerb(t, "new", "--template="+template, "--force", dir)
			if code != 0 {
				t.Fatalf("new --force = %d: %s", code, output)
			}
			for name, body := range owned {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != body {
					t.Errorf("existing %s changed: %q (%v)", name, got, err)
				}
			}
		})
	}
}

func TestNewWorkspaceRejectsDuplicateProjectNameBeforeCreating(t *testing.T) {
	isolateWorkspaceRegistry(t)
	first := filepath.Join(t.TempDir(), "Shared name")
	if code, output := execVerb(t, "new", "--template=blank", first); code != 0 {
		t.Fatalf("first new = %d: %s", code, output)
	}
	registeredPath := filepath.Join(registry.Dir(), slugFromName("Shared name")+".toml")
	before, err := os.ReadFile(registeredPath)
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(t.TempDir(), "Shared name")
	code, output := execVerb(t, "new", "--template=documents", "--force", second)
	if code != 1 || !strings.Contains(output, "already registered") {
		t.Fatalf("duplicate new = %d: %s", code, output)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Errorf("conflicting destination was created: %v", err)
	}
	after, err := os.ReadFile(registeredPath)
	if err != nil || string(after) != string(before) {
		t.Error("duplicate attempt rewrote original registry entry")
	}
}

func TestNewWorkspaceForcePreservesExistingRegistration(t *testing.T) {
	isolateWorkspaceRegistry(t)
	dir := filepath.Join(t.TempDir(), "Existing workspace")
	if code, output := execVerb(t, "new", "--template=simple", dir); code != 0 {
		t.Fatalf("first new = %d: %s", code, output)
	}
	path := filepath.Join(registry.Dir(), slugFromName(filepath.Base(dir))+".toml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before = append(before, []byte("icon_emoji = \"📄\"\n# Owner's richer registration\n")...)
	if err := os.WriteFile(path, before, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := execVerb(t, "new", "--template=documents", "--force", dir); code != 0 {
		t.Fatalf("force new = %d: %s", code, output)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Error("force creation stripped existing registration fields")
	}
}

func TestNewWorkspaceRejectsCollidingRegistrySlug(t *testing.T) {
	isolateWorkspaceRegistry(t)
	first := filepath.Join(t.TempDir(), "My notes")
	if code, output := execVerb(t, "new", "--template=blank", first); code != 0 {
		t.Fatalf("first new = %d: %s", code, output)
	}
	second := filepath.Join(t.TempDir(), "my-notes")
	if slugFromName(filepath.Base(first)) != slugFromName(filepath.Base(second)) {
		t.Fatal("fixture does not exercise a slug collision")
	}
	code, output := execVerb(t, "new", "--template=simple", second)
	if code != 1 || !strings.Contains(output, "already registered") {
		t.Fatalf("slug collision = %d: %s", code, output)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Errorf("slug collision created destination: %v", err)
	}
}

func TestNewWorkspaceRegistrationFailureReportsPartialCreation(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-denial control requires an unprivileged user")
	}
	isolateWorkspaceRegistry(t)
	if err := os.MkdirAll(registry.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(registry.Dir(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(registry.Dir(), 0o755) })
	dir := filepath.Join(t.TempDir(), "Registration's $(not-a-command) failure")
	code, output := execVerb(t, "new", "--template=blank", dir)
	if code != 1 || !strings.Contains(output, "workspace files created at "+dir) || !strings.Contains(output, "registry registration failed") || !strings.Contains(output, "commandem add") {
		t.Fatalf("registration failure = %d: %s", code, output)
	}
	if got := workspaceFiles(t, dir); !slices.Equal(got, []string{"commandem.toml"}) {
		t.Errorf("partial creation files = %v", got)
	}
	if strings.Contains(output, "commandem: created") {
		t.Error("registration failure reported full success")
	}
	if !strings.Contains(output, "commandem add '"+strings.ReplaceAll(dir, "'", "'\\''")+"'") {
		t.Errorf("recovery path is not shell-literal: %s", output)
	}
}

func TestNewWorkspaceEscapesProjectNames(t *testing.T) {
	for _, name := range []string{"Quotes \" and slash \\", "line\nbreak", "tab\there", "accent é and 文", "control\x01"} {
		t.Run(name, func(t *testing.T) {
			isolateWorkspaceRegistry(t)
			dir := filepath.Join(t.TempDir(), name)
			if code, output := execVerb(t, "new", "--template=blank", dir); code != 0 {
				t.Fatalf("escaped new = %d: %s", code, output)
			}
			manifest, err := registry.LoadManifest(dir)
			if err != nil || manifest.Name != name {
				t.Errorf("name roundtrip = %q (%v), want %q", manifest.Name, err, name)
			}
			projects, invalid, err := registry.LoadFromCollect(registry.Dir())
			if err != nil || len(invalid) != 0 || len(projects) != 1 || projects[0].Name != name || projects[0].WorkingDir != dir {
				t.Errorf("registry name roundtrip = %+v; invalid %+v (%v)", projects, invalid, err)
			}
		})
	}
}

func TestWriteIfMissingPreservesDanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "README.md")
	target := "original-missing.md"
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := writeIfMissing(link, []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Errorf("symlink overwritten: %q (%v)", got, err)
	}
}

func TestNewWorkspaceForceRefusesSymlinkedFolders(t *testing.T) {
	for _, template := range []string{"documents", "simple"} {
		t.Run(template, func(t *testing.T) {
			isolateWorkspaceRegistry(t)
			dir := t.TempDir()
			outside := t.TempDir()
			if err := os.Symlink(outside, filepath.Join(dir, "notes")); err != nil {
				t.Fatal(err)
			}
			code, output := execVerb(t, "new", "--template="+template, "--force", dir)
			if code != 1 || !strings.Contains(output, "workspace folders must be directories") {
				t.Fatalf("symlink folder = %d: %s", code, output)
			}
			if got := workspaceFiles(t, outside); len(got) != 0 {
				t.Errorf("external folder changed: %v", got)
			}
			if got, err := os.Readlink(filepath.Join(dir, "notes")); err != nil || got != outside {
				t.Errorf("user symlink changed: %q (%v)", got, err)
			}
		})
	}
}

func TestNewWorkspaceForceRefusesDanglingManifest(t *testing.T) {
	isolateWorkspaceRegistry(t)
	dir := t.TempDir()
	if err := os.Symlink("missing-manifest.toml", filepath.Join(dir, registry.ManifestName)); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "new", "--template=blank", "--force", dir)
	if code != 1 || !strings.Contains(output, "preserve existing manifest") {
		t.Fatalf("dangling manifest = %d: %s", code, output)
	}
	if got, err := os.Readlink(filepath.Join(dir, registry.ManifestName)); err != nil || got != "missing-manifest.toml" {
		t.Errorf("user manifest symlink changed: %q (%v)", got, err)
	}
	projects, err := registry.Load()
	if err != nil || len(projects) != 0 {
		t.Errorf("dangling manifest unexpectedly registered: %v (%v)", projects, err)
	}
}

func TestNewExistingDirWithForce(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "existing")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	code, _ := execVerb(t, "new", "--force", "--template=bare", projDir)
	if code != 0 {
		t.Fatalf("cmdNew --force returned %d, want 0", code)
	}

	if _, err := os.Stat(filepath.Join(projDir, "commandem.toml")); err != nil {
		t.Errorf("commandem.toml not created with --force: %v", err)
	}
}

func TestNewExistingDirWithoutForceErrors(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "existing")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	code, _ := execVerb(t, "new", "--template=bare", projDir)
	if code != 1 {
		t.Fatalf("cmdNew without --force returned %d, want 1", code)
	}
}
