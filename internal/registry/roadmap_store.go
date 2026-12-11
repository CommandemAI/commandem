package registry

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// The roadmap store (Mission m-a402af0f). By default a project's roadmap is
// the in-tree <repo>/.commandem/roadmap. When a store root is configured
// (COMMANDEM_ROADMAP_STORE, else the roadmap_store pref) and
// <store>/<project>/roadmap/roadmap.toml exists, that directory is the live
// roadmap instead, for every worktree of the project. Nothing changes until
// both are true, so an unconfigured install behaves exactly as before.

// RoadmapStoreEnv names the environment variable that selects the store root.
const RoadmapStoreEnv = "COMMANDEM_ROADMAP_STORE"

// RoadmapStoreAutoCommitEnv set to "0" turns off the store auto-commit.
const RoadmapStoreAutoCommitEnv = "COMMANDEM_ROADMAP_STORE_COMMIT"

// RoadmapStoreCommittingEnv is set while the store's auto-commit runs; a
// roadmap write started from inside that commit (a store hook) is refused.
const RoadmapStoreCommittingEnv = "COMMANDEM_ROADMAP_STORE_COMMITTING"

// roadmapStoreCommitTimeout bounds one auto-commit (hooks included).
const roadmapStoreCommitTimeout = 60 * time.Second

// storeStampName is the dotfile that ties a store entry to one repository:
// it names the project key and the resolved root of the main worktree. The
// folder-name key alone is not an identity (two repos can share a name).
const storeStampName = ".store-id"

var storePrefCache struct {
	sync.Mutex
	path  string
	mtime int64
	size  int64
	value string
}

// RoadmapStoreRoot returns the configured store root ("" when none): the
// environment variable wins over the saved preference. The preference read is
// cached on the settings file's mtime and size because manifests load often.
//
// Inside an unattended agent run or a plugin the environment variable is
// ignored: a run could otherwise aim the resolver (and the pre-push Mission
// check) at a directory it wrote itself. Only the owner's saved preference
// selects the store there.
func RoadmapStoreRoot() string {
	if v := strings.TrimSpace(os.Getenv(RoadmapStoreEnv)); v != "" && !storeEnvUntrusted() {
		return filepath.Clean(v)
	}
	path := support.SettingsPath()
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	c := &storePrefCache
	c.Lock()
	defer c.Unlock()
	if c.path == path && c.mtime == info.ModTime().UnixNano() && c.size == info.Size() {
		return c.value
	}
	value := ""
	if prefs, err := support.LoadPreferencesReadOnly(); err == nil {
		value = strings.TrimSpace(prefs.RoadmapStore)
	}
	if value != "" {
		value = filepath.Clean(value)
	}
	c.path, c.mtime, c.size, c.value = path, info.ModTime().UnixNano(), info.Size(), value
	return value
}

// RoadmapProjectKey names the store subdirectory for a project: the base
// name of its main worktree, so every worktree and workbench of one
// repository shares one store entry.
func RoadmapProjectKey(repo string) string {
	return filepath.Base(baseRepoRoot(repo))
}

// baseRepoRoot resolves a linked worktree to its main worktree by reading the
// .git file and commondir (no subprocess: manifest loads are hot).
func baseRepoRoot(repo string) string {
	gitPath := filepath.Join(repo, ".git")
	info, err := os.Lstat(gitPath)
	if err != nil || info.IsDir() {
		return repo
	}
	raw, err := os.ReadFile(gitPath)
	if err != nil {
		return repo
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
	if !ok {
		return repo
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(repo, gitdir)
	}
	common, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return repo
	}
	dir := strings.TrimSpace(string(common))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(gitdir, dir)
	}
	dir = filepath.Clean(dir)
	if filepath.Base(dir) != ".git" {
		return repo
	}
	return filepath.Dir(dir)
}

// StoreProjectDir is <store>/<project key>/roadmap for a given store root,
// whether or not it exists yet.
func StoreProjectDir(storeRoot, repo string) string {
	return filepath.Join(storeRoot, RoadmapProjectKey(repo), "roadmap")
}

func storeEnvUntrusted() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != ""
}

// resolveExisting resolves symlinks in the longest existing prefix of path
// and appends the rest, so a not-yet-created directory still compares by its
// real location.
func resolveExisting(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(p) == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

func sameDir(a, b string) bool { return resolveExisting(a) == resolveExisting(b) }

// resolvedBaseRoot is the symlink-resolved main worktree of repo.
func resolvedBaseRoot(repo string) string { return resolveExisting(baseRepoRoot(repo)) }

func storeStampBody(repo string) string {
	return "project=" + RoadmapProjectKey(repo) + "\nroot=" + resolvedBaseRoot(repo) + "\n"
}

// writeStoreStamp ties dir (a store project entry) to repo.
func writeStoreStamp(dir, repo string) error {
	return store.WriteAtomic(filepath.Join(dir, storeStampName), []byte(storeStampBody(repo)), 0o644)
}

func storeStampMatches(dir, repo string) bool {
	info, err := os.Lstat(filepath.Join(dir, storeStampName))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dir, storeStampName))
	return err == nil && string(raw) == storeStampBody(repo)
}

// migratedSentinel records that repo's roadmap was migrated into a store, so a
// later unreachable store is told apart from a project that never used one.
func migratedSentinel(repo string) string {
	base := support.Path("roadmap_store_migrated")
	if base == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(resolvedBaseRoot(repo)))
	return filepath.Join(base, fmt.Sprintf("%x", sum[:16]))
}

// treeHash is a stable hash of a roadmap file set (names and bytes).
func treeHash(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s\x00%d\x00", n, len(files[n]))
		h.Write(files[n])
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// inTreeHash hashes the in-tree split roadmap ("" when there is none).
func inTreeHash(repo string) string {
	root := splitRoadmapRoot(repo)
	if _, err := os.Stat(filepath.Join(root, "roadmap.toml")); err != nil {
		return ""
	}
	files, err := readRoadmapTree(root)
	if err != nil {
		return "unreadable"
	}
	return treeHash(files)
}

const removedTreeToken = "removed"

// markMigrated records that repo's roadmap now lives in dir, plus the hash of
// the in-tree copy at that moment ("" when it was removed).
func markMigrated(repo, dir, inTree string) error {
	p := migratedSentinel(repo)
	if p == "" {
		return errors.New("no support directory to record the migration")
	}
	if inTree == "" {
		// An explicit token: an empty line would be trimmed away and a later
		// in-tree copy would look like "no hash recorded".
		inTree = removedTreeToken
	}
	return store.WriteAtomic(p, []byte(dir+"\n"+inTree+"\n"), 0o600)
}

// migratedRecord reads the sentinel: the recorded store directory, the
// recorded in-tree hash, and whether the hash line exists (older sentinels
// carry only the directory).
func migratedRecord(repo string) (dir, hash string, hasHash, ok bool) {
	p := migratedSentinel(repo)
	if p == "" {
		return "", "", false, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", "", false, false
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	dir = lines[0]
	if len(lines) > 1 {
		return dir, lines[1], true, true
	}
	return dir, "", false, true
}

func wasMigrated(repo string) bool {
	_, _, _, ok := migratedRecord(repo)
	return ok
}

var storeBothWarned sync.Map
var storeUnreachableWarned sync.Map

// RoadmapStoreDir is the directory that holds repo's live roadmap: the
// configured store entry when its marker exists and its stamp names this
// repository, else the in-tree default.
func RoadmapStoreDir(repo string) string {
	if d, ok := pinnedDirs.Load(repo); ok {
		return d.(string)
	}
	return resolveRoadmapStoreDir(repo)
}

// pinnedDirs holds the directory a write transaction resolved when it took the
// roadmap lock, so the read, the write and the snapshots of one transaction
// cannot land in different places if the configuration changes mid-way.
var pinnedDirs sync.Map

func resolveRoadmapStoreDir(repo string) string {
	root := RoadmapStoreRoot()
	if root == "" {
		return splitRoadmapRoot(repo)
	}
	dir := StoreProjectDir(root, repo)
	info, err := os.Lstat(filepath.Join(dir, "roadmap.toml"))
	if err != nil || !info.Mode().IsRegular() || !storeStampMatches(dir, repo) {
		if err == nil && info.Mode().IsRegular() && !wasMigrated(repo) {
			if _, seen := storeUnreachableWarned.LoadOrStore("stamp:"+repo, true); !seen {
				fmt.Fprintf(os.Stderr, "commandem: the roadmap store entry %s is stamped for a different repository; ignoring it. If this project folder was renamed or moved, run `commandem roadmap migrate-store %s --to <store> --restamp --from-key <old name> --apply`.\n", dir, RoadmapProjectKey(repo))
			}
		}
		if wasMigrated(repo) {
			if _, seen := storeUnreachableWarned.LoadOrStore(repo, true); !seen {
				fmt.Fprintf(os.Stderr, "commandem: WARNING: the roadmap store for %s (%s) is configured but unreachable or not this project's; roadmap writes are refused until it is back.\n", RoadmapProjectKey(repo), dir)
			}
		}
		return splitRoadmapRoot(repo)
	}
	if _, err := os.Stat(filepath.Join(splitRoadmapRoot(repo), "roadmap.toml")); err == nil {
		if _, seen := storeBothWarned.LoadOrStore(repo, true); !seen {
			fmt.Fprintf(os.Stderr, "commandem: roadmap for %s exists in-tree and in the store; using the store (%s).\n", RoadmapProjectKey(repo), dir)
		}
	}
	return dir
}

// RoadmapStoreActive reports whether repo's live roadmap is an external store.
func RoadmapStoreActive(repo string) bool {
	return RoadmapStoreDir(repo) != splitRoadmapRoot(repo)
}

// RoadmapWriteRefusal makes the migration record authoritative. Once a project
// was migrated into a store, a write is refused (loudly, with the way out)
// when this process does not resolve to the recorded store, or when the
// in-tree copy changed since the migration. Without a record it is nil, so
// projects that never migrated behave exactly as before.
func RoadmapWriteRefusal(repo string) error {
	rec, hash, hasHash, ok := migratedRecord(repo)
	if !ok {
		return nil
	}
	key := RoadmapProjectKey(repo)
	if !RoadmapStoreActive(repo) {
		return fmt.Errorf("the roadmap for %s was migrated to %s, but this process resolves the in-tree roadmap (the store is not configured here, is ignored in an agent run or plugin, or is unreachable). Writing would split the roadmap in two. Configure roadmap_store (`commandem prefs roadmap_store <dir>`) or restore the store, then retry", key, rec)
	}
	if cur := RoadmapStoreDir(repo); !sameDir(cur, rec) {
		return fmt.Errorf("the roadmap for %s was migrated to %s, but this process resolves %s; point roadmap_store back at the recorded store (or run `commandem roadmap migrate-store %s --restamp`)", key, rec, cur, key)
	}
	if hasHash {
		// Only the primary checkout's copy counts: a workbench's own in-tree
		// copy is a branch artifact, not the project's roadmap.
		if now := inTreeHash(baseRepoRoot(repo)); now != "" && now != hash {
			return fmt.Errorf("the in-tree roadmap for %s changed after it was migrated to %s; the two copies differ, so a write would silently pick one. Copy what you need from %s into the store, delete the in-tree roadmap files, then retry", key, rec, splitRoadmapRoot(repo))
		}
	}
	return nil
}

// RoadmapStoreUnreachable is kept for callers that only want the refusal.
func RoadmapStoreUnreachable(repo string) error { return RoadmapWriteRefusal(repo) }

// AutoCommitRoadmapStore records a roadmap write in the store's own git
// repository, when the store is one and auto-commit is not turned off. A
// failure is returned for disclosure; callers must not fail the verb on it.
// Call it after releasing the roadmap lock: the store repository's own hooks
// run (they are its commit gate) and must not wait on a lock the caller holds.
func AutoCommitRoadmapStore(repo, verb string, missionIDs []string) (bool, error) {
	if os.Getenv(RoadmapStoreAutoCommitEnv) == "0" || !RoadmapStoreActive(repo) {
		return false, nil
	}
	dir := RoadmapStoreDir(repo)
	// <root>/<key>/roadmap: the store root is two levels up.
	return commitStoreDir(dir, filepath.Dir(filepath.Dir(dir)), RoadmapProjectKey(repo), verb, missionIDs)
}

// commitStoreDir commits dir inside its repository. The repository's top
// level must be the store root itself: a store that is a plain folder inside
// some other repository must never get commits (and hooks) made in that one.
func commitStoreDir(dir, storeRoot, key, verb string, missionIDs []string) (bool, error) {
	topRaw, err := safegit.Command(nil, dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return false, nil // not a git repository: nothing to commit
	}
	top := strings.TrimSpace(string(topRaw))
	if !sameDir(top, storeRoot) {
		return false, fmt.Errorf("roadmap store %s is inside another git repository (%s) rather than being its own; not committing there (run `git init` in the store root)", storeRoot, top)
	}
	if out, err := safegit.Command(nil, top, "add", "-A", "--", dir).CombinedOutput(); err != nil {
		return false, fmt.Errorf("git add in roadmap store: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if err := safegit.Command(nil, top, "diff", "--cached", "--quiet", "--", dir).Run(); err == nil {
		return false, nil // nothing changed
	}
	msg := fmt.Sprintf("docs(roadmap): %s %s", key, verb)
	for i, id := range missionIDs {
		sep := "\n"
		if i == 0 {
			sep = "\n\n"
		}
		msg += sep + "Mission: " + id
	}
	ctx, cancel := context.WithTimeout(context.Background(), roadmapStoreCommitTimeout)
	defer cancel()
	cmd := safegit.CommandWithHooks(ctx, top, "commit", "-q", "-m", msg, "--", dir)
	cmd.Env = append(cmd.Env, RoadmapStoreCommittingEnv+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("git commit in roadmap store: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return true, nil
}

// MissionIDSource says where Mission id resolves: "tree" (a file in the
// in-tree roadmap), "store" (a Mission file in the active store whose own
// id field is id), or "" (nowhere).
func MissionIDSource(repo, id string) string {
	if !validRoadmapID(id, "m-") {
		return ""
	}
	if info, err := os.Stat(filepath.Join(splitRoadmapRoot(repo), "missions", id+".toml")); err == nil && info.Mode().IsRegular() {
		return "tree"
	}
	if !RoadmapStoreActive(repo) {
		return ""
	}
	p := filepath.Join(RoadmapStoreDir(repo), "missions", id+".toml")
	if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	var head struct {
		Id string `toml:"id"`
	}
	if toml.Unmarshal(raw, &head) != nil || head.Id != id {
		return ""
	}
	return "store"
}

// MissionIDExists reports whether Mission id resolves in repo's roadmap.
func MissionIDExists(repo, id string) bool { return MissionIDSource(repo, id) != "" }

// WriteStoreStamp ties a store project entry to repo (used by migration and
// by tests that build a store entry by hand).
func WriteStoreStamp(dir, repo string) error { return writeStoreStamp(dir, repo) }

// RoadmapStoreStampMismatch reports whether the configured store has an entry
// for this folder name whose stamp names a different repository.
func RoadmapStoreStampMismatch(repo string) bool {
	root := RoadmapStoreRoot()
	if root == "" {
		return false
	}
	dir := StoreProjectDir(root, repo)
	info, err := os.Lstat(filepath.Join(dir, "roadmap.toml"))
	return err == nil && info.Mode().IsRegular() && !storeStampMatches(dir, repo)
}
