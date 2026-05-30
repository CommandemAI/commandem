package main

// `polaris new` bootstraps a new project directory with best-practice
// configuration: git init, polaris.toml, CLAUDE.md, .gitignore, and
// .pre-commit-config.yaml pre-filled for the chosen language template.
// After scaffolding, it registers the project via the same path as
// `polaris add` so the project appears in `polaris status` immediately.

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/example-org/private-repo/internal/store"
)

// templateNames is the ordered list of available templates.
var templateNames = []string{"bare", "go", "python", "node", "swift"}

// templates maps template name to its scaffold function.
var templates = map[string]func(dir, name string) error{
	"bare":   scaffoldBare,
	"go":     scaffoldGo,
	"python": scaffoldPython,
	"node":   scaffoldNode,
	"swift":  scaffoldSwift,
}

func cmdNew(args []string) int {
	flagSet := flag.NewFlagSet("new", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris new <name> [--template go|python|node|swift|bare] [--force]")
		fmt.Fprintln(flagSet.Output(),
			"  Scaffolds a new project directory with polaris.toml, CLAUDE.md,")
		fmt.Fprintln(flagSet.Output(),
			"  .gitignore, and .pre-commit-config.yaml for the chosen template.")
		fmt.Fprintln(flagSet.Output(),
			"  --list shows available templates.")
		flagSet.PrintDefaults()
	}
	tmpl := flagSet.String("template", "bare", "Language template (bare|go|python|node|swift).")
	force := flagSet.Bool("force", false, "Proceed even if the directory already exists.")
	list := flagSet.Bool("list", false, "List available templates and exit.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *list {
		fmt.Println("Available templates:")
		for _, n := range templateNames {
			desc := templateDesc(n)
			fmt.Printf("  %-8s  %s\n", n, desc)
		}
		return 0
	}

	positional := flagSet.Args()
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr,
			"polaris: `polaris new` requires a project name.")
		return 2
	}
	name := positional[0]

	if _, ok := templates[*tmpl]; !ok {
		fmt.Fprintf(os.Stderr,
			"polaris: unknown template %q (available: %s).\n",
			*tmpl, strings.Join(templateNames, ", "))
		return 2
	}

	dir, err := filepath.Abs(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	projName := filepath.Base(dir)

	// Check if directory already exists.
	if info, statErr := os.Stat(dir); statErr == nil {
		if !info.IsDir() {
			fmt.Fprintf(os.Stderr,
				"polaris: %s exists and is not a directory.\n", dir)
			return 1
		}
		if !*force {
			fmt.Fprintf(os.Stderr,
				"polaris: %s already exists (use --force to proceed).\n", dir)
			return 1
		}
	}

	// Create directory.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: create directory: %v\n", err)
		return 1
	}

	// Git init (skip if .git already exists).
	gitPath := filepath.Join(dir, ".git")
	if _, err := os.Stat(gitPath); err != nil {
		cmd := exec.Command("git", "init", dir)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: git init failed: %v\n", err)
			return 1
		}
	}

	// Run the template scaffold.
	if err := templates[*tmpl](dir, projName); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: scaffold failed: %v\n", err)
		return 1
	}

	// Register in polaris's central registry (minimal, like scan).
	if err := registerMinimal(projName, dir); err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: registered locally but failed to add to registry: %v\n", err)
		fmt.Fprintln(os.Stderr,
			"polaris: run `polaris add` manually after configuring a mode.")
		// Not fatal; the files are already on disk.
	}

	// Summary.
	fmt.Printf("\npolaris: created %s (template: %s)\n", dir, *tmpl)
	fmt.Println("  Files:")
	for _, f := range filesCreated(dir) {
		rel, _ := filepath.Rel(dir, f)
		if rel == "" {
			rel = f
		}
		fmt.Printf("    %s\n", rel)
	}
	fmt.Println("\nNext steps:")
	fmt.Printf("  cd %s\n", name)
	fmt.Println("  Edit polaris.toml to set a mode (check_command or process_pattern).")
	fmt.Println("  Then: polaris add .")
	return 0
}

// filesCreated returns a list of notable files that exist in dir after
// scaffolding, for the summary printout.
func filesCreated(dir string) []string {
	candidates := []string{
		"polaris.toml",
		"CLAUDE.md",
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
	case "bare":
		return "Minimal (polaris.toml + git init only)."
	case "go":
		return "Go project (go.mod, go vet + go test checks)."
	case "python":
		return "Python project (pyproject.toml, ruff + pytest checks)."
	case "node":
		return "Node.js project (package.json, npm test checks)."
	case "swift":
		return "Swift project (Package.swift, swift test checks)."
	default:
		return ""
	}
}

// ----- scaffold helpers ------------------------------------------------

// writeIfMissing writes content to path only if the file does not
// already exist. Returns nil if the file already exists (idempotent).
func writeIfMissing(path string, content []byte) error {
	if _, err := os.Stat(path); err == nil {
		return nil // already exists, don't clobber
	}
	return store.WriteAtomic(path, content, 0o644)
}

// scaffoldCommon writes the files shared by all templates: polaris.toml,
// CLAUDE.md, and .gitignore (with the provided gitignore content).
func scaffoldCommon(dir, name, gitignore string) error {
	if err := writeIfMissing(filepath.Join(dir, "polaris.toml"),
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

func manifestForNew(name, dir string) string {
	return fmt.Sprintf(`# polaris project manifest - see SPEC.md for the full contract.
# Committed at the project root; this is the authoritative
# self-description. Re-run `+"`polaris add .`"+` after editing.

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

# polaris iCloud hygiene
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
