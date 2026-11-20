// Package mergedriver is the git merge driver for commandem.toml.
//
// Trigger: the roadmap section of commandem.toml is rewritten constantly, and
// two branches that each append a Mission conflict in git's line merge even
// though nothing actually disagrees. The conflict markers then stop the policy
// loader (Mission m-b84cffa0). The driver resolves exactly that case, keeping
// both appended blocks, and otherwise leaves git's ordinary conflict output
// and exits non-zero, so a real disagreement is never merged silently.
package mergedriver

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/manifestfix"
	"github.com/CommandemAI/commandem/internal/store"
)

// Name is the merge driver name used in .gitattributes and git config.
const Name = "commandem-roadmap"

// mergeFile runs `git merge-file -p` and returns the merged text and the
// number of conflicts. It writes nothing.
func mergeFile(ours, base, theirs string, diff3 bool) ([]byte, int, error) {
	git, err := gitbin.Path()
	if err != nil {
		return nil, 0, err
	}
	args := []string{"merge-file", "-p", "-L", "ours", "-L", "base", "-L", "theirs"}
	if diff3 {
		args = append(args, "--diff3")
	}
	args = append(args, ours, base, theirs)
	cmd := exec.Command(git, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	if err == nil {
		return out.Bytes(), 0, nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() > 0 && ee.ExitCode() < 127 {
		return out.Bytes(), ee.ExitCode(), nil
	}
	return nil, 0, fmt.Errorf("git merge-file: %v: %s", err, strings.TrimSpace(errb.String()))
}

// ErrPortRequired leaves the valid split manifest in the output path while
// making Git stop the merge. The caller must port the inline-era branch.
var ErrPortRequired = errors.New("roadmap layouts differ; retained the split manifest; run commandem roadmap port before merging")

func isSplitManifest(raw []byte) bool {
	if !bytes.Contains(raw, []byte("manifest_schema")) {
		return false
	}
	var doc map[string]any
	if _, err := toml.Decode(string(raw), &doc); err != nil || doc["manifest_schema"] != int64(2) {
		return false
	}
	for _, key := range []string{"mission", "campaign", "phase", "milestone"} {
		if _, exists := doc[key]; exists {
			return false
		}
	}
	return true
}

// MergeRoadmap three-way merges the manifest, writing the result to oursPath.
// merged is true when the result has no conflict markers. On a real conflict
// it writes git's standard conflict output and returns merged=false.
func MergeRoadmap(basePath, oursPath, theirsPath string) (merged bool, err error) {
	ours, err := os.ReadFile(oursPath)
	if err != nil {
		return false, err
	}
	theirs, err := os.ReadFile(theirsPath)
	if err != nil {
		return false, err
	}
	oursSplit, theirsSplit := isSplitManifest(ours), isSplitManifest(theirs)
	if oursSplit != theirsSplit {
		if theirsSplit {
			if err := store.WriteAtomic(oursPath, theirs, 0o644); err != nil {
				return false, err
			}
		}
		return false, ErrPortRequired
	}
	out, conflicts, err := mergeFile(oursPath, basePath, theirsPath, true)
	if err != nil {
		return false, err
	}
	if conflicts == 0 {
		return true, store.WriteAtomic(oursPath, out, 0o644)
	}
	if fixed, _, rerr := manifestfix.RepairKeepBoth(out); rerr == nil {
		return true, store.WriteAtomic(oursPath, fixed, 0o644)
	}
	std, _, err := mergeFile(oursPath, basePath, theirsPath, false)
	if err != nil {
		return false, err
	}
	return false, store.WriteAtomic(oursPath, std, 0o644)
}

// InstallResult says what Install did, for disclosure.
type InstallResult struct {
	Attributes string `json:"attributes"` // "added" | "present"
	Config     string `json:"config"`     // "set" | "present"
	Path       string `json:"path"`
}

const attributesLine = "commandem.toml merge=" + Name

// ErrNotGitRepository lets init skip setup for a project without Git.
var ErrNotGitRepository = errors.New("not a git repository")

// Prefer the normal installed path when it is known to contain this source.
// Keep that path instead of resolving its symlink so an ordinary replacement
// of the installed CLI does not break the repository's merge driver.
func preferredExecutable(executable string) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return executable
	}
	candidate := filepath.Join(home, "go", "bin", "commandem")
	if _, err := exec.LookPath(candidate); err != nil {
		return executable
	}
	running, ok := debug.ReadBuildInfo()
	installed, err := buildinfo.ReadFile(candidate)
	if !ok || err != nil || running.Path != installed.Path || running.Main.Path != installed.Main.Path {
		return executable
	}
	if sameCleanSource(running, installed) || sameBinary(executable, candidate) {
		return candidate
	}
	return executable
}

func sameCleanSource(a, b *debug.BuildInfo) bool {
	revision := func(info *debug.BuildInfo) string {
		var sha, vcs, modified string
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				sha = setting.Value
			case "vcs":
				vcs = setting.Value
			case "vcs.modified":
				modified = setting.Value
			}
		}
		if vcs != "git" || modified != "false" {
			return ""
		}
		return sha
	}
	sha := revision(a)
	return sha != "" && sha == revision(b)
}

func sameBinary(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	if err != nil || first.Size() != second.Size() {
		return false
	}
	if os.SameFile(first, second) {
		return true
	}
	hash := func(path string) ([]byte, error) {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		digest := sha256.New()
		_, err = io.Copy(digest, file)
		return digest.Sum(nil), err
	}
	left, err := hash(a)
	if err != nil {
		return false
	}
	right, err := hash(b)
	return err == nil && bytes.Equal(left, right)
}

func installedCommand() (string, error) {
	executable, err := os.Executable()
	if err == nil {
		executable, err = filepath.Abs(executable)
	}
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err == nil {
		_, err = exec.LookPath(executable)
	}
	if err != nil {
		return "", fmt.Errorf("resolve the running Commandem executable for the merge driver: %w", err)
	}
	// Git expands percent placeholders before passing the line to the shell.
	// Quote the executable as one shell word and protect literal percent signs.
	executable = strings.ReplaceAll(filepath.ToSlash(preferredExecutable(executable)), "%", "%%")
	executable = "'" + strings.ReplaceAll(executable, "'", `'\''`) + "'"
	return executable + " merge-driver roadmap %O %A %B %P", nil
}

// Install wires the driver into ONE repository: a .gitattributes entry and the
// repository's own git config. It never touches global config. dryRun reports
// what would change without writing.
func Install(repoDir string, dryRun bool) (InstallResult, error) {
	res := InstallResult{Path: filepath.Join(repoDir, ".gitattributes")}
	git, err := gitbin.Path()
	if err != nil {
		return res, err
	}
	probe := exec.Command(git, "-C", repoDir, "rev-parse", "--git-dir")
	probe.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := probe.CombinedOutput(); err != nil {
		diagnostic := strings.TrimSpace(string(out))
		if strings.HasPrefix(diagnostic, "fatal: not a git repository") {
			return res, fmt.Errorf("%s: %w", repoDir, ErrNotGitRepository)
		}
		return res, fmt.Errorf("inspect git repository %s: %w: %s", repoDir, err, diagnostic)
	}
	command, err := installedCommand()
	if err != nil {
		return res, err
	}
	raw, _ := os.ReadFile(res.Path)
	res.Attributes = "present"
	if !hasLine(string(raw), attributesLine) {
		res.Attributes = "added"
	}
	cur, _ := exec.Command(git, "-C", repoDir, "config", "--local", "--get", "merge."+Name+".driver").Output()
	res.Config = "present"
	if strings.TrimSpace(string(cur)) != command {
		res.Config = "set"
	}
	if dryRun {
		return res, nil
	}
	if res.Attributes == "added" {
		text := string(raw)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "# Resolve concurrent Mission appends in commandem.toml; real conflicts still conflict.\n" + attributesLine + "\n"
		if err := store.WriteAtomic(res.Path, []byte(text), 0o644); err != nil {
			return res, err
		}
	}
	if res.Config == "set" {
		for _, kv := range [][2]string{
			{"merge." + Name + ".name", "commandem roadmap three-way merge"},
			{"merge." + Name + ".driver", command},
		} {
			if out, err := exec.Command(git, "-C", repoDir, "config", "--local", kv[0], kv[1]).CombinedOutput(); err != nil {
				return res, fmt.Errorf("git config %s: %v: %s", kv[0], err, strings.TrimSpace(string(out)))
			}
		}
	}
	return res, nil
}

func hasLine(text, want string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.Join(strings.Fields(l), " ") == want {
			return true
		}
	}
	return false
}
