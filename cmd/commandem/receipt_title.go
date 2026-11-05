package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// init wires the receipt Mission-title lookup. It reads the roadmap the same
// way Debrief does (loadDebriefMissions) and returns "" whenever any part of
// that read fails, so a receipt then falls back to its goal's first line.
func init() {
	agents.ReceiptMissionTitle = func(missionRef string) string {
		ref, ok := roadmap.ParseRef(missionRef)
		if !ok {
			return ""
		}
		cfgs, _ := registry.Load()
		byName := func(name string) *registry.ProjectConfig {
			for i := range cfgs {
				if cfgs[i].Name == name {
					return &cfgs[i]
				}
			}
			return nil
		}
		missions, found := loadDebriefMissions(byName, ref.Project, registry.RoadmapSourceFor)
		if !found {
			return ""
		}
		idx, ok := ref.Resolve(missions)
		if !ok {
			return ""
		}
		return missions[idx].Title
	}
}
