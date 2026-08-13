// Package gitguard watches git METADATA (config + indexes) for out-of-band
// changes, so the next metadata corruption names its writer instead of being
// reconstructed from timelines.
//
// Born from the 2026-08-13 corruption postmortem: git hooks export an
// absolute GIT_DIR that overrides -C discovery in every child, and test
// fixtures under the pre-push hook silently rewrote the REAL repo's config
// (core.bare=true after every push, a fixture identity replacing the author)
// and phantom-staged the pushing worktree's index. The mechanism was found by
// reproduction, but the specific writer of two config flips could only be
// bracketed by mtime -- the forensic gap this sentinel closes: on any watched
// file change it records the timestamp, the content-hash delta, the CONFIG
// KEY diff (for config files), and a snapshot of running git-adjacent
// processes, durably.
//
// Deliberately lean: mtime/size polling (the internal/watch idiom -- no
// FSEvents dependency, works headless), pure helpers unit-tested, zero root,
// read-only against the repos it watches.
package gitguard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Target is one watched metadata file.
type Target struct {
	Repo string // project name (or dir) the file belongs to
	Path string
	Kind string // "config" | "index" | "worktree-index"
}

// State is a point-in-time observation of a target.
type State struct {
	Exists  bool
	Size    int64
	MTimeNS int64
	Hash    string            // sha256 (short) of content; "" when unread
	Keys    map[string]string // config files only: parsed key -> value
}

// ResolveGitDirs returns (gitDir, commonDir) for a checkout WITHOUT shelling
// git: <dir>/.git as a directory is both; as a FILE it is a linked worktree
// ("gitdir: <path>"), whose commondir file points back at the shared .git.
// Pure file reads so the sentinel stays cheap and hermetic under test.
func ResolveGitDirs(workDir string) (gitDir, commonDir string, err error) {
	dotGit := filepath.Join(workDir, ".git")
	fi, err := os.Stat(dotGit)
	if err != nil {
		return "", "", err
	}
	if fi.IsDir() {
		return dotGit, dotGit, nil
	}
	b, err := os.ReadFile(dotGit)
	if err != nil {
		return "", "", err
	}
	line := strings.TrimSpace(string(b))
	const p = "gitdir:"
	if !strings.HasPrefix(line, p) {
		return "", "", fmt.Errorf("unrecognized .git file in %s", workDir)
	}
	gitDir = strings.TrimSpace(strings.TrimPrefix(line, p))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(workDir, gitDir)
	}
	commonDir = gitDir
	if cb, err2 := os.ReadFile(filepath.Join(gitDir, "commondir")); err2 == nil {
		cd := strings.TrimSpace(string(cb))
		if !filepath.IsAbs(cd) {
			cd = filepath.Join(gitDir, cd)
		}
		commonDir = filepath.Clean(cd)
	}
	return gitDir, commonDir, nil
}

// Targets enumerates the watched files for one checkout: the SHARED config
// (where core.bare/user.* live -- one write there corrupts every checkout),
// the main index, and every linked worktree's private index (the
// phantom-staged-deletion victim in the postmortem).
func Targets(repoName, workDir string) ([]Target, error) {
	gitDir, commonDir, err := ResolveGitDirs(workDir)
	if err != nil {
		return nil, err
	}
	out := []Target{
		{Repo: repoName, Path: filepath.Join(commonDir, "config"), Kind: "config"},
		{Repo: repoName, Path: filepath.Join(commonDir, "index"), Kind: "index"},
	}
	if gitDir != commonDir { // we're watching from a linked worktree
		out = append(out, Target{Repo: repoName, Path: filepath.Join(gitDir, "index"), Kind: "worktree-index"})
	}
	wts, _ := os.ReadDir(filepath.Join(commonDir, "worktrees"))
	for _, wt := range wts {
		if !wt.IsDir() {
			continue
		}
		p := filepath.Join(commonDir, "worktrees", wt.Name(), "index")
		if p == filepath.Join(gitDir, "index") {
			continue // already added above
		}
		out = append(out, Target{Repo: repoName, Path: p, Kind: "worktree-index"})
	}
	return out, nil
}

// Observe reads a target's current state. A missing file is a valid state
// (indexes come and go); read errors degrade to a stat-only state.
func Observe(t Target) State {
	fi, err := os.Stat(t.Path)
	if err != nil {
		return State{Exists: false}
	}
	s := State{Exists: true, Size: fi.Size(), MTimeNS: fi.ModTime().UnixNano()}
	b, err := os.ReadFile(t.Path)
	if err != nil {
		return s
	}
	sum := sha256.Sum256(b)
	s.Hash = hex.EncodeToString(sum[:])[:12]
	if t.Kind == "config" {
		s.Keys = ParseConfigKeys(string(b))
	}
	return s
}

// Changed reports whether two observations differ materially.
func Changed(old, new State) bool {
	return old.Exists != new.Exists || old.Size != new.Size ||
		old.MTimeNS != new.MTimeNS || old.Hash != new.Hash
}

// ParseConfigKeys parses git-config content into "section.key" -> value.
// Deliberately simple (sections + key = value lines; quotes and comments
// trimmed) -- it exists to DIFF two versions of the same file, not to be a
// full git-config reader.
func ParseConfigKeys(content string) map[string]string {
	out := map[string]string{}
	section := ""
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			// [branch "master"] -> branch.master
			sec = strings.ReplaceAll(sec, "\" ", ".")
			sec = strings.NewReplacer("\"", "", " ", ".").Replace(sec)
			section = sec
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if section != "" {
			key = section + "." + key
		}
		out[key] = strings.TrimSpace(v)
	}
	return out
}

// DiffConfig names every key added, removed, or changed between two parses,
// sorted for stable log lines ("changed core.bare: false -> true").
func DiffConfig(old, new map[string]string) []string {
	var out []string
	for k, nv := range new {
		if ov, ok := old[k]; !ok {
			out = append(out, fmt.Sprintf("added %s=%s", k, nv))
		} else if ov != nv {
			out = append(out, fmt.Sprintf("changed %s: %s -> %s", k, ov, nv))
		}
	}
	for k, ov := range old {
		if _, ok := new[k]; !ok {
			out = append(out, fmt.Sprintf("removed %s (was %s)", k, ov))
		}
	}
	sort.Strings(out)
	return out
}

// DescribeChange renders one durable log line for a changed target.
func DescribeChange(t Target, old, new State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CHANGE repo=%s kind=%s path=%s", t.Repo, t.Kind, t.Path)
	switch {
	case !old.Exists && new.Exists:
		fmt.Fprintf(&b, " appeared size=%d hash=%s", new.Size, new.Hash)
	case old.Exists && !new.Exists:
		b.WriteString(" deleted")
	default:
		fmt.Fprintf(&b, " size=%d->%d hash=%s->%s", old.Size, new.Size, old.Hash, new.Hash)
	}
	if t.Kind == "config" {
		if diff := DiffConfig(old.Keys, new.Keys); len(diff) > 0 {
			fmt.Fprintf(&b, " keys[%s]", strings.Join(diff, "; "))
		}
	}
	return b.String()
}
