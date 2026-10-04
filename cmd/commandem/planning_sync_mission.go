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
	if request.LocalProject == "" || request.LocalProject != strings.TrimSpace(request.LocalProject) || request.MissionID == "" {
		return source, preview, fmt.Errorf("exact registered project and durable Mission id are required")
	}
	projects, err := registry.Load()
	if err != nil {
		return source, preview, fmt.Errorf("resolve registered project: %w", err)
	}
	var selected *registry.ProjectConfig
	for i := range projects {
		if projects[i].Name == request.LocalProject {
			if selected != nil {
				return source, preview, fmt.Errorf("registered project identity is ambiguous")
			}
			selected = &projects[i]
		}
	}
	if selected == nil {
		return source, preview, fmt.Errorf("Mission preview requires one exact registered project identity; fuzzy matches are refused")
	}
	manifest, err := registry.LoadManifest(selected.WorkingDir)
	if err != nil {
		return source, preview, fmt.Errorf("read authored roadmap: %w", err)
	}
	var mission *registry.Mission
	for i := range manifest.Missions {
		if manifest.Missions[i].Id == request.MissionID {
			if mission != nil {
				return source, preview, fmt.Errorf("Mission id is ambiguous in the authored roadmap")
			}
			mission = &manifest.Missions[i]
		}
	}
	if mission == nil {
		return source, preview, fmt.Errorf("durable Mission id is absent from the authored roadmap; positions and titles are not identities")
	}
	source, err = roadmapsource.ProjectMission(selected.Name, *mission, manifest.Campaigns)
	if err != nil {
		return source, preview, err
	}
	if request.ExpectedSourceRevision != "" && request.ExpectedSourceRevision != source.Source.Revision {
		return source, preview, fmt.Errorf("authored Mission source changed or expected revision is invalid; reopen the preview before review")
	}
	preview, err = planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	return source, preview, err
}
