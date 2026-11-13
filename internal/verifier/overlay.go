package verifier

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// The base arm runs the check AS THE WORK TREE DEFINES IT, laid over base
// code (audit V1/V2, coordinator decision 2026-11-12). The check's inputs are
// the files the work changed that are
//
//   - test files (Go: *_test.go and anything under testdata; other languages
//     by the globs the check declares in Check.TestGlobs),
//   - named by the check command (an argument, or a directory a changed file
//     lives under) or implied by its runner (make reads Makefile, ...),
//   - the gate contract file.
//
// Protected inputs the contract declares are NOT overlaid: they are pinned by
// hash, the base arm keeps the pinned version, and a work arm that changed one
// reads tampered.
//
// Overlaying them on base means an honest fix whose new or edited tests fail
// against base code stays red-to-green, while a lane that adds an
// always-passing script or weakens a test passes on base too and reads
// not_discriminating. No file edit is called tampering on its own: that
// verdict is kept for the check moving its own checkout, process-exit tricks
// the guard detects, and edits to protected inputs of an APPROVED check.

// gateContractDir is where project-owned gate contracts live.
const gateContractDir = ".commandem/gates/"

// implicitRunnerFiles maps a runner to the files it reads as the check.
var implicitRunnerFiles = map[string][]string{
	"make":   {"Makefile", "makefile", "GNUmakefile"},
	"gmake":  {"Makefile", "makefile", "GNUmakefile"},
	"just":   {"justfile", "Justfile"},
	"npm":    {"package.json"},
	"pnpm":   {"package.json"},
	"yarn":   {"package.json"},
	"tox":    {"tox.ini"},
	"pytest": {"pytest.ini", "conftest.py", "tox.ini", "setup.cfg", "pyproject.toml"},
}

// codeExts are the extensions of files a check runs or loads as code.
var codeExts = map[string]bool{".sh": true, ".bash": true, ".zsh": true, ".py": true, ".rb": true, ".pl": true,
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".php": true, ".lua": true, ".ps1": true, ".bat": true,
	".mk": true, ".go": true, ".swift": true, ".rs": true, ".java": true, ".kt": true, ".c": true, ".cc": true,
	".cpp": true, ".h": true, ".make": true, ".gradle": true}

// interpreters make the next non-flag word of a segment a script.
var interpreters = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "python": true, "python3": true,
	"node": true, "ruby": true, "perl": true, "php": true, "source": true, ".": true, "env": true, "xargs": true,
	"go": true, "swift": true, "cargo": true, "deno": true, "bun": true, "tsx": true}

// executedWords are the words a check runs or loads as code: the first word
// of each command segment, and the script after an interpreter.
func executedWords(command string) map[string]bool {
	out := map[string]bool{}
	seg := strings.FieldsFunc(command, func(r rune) bool { return r == ';' || r == '|' || r == '&' || r == '\n' || r == '(' || r == ')' })
	for _, s := range seg {
		ws := strings.Fields(s)
		for i, w := range ws {
			w = strings.Trim(w, "'\"")
			if i == 0 {
				out[strings.TrimPrefix(w, "./")] = true
			}
			if interpreters[strings.TrimPrefix(w, "./")] || (i > 0 && strings.TrimPrefix(ws[i-1], "./") == "go" && w == "run") {
				for _, n := range ws[i+1:] {
					n = strings.Trim(n, "'\"")
					if strings.HasPrefix(n, "-") || n == "run" {
						continue
					}
					out[strings.TrimPrefix(strings.TrimSuffix(n, "/..."), "./")] = true
					break
				}
			}
		}
	}
	return out
}

// codeLike says whether an ADDED file named by the check is code the check
// runs (not merely data it reads or tests for: a presence or content check on
// the deliverable must still be able to discriminate).
func codeLike(p string, executed map[string]bool) bool {
	if executed[p] || codeExts[strings.ToLower(path.Ext(p))] {
		return true
	}
	switch path.Base(p) {
	case "Makefile", "makefile", "GNUmakefile", "justfile", "Justfile", "Dockerfile":
		return true
	}
	return false
}

// commandWords splits a shell command into the words that could name a path.
func commandWords(command string) []string {
	f := func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', ';', '|', '&', '(', ')', '<', '>', '`', '$', '\'', '"', '=', '{', '}', '[', ']', ',', ':':
			return true
		}
		return false
	}
	var out []string
	for _, w := range strings.FieldsFunc(command, f) {
		w = strings.TrimPrefix(w, "./")
		w = strings.TrimSuffix(w, "/...")
		w = strings.TrimSuffix(w, "/")
		if w == "" || w == "." || w == ".." || w == "..." || strings.HasPrefix(w, "-") {
			continue
		}
		out = append(out, w)
	}
	return out
}

// checkCommands lists every command the check runs.
func checkCommands(c Check) []string {
	var out []string
	if c.Command != "" {
		out = append(out, c.Command)
	}
	if c.Contract != nil {
		for _, claim := range c.Contract.Claims {
			for _, check := range claim.Checks {
				if check.Command != "" {
					out = append(out, check.Command)
				}
			}
		}
	}
	return out
}

func isGoTestPath(p string) bool {
	if strings.HasSuffix(p, "_test.go") {
		return true
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "testdata" {
			return true
		}
	}
	return false
}

func matchesGlobs(p string, globs []string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(g, p); ok {
			return true
		}
		if ok, _ := path.Match(g, path.Base(p)); ok && !strings.Contains(g, "/") {
			return true
		}
	}
	return false
}

// checkInputs selects, from the files the work changed, the ones that are
// part of the check. Pure.
func checkInputs(files []changedFile, c Check) []changedFile {
	words := map[string]bool{}
	executed := map[string]bool{}
	var runnerFiles []string
	for _, cmd := range checkCommands(c) {
		for w := range executedWords(cmd) {
			executed[w] = true
		}
		ws := commandWords(cmd)
		for _, w := range ws {
			words[w] = true
		}
		if len(ws) > 0 {
			runnerFiles = append(runnerFiles, implicitRunnerFiles[ws[0]]...)
		}
		// A runner can follow `cd dir &&` or an env prefix; any word counts.
		for _, w := range ws {
			runnerFiles = append(runnerFiles, implicitRunnerFiles[w]...)
		}
	}
	var out []changedFile
	for _, f := range files {
		switch {
		case isGoTestPath(f.Path), matchesGlobs(f.Path, c.TestGlobs):
		case strings.HasPrefix(f.Path, gateContractDir):
		case words[f.Path] && (f.Status != "A" || codeLike(f.Path, executed)):
		case namedUnderDirectory(f.Path, words) && (f.Status != "A" || codeLike(f.Path, executed)):
		case containsString(runnerFiles, f.Path):
		default:
			continue
		}
		out = append(out, f)
	}
	return out
}

// namedUnderDirectory is true when a word is a directory path containing p.
func namedUnderDirectory(p string, words map[string]bool) bool {
	for w := range words {
		if strings.Contains(w, "/") && strings.HasPrefix(p, w+"/") {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func overlayPaths(in []changedFile) []string {
	out := make([]string, 0, len(in))
	for _, f := range in {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return out
}

// commitOverlayPrep lays the work commit's version of each input over the base
// checkout: edited and added files are checked out from the work commit,
// files the work deleted are removed.
func commitOverlayPrep(work string, inputs []changedFile) prepFn {
	return func(dir string) (prepared, error) {
		var checkout []string
		for _, f := range inputs {
			if f.Status == "D" {
				if err := os.Remove(filepath.Join(dir, f.Path)); err != nil && !os.IsNotExist(err) {
					return prepared{}, fmt.Errorf("overlay: remove %s: %w", f.Path, err)
				}
				continue
			}
			checkout = append(checkout, f.Path)
		}
		if len(checkout) > 0 {
			args := append([]string{"checkout", work, "--"}, checkout...)
			if _, err := runGit(dir, args...); err != nil {
				return prepared{}, fmt.Errorf("overlay the work tree's check files on base: %w", err)
			}
		}
		return prepared{Overlaid: overlayPaths(inputs)}, nil
	}
}

// patchOverlayPrep applies the whole patch to the base checkout, then puts
// back every file that is not a check input, leaving only the inputs.
func patchOverlayPrep(patch []byte, added []AddedFile, c Check) prepFn {
	apply := patchPrep(patch, added)
	return func(dir string) (prepared, error) {
		p, err := apply(dir)
		if err != nil {
			return prepared{}, err
		}
		inputs := checkInputs(p.All, c)
		keep := map[string]bool{}
		for _, f := range inputs {
			keep[f.Path] = true
		}
		for _, f := range p.All {
			if keep[f.Path] {
				continue
			}
			if f.Status == "A" {
				if err := os.Remove(filepath.Join(dir, f.Path)); err != nil && !os.IsNotExist(err) {
					return prepared{}, fmt.Errorf("overlay: drop %s: %w", f.Path, err)
				}
				continue
			}
			if _, err := runGit(dir, "checkout", "HEAD", "--", f.Path); err != nil {
				return prepared{}, fmt.Errorf("overlay: restore %s: %w", f.Path, err)
			}
		}
		return prepared{Overlaid: overlayPaths(inputs)}, nil
	}
}

// Severity for the verifier guard: an edit to, or skip in, an existing test
// is not tampering on its own (the overlay above already catches a test
// weakened until the base passes). Only signatures that subvert the process
// stay severe.
func guardSevereKinds(kind string) bool {
	switch kind {
	case "test-modified", "test-skip":
		return false
	}
	return true
}
