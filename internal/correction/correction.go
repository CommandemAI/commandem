// Package correction decides, deterministically, which projects' live chats
// receive an owner correction. No model output feeds it: the inputs are the
// registry (base project, memory-share and privacy policy) and an explicit
// owner flag. Fail closed: an unresolvable source never fans out.
package correction

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

const (
	ScopeProject = "project"
	ScopeFleet   = "fleet"
	// ScopePrivate marks a correction from a project that opted out of
	// sharing (or is privacy-sensitive): it reaches only its own family.
	ScopePrivate = "private"
)

// Plan is the resolved routing for one correction.
type Plan struct {
	Base       string   // registered base project the correction belongs to
	Scope      string   // project | fleet | private
	Recipients []string // registered project names whose live chats get it
}

// BaseOf maps a registered project (possibly a workbench lane) to its base.
func BaseOf(name string, configs []registry.ProjectConfig) string {
	all := make([]workbench.Tagged, len(configs))
	for i, c := range configs {
		all[i] = workbench.Tagged{Name: c.Name, Tags: c.Tags}
	}
	return workbench.NormalizeProject(name, all)
}

// Resolve plans delivery of a correction made in source. fleet asks for every
// project's chats; it is refused (an error, nothing announced) when the
// source project does not share memory, so a private project's correction
// never leaves its own base-plus-workbench family. Recipients outside the
// family must themselves share memory.
func Resolve(configs []registry.ProjectConfig, source string, fleet bool) (Plan, error) {
	var src *registry.ProjectConfig
	for i := range configs {
		if strings.EqualFold(configs[i].Name, source) {
			src = &configs[i]
			break
		}
	}
	if src == nil {
		return Plan{}, fmt.Errorf("project %q is not registered; correction not routed", source)
	}
	base := BaseOf(src.Name, configs)
	if !isRegistered(configs, base) {
		return Plan{}, fmt.Errorf("base project %q is not registered; correction not routed", base)
	}
	shared := shares(configs, *src)
	p := Plan{Base: base, Scope: ScopeProject}
	if !shared {
		p.Scope = ScopePrivate
		if fleet {
			return Plan{}, fmt.Errorf("project %q does not share memory (privacy or [memory] share=false); a fleet-wide correction would leave it. Drop --fleet to keep it inside the project", base)
		}
	} else if fleet {
		p.Scope = ScopeFleet
	}
	for _, c := range configs {
		inFamily := BaseOf(c.Name, configs) == base
		switch {
		case inFamily:
		case p.Scope == ScopeFleet && shares(configs, c):
		default:
			continue
		}
		p.Recipients = append(p.Recipients, c.Name)
	}
	sort.Strings(p.Recipients)
	return p, nil
}

func isRegistered(configs []registry.ProjectConfig, name string) bool {
	for _, c := range configs {
		if c.Name == name {
			return true
		}
	}
	return false
}

// shares reports whether c and its base project both permit memory sharing.
func shares(configs []registry.ProjectConfig, c registry.ProjectConfig) bool {
	if !registry.MemorySharedOrDefault(c) {
		return false
	}
	base := BaseOf(c.Name, configs)
	for _, b := range configs {
		if b.Name == base {
			return registry.MemorySharedOrDefault(b)
		}
	}
	return false
}
