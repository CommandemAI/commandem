package roadmapsource

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
)

const OmissionCampaignComments OmissionKind = "campaign_comments"

// CampaignProjection is one authored Campaign, not a recursive Mission export.
// Comments belong to the collaboration thread contract, never a description
// concatenation. Their omission stays visible and their bytes bind the source
// revision so a previously reviewed source cannot survive a thread edit.
type CampaignProjection struct {
	Source    planningsync.PlanningObject `json:"source"`
	Omissions []Omission                  `json:"omissions"`
}

// ProjectCampaign projects only authored Campaign fields. It invents no
// Project parent id, roll-up status, Mission membership or provider identity.
func ProjectCampaign(project string, campaign registry.Campaign) (CampaignProjection, error) {
	if project == "" || project != strings.TrimSpace(project) {
		return CampaignProjection{}, fmt.Errorf("exact project identity is required")
	}
	if !validDurableID(campaign.Id, "c-") {
		return CampaignProjection{}, fmt.Errorf("Campaign requires a durable c-xxxxxxxx id before Planning projection")
	}
	projection := CampaignProjection{
		Source: planningsync.PlanningObject{
			Ref:    planningsync.ObjectRef{Project: project, Kind: planningsync.KindCampaign, ID: campaign.Id},
			Fields: make(map[planningsync.Field]string),
		},
		Omissions: []Omission{},
	}
	putField(projection.Source.Fields, planningsync.FieldTitle, campaign.Title)
	putField(projection.Source.Fields, planningsync.FieldDescription, campaign.Why)
	putField(projection.Source.Fields, planningsync.FieldStatus, campaign.Status)
	putField(projection.Source.Fields, planningsync.FieldDue, campaign.Due)
	putField(projection.Source.Fields, planningsync.FieldDesign, campaign.Design)
	if len(campaign.Comments) > 0 {
		projection.Omissions = append(projection.Omissions, Omission{
			Kind: OmissionCampaignComments, Count: len(campaign.Comments),
			Reason: "Campaign comments remain owned by the collaboration thread contract; they are not merged into the Planning description",
		})
	}
	// Hash the full authored tuple, including omitted thread state and blank
	// fields. The tuple is not serialized into the response or persisted.
	raw, err := json.Marshal(struct {
		Project  string            `json:"project"`
		Campaign registry.Campaign `json:"campaign"`
	}{project, campaign})
	if err != nil {
		return CampaignProjection{}, fmt.Errorf("encode Campaign Planning source: %w", err)
	}
	sum := sha256.Sum256(raw)
	projection.Source.Revision = "sha256:" + hex.EncodeToString(sum[:])
	return projection, nil
}
