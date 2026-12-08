package agents

import (
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// ownWorkbenchesTTL bounds how stale the gate's view of a project's
// registered workbenches can be; a workbench registered after a chat started
// counts within this long, without a registry read on every tool call.
const ownWorkbenchesTTL = 30 * time.Second

var ownWorkbenchesCache struct {
	sync.Mutex
	at   map[string]time.Time
	dirs map[string][]string
}

// ownWorkbenches lists the canonical directories of workingDir's own
// registered workbenches (personalWrite counts them as the workspace).
func ownWorkbenches(workingDir string) []string {
	if workingDir == "" {
		return nil
	}
	c := &ownWorkbenchesCache
	c.Lock()
	defer c.Unlock()
	if at, ok := c.at[workingDir]; ok && time.Since(at) < ownWorkbenchesTTL {
		return c.dirs[workingDir]
	}
	cfgs, err := registry.Load()
	if err != nil {
		return nil
	}
	dirs := workbench.OwnRegisteredDirs(workingDir, cfgs)
	if c.at == nil {
		c.at, c.dirs = map[string]time.Time{}, map[string][]string{}
	}
	c.at[workingDir], c.dirs[workingDir] = time.Now(), dirs
	return dirs
}
