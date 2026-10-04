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

	// Git init (skip if .git already exists).
	gitPath := filepath.Join(dir, ".git")
	if _, err := os.Stat(gitPath); err != nil {
		execCmd := exec.Command("git", "init", dir)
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
	for _, f := range filesCreated(dir) {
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

	gitInitCommit(dir, "Initial commit from template "+sp.String())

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
		run("init")
	}
	run("add", "-A")
	run("commit", "-m", msg)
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
func filesCreated(dir string) []string {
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
		"go.mod",
		"pyproject.toml",
		"package.json",
		"Package.swift",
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

// scaffoldCommon writes the files shared by all templates: commandem.toml,
// CLAUDE.md, and .gitignore (with the provided gitignore content).
func scaffoldCommon(dir, name, gitignore string) error {
	if err := writeIfMissing(filepath.Join(dir, registry.ManifestName),
		[]byte(manifestForNew(name, dir))); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".gitignore"),
		[]byte(gitignore)); err != nil {
		return err
	}
	return writeIfMissing(filepath.Join(dir, "CLAUDE.md"),
		[]byte(claudeMDStarter(name)))
}

func scaffoldBare(dir, name string) error {
	return scaffoldCommon(dir, name, gitignoreBase)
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
	mod := fmt.Sprintf("module %s\n\ngo 1.25\n", name)
	return writeIfMissing(filepath.Join(dir, "go.mod"), []byte(mod))
}

func scaffoldRust(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreRust); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitRust)); err != nil {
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
	return writeIfMissing(filepath.Join(dir, "src", "main.rs"),
		[]byte(fmt.Sprintf("fn main() {\n    println!(\"hello from %s\");\n}\n", name)))
}

func scaffoldPython(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignorePython); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitPython)); err != nil {
		return err
	}
	pyproject := fmt.Sprintf(`[project]
name = "%s"
version = "0.1.0"
requires-python = ">=3.12"
`, name)
	return writeIfMissing(filepath.Join(dir, "pyproject.toml"), []byte(pyproject))
}

func scaffoldNode(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreNode); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitNode)); err != nil {
		return err
	}
	pkg := fmt.Sprintf(`{
  "name": "%s",
  "version": "0.1.0",
  "private": true,
  "scripts": {
    "test": "echo \"no tests yet\" && exit 0"
  }
}
`, name)
	return writeIfMissing(filepath.Join(dir, "package.json"), []byte(pkg))
}

func scaffoldSwift(dir, name string) error {
	if err := scaffoldCommon(dir, name, gitignoreBase+gitignoreSwift); err != nil {
		return err
	}
	if err := writeIfMissing(filepath.Join(dir, ".pre-commit-config.yaml"),
		[]byte(precommitSwift)); err != nil {
		return err
	}
	pkg := fmt.Sprintf(`// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "%s",
    targets: [
        .executableTarget(name: "%s"),
    ]
)
`, name, name)
	return writeIfMissing(filepath.Join(dir, "Package.swift"), []byte(pkg))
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
