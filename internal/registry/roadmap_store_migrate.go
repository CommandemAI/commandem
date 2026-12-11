package registry

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
)

// StoreMigrationResult is the `roadmap migrate-store --json` payload.
type StoreMigrationResult struct {
	Project    string   `json:"project"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	Files      int      `json:"files"`
	Missions   []string `json:"missions"`
	Campaigns  []string `json:"campaigns"`
	Changed    bool     `json:"changed"`
	Applied    bool     `json:"applied"`
	Verified   bool     `json:"verified"`
	Removed    bool     `json:"removed_in_tree"`
	Committed  bool     `json:"committed"`
	CommitNote string   `json:"commit_note,omitempty"`
}

// MigrateRoadmapStore copies a project's in-tree split roadmap into
// <storeRoot>/<project>/roadmap, keeping every file name (m-<id>.toml,
// c-<id>.toml) and byte, so Mission ids and trailers resolve unchanged. A
// preview (apply=false) reads only.
//
// Safety order (Mission m-a402af0f review): the roadmap lock is taken before
// the first read of the source; a destination that is not empty and has no
// marker is refused (leftovers listed); the marker is written only after the
// copied files verify; --remove-in-tree needs the destination to be the
// store the resolver reads, re-reads the source, and deletes only the files
// it verified, and a directory only when it is empty.
func MigrateRoadmapStore(repo, storeRoot string, apply, removeInTree bool) (StoreMigrationResult, error) {
	res := StoreMigrationResult{Project: RoadmapProjectKey(repo), Missions: []string{}, Campaigns: []string{}}
	if strings.TrimSpace(storeRoot) == "" {
		return res, errors.New("a store directory is required")
	}
	abs, err := filepath.Abs(storeRoot)
	if err != nil {
		return res, err
	}
	// A linked worktree's roadmap is not the project's: migrating from one
	// would make a branch's copy the live roadmap of the primary checkout.
	if br := resolveExisting(baseRepoRoot(repo)); br != resolveExisting(repo) {
		return res, fmt.Errorf("migrate-store must run from the primary checkout (%s), not a linked worktree", br)
	}
	src := splitRoadmapRoot(repo)
	dst := StoreProjectDir(abs, repo)
	res.From, res.To = src, dst
	if _, err := os.Stat(filepath.Join(src, "roadmap.toml")); err != nil {
		return res, fmt.Errorf("no in-tree split roadmap at %s (run `commandem roadmap migrate <project> --apply` first)", src)
	}
	// Resolve symlinks before the containment check: a link into the project
	// would otherwise pass a purely lexical test.
	if inside(resolveExisting(abs), resolvedBaseRoot(repo)) || inside(resolveExisting(abs), resolveExisting(repo)) {
		return res, fmt.Errorf("the store %s sits inside the project; pick a directory outside it", abs)
	}
	if apply && removeInTree {
		if root := RoadmapStoreRoot(); root == "" || !sameDir(StoreProjectDir(root, repo), dst) {
			return res, fmt.Errorf("--remove-in-tree needs %s to be the configured roadmap store (set roadmap_store, or COMMANDEM_ROADMAP_STORE outside an agent run) so the roadmap stays live after the in-tree copy goes", abs)
		}
	}
	if apply {
		// Lock before the first read so a concurrent write cannot be lost.
		unlock, err := lockRoadmapUnguarded(repo)
		if err != nil {
			return res, err
		}
		err = migrateLocked(&res, repo, abs, src, dst, apply, removeInTree)
		unlock()
		if err != nil {
			return res, err
		}
		if res.Changed && res.Applied {
			// After the lock is released: the store's own hooks run in this commit.
			ok, cerr := commitStoreDir(dst, abs, res.Project, "migrate roadmap into the store", res.Missions)
			res.Committed = ok
			if cerr != nil {
				res.CommitNote = cerr.Error()
			}
		}
		return res, nil
	}
	err = migrateLocked(&res, repo, abs, src, dst, apply, removeInTree)
	return res, err
}

func inside(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// listLeftovers lists every entry under root (dotfiles and unreadable kinds
// included) that is not in verified, sorted, as slash-relative paths.
func listLeftovers(root string, verified map[string][]byte) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if _, ok := verified[rel]; !ok {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func migrateLocked(res *StoreMigrationResult, repo, abs, src, dst string, apply, removeInTree bool) error {
	files, err := readRoadmapTree(src)
	if err != nil {
		return err
	}
	// A damaged source must not be copied as if it were healthy.
	if _, _, err := loadSplitRoadmapAt(src); err != nil {
		return fmt.Errorf("in-tree roadmap is damaged, not migrating: %w", err)
	}
	for name := range files {
		switch {
		case strings.HasPrefix(name, "missions/"):
			res.Missions = append(res.Missions, strings.TrimSuffix(strings.TrimPrefix(name, "missions/"), ".toml"))
		case strings.HasPrefix(name, "campaigns/"):
			res.Campaigns = append(res.Campaigns, strings.TrimSuffix(strings.TrimPrefix(name, "campaigns/"), ".toml"))
		}
	}
	sort.Strings(res.Missions)
	sort.Strings(res.Campaigns)
	res.Files = len(files)

	if _, err := os.Stat(filepath.Join(dst, "roadmap.toml")); err == nil {
		existing, err := readRoadmapTree(dst)
		if err != nil {
			return err
		}
		if !sameTree(files, existing) {
			return fmt.Errorf("the store already holds a different roadmap for %s at %s; refusing to overwrite", res.Project, dst)
		}
		if _, serr := os.Lstat(filepath.Join(dst, storeStampName)); serr == nil && !storeStampMatches(dst, repo) {
			return fmt.Errorf("the store entry %s belongs to a different repository; refusing", dst)
		}
		res.Verified = true
		if !apply {
			return nil
		}
		if err := writeStoreStamp(dst, repo); err != nil {
			return err
		}
		if err := markMigrated(repo, dst, inTreeHash(repo)); err != nil {
			return err
		}
	} else {
		res.Changed = true
		// Not empty and not marked: someone else's files, or a failed copy.
		if left := listLeftovers(dst, nil); len(left) > 0 {
			return fmt.Errorf("the store destination %s is not empty and has no roadmap marker; refusing. Leftovers: %s", dst, strings.Join(left, ", "))
		}
		if !apply {
			return nil
		}
		names := make([]string, 0, len(files))
		for n := range files {
			if n != "roadmap.toml" {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			path := filepath.Join(dst, filepath.FromSlash(n))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := store.WriteAtomic(path, files[n], 0o644); err != nil {
				return fmt.Errorf("write %s: %w", path, err)
			}
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		// Verify everything but the marker before the marker exists.
		got, err := readRoadmapTree(dst)
		want := map[string][]byte{}
		for n, b := range files {
			if n != "roadmap.toml" {
				want[n] = b
			}
		}
		if err != nil || !sameTree(want, got) {
			return fmt.Errorf("store copy at %s does not match the in-tree roadmap; no marker written, the in-tree copy is untouched (%v)", dst, err)
		}
		if err := writeStoreStamp(dst, repo); err != nil {
			return err
		}
		if err := store.WriteAtomic(filepath.Join(dst, "roadmap.toml"), files["roadmap.toml"], 0o644); err != nil {
			return fmt.Errorf("write marker: %w", err)
		}
		got, err = readRoadmapTree(dst)
		if err != nil || !sameTree(files, got) {
			return fmt.Errorf("store copy at %s does not match after the marker was written (%v)", dst, err)
		}
		if err := markMigrated(repo, dst, inTreeHash(repo)); err != nil {
			return err
		}
		res.Verified = true
		res.Applied = true
	}
	if !removeInTree || !res.Verified {
		return nil
	}
	// Fresh re-read of the source: remove only what is verified equal now.
	fresh, err := readRoadmapTree(src)
	if err != nil {
		return err
	}
	if !sameTree(files, fresh) {
		return fmt.Errorf("the in-tree roadmap changed during migration; nothing removed")
	}
	if left := listLeftovers(src, files); len(left) > 0 {
		return fmt.Errorf("not removing the in-tree roadmap: files that were not copied or verified remain: %s", strings.Join(left, ", "))
	}
	for n := range files {
		if err := os.Remove(filepath.Join(src, filepath.FromSlash(n))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove in-tree %s: %w", n, err)
		}
	}
	// Directories only if empty, deepest first.
	dirs := []string{src}
	_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != src {
			dirs = append(dirs, p)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		if err := os.Remove(d); err != nil {
			return fmt.Errorf("in-tree directory %s is not empty or not removable: %w", d, err)
		}
	}
	if err := markMigrated(repo, dst, ""); err != nil {
		return err
	}
	res.Removed, res.Applied = true, true
	return nil
}

func readRoadmapTree(root string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("roadmap entry is not a regular file: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(filepath.Base(rel), ".") {
			return nil // atomic-write temp files and dotfiles
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	return out, err
}

func sameTree(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

// RestampRoadmapStore re-ties an existing store entry to repo after the
// project folder was renamed or moved. fromKey is the entry's old project key
// (the old folder name; empty means the same key) and must equal the project
// named by the entry's own stamp, so another project's entry is never taken.
// Without apply it only checks and reports. The entry is renamed to the new
// key when it differs, restamped for repo and recorded as migrated.
func RestampRoadmapStore(repo, storeRoot, fromKey string, apply bool) error {
	if br := resolveExisting(baseRepoRoot(repo)); br != resolveExisting(repo) {
		return fmt.Errorf("restamp must run from the primary checkout (%s), not a linked worktree", br)
	}
	abs, err := filepath.Abs(storeRoot)
	if err != nil {
		return err
	}
	if fromKey == "" {
		fromKey = RoadmapProjectKey(repo)
	}
	if strings.ContainsAny(fromKey, `/\`) || fromKey == "." || fromKey == ".." {
		return fmt.Errorf("invalid --from-key %q", fromKey)
	}
	oldDir := filepath.Join(abs, fromKey, "roadmap")
	newDir := StoreProjectDir(abs, repo)
	if info, err := os.Lstat(filepath.Join(oldDir, "roadmap.toml")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("no store entry with a roadmap marker at %s", oldDir)
	}
	raw, err := os.ReadFile(filepath.Join(oldDir, storeStampName))
	if err != nil || !strings.HasPrefix(string(raw), "project="+fromKey+"\n") {
		return fmt.Errorf("the store entry %s is not stamped for project %q; refusing to take over another project's roadmap", oldDir, fromKey)
	}
	// The entry's recorded folder must be gone: a live folder elsewhere means
	// the entry belongs to another project, not to a moved one.
	for _, line := range strings.Split(string(raw), "\n") {
		if oldRoot, ok := strings.CutPrefix(line, "root="); ok && oldRoot != "" && oldRoot != resolvedBaseRoot(repo) {
			if _, serr := os.Stat(oldRoot); serr == nil {
				return fmt.Errorf("the store entry %s is stamped for %s, which still exists; refusing to take it over (it is another project's roadmap)", oldDir, oldRoot)
			}
		}
	}
	if oldDir != newDir {
		if _, err := os.Lstat(filepath.Join(abs, RoadmapProjectKey(repo))); err == nil {
			return fmt.Errorf("the store already has an entry named %s; refusing to replace it", RoadmapProjectKey(repo))
		}
	}
	if !apply {
		return nil
	}
	unlock, err := lockRoadmapUnguarded(repo)
	if err != nil {
		return err
	}
	defer unlock()
	if oldDir != newDir {
		if err := os.Rename(filepath.Join(abs, fromKey), filepath.Join(abs, RoadmapProjectKey(repo))); err != nil {
			return err
		}
	}
	if err := writeStoreStamp(newDir, repo); err != nil {
		return err
	}
	return markMigrated(repo, newDir, inTreeHash(repo))
}
