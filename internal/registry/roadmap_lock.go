package registry

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// RoadmapStoreLockTimeout bounds how long a writer waits for the store lock.
// The default manifest lock stays unbounded, exactly as before.
const RoadmapStoreLockTimeout = 60 * time.Second

// LockRoadmap serializes a complete roadmap read-modify-write transaction for
// one manifest across commandem processes. Atomic replacement prevents torn
// TOML, but it cannot prevent two writers that read the same old snapshot from
// overwriting one another; callers must acquire this lock before their read and
// hold it through WriteRoadmap.
func LockRoadmap(repoPath string) (release func(), err error) {
	if os.Getenv(RoadmapStoreCommittingEnv) != "" {
		return nil, errors.New("roadmap writes are refused inside the roadmap store's own commit (a store hook called a roadmap write verb)")
	}
	if uerr := RoadmapWriteRefusal(repoPath); uerr != nil {
		return nil, uerr
	}
	return lockRoadmapUnguarded(repoPath)
}

// lockRoadmapUnguarded is LockRoadmap without the migration-record check; the
// migrate and restamp verbs use it because they are what repairs the record.
func lockRoadmapUnguarded(repoPath string) (release func(), err error) {
	if os.Getenv(RoadmapStoreCommittingEnv) != "" {
		return nil, errors.New("roadmap writes are refused inside the roadmap store's own commit (a store hook called a roadmap write verb)")
	}
	path, err := RoadmapLockTarget(repoPath)
	if err != nil {
		return nil, err
	}
	var rel func()
	if RoadmapStoreActive(repoPath) || wasMigrated(repoPath) {
		rel, err = store.LockTimeout(path, RoadmapStoreLockTimeout)
	} else {
		rel, err = store.Lock(path)
	}
	if err != nil {
		return nil, err
	}
	// Pin the resolved directory for the life of the transaction.
	pinnedDirs.Store(repoPath, resolveRoadmapStoreDir(repoPath))
	return func() {
		pinnedDirs.Delete(repoPath)
		rel()
	}, nil
}

// RoadmapLockTarget is the store key for the project roadmap lock.
func RoadmapLockTarget(repoPath string) (string, error) {
	// A migrated project always locks its recorded store, so the lock does not
	// change identity when the store is activated or deactivated.
	if rec, _, _, ok := migratedRecord(repoPath); ok && rec != "" {
		return storeLockTarget(rec)
	}
	if RoadmapStoreActive(repoPath) {
		// One store, one lock: lanes in different worktrees serialize here.
		return storeLockTarget(RoadmapStoreDir(repoPath))
	}
	return manifestLockTarget(repoPath)
}

func storeLockTarget(storeDir string) (string, error) {
	sp, err := filepath.Abs(storeDir)
	if err != nil {
		return "", fmt.Errorf("resolve roadmap store for lock: %w", err)
	}
	base := support.Path("roadmap_locks")
	if base == "" {
		return "", fmt.Errorf("resolve Commandem support directory for roadmap lock")
	}
	sum := sha256.Sum256([]byte("store:" + filepath.Clean(sp)))
	return filepath.Join(base, fmt.Sprintf("%x", sum[:16])), nil
}

func manifestLockTarget(repoPath string) (string, error) {
	mp, err := filepath.Abs(ManifestPath(repoPath))
	if err != nil {
		return "", fmt.Errorf("resolve roadmap manifest for lock: %w", err)
	}
	base := support.Path("roadmap_locks")
	if base == "" {
		return "", fmt.Errorf("resolve Commandem support directory for roadmap lock")
	}
	sum := sha256.Sum256([]byte(filepath.Clean(mp)))
	return filepath.Join(base, fmt.Sprintf("%x", sum[:16])), nil
}
