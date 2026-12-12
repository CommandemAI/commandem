package main

// `commandem new` bootstraps a local project directory. Language templates
// include coding configuration; documents/simple/blank stay create-only and
// do not add a language toolchain, checks, commits, or remote configuration.
// After scaffolding, it registers the project via the same path as
// `commandem add` so the project appears in `commandem status` immediately.

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/registry"

	"github.com/CommandemAI/commandem/internal/scaffold"
	"github.com/CommandemAI/commandem/internal/store"
)

// templateNames is the ordered list of available templates.
var templateNames = []string{"documents", "simple", "blank", "bare", "go", "python", "node", "swift", "rust"}

// templates maps template name to its scaffold function.
var templates = map[string]func(dir, name string) error{
	"documents": scaffoldDocuments,
	"simple":    scaffoldSimple,
	"blank":     scaffoldBlank,
	"bare":      scaffoldBare,
	"go":        scaffoldGo,
	"python":    scaffoldPython,
	"rust":      scaffoldRust,
	"node":      scaffoldNode,
	"swift":     scaffoldSwift,
}

func cmdNew(cmd *cobra.Command, args []string) int {
	tmpl, _ := cmd.Flags().GetString("template")
	force, _ := cmd.Flags().GetBool("force")
	list, _ := cmd.Flags().GetBool("list")

	if list {
		fmt.Println("Built-in templates (scaffold a minimal project):")
		for _, n := range templateNames {
			fmt.Printf("  %-16s %s\n", n, templateDesc(n))
		}
		fmt.Println("\nGitHub starters (clone an open-source template):")
		for _, s := range scaffold.Starters {
			fmt.Printf("  %-16s %s\n", s.Alias, s.Desc)
		}
		fmt.Println("\nOr any repo: commandem new <name> --template owner/repo[/subdir][@ref]")
		return 0
	}

	if len(args) != 1 {
		fmt.Fprintln(os.Stderr,
			"commandem: `commandem new` requires a project name.")
		return 2
	}
	name := args[0]

	// A curated alias or a GitHub spec (owner/repo, detected by a slash) routes
	// to the template fetcher; a bare builtin name uses the local scaffold.
	spec := tmpl
	if s, ok := scaffold.StarterSpec(tmpl); ok {
		spec = s
	}
	if ghSpec, ok := scaffold.ParseGitHubSpec(spec); ok {
		return newFromGitHub(name, ghSpec, force)
	}

	if _, ok := templates[tmpl]; !ok {
		fmt.Fprintf(os.Stderr,
			"commandem: unknown template %q (available: %s).\n",
			tmpl, strings.Join(templateNames, ", "))
		return 2
	}

	dir, err := filepath.Abs(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	projName := filepath.Base(dir)
	workspaceTemplate := tmpl == "documents" || tmpl == "simple" || tmpl == "blank"
	alreadyRegistered := false
	if workspaceTemplate {
		if _, manifestStatErr := os.Lstat(filepath.Join(dir, registry.ManifestName)); manifestStatErr == nil {
			manifest, manifestErr := registry.LoadManifest(dir)
			if manifestErr != nil {
				fmt.Fprintf(os.Stderr, "commandem: preserve existing manifest: %v\n", manifestErr)
				return 1
			}
			if filepath.Clean(manifest.WorkingDir) != filepath.Clean(dir) {
				fmt.Fprintln(os.Stderr, "commandem: existing manifest points to a different directory. Use commandem add to adopt it.")
				return 1
			}
			projName = manifest.Name
		} else if !os.IsNotExist(manifestStatErr) {
			fmt.Fprintf(os.Stderr, "commandem: inspect existing manifest: %v\n", manifestStatErr)
			return 1
		}
		alreadyRegistered, err = workspaceRegistrationPreflight(projName, dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot register workspace: %v\n", err)
			return 1
		}
	}

	// Check if directory already exists.
	if info, statErr := os.Stat(dir); statErr == nil {
		if !info.IsDir() {
			fmt.Fprintf(os.Stderr,
				"commandem: %s exists and is not a directory.\n", dir)
			return 1
		}
		if !force {
			fmt.Fprintf(os.Stderr,
				"commandem: %s already exists (use --force to proceed).\n", dir)
			return 1
		}
	}

	// Create directory.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create directory: %v\n", err)
		return 1
	}

	// Git init (skip if .git already exists). --initial-branch=main keeps
	// every scaffolded project on the trunk-based convention this repo's
	// own commit conventions document, regardless of the invoking
	// machine's init.defaultBranch.
	gitPath := filepath.Join(dir, ".git")
	if _, err := os.Stat(gitPath); err != nil {
		execCmd := exec.Command("git", "init", "--initial-branch=main", dir)
		execCmd.Stdout = os.Stderr
		execCmd.Stderr = os.Stderr
		if err := execCmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: git init failed: %v\n", err)
			return 1
		}
	}

	// Run the template scaffold.
	if err := templates[tmpl](dir, projName); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: scaffold failed: %v\n", err)
		return 1
	}

	// A coding template (not a documents/simple/blank workspace) should
	// start compliant with commandem's own engineering-hygiene bar, not
	// just scaffolded: apply every auto-fixable `commandem health`
	// finding, then make the first commit with a Conventional Commits
	// message (owner ask 2026-10-27; see applyFixableHealthFindings for
	// why this runs in two passes around the commit).
	if !workspaceTemplate {
		applyFixableHealthFindings(projName, dir, false)
		gitInitCommit(dir, conventionalInitialCommitMessage(projName, ""))
		applyFixableHealthFindings(projName, dir, true)
	}

	// Register in commandem's central registry (minimal, like scan).
	if !alreadyRegistered {
		var registrationErr error
		if workspaceTemplate {
			registrationErr = registerWorkspace(projName, dir)
		} else {
			registrationErr = registerMinimal(projName, dir, "")
		}
		if err := registrationErr; err != nil {
			if workspaceTemplate {
				fmt.Fprintf(os.Stderr, "commandem: workspace files created at %s, but registry registration failed: %v\n", dir, err)
				recoveryPath := "'" + strings.ReplaceAll(dir, "'", "'\\''") + "'"
				fmt.Fprintf(os.Stderr, "commandem: files are preserved. After fixing the registry, run: commandem add %s\n", recoveryPath)
				return 1
			}
			fmt.Fprintf(os.Stderr,
				"commandem: registered locally but failed to add to registry: %v\n", err)
			fmt.Fprintln(os.Stderr,
				"commandem: run `commandem add` manually after configuring a mode.")
			// Not fatal; the files are already on disk.
		}
	}

	// Summary.
	fmt.Printf("\ncommandem: created %s (template: %s)\n", dir, tmpl)
	fmt.Println("  Files:")
	for _, f := range filesCreated(dir, projName) {
		rel, _ := filepath.Rel(dir, f)
		if rel == "" {
			rel = f
		}
		fmt.Printf("    %s\n", rel)
	}
	fmt.Println("\nNext steps:")
	if workspaceTemplate {
		fmt.Println("  Open Files to add or edit your content, or Chat to work with an agent.")
		fmt.Println("  No build setup or automated agent task was started.")
		return 0
	}
	fmt.Printf("  cd %s\n", name)
	fmt.Println("  Edit commandem.toml to set a mode (check_command or process_pattern).")
	fmt.Println("  Then: commandem add .")
	return 0
}

// registerWorkspace uses the same TOML encoder as the workspace manifest.
// Go's %q can emit escapes (such as \x01) that TOML does not accept.
func registerWorkspace(name, dir string) error {
	var content strings.Builder
	if err := toml.NewEncoder(&content).Encode(struct {
		Name       string `toml:"name"`
		WorkingDir string `toml:"working_dir"`
	}{Name: name, WorkingDir: dir}); err != nil {
		return fmt.Errorf("encode workspace registration: %w", err)
	}
	registryDir := registry.Dir()
	if registryDir == "" {
		return fmt.Errorf("could not resolve registry directory")
	}
	if err := os.MkdirAll(registryDir, 0o755); err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(registryDir, slugFromName(name)+".toml"), []byte(content.String()), 0o644)
}

// workspaceRegistrationPreflight prevents create-only templates from repointing
// an existing project or overwriting its richer registry configuration. It
// runs before directory creation so a conflicting name leaves no partial tree.
func workspaceRegistrationPreflight(name, dir string) (bool, error) {
	projects, _, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		return false, err
	}
	registrationPath := filepath.Join(registry.Dir(), slugFromName(name)+".toml")
	for _, project := range projects {
		if !strings.EqualFold(project.Name, name) && project.ConfigPath != registrationPath {
			continue
		}
		if filepath.Clean(project.WorkingDir) != filepath.Clean(dir) {
			return false, fmt.Errorf("project name %q is already registered at %s. Choose another name", name, project.WorkingDir)
		}
		return true, nil
	}
	if _, err := os.Lstat(registrationPath); err == nil {
		return false, fmt.Errorf("registry entry %s already exists and cannot be safely replaced", registrationPath)
	} else if !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}

// newFromGitHub scaffolds a project from a GitHub template (degit-style: the
// tarball snapshot, no history), then adds commandem.toml + CLAUDE.md (if the
// template lacks them), a fresh git repo with one commit, and registers it.
func newFromGitHub(name string, sp scaffold.Spec, force bool) int {
	dir, err := filepath.Abs(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	projName := filepath.Base(dir)

	if info, statErr := os.Stat(dir); statErr == nil {
		if !info.IsDir() {
			fmt.Fprintf(os.Stderr, "commandem: %s exists and is not a directory.\n", dir)
			return 1
		}
		if !force && !dirEmpty(dir) {
			fmt.Fprintf(os.Stderr, "commandem: %s already exists and is not empty (use --force).\n", dir)
			return 1
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create directory: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	fmt.Fprintf(os.Stderr, "commandem: fetching template %s ...\n", sp)
	if err := scaffold.Fetch(ctx, sp, dir, githubTemplateToken()); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// commandem needs a manifest to track the project; add it + a CLAUDE.md
	// only if the template didn't ship them (never clobber the template's files).
	_ = writeIfMissing(filepath.Join(dir, registry.ManifestName), []byte(manifestForNew(projName, dir)))
	_ = writeIfMissing(filepath.Join(dir, "CLAUDE.md"), []byte(claudeMDStarter(projName)))

	// Git init happens inside gitInitCommit (scaffold.Fetch writes no .git);
	// apply the same auto-fixable health compliance bare/go/etc. get, around
	// the first commit (see applyFixableHealthFindings for the two-pass
	// rationale), and keep the first commit's message Conventional Commits
	// rather than the free-text "Initial commit from template ..." this used
	// to write.
	applyFixableHealthFindings(projName, dir, false)
	gitInitCommit(dir, conventionalInitialCommitMessage(projName, sp.String()))
	applyFixableHealthFindings(projName, dir, true)

	if err := registerMinimal(projName, dir, ""); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: registered locally but failed to add to registry: %v\n", err)
	}

	fmt.Printf("\ncommandem: created %s from template %s\n", dir, sp)
	fmt.Println("\nNext steps:")
	fmt.Printf("  cd %s\n", name)
	fmt.Println("  Read the template's README for its own setup (install deps, run dev server).")
	fmt.Println("  Edit commandem.toml to set check_command / run_command, then: commandem add .")
	return 0
}

// dirEmpty reports whether dir has no entries.
func dirEmpty(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err == io.EOF
}

// gitInitCommit makes dir a fresh git repo with one commit (best-effort -- the
// commit is skipped silently if git has no user identity configured).
func gitInitCommit(dir, msg string) {
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = dir
		_ = c.Run()
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		run("init", "--initial-branch=main")
	}
	run("add", "-A")
	run("commit", "-m", msg)
}

// conventionalInitialCommitMessage is the Conventional Commits message for a
// freshly scaffolded project's first commit (owner ask 2026-10-27: a project
// commandem creates must start compliant with commandem's own commit
// convention, not the free-text "Initial commit from template ..." this used
// to write for a GitHub starter, or no commit at all for a builtin template).
// templateLabel is empty for a builtin template, else the GitHub spec string.
func conventionalInitialCommitMessage(name, templateLabel string) string {
	if templateLabel == "" {
		return fmt.Sprintf("chore: initialize %s", name)
	}
	return fmt.Sprintf("chore: initialize %s from %s", name, templateLabel)
}

// gitHookTouchingHealthChecks names the `commandem health` findings whose
// fix writes only into .git/hooks (never a git-tracked file): installing a
// pre-commit config or a managed hook script. Applying them is deliberately
// deferred to AFTER the first commit (applyFixableHealthFindings's second
// pass), for two reasons. First, correctness: the fix never dirties the
// working tree (`.git/` is never part of `git status`), so no second commit
// is needed to keep `git_clean` passing. Second, and more importantly,
// safety: installing these hooks BEFORE the first commit would make that
// very commit the hook's first real invocation -- for Python specifically,
// `pre-commit`'s remote ruff hook fetches its environment from GitHub on
// first run, and for go/rust/swift the hook actually compiles the project.
// Project *creation* must never silently require network or spend real
// compile time; a later commit the user makes deliberately (with network
// and time available) is the right place for a hook to first execute.
var gitHookTouchingHealthChecks = map[string]bool{
	"pre_commit_hooks":     true,
	"roadmap_push_binding": true,
	"memory_capture_hook":  true,
	"ticket_stamp_hook":    true,
}

// applyFixableHealthFindings runs `commandem health`'s checks against a
// freshly scaffolded project and applies every auto-fixable finding via the
// same internal/health logic `commandem health --apply` uses -- reused, not
// duplicated, so a fix for one never drifts from the fix for the other.
// onlyGitHookTouching selects which half of gitHookTouchingHealthChecks to
// apply (see its doc comment for why the split exists and why it is safe:
// every other fixable finding -- commandem.toml roadmap seeding, the brief's
// managed CLAUDE.md block, .gitignore patterns, a missing linter config --
// only ever writes a git-tracked file, so applying those before the first
// commit means they land IN it). Best-effort and silent-degrade by
// construction: health.ApplyFix already reports a failed fix (e.g. a missing
// `pre-commit` binary) to stderr and returns false without erroring, so a
// fix that cannot be applied here never fails project creation -- it is
// just a finding the project still carries, same as any project a human
// scaffolded by hand.
func applyFixableHealthFindings(name, workingDir string, onlyGitHookTouching bool) {
	var requestedHooks map[string]bool
	if onlyGitHookTouching {
		requestedHooks = gitHookTouchingHealthChecks
	}
	hp := health.RunProjectChecksWithHooks(registry.ProjectConfig{Name: name, WorkingDir: workingDir}, requestedHooks)
	for i := range hp.Checks {
		c := &hp.Checks[i]
		if !c.Fixable || (c.Status != health.StatusFail && c.Status != health.StatusSkip) {
			continue
		}
		if gitHookTouchingHealthChecks[c.Name] != onlyGitHookTouching {
			continue
		}
		health.ApplyFix(name, workingDir, c)
	}
}

// githubTemplateToken returns a token to authorize a PRIVATE template repo:
// GITHUB_TOKEN, else `gh auth token`. Empty for public repos (no auth needed).
func githubTemplateToken() string {
	if t := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); t != "" {
		return t
	}
	if out, err := exec.Command("gh", "auth", "token").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return ""
}

// filesCreated returns a list of notable files that exist in dir after
// scaffolding, for the summary printout.
func filesCreated(dir, name string) []string {
	candidates := []string{
		registry.ManifestName,
		"README.md",
		"AGENTS.md",
		"CLAUDE.md",
		"GEMINI.md",
		"documents/README.md",
		"notes/README.md",
		"references/README.md",
		".gitignore",
		".pre-commit-config.yaml",
		".swiftlint.yml",
		"go.mod",
		"main.go",
		"main_test.go",
		"pyproject.toml",
		"tests/basic_test.py",
		"package.json",
		"tests/basic.test.js",
		"Cargo.toml",
		"src/main.rs",
		"tests/basic.rs",
		"Package.swift",
		filepath.Join("Sources", name, "main.swift"),
		filepath.Join("Tests", name+"Tests", name+"Tests.swift"),
	}
	var found []string
	for _, c := range candidates {
		p := filepath.Join(dir, c)
		if _, err := os.Stat(p); err == nil {
			found = append(found, p)
		}
	}
	return found
}

func templateDesc(name string) string {
	switch name {
	case "documents":
		return "Documents, notes, and references. No build setup."
	case "simple":
		return "Lightweight workspace with a README and notes. No build setup."
	case "blank":
		return "Empty workspace (commandem.toml + local git metadata only)."
	case "bare":
		return "Minimal coding scaffold (manifest, agent instructions, .gitignore)."
	case "go":
		return "Go project (go.mod, go vet + go test checks)."
	case "python":
		return "Python project (pyproject.toml, ruff + pytest checks)."
	case "node":
		return "Node.js project (package.json, npm test checks)."
	case "swift":
		return "Swift project (Package.swift, swift test checks)."
	case "rust":
		return "Rust project (Cargo.toml, clippy + cargo test checks)."
	default:
		return ""
	}
}

// ----- scaffold helpers ------------------------------------------------

// writeIfMissing writes content to path only if the file does not
// already exist. Returns nil if the file already exists (idempotent).
func writeIfMissing(path string, content []byte) error {
	if _, err := os.Lstat(path); err == nil {
		return nil // already exists, don't clobber
	} else if !os.IsNotExist(err) {
		return err
	}
	return store.WriteAtomic(path, content, 0o644)
}

// scaffoldCommon writes the files shared by every coding template:
// commandem.toml and .gitignore (with the provided gitignore content).
// CLAUDE.md is deliberately NOT written here: `bare` has no real build/test
// command to document (no toolchain is chosen yet) and keeps the generic
// claudeMDStarter placeholder, while each language template writes its own
// tailored CLAUDE.md naming its real commands (see claudeMDStarterForStack) --
// a single shared starter can't do both honestly.
func scaffoldCommon(dir, name, gitignore string) error {
	if err := writeIfMissing(filepath.Join(dir, registry.ManifestName),
		[]byte(manifestForNew(name, dir))); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, ".gitignore"), []byte(gitignore))
}

func scaffoldBare(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "CLAUDE.md"), []byte(claudeMDStarter(name)))
}

// scaffoldBlank deliberately omits README, agent instructions, and tooling.
// working_dir resolves from the manifest location, keeping it portable and
// avoiding a personal absolute path in a document workspace's tracked files.
func scaffoldBlank(dir, name string) error {
	var manifest strings.Builder
	manifest.WriteString("# Local workspace. No checks or background process are configured.\n")
	if err := toml.NewEncoder(&manifest).Encode(struct {
		Name string `toml:"name"`
	}{Name: name}); err != nil {
		return fmt.Errorf("encode workspace manifest: %w", err)
	}
	return writeIfMissing(filepath.Join(dir, registry.ManifestName), []byte(manifest.String()))
}

func scaffoldDocuments(dir, name string) error {
	return scaffoldWorkspace(dir, name, documentsReadme, []workspaceFolder{
		{"documents", "Documents", "Keep drafts and finished documents here. Add the formats that suit your work, such as Markdown, text, PDF, or office documents."},
		{"notes", "Notes", "Capture working notes, questions, and decisions. Link to related documents and references when useful."},
		{"references", "References", "Keep source material and links here. Record a source, date, and any usage restrictions when known; do not invent citations."},
	})
}

func scaffoldSimple(dir, name string) error {
	return scaffoldWorkspace(dir, name, simpleReadme, []workspaceFolder{
		{"notes", "Notes", "Capture working notes, questions, and decisions. Add other files or folders only when your work needs them."},
	})
}

type workspaceFolder struct {
	path, title, guidance string
}

func scaffoldWorkspace(dir, name, readme string, folders []workspaceFolder) error {
	// --force may target a directory with user-owned links. Do not follow a
	// scaffold folder outside that directory or replace an existing file.
	for _, folder := range folders {
		path := filepath.Join(dir, folder.path)
		if info, err := os.Lstat(path); err == nil {
			if !info.IsDir() {
				return fmt.Errorf("preserve existing %s: workspace folders must be directories, not symlinks or files", folder.path)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if err := scaffoldBlank(dir, name); err != nil {
		return err
	}
	for _, file := range []struct{ name, content string }{
		{"README.md", readme},
		{"AGENTS.md", workspaceAgentInstructions},
		{"CLAUDE.md", "# Workspace instructions\n\nRead [AGENTS.md](AGENTS.md) for the shared instructions before changing this workspace.\n"},
		{"GEMINI.md", "# Workspace instructions\n\nRead [AGENTS.md](AGENTS.md) for the shared instructions before changing this workspace.\n"},
	} {
		if err := writeIfMissing(filepath.Join(dir, file.name), []byte(file.content)); err != nil {
			return err
		}
	}
	for _, folder := range folders {
		path := filepath.Join(dir, folder.path)
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		content := "# " + folder.title + "\n\n" + folder.guidance + "\n"
		if err := writeIfMissing(filepath.Join(path, "README.md"), []byte(content)); err != nil {
			return err
		}
	}
	return nil
}

func scaffoldGo(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreGo); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitGo)); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarterForStack(name, goBuildSection, goTestSection, goCodeStyle))); err != nil {
		return err
	}
	mod := fmt.Sprintf("module %s\n\ngo 1.25\n", name)
	if err := writeIfMissing(filepath.Join(dir, "go.mod"), []byte(mod)); err != nil {
		return err
	}
	// `go vet ./...` and `go test ./...` both exit nonzero ("no packages to
	// vet/test") against a go.mod with zero .go files -- a module with no
	// entry point is not actually buildable, the same gap scaffoldRust
	// already guards against for Cargo. main.go + main_test.go close it and
	// give the test_files health check something real to find.
	if err := writeIfMissing(filepath.Join(dir, "main.go"), []byte(goMainStarter)); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "main_test.go"), []byte(goMainTestStarter))
}

func scaffoldRust(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreRust); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitRust)); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarterForStack(name, rustBuildSection, rustTestSection, rustCodeStyle))); err != nil {
		return err
	}
	cargo := fmt.Sprintf(`[package]
name = "%s"
version = "0.1.0"
edition = "2021"

[dependencies]
`, name)
	if err := writeIfMissing(filepath.Join(dir, "Cargo.toml"), []byte(cargo)); err != nil {
		return err
	}
	// Cargo refuses to build without an entry point, so a scaffold that
	// omits src/main.rs is not actually buildable -- the empty-folder
	// failure in a different costume.
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "src", "main.rs"),
		[]byte(fmt.Sprintf("fn main() {\n    println!(\"hello from %s\");\n}\n", name))); err != nil {
		return err
	}
	// An integration test under tests/ so `cargo test` has something real
	// to run (and the test_files health check something real to find --
	// internal/health's test-directory scan now recognizes .rs there).
	if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "tests", "basic.rs"), []byte(rustTestStarter))
}

func scaffoldPython(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignorePython); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitPython)); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarterForStack(name, pythonBuildSection, pythonTestSection, pythonCodeStyle))); err != nil {
		return err
	}
	pyproject := fmt.Sprintf(`[project]
name = "%s"
version = "0.1.0"
requires-python = ">=3.12"
`, name)
	if err := writeIfMissing(filepath.Join(dir, "pyproject.toml"), []byte(pyproject)); err != nil {
		return err
	}
	// A stdlib unittest placeholder -- no package install needed to run it
	// (pytest, if the user later adds it, discovers unittest.TestCase tests
	// natively too), so `test_files` finds something real with zero network.
	if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "tests", "basic_test.py"), []byte(pythonTestStarter))
}

func scaffoldNode(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreNode); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitNode)); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarterForStack(name, nodeBuildSection, nodeTestSection, nodeCodeStyle))); err != nil {
		return err
	}
	pkg := fmt.Sprintf(`{
  "name": "%s",
  "version": "0.1.0",
  "private": true,
  "scripts": {
    "build": "echo \"no build step\" && exit 0",
    "test": "node --test"
  }
}
`, name)
	if err := writeIfMissing(filepath.Join(dir, "package.json"), []byte(pkg)); err != nil {
		return err
	}
	// node's built-in test runner needs no install (and so no network) to
	// actually run `npm test` against this.
	if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "tests", "basic.test.js"), []byte(nodeTestStarter))
}

func scaffoldSwift(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreSwift); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitSwift)); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarterForStack(name, swiftBuildSection, swiftTestSection, swiftCodeStyle))); err != nil {
		return err
	}
	// No standalone linter ships with Swift the way `go vet` ships with Go;
	// a SwiftLint config (even an unconfigured one) is what the
	// linter_configured health check recognizes for this stack.
	if err := writeIfMissing(filepath.Join(dir, ".swiftlint.yml"), []byte(swiftlintStarter)); err != nil {
		return err
	}
	pkg := fmt.Sprintf(`// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "%s",
    targets: [
        .executableTarget(name: "%s"),
        .testTarget(name: "%sTests", dependencies: ["%s"]),
    ]
)
`, name, name, name, name)
	if err := writeIfMissing(filepath.Join(dir, "Package.swift"), []byte(pkg)); err != nil {
		return err
	}
	// The executableTarget above expects Sources/<name>/*.swift by SwiftPM
	// convention; without it the package has no entry point, mirroring the
	// same "not actually buildable" gap scaffoldRust/scaffoldGo guard
	// against for their own toolchains.
	srcDir := filepath.Join(dir, "Sources", name)
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(srcDir, "main.swift"),
		[]byte(fmt.Sprintf("print(\"hello from %s\")\n", name))); err != nil {
		return err
	}
	// A matching test target + a file ending in "Tests.swift" so `swift
	// test` has something real to run and test_files has something real
	// to find.
	testDir := filepath.Join(dir, "Tests", name+"Tests")
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		return err
	}
	// File/directory names and Package.swift's target `name:`/dependency
	// strings may contain a hyphen (an ordinary project name like
	// "my-app"), but `@testable import` and a type name inside the
	// generated .swift SOURCE must be a valid Swift identifier -- SwiftPM
	// itself derives one by replacing each run of invalid characters with
	// "_" (confirmed by a real `swift build && swift test`, 2026-10-27:
	// `swift build` succeeds using the raw hyphenated name as the target's
	// string identifier, but the test target then fails to even compile
	// with "consecutive statements on a line must be separated by ';'" at
	// the `@testable import proj-swift` line).
	testFile := fmt.Sprintf(swiftTestStarter, swiftModuleIdentifier(name))
	return writeIfMissing(filepath.Join(testDir, name+"Tests.swift"), []byte(testFile))
}

// swiftModuleIdentifier sanitizes name into a valid Swift identifier for use
// inside generated .swift source (an `@testable import` target, a type
// name) -- never for a file path or a Package.swift target/dependency
// string, which accept the raw name unchanged. See its one call site for
// the real build failure this fixes.
func swiftModuleIdentifier(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '_', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	if out == "" || (out[0] >= '0' && out[0] <= '9') {
		out = "_" + out
	}
	return out
}

// ----- template content ------------------------------------------------

const documentsReadme = `# Documents workspace

A local space for writing, reviewing, and organizing documents.

- documents/: drafts and finished documents in the formats you choose.
- notes/: working notes, questions, and decisions.
- references/: source material, citations, and useful links.

Open Files to add or edit content, or use Chat when you want an agent's help.
No build setup, dependency installation, or automated agent task is required.
`

const simpleReadme = `# Simple workspace

A lightweight local space for notes, planning, and other small tasks.

Use notes/ for working material. Add your own files or folders as needed.
Open Files to begin directly, or use Chat when you want an agent's help.
No build setup, dependency installation, or automated agent task is required.
`

const workspaceAgentInstructions = `# Workspace instructions

This workspace is for documents, notes, and other lightweight tasks.

- Follow the user's requested format and scope. Ask before making changes
  that materially expand the task.
- Preserve existing files and meaning. Never overwrite the user's drafts
  or source material without their explicit direction.
- Distinguish supported facts, inferences, and unknowns. Keep source links
  when provided, and never fabricate citations or verification.
- Keep sensitive information and credentials private. Do not publish, sync,
  upload, or create remote repositories without the user's explicit request.
- No programming language, package manager, build system, or check command
  is assumed. Add tooling only when the user requests work that needs it.
- Review changed content for accuracy and requested formatting before
  reporting it complete. State any verification that was not possible.
`

func manifestForNew(name, dir string) string {
	return fmt.Sprintf(`# commandem project manifest - see SPEC.md for the full contract.
# Committed at the project root; this is the authoritative
# self-description. Re-run `+"`commandem add .`"+` after editing.

name = "%s"
working_dir = "%s"

# --- Mode A: periodic checks -------------------------------------
# check_command = "go test ./..."
# check_interval_minutes = 15

# --- Mode B: long-running job ------------------------------------
# process_pattern = "server"
# log_glob = "logs/*.log"
`, name, dir)
}

func claudeMDStarter(name string) string {
	return fmt.Sprintf(`# %s

## Build & Run

(fill in build/run instructions)

## Code style

(fill in code style notes)

## Commit conventions

Follow [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/).
Format: `+"`<type>(<scope>): <subject>`"+`. Subject in imperative mood.
`, name)
}

// claudeMDStarterForStack composes a stack-aware CLAUDE.md starter whose
// Build/Testing sections name real, backticked commands -- unlike the bare
// placeholder above, a language template knows its own toolchain, so there
// is no reason to leave an agent guessing at "(fill in build/run
// instructions)". buildSection/testSection/codeStyle are pre-rendered body
// text (a backticked command plus any honest caveat), composed by the
// caller so a stack with no idiomatic step for one section (Python has no
// separate build step) can say so truthfully rather than naming a command
// that doesn't exist.
func claudeMDStarterForStack(name, buildSection, testSection, codeStyle string) string {
	return fmt.Sprintf(`# %s

## Build & Run

%s

## Testing

%s

## Architecture

A fresh scaffold: everything lives at the project root today. Document the
real layout here as the project grows past a single entry point.

## Code style

%s

## Commit conventions

Follow [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/).
Format: `+"`<type>(<scope>): <subject>`"+`. Subject in imperative mood.
`, name, buildSection, testSection, codeStyle)
}

const (
	goBuildSection = "`go build ./...`"
	goTestSection  = "`go test ./...` (also run `go vet ./...`)"
	goCodeStyle    = "`gofmt -w` on save; keep it idiomatic Go."

	pythonBuildSection = "No separate build step. Package it with `pip install -e .` once you add a real entry point."
	pythonTestSection  = "`python3 -m unittest discover -s tests -p \"*_test.py\"` (`pytest` also discovers these tests, if installed). unittest's own default discovery pattern is `test*.py`, which a `*_test.py` file name does not match -- the `-p` flag is required."
	pythonCodeStyle    = "`ruff check .` and `ruff format .`."

	nodeBuildSection = "`npm run build`"
	nodeTestSection  = "`npm test`"
	nodeCodeStyle    = "Keep to the repo's existing formatting; add a linter config as the project grows."

	swiftBuildSection = "`swift build`"
	swiftTestSection  = "`swift test`"
	swiftCodeStyle    = "Standard Swift API design guidelines; `.swiftlint.yml` is scaffolded for when SwiftLint is set up."

	rustBuildSection = "`cargo build`"
	rustTestSection  = "`cargo test` (also run `cargo clippy -- -D warnings`)"
	rustCodeStyle    = "`cargo fmt` on save; address `cargo clippy` lints."
)

const goMainStarter = `package main

func main() {}
`

const goMainTestStarter = `package main

import "testing"

// TestPlaceholder exists so ` + "`go test ./...`" + ` has something real to
// run. Replace it with real coverage as the project grows.
func TestPlaceholder(t *testing.T) {}
`

const rustTestStarter = `// Placeholder integration test so ` + "`cargo test`" + ` has something real
// to run. Replace it with real coverage as the project grows.

#[test]
fn placeholder() {
    assert_eq!(1 + 1, 2);
}
`

const pythonTestStarter = `"""Placeholder test so ` + "`python3 -m unittest discover -s tests -p \"*_test.py\"`" + ` has
something real to run. Replace it with real coverage as the project grows.
"""

import unittest


class BasicTest(unittest.TestCase):
    def test_placeholder(self):
        self.assertEqual(1 + 1, 2)


if __name__ == "__main__":
    unittest.main()
`

const nodeTestStarter = `// Placeholder test so ` + "`npm test`" + ` has something real to run.
// Replace it with real coverage as the project grows.
const test = require('node:test');
const assert = require('node:assert');

test('placeholder', () => {
  assert.strictEqual(1 + 1, 2);
});
`

// swiftTestStarter takes one %s (the project name, used for both the
// XCTestCase class name and the import).
const swiftTestStarter = `import XCTest
@testable import %[1]s

// Placeholder test so ` + "`swift test`" + ` has something real to run.
// Replace it with real coverage as the project grows.
final class %[1]sTests: XCTestCase {
    func testPlaceholder() throws {
        XCTAssertEqual(1 + 1, 2)
    }
}
`

const swiftlintStarter = `# Minimal SwiftLint configuration; see https://github.com/realm/SwiftLint.
# Add rules as the project grows.
`

const gitignoreBase = `# OS
.DS_Store
Thumbs.db

# Editor
*.swp
*.swo
*~
.idea/
.vscode/

# commandem iCloud hygiene
*.nosync/
`

const gitignoreGo = `
# Go
/bin/
*.exe
*.test
*.out
vendor/
`

const gitignoreRust = `
# Rust
/target/
**/*.rs.bk
`

const precommitRust = `repos:
  - repo: local
    hooks:
      - id: fmt
        name: cargo fmt
        entry: cargo fmt --
        language: system
        types: [rust]
      - id: clippy
        name: cargo clippy
        entry: cargo clippy -- -D warnings
        language: system
        pass_filenames: false
        types: [rust]
`

const gitignorePython = `
# Python
__pycache__/
*.py[cod]
*.egg-info/
dist/
build/
.venv/
venv/
.ruff_cache/
`

const gitignoreNode = `
# Node
node_modules/
dist/
coverage/
*.tgz
.env
`

const gitignoreSwift = `
# Swift
.build/
.build.nosync/
*.xcodeproj/
DerivedData/
`

const precommitGo = `repos:
  - repo: local
    hooks:
      - id: gofmt
        name: gofmt
        entry: gofmt -w
        language: system
        types: [go]
      - id: govet
        name: go vet
        entry: go vet ./...
        language: system
        types: [go]
        pass_filenames: false
`

const precommitPython = `repos:
  - repo: https://github.com/astral-sh/ruff-pre-commit
    rev: v0.8.6
    hooks:
      - id: ruff
        args: [--fix]
      - id: ruff-format
`

const precommitNode = `repos:
  - repo: local
    hooks:
      - id: lint
        name: lint
        entry: npm run lint --if-present
        language: system
        pass_filenames: false
`

const precommitSwift = `repos:
  - repo: local
    hooks:
      - id: swift-build
        name: swift build
        entry: swift build
        language: system
        pass_filenames: false
`
