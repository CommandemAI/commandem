//go:build !windows

package main

import (
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/registry"
)

// lockRoadmapSync serializes syncs of one project across processes (a toggle
// burst spawns several children; they run in turn, each against fresh state,
// so the last one pushes the final shape). Returns the unlock func; lock
// failures degrade to running unserialized rather than not at all.
func lockRoadmapSync(project string) func() {
	dir := roadmapSyncStateDir()
	if dir == "" {
		return func() {}
	}
	_ = os.MkdirAll(dir, 0o755)
	lf, err := os.OpenFile(filepath.Join(dir, registry.Slug(project)+".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return func() {}
	}
	if err := filelock.Lock(lf); err != nil {
		lf.Close()
		return func() {}
	}
	return func() {
		_ = filelock.Unlock(lf)
		lf.Close()
	}
}

// Keep the Unix best-effort compatibility contract unchanged.
func lockRoadmapSyncChecked(project string) (func(), error) { return lockRoadmapSync(project), nil }
