package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/registry"
)

type importJSONResult struct {
	Candidates []struct {
		WorkingDir   string   `json:"working_dir"`
		SessionCount int      `json:"session_count"`
		Agents       []string `json:"agents"`
	} `json:"candidates"`
	Applied bool `json:"applied"`
}

// importCLI has explicit, invented provider roots and a registry. Its PATH and
// provider override commands are harmless marker-writing fakes, never vendors.
type importCLI struct {
	*cli
	env        []string
	state      string
	launchMark string
	fake       string
}

func newImportCLI(t *testing.T) *importCLI {
	t.Helper()
	c := newCLI(t)
	if strings.HasPrefix(c.home, "/tmp/") || strings.HasPrefix(c.home, "/private/tmp/") {
		t.Skip("agent discovery deliberately excludes projects beneath /tmp")
	}
	state := filepath.Join(c.home, "commandem-state")
	fakeDir := filepath.Join(c.home, "fake-bin")
	if err := os.MkdirAll(fakeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(c.home, "unexpected-launch")
	for _, name := range []string{"claude", "codex", "gemini", "open", "osascript", "commandem-generate", "commandem-embed"} {
		path := filepath.Join(fakeDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'launched\\n' >> \"$IMPORT_LAUNCH_MARK\"\nexit 99\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	fake := filepath.Join(fakeDir, "claude")
	return &importCLI{cli: c, state: state, launchMark: mark, fake: fake, env: []string{
		"COMMANDEM_HOME=" + state,
		"COMMANDEM_NO_DOTENV=1",
		"CLAUDE_CONFIG_DIR=" + filepath.Join(c.home, ".claude"),
		"CODEX_HOME=" + filepath.Join(c.home, ".codex"),
		"GEMINI_CLI_HOME=" + c.home,
		"PATH=" + fakeDir,
		"COMMANDEM_CLAUDE_BIN=" + fake,
		"IMPORT_LAUNCH_MARK=" + mark,
	}}
}

func (c *importCLI) runImport(args ...string) (string, string, int) {
	c.t.Helper()
	c.t.Logf("real CLI delivery: import %s; HOME/provider roots/registry are fixture-owned", strings.Join(args, " "))
	command := exec.Command(binPath, append([]string{"import"}, args...)...)
	command.Dir = c.home
	command.Env = append([]string{"HOME=" + c.home}, c.env...)
	var output, stderr bytes.Buffer
	command.Stdout, command.Stderr = &output, &stderr
	code := 0
	if err := command.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			c.t.Fatalf("real import CLI failed to run: %v", err)
		}
	}
	return output.String(), stderr.String(), code
}

func (c *importCLI) project(rel string, sessions int) string {
	c.t.Helper()
	repo := filepath.Join(c.home, "Code", rel)
	if err := os.MkdirAll(repo, 0o700); err != nil {
		c.t.Fatal(err)
	}
	writeF(c.t, filepath.Join(repo, "source.txt"), "synthetic project content\n")
	for i := 0; i < sessions; i++ {
		c.seedClaudeSession(repo, fmt.Sprintf("synthetic-%d", i))
	}
	return repo
}

func decodeImportJSON(t *testing.T, output string) importJSONResult {
	t.Helper()
	var result importJSONResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode import JSON: %v\n%s", err, output)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &fields); err != nil || len(fields) != 2 || fields["candidates"] == nil || fields["applied"] == nil || result.Candidates == nil {
		t.Fatalf("changed import success contract or null candidates: %s", output)
	}
	return result
}

func importTreeBytes(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if os.IsNotExist(err) && path == dir {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			files[path] = []byte(target)
			return nil
		}
		files[path], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func (c *importCLI) assertNoLaunch() {
	c.t.Helper()
	if _, err := os.Stat(c.launchMark); !os.IsNotExist(err) {
		c.t.Fatalf("import launched a pinned provider/app command: %v", err)
	}
}

func (c *importCLI) registryEntry(name, repo string) []byte {
	c.t.Helper()
	path := filepath.Join(c.state, "projects", registry.Slug(name)+".toml")
	raw, err := os.ReadFile(path)
	if err != nil {
		c.t.Fatalf("JSON/text apply expected registry entry %q: %v", name, err)
	}
	var cfg struct {
		Name           string `toml:"name"`
		WorkingDir     string `toml:"working_dir"`
		CheckCommand   string `toml:"check_command"`
		ProcessPattern string `toml:"process_pattern"`
		RunCommand     string `toml:"run_command"`
		DeployCommand  string `toml:"deploy_command"`
	}
	if _, err := toml.Decode(string(raw), &cfg); err != nil {
		c.t.Fatalf("decode actual registry entry: %v", err)
	}
	wd := cfg.WorkingDir
	if strings.HasPrefix(wd, "~/") {
		wd = filepath.Join(c.home, strings.TrimPrefix(wd, "~/"))
	}
	if cfg.Name != name || wd != repo || cfg.CheckCommand != "" || cfg.ProcessPattern != "" || cfg.RunCommand != "" || cfg.DeployCommand != "" {
		c.t.Fatalf("registry read-back did not preserve observe-only identity: %#v", cfg)
	}
	return raw
}

func TestImportJSONApplyRegistersAndRepeats(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	repo := c.project("json-demo", 1)
	beforeSource := importTreeBytes(t, filepath.Join(c.home, "Code"))
	beforeHistory := importTreeBytes(t, filepath.Join(c.home, ".claude"))
	output, stderr, code := c.runImport("--apply", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("JSON apply exit=%d stderr=%q output=%q", code, stderr, output)
	}
	result := decodeImportJSON(t, output)
	if !result.Applied || len(result.Candidates) != 1 || result.Candidates[0].WorkingDir != repo || result.Candidates[0].SessionCount != 1 || !reflect.DeepEqual(result.Candidates[0].Agents, []string{"claude"}) {
		t.Fatalf("fixture was not discovered before JSON apply: %s", output)
	}
	t.Log("delivery confirmed: synthetic cwd discovered and applied=true emitted; checking registry independently")
	c.registryEntry("json-demo", repo)
	beforeRegistry := importTreeBytes(t, filepath.Join(c.state, "projects"))
	output, stderr, code = c.runImport("--apply", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("repeated JSON apply exit=%d stderr=%q", code, stderr)
	}
	result = decodeImportJSON(t, output)
	if !result.Applied || len(result.Candidates) != 0 || !reflect.DeepEqual(beforeRegistry, importTreeBytes(t, filepath.Join(c.state, "projects"))) {
		t.Fatalf("repeated apply rewrote or duplicated registry entries: %s", output)
	}
	if !reflect.DeepEqual(beforeSource, importTreeBytes(t, filepath.Join(c.home, "Code"))) || !reflect.DeepEqual(beforeHistory, importTreeBytes(t, filepath.Join(c.home, ".claude"))) {
		t.Fatal("import changed project or provider source bytes")
	}
	c.assertNoLaunch()
}

func TestImportPreviewAndTextApply(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	repo := c.project("text-demo", 1)
	beforeSource := importTreeBytes(t, filepath.Join(c.home, "Code"))
	beforeHistory := importTreeBytes(t, filepath.Join(c.home, ".claude"))
	assertSourcesUnchanged := func() {
		t.Helper()
		if !reflect.DeepEqual(beforeSource, importTreeBytes(t, filepath.Join(c.home, "Code"))) || !reflect.DeepEqual(beforeHistory, importTreeBytes(t, filepath.Join(c.home, ".claude"))) {
			t.Fatal("preview/text apply changed project or provider source bytes")
		}
		c.assertNoLaunch()
	}
	for _, args := range [][]string{{"--json"}, {}} {
		output, stderr, code := c.runImport(args...)
		if code != 0 || stderr != "" {
			t.Fatalf("preview %v exit=%d stderr=%q", args, code, stderr)
		}
		if len(args) > 0 {
			result := decodeImportJSON(t, output)
			if result.Applied || len(result.Candidates) != 1 || result.Candidates[0].WorkingDir != repo {
				t.Fatalf("bad preview: %s", output)
			}
		} else if !strings.Contains(output, "text-demo") || !strings.Contains(output, "dry run") {
			t.Fatalf("text preview missed fixture or dry-run context: %s", output)
		}
		if _, err := os.Stat(filepath.Join(c.state, "projects")); !os.IsNotExist(err) {
			t.Fatalf("preview created registry: %v", err)
		}
		assertSourcesUnchanged()
	}
	output, stderr, code := c.runImport("--apply")
	if code != 0 || stderr != "" || !strings.Contains(output, "imported 1 project(s)") {
		t.Fatalf("text apply exit=%d stderr=%q output=%q", code, stderr, output)
	}
	c.registryEntry("text-demo", repo)
	assertSourcesUnchanged()
	beforeRegistry := importTreeBytes(t, filepath.Join(c.state, "projects"))
	for _, args := range [][]string{{"--json"}, {"--apply"}, {}} {
		output, stderr, code := c.runImport(args...)
		if code != 0 || stderr != "" || !reflect.DeepEqual(beforeRegistry, importTreeBytes(t, filepath.Join(c.state, "projects"))) {
			t.Fatalf("empty import %v exit=%d stderr=%q rewrote registry", args, code, stderr)
		}
		if len(args) > 0 && args[0] == "--json" {
			result := decodeImportJSON(t, output)
			if result.Applied || len(result.Candidates) != 0 {
				t.Fatalf("empty preview contract: %s", output)
			}
		}
		assertSourcesUnchanged()
	}
}

func TestImportLaunchDetectorControl(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	child := exec.Command(c.fake)
	child.Env = []string{"IMPORT_LAUNCH_MARK=" + c.launchMark}
	if err := child.Run(); err == nil {
		t.Fatal("marker fake should exit with its distinctive failure")
	}
	marker, err := os.ReadFile(c.launchMark)
	if err != nil || !bytes.Equal(marker, []byte("launched\n")) {
		t.Fatalf("no-launch detector did not observe a real harmless child: marker=%q err=%v", marker, err)
	}
}

func TestImportRefusesExistingBasenameCollision(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	original := c.project("first/same-demo", 1)
	if output, stderr, code := c.runImport("--apply"); code != 0 {
		t.Fatalf("seed text apply exit=%d stderr=%q output=%q", code, stderr, output)
	}
	c.registryEntry("same-demo", original)
	beforeRegistry := importTreeBytes(t, filepath.Join(c.state, "projects"))
	c.project("second/same-demo", 2)
	c.project("safe-demo", 3)
	for _, args := range [][]string{{"--apply"}, {"--apply", "--json"}} {
		output, stderr, code := c.runImport(args...)
		if code == 0 {
			current := importTreeBytes(t, filepath.Join(c.state, "projects"))
			t.Fatalf("existing basename collision accepted exit=0; original registry preserved=%t; output=%q stderr=%q", reflect.DeepEqual(beforeRegistry, current), output, stderr)
		}
		if !strings.Contains(stderr, "collision") || output != "" || !reflect.DeepEqual(beforeRegistry, importTreeBytes(t, filepath.Join(c.state, "projects"))) {
			t.Fatalf("collision did not refuse before all writes: exit=%d stdout=%q stderr=%q", code, output, stderr)
		}
	}
	c.assertNoLaunch()
}

func TestImportRefusesSlugCollisions(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"existing-alias", "existing-name-with-drifted-file", "within-batch"} {
		t.Run(mode, func(t *testing.T) {
			c := newImportCLI(t)
			original := c.project("first/Demo Alias", 1)
			if mode != "within-batch" {
				if output, stderr, code := c.runImport("--apply"); code != 0 {
					t.Fatalf("seed text apply exit=%d stderr=%q output=%q", code, stderr, output)
				}
				c.registryEntry("Demo Alias", original)
				if mode == "existing-name-with-drifted-file" {
					base := filepath.Join(c.state, "projects")
					if err := os.Rename(filepath.Join(base, "demo-alias.toml"), filepath.Join(base, "old-filename.toml")); err != nil {
						t.Fatal(err)
					}
				}
			}
			c.project("second/demo_alias", 2)
			c.project("safe-demo", 3)
			before := importTreeBytes(t, filepath.Join(c.state, "projects"))
			for _, args := range [][]string{{"--apply", "--json"}, {"--apply"}} {
				output, stderr, code := c.runImport(args...)
				if code != 1 || output != "" || !strings.Contains(stderr, "collision") || !reflect.DeepEqual(before, importTreeBytes(t, filepath.Join(c.state, "projects"))) {
					t.Fatalf("%s accepted or changed a slug collision: exit=%d stdout=%q stderr=%q", mode, code, output, stderr)
				}
			}
			c.assertNoLaunch()
		})
	}
}

func TestImportRefusesOccupiedTargets(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"invalid-toml", "drifted-name", "directory", "dangling-symlink"} {
		t.Run(kind, func(t *testing.T) {
			c := newImportCLI(t)
			repo := c.project("occupied-demo", 1)
			c.project("safe-demo", 2)
			projects := filepath.Join(c.state, "projects")
			if err := os.MkdirAll(projects, 0o700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(projects, "occupied-demo.toml")
			switch kind {
			case "invalid-toml":
				writeF(t, target, "synthetic invalid TOML, preserve these bytes\n")
			case "drifted-name":
				writeF(t, target, fmt.Sprintf("name = \"other-project\"\nworking_dir = %q\n", filepath.Join(c.home, "elsewhere")))
			case "directory":
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
			case "dangling-symlink":
				if err := os.Symlink(filepath.Join(c.home, "missing-owned-target"), target); err != nil {
					t.Fatal(err)
				}
			}
			before := importTreeBytes(t, projects)
			beforeTarget, err := os.Lstat(target)
			if err != nil {
				t.Fatal(err)
			}
			output, stderr, code := c.runImport("--apply", "--json")
			if code != 1 || output != "" || !strings.Contains(stderr, "collision") || !strings.Contains(stderr, repo) || !reflect.DeepEqual(before, importTreeBytes(t, projects)) {
				t.Fatalf("%s occupied target not preserved/refused: exit=%d stdout=%q stderr=%q", kind, code, output, stderr)
			}
			afterTarget, err := os.Lstat(target)
			if err != nil || !os.SameFile(beforeTarget, afterTarget) {
				t.Fatalf("occupied target was replaced: %v", err)
			}
			c.assertNoLaunch()
		})
	}
}

func TestImportRegistrationFailureIsTruthful(t *testing.T) {
	t.Parallel()
	for _, jsonOut := range []bool{true, false} {
		for _, partial := range []bool{true, false} {
			t.Run(fmt.Sprintf("json=%t/partial=%t", jsonOut, partial), func(t *testing.T) {
				c := newImportCLI(t)
				if partial {
					c.project("earlier-demo", 2)
				}
				blocked := c.project("blocked-demo", 1)
				// Test-only fault seam in store.WriteAtomic (the old fixed
				// .tmp name no longer exists, so a blocking directory cannot work).
				faultEnv := "COMMANDEM_TEST_FAIL_ATOMIC_WRITE=blocked-demo.toml"
				c.env = append(c.env, faultEnv)
				beforeHistory := importTreeBytes(t, filepath.Join(c.home, ".claude"))
				beforeSource := importTreeBytes(t, filepath.Join(c.home, "Code"))
				args := []string{"--apply"}
				if jsonOut {
					args = append(args, "--json")
				}
				output, stderr, code := c.runImport(args...)
				counts := "registered 0 of 1 project(s); 1 failed"
				if partial {
					counts = "registered 1 of 2 project(s); 1 failed"
					c.registryEntry("earlier-demo", filepath.Join(c.home, "Code", "earlier-demo"))
				}
				if code != 1 || output != "" || !strings.Contains(stderr, "could not import blocked-demo") || !strings.Contains(stderr, counts) || !strings.Contains(stderr, "no rollback was performed") {
					t.Fatalf("registration failure was hidden or claimed success: exit=%d stdout=%q stderr=%q", code, output, stderr)
				}
				if _, err := os.Stat(filepath.Join(c.state, "projects", "blocked-demo.toml")); !os.IsNotExist(err) {
					t.Fatalf("failed registration produced a final entry: %v", err)
				}
				if !reflect.DeepEqual(beforeHistory, importTreeBytes(t, filepath.Join(c.home, ".claude"))) || !reflect.DeepEqual(beforeSource, importTreeBytes(t, filepath.Join(c.home, "Code"))) {
					t.Fatal("failed apply changed source bytes")
				}
				// Removing only the owned fault permits retry; earlier success is
				// filtered by cwd and must not be rewritten or counted again.
				before := importTreeBytes(t, filepath.Join(c.state, "projects"))
				c.env = c.env[:len(c.env)-1]
				output, stderr, code = c.runImport("--apply", "--json")
				if code != 0 || stderr != "" {
					t.Fatalf("retry after owned fault removal exit=%d stderr=%q", code, stderr)
				}
				result := decodeImportJSON(t, output)
				if !result.Applied || len(result.Candidates) != 1 || result.Candidates[0].WorkingDir != blocked {
					t.Fatalf("retry did not isolate the failed candidate: %s", output)
				}
				c.registryEntry("blocked-demo", blocked)
				if partial {
					path := filepath.Join(c.state, "projects", "earlier-demo.toml")
					if !bytes.Equal(before[path], importTreeBytes(t, filepath.Join(c.state, "projects"))[path]) {
						t.Fatal("retry rewrote the earlier successful entry")
					}
				}
				c.assertNoLaunch()
			})
		}
	}
}

func TestImportRegistryReadFailureRefuses(t *testing.T) {
	t.Parallel()
	c := newImportCLI(t)
	c.project("read-failure-demo", 1)
	if err := os.MkdirAll(c.state, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(c.state, "projects")
	want := []byte("synthetic registry-path fault; preserve\n")
	if err := os.WriteFile(target, want, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--json"}, {}, {"--apply", "--json"}, {"--apply"}} {
		output, stderr, code := c.runImport(args...)
		got, err := os.ReadFile(target)
		if code != 1 || output != "" || !strings.Contains(stderr, "without reading the existing registry") || err != nil || !bytes.Equal(got, want) {
			t.Fatalf("registry read failure ignored or mutated: exit=%d stdout=%q stderr=%q readerr=%v", code, output, stderr, err)
		}
	}
	c.assertNoLaunch()
}

func TestImportInvalidDestinationRefusesBeforeWrites(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"---", strings.Repeat("a", 255)} {
		t.Run(fmt.Sprintf("name-length-%d", len(name)), func(t *testing.T) {
			c := newImportCLI(t)
			repo := c.project(name, 0)
			// Codex records cwd in a fixed-name file, avoiding Claude's lossy
			// encoded directory name exceeding the platform's filename cap.
			c.seedCodexSession(repo, "synthetic-destination")
			c.project("safe-demo", 2)
			if len(name) == 255 {
				// With an absent parent, Lstat stops at ENOENT and cannot
				// deliver the filename-limit error this control must exercise.
				projects := filepath.Join(c.state, "projects")
				if err := os.MkdirAll(projects, 0o700); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(filepath.Join(projects, registry.Slug(name)+".toml")); err == nil || os.IsNotExist(err) {
					t.Fatalf("unexpected-stat-error fixture was not delivered: %v", err)
				} else {
					t.Logf("delivery confirmed: owned destination Lstat fails before the CLI with %v", err)
				}
			}
			output, stderr, code := c.runImport("--apply", "--json")
			want := "empty registry slug"
			if len(name) == 255 {
				want = "cannot inspect import destination"
			}
			if code != 1 || output != "" || !strings.Contains(stderr, want) || len(importTreeBytes(t, filepath.Join(c.state, "projects"))) != 0 {
				t.Fatalf("invalid destination was admitted or wrote safe candidate: exit=%d stdout=%q stderr=%q", code, output, stderr)
			}
			c.assertNoLaunch()
		})
	}
}
