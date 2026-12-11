package main

import (
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// maxOutsideLanes bounds the git reads one command makes for lanes that are
// not squadron members. A project rarely has more live workbenches than this.
const maxOutsideLanes = 16

var outsideDirs sync.Map // project -> []string, one `git worktree list` per command

// projectLanes returns the project's workbench lanes that hold unlanded work,
// for outside-lane overlap detection. gitOf is the command's cached per-dir
// git observation, so a lane that is also a member costs nothing extra.
func projectLanes(project string, gitOf func(string) (squadron.GitState, bool)) []squadron.LaneTouch {
	dirs := outsideLaneDirs(project)
	var out []squadron.LaneTouch
	for i, dir := range dirs {
		if i >= maxOutsideLanes {
			break
		}
		g, ok := gitOf(dir)
		if !ok || len(g.Touched) == 0 {
			continue
		}
		out = append(out, squadron.LaneTouch{
			Lane: strings.TrimPrefix(g.Branch, workbench.BranchPrefix), Dir: dir, Branch: g.Branch, Paths: g.Touched,
		})
	}
	return out
}

// outsideLaneDirs lists the project's workbench dirs, cached per command.
func outsideLaneDirs(project string) []string {
	var dirs []string
	if v, ok := outsideDirs.Load(project); ok {
		dirs = v.([]string)
	} else {
		if configs, err := registry.Load(); err == nil {
			for _, c := range configs {
				if c.Name == project && c.WorkingDir != "" {
					dirs, _ = workbench.Dirs(c.WorkingDir)
					break
				}
			}
		}
		outsideDirs.Store(project, dirs)
	}
	return dirs
}
