package main

import (
	"sort"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/restartbrief"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func init() { agents.RestartOpenSteps = restartOpenSteps }

// restartOpenSteps reads only the current project's owner steps. A registered
// workbench uses its base manifest and answer IDs, with the lane's project
// label for the brief. An orphan workbench keeps its own manifest.
func restartOpenSteps(project string) []restartbrief.Step {
	if project == "" {
		return nil
	}
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	all := make([]workbench.Tagged, 0, len(configs))
	for _, c := range configs {
		all = append(all, workbench.Tagged{Name: c.Name, Tags: c.Tags})
	}
	base := workbench.NormalizeProject(project, all)
	for _, c := range configs {
		if c.Name != base {
			continue
		}
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			return nil
		}
		answers := ownerask.ReadAnswers().Answers
		var out []restartbrief.Step
		for _, st := range rules.OwnerSteps(c.Name, cfg.Missions) {
			step := restartbrief.Step{Project: project, Text: st.Title, Asked: st.Asked}
			if a, ok := answers[st.ID()]; ok && a.Answered {
				step.Answer = a.Excerpt
			}
			out = append(out, step)
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Asked != out[j].Asked {
				return out[i].Asked > out[j].Asked // RFC3339, unknown dates last
			}
			return out[i].Text < out[j].Text
		})
		return out
	}
	return nil
}
