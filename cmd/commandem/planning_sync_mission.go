package main

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

// The caller supplies mapping/capability evidence, never a hand-built source.
// This read seam is not write permission, a send approval or a fresh remote
// capability probe. Those remain at the shared review/runtime boundary.
type missionPlanningPreviewRequest struct {
	SchemaVersion          int                       `json:"schema_version"`
	LocalProject           string                    `json:"local_project"`
	MissionID              string                    `json:"mission_id"`
	ExpectedSourceRevision string                    `json:"expected_source_revision,omitempty"`
	Binding                planningsync.Binding      `json:"binding"`
	Capabilities           planningsync.Capabilities `json:"capabilities"`
	Operation              planningsync.Operation    `json:"operation"`
}

func previewRegisteredMission(request missionPlanningPreviewRequest) (roadmapsource.MissionProjection, planningsync.Preview, error) {
	var source roadmapsource.MissionProjection
	var preview planningsync.Preview
	if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return source, preview, err
	}
	manifest, mission, err := readRegisteredPlanningMission(request.LocalProject, request.MissionID)
	if err != nil {
		return source, preview, err
	}
	source, err = roadmapsource.ProjectMission(request.LocalProject, mission, manifest.Campaigns)
	if err != nil {
		return source, preview, err
	}
	if request.ExpectedSourceRevision != "" && request.ExpectedSourceRevision != source.Source.Revision {
		return source, preview, fmt.Errorf("authored Mission source changed or expected revision is invalid; reopen the preview before review")
	}
	preview, err = planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	return source, preview, err
}

// Resolve the exact authored parent once, without fuzzy lookup, migration or
// operations-store access. Task and Mission previews share this read boundary.
func readRegisteredPlanningMission(localProject, missionID string) (registry.ProjectConfig, registry.Mission, error) {
	var manifest registry.ProjectConfig
	if localProject == "" || localProject != strings.TrimSpace(localProject) || missionID == "" {
		return manifest, registry.Mission{}, fmt.Errorf("exact registered project and durable Mission id are required")
	}
	projects, err := registry.Load()
	if err != nil {
		return manifest, registry.Mission{}, fmt.Errorf("resolve registered project: %w", err)
	}
	var selected *registry.ProjectConfig
	for i := range projects {
		if projects[i].Name == localProject {
			if selected != nil {
				return manifest, registry.Mission{}, fmt.Errorf("registered project identity is ambiguous")
			}
			selected = &projects[i]
		}
	}
	if selected == nil {
		return manifest, registry.Mission{}, fmt.Errorf("Mission preview requires one exact registered project identity; fuzzy matches are refused")
	}
	manifest, err = registry.LoadManifest(selected.WorkingDir)
	if err != nil {
		return manifest, registry.Mission{}, fmt.Errorf("read authored roadmap: %w", err)
	}
	var mission *registry.Mission
	for i := range manifest.Missions {
		if manifest.Missions[i].Id == missionID {
			if mission != nil {
				return manifest, registry.Mission{}, fmt.Errorf("Mission id is ambiguous in the authored roadmap")
			}
			mission = &manifest.Missions[i]
		}
	}
	if mission == nil {
		return manifest, registry.Mission{}, fmt.Errorf("durable Mission id is absent from the authored roadmap; positions and titles are not identities")
	}
	return manifest, *mission, nil
}
