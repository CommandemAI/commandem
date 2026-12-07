package main

import (
	"sort"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/restartbrief"
	"github.com/CommandemAI/commandem/internal/rules"
)

func init() { agents.RestartOpenSteps = restartOpenSteps }

// restartOpenSteps lists every open owner step with the owner's recorded answer
// when there is one. Best effort and bounded: an unreadable manifest is skipped.
// It reads only the answers sidecar, never a transcript.
func restartOpenSteps() []restartbrief.Step {
	configs, err := registry.Load()
	if err != nil {
		return nil
	}
	answers := ownerask.ReadAnswers().Answers
	var out []restartbrief.Step
	for _, c := range configs {
		cfg, err := registry.LoadManifest(c.WorkingDir)
		if err != nil {
			continue
		}
		for _, st := range rules.OwnerSteps(c.Name, cfg.Missions) {
			step := restartbrief.Step{Project: st.Project, Text: st.Title}
			if a, ok := answers[st.ID()]; ok && a.Answered {
				step.Answer = a.Excerpt
			}
			out = append(out, step)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].Text < out[j].Text
	})
	return out
}
