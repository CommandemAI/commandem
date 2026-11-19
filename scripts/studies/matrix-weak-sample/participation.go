package main

import (
	"errors"

	"github.com/CommandemAI/commandem/internal/matrixtraining/participation"
)

// Resolve copied metadata only. A snapshot is complete for this explicit
// inventory, not proof of any live registry, file or account state.
func freezeParticipation(input *frozenInput) (*participation.Resolution, error) {
	if input.ParticipationConfig == nil {
		return nil, nil
	}
	refuse := func() (*participation.Resolution, error) {
		return nil, errors.New("invalid frozen participation config; no export written")
	}
	projects := map[string]bool{}
	for _, session := range input.Extraction.Inventory {
		projects[session.Project] = true
	}
	if len(projects) != len(input.ParticipationConfig.Projects) {
		return refuse()
	}
	for _, project := range input.ParticipationConfig.Projects {
		if !projects[project.Name] {
			return refuse()
		}
	}
	resolved, err := participation.Resolve(*input.ParticipationConfig)
	if err != nil {
		return refuse()
	}
	for project, value := range input.Spec.Participation {
		if resolvedValue, found := resolved.Participation[project]; !found || value != resolvedValue {
			return refuse()
		}
	}
	if previous := input.Spec.InputHashes["participation_config"]; previous != "" && previous != resolved.ConfigHash {
		return refuse()
	}
	input.Spec.InputHashes["participation_config"] = resolved.ConfigHash
	input.Spec.Participation = resolved.Participation
	return &resolved, nil
}
