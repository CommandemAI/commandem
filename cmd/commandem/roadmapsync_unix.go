//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// maybeAutoSyncRoadmap opportunistically spawns a DETACHED, fire-and-forget
// `commandem roadmap <project> --sync` -- the no-daemon auto-sync. Called after
// a roadmap mutation (push the edit through promptly) and on a plain roadmap
// read (the app's tab open; debounced to stay bounded + quiet). It never
// blocks, never errors, and is a no-op when nothing is linked or gh is absent.
func maybeAutoSyncRoadmap(wd, project string, missions []registry.Mission, afterMutation bool) {
	if os.Getenv(noAutoSyncEnv) == "1" || project == "" {
		return
	}
	linked, dirty := false, false
	for _, mission := range missions {
		if mission.Issue <= 0 {
			continue
		}
		linked = true
		if roadmap.MissionFingerprint(mission) != mission.SyncHash {
			dirty = true
		}
	}
	if !linked {
		return
	}
	if afterMutation && !dirty {
		return // e.g. a task toggled and untoggled; nothing to push
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return
	}
	if !afterMutation && !roadmapSyncDebounceOK(project) {
		return // a read only re-syncs occasionally; mutations always push through
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	child := exec.Command(exe, "roadmap", project, "--sync")
	child.Env = os.Environ()
	child.Stdin = nil
	if lf := roadmapSyncLog(); lf != nil {
		fmt.Fprintf(lf, "\n=== roadmap sync %s @ %s ===\n", project, time.Now().Format(time.RFC3339))
		child.Stdout, child.Stderr = lf, lf
		defer lf.Close()
	}
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if child.Start() == nil {
		_ = child.Process.Release()
	}
}
