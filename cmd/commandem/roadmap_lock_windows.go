//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/registry"
)

func lockRoadmapSyncChecked(project string) (func(), error) {
	dir := roadmapSyncStateDir()
	if dir == "" {
		return nil, fmt.Errorf("roadmap sync lock: support directory unavailable")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create roadmap sync lock directory: %w", err)
	}
	path := filepath.Join(dir, registry.Slug(project)+".lock")
	lf, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open roadmap sync lock: %w", err)
	}
	if err := filelock.Lock(lf); err != nil {
		lf.Close()
		return nil, fmt.Errorf("lock roadmap sync: %w", err)
	}
	return func() { _ = filelock.Unlock(lf); _ = lf.Close() }, nil
}
