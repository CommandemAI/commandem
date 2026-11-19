package main

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/roadmapsource"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Like the Mission seam, this request supplies provider mapping evidence but
// never a hand-authored source. A source hash is not a human approval or a
// current provider permission check.
type campaignPlanningPreviewRequest struct {
	SchemaVersion          int                       `json:"schema_version"`
	LocalProject           string                    `json:"local_project"`
	CampaignID             string                    `json:"campaign_id"`
	ExpectedSourceRevision string                    `json:"expected_source_revision,omitempty"`
	Binding                planningsync.Binding      `json:"binding"`
	Capabilities           planningsync.Capabilities `json:"capabilities"`
	Operation              planningsync.Operation    `json:"operation"`
}

func previewRegisteredCampaign(request campaignPlanningPreviewRequest) (roadmapsource.CampaignProjection, planningsync.Preview, error) {
	var source roadmapsource.CampaignProjection
	var preview planningsync.Preview
	if err := planningsync.ValidateSurfaceSchema(request.SchemaVersion); err != nil {
		return source, preview, err
	}
	if request.LocalProject == "" || request.LocalProject != strings.TrimSpace(request.LocalProject) || request.CampaignID == "" {
		return source, preview, fmt.Errorf("exact registered project and durable Campaign id are required")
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
		return source, preview, fmt.Errorf("Campaign preview requires one exact registered project identity; fuzzy matches are refused")
	}
	manifest, err := registry.LoadManifest(selected.WorkingDir)
	if err != nil {
		return source, preview, fmt.Errorf("read authored roadmap: %w", err)
	}
	var campaign *registry.Campaign
	for i := range manifest.Campaigns {
		if manifest.Campaigns[i].Id == request.CampaignID {
			if campaign != nil {
				return source, preview, fmt.Errorf("Campaign id is ambiguous in the authored roadmap")
			}
			campaign = &manifest.Campaigns[i]
		}
	}
	if campaign == nil {
		return source, preview, fmt.Errorf("durable Campaign id is absent from the authored roadmap; positions and titles are not identities")
	}
	source, err = roadmapsource.ProjectCampaign(selected.Name, *campaign)
	if err != nil {
		return source, preview, err
	}
	if request.ExpectedSourceRevision != "" && request.ExpectedSourceRevision != source.Source.Revision {
		return source, preview, fmt.Errorf("authored Campaign source changed or expected revision is invalid; reopen the preview before review")
	}
	preview, err = planningsync.PreviewProjection(source.Source, request.Binding, request.Capabilities, request.Operation)
	return source, preview, err
}
