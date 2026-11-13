package workbench

import (
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// Base says which registered project owns a project's Missions and, when the
// project is a lane (workbench), which lane it is. Basis records how it was
// decided: "git" (shared git common dir), "name" (the dash-prefix name rule),
// "self" (no base found), "unregistered".
type Base struct {
	Project    string // the project that owns the Missions (the base)
	Worktree   string // the lane's own registered name when it is not the base; "" on the base
	Basis      string
	HeadCommit string // git rev-parse HEAD in the project's working dir; "" on failure
}

// ResolveBaseNoGit resolves by the registry and the name rule only, running no
// subprocess (the private demo forbids any external process).
func ResolveBaseNoGit(project string) Base {
	configs, err := registry.Load()
	if err != nil {
		return Base{Project: project, Basis: "unregistered"}
	}
	var cfg *registry.ProjectConfig
	for i := range configs {
		if configs[i].Name == project {
			cfg = &configs[i]
		}
	}
	if cfg == nil {
		return Base{Project: project, Basis: "unregistered"}
	}
	all := make([]Tagged, 0, len(configs))
	for _, c := range configs {
		all = append(all, Tagged{Name: c.Name, Tags: c.Tags})
	}
	if nb := NormalizeProject(project, all); nb != project {
		return Base{Project: nb, Worktree: project, Basis: "name"}
	}
	b := Base{Project: project, Basis: "self"}
	if IsLaneProject(cfg.Tags, cfg.WorkingDir) {
		b.Worktree = project
	}
	return b
}

// ResolveBase loads the registry and resolves project. It never errors: every
// failure falls back (fail open, like guard.go) and the Basis says how.
func ResolveBase(project string) Base {
	configs, err := registry.Load()
	if err != nil {
		return Base{Project: project, Basis: "unregistered"}
	}
	return resolveBaseIn(project, configs)
}

func resolveBaseIn(project string, configs []registry.ProjectConfig) Base {
	var cfg *registry.ProjectConfig
	for i := range configs {
		if configs[i].Name == project {
			cfg = &configs[i]
			break
		}
	}
	if cfg == nil {
		return Base{Project: project, Basis: "unregistered"}
	}
	b := Base{Project: project, Basis: "self"}
	if head, err := git(cfg.WorkingDir, "rev-parse", "HEAD"); err == nil {
		b.HeadCommit = strings.TrimSpace(head)
	}
	top, terr := gitToplevel(cfg.WorkingDir)
	primaryRaw, perr := PrimaryDir(cfg.WorkingDir)
	if terr == nil && perr == nil {
		primary := resolvePath(primaryRaw)
		if top == primary {
			b.Basis = "git"
			return b
		}
		myCommon, ok := commonDir(cfg.WorkingDir)
		if ok {
			for _, other := range configs {
				if other.Name == project || other.WorkingDir == "" || IsLaneProject(other.Tags, other.WorkingDir) {
					continue
				}
				if resolvePath(other.WorkingDir) != primary {
					continue
				}
				if oc, ok2 := commonDir(other.WorkingDir); ok2 && oc == myCommon {
					b.Project, b.Worktree, b.Basis = other.Name, project, "git"
					return b
				}
			}
		}
	}
	// Git could not decide (no git, or no registered project at the primary):
	// the existing name rule.
	all := make([]Tagged, 0, len(configs))
	for _, c := range configs {
		all = append(all, Tagged{Name: c.Name, Tags: c.Tags})
	}
	if nb := NormalizeProject(project, all); nb != project {
		b.Project, b.Worktree, b.Basis = nb, project, "name"
		return b
	}
	if IsLaneProject(cfg.Tags, cfg.WorkingDir) {
		b.Worktree = project
	}
	return b
}
