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

// baseProjects drops every workbench copy whose base project is registered.
// A workbench is a copy of its base's manifest, so listing both repeats each
// owner step once per copy (AgenticBot, AgenticBot-claude, AgenticBot-claude-2
// all listed the same steps). The relation is the registry's own: the
// agent-worktree tag plus the longest registered dash-prefix base
// (workbench.NormalizeProject). An orphan workbench (base not registered) is
// kept, never silently dropped.
func baseProjects(configs []registry.ProjectConfig) []registry.ProjectConfig {
	all := make([]workbench.Tagged, 0, len(configs))
	for _, c := range configs {
		all = append(all, workbench.Tagged{Name: c.Name, Tags: c.Tags})
	}
	var out []registry.ProjectConfig
	for _, c := range configs {
		if workbench.NormalizeProject(c.Name, all) != c.Name {
			continue
		}
		out = append(out, c)
	}
	return out
}

// restartOpenSteps lists every open owner step of the base projects with the
// owner's recorded answer when there is one, most recently asked first (Build
// puts the chat's own project ahead and caps the list). Best effort and
// bounded: an unreadable manifest is skipped. It reads only the answers
// sidecar, never a transcript.
func restartOpenSteps() []restartbrief.Step {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	answers := ownerask.ReadAnswers().Answers
	var out []restartbrief.Step
	for _, c := range baseProjects(configs) {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue
		}
		for _, st := range rules.OwnerSteps(c.Name, cfg.Missions) {
			step := restartbrief.Step{Project: st.Project, Text: st.Title, Asked: st.Asked}
			if a, ok := answers[st.ID()]; ok && a.Answered {
				step.Answer = a.Excerpt
			}
			out = append(out, step)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Asked != out[j].Asked {
			return out[i].Asked > out[j].Asked // RFC3339 sorts as text; unknown ("") last
		}
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].Text < out[j].Text
	})
	return out
}
