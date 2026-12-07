package registry

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// LockRoadmap serializes a complete roadmap read-modify-write transaction for
// one manifest across commandem processes. Atomic replacement prevents torn
// TOML, but it cannot prevent two writers that read the same old snapshot from
// overwriting one another; callers must acquire this lock before their read and
// hold it through WriteRoadmap.
func LockRoadmap(repoPath string) (release func(), err error) {
	path, err := RoadmapLockTarget(repoPath)
	if err != nil {
		return nil, err
	}
	return store.Lock(path)
}

// RoadmapLockTarget is the store key for the project roadmap lock.
func RoadmapLockTarget(repoPath string) (string, error) {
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
