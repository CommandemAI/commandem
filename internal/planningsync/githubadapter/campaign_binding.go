package githubadapter

import (
	"errors"
	"regexp"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// CampaignBindingRequest converts an explicitly selected discovery row into
// the existing shared binding contract. This is local setup, not a new sync
// engine, permission probe or provider mutation.
type CampaignBindingRequest struct {
	SchemaVersion int                            `json:"schema_version"`
	Discovery     Discovery                      `json:"discovery"`
	Mapping       CampaignMapping                `json:"mapping"`
	LocalProject  string                         `json:"local_project"`
	BindingID     string                         `json:"binding_id"`
	Credential    collabsync.CredentialReference `json:"credential"`
	PrivacyMode   privacy.Mode                   `json:"privacy_mode,omitempty"`
}

var durableCampaignID = regexp.MustCompile(`^c-[0-9a-f]{8}$`)

func PrepareCampaignBinding(request CampaignBindingRequest) (planningsync.SaveBindingRequest, error) {
	d := request.Discovery
	if request.SchemaVersion != 1 || d.SchemaVersion != DiscoverySchemaVersion || d.Provider != "github" {
		return planningsync.SaveBindingRequest{}, errors.New("Campaign binding requires supported request and GitHub discovery schemas")
	}
	if !durableCampaignID.MatchString(request.Mapping.CampaignID) || strings.TrimSpace(request.LocalProject) == "" || strings.TrimSpace(request.BindingID) == "" {
		return planningsync.SaveBindingRequest{}, errors.New("Campaign binding requires a durable Campaign id, local project and binding id")
	}
	if _, _, err := splitRepository(d.Repository); err != nil {
		return planningsync.SaveBindingRequest{}, err
	}
	if d.Account == "" || d.Profile == "" || strings.TrimSpace(d.AuthenticatedLogin) == "" ||
		(d.AuthenticationSource != "gh_cli_current" && d.AuthenticationSource != "gh_cli_stored_account") {
		return planningsync.SaveBindingRequest{}, errors.New("Campaign binding requires the exact discovered account, Profile and authentication evidence")
	}
	if err := ValidateCampaignMapping(d, request.Mapping); err != nil {
		return planningsync.SaveBindingRequest{}, err
	}
	mode, err := privacy.ParseMode(string(request.PrivacyMode))
	if err != nil {
		return planningsync.SaveBindingRequest{}, err
	}
	if mode == privacy.ModeIncognito {
		return planningsync.SaveBindingRequest{}, errors.New("Incognito refuses durable Campaign binding setup")
	}
	credential := request.Credential
	if credential.Reference != "" {
		return planningsync.SaveBindingRequest{}, errors.New("read-only Campaign selection does not accept credential values or references; configure delivery credentials separately")
	}
	if credential.Profile == "" {
		credential.Profile = d.Profile
	}
	if credential.Profile != d.Profile {
		return planningsync.SaveBindingRequest{}, errors.New("Campaign credential reference belongs to another Profile")
	}
	var operations Operations
	switch request.Mapping.DestinationKind {
	case "milestone":
		operations = d.MilestoneOperations
	case "project_v2":
		operations = d.ProjectV2Operations
	default:
		return planningsync.SaveBindingRequest{}, errors.New("local-only keeps the Campaign unbound; no external binding is created")
	}
	if operations.Read != Supported {
		return planningsync.SaveBindingRequest{}, errors.New("selected Campaign destination has no supported read evidence")
	}
	// Read discovery is never upgraded to write permission. Even if a caller
	// supplies an optimistic Operations value, this setup advertises no
	// mutations and rejects outbound projections through the common runtime.
	kind := request.Mapping.DestinationKind
	setup := planningsync.BindingSetup{
		Binding: planningsync.Binding{
			ID: request.BindingID, LocalProject: request.LocalProject, RemoteContainer: d.Repository,
			Connection: planningsync.ConnectionRef{Provider: "github", Account: d.Account, Profile: d.Profile},
			Direction:  planningsync.DirectionImport, Authority: planningsync.AuthorityLocalPrimary,
			Mapping: planningsync.MappingProfile{Version: "github-campaign-read/v1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{
				planningsync.KindCampaign: {RemoteKind: kind, ProjectionMode: planningsync.ProjectionObject},
			}},
			RemoteObject: &planningsync.RemoteObjectRef{
				Source:     planningsync.ObjectRef{Project: request.LocalProject, Kind: planningsync.KindCampaign, ID: request.Mapping.CampaignID},
				RemoteKind: kind, RemoteID: request.Mapping.RemoteID,
			},
		},
		Capabilities: planningsync.Capabilities{Provider: "github", EvidenceRevision: d.EvidenceRevision,
			Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{planningsync.KindCampaign: {
				RemoteKinds: []string{kind}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject},
				PrivateResources: collabsync.Capability{Support: collabsync.SupportUnsupported, Reason: "read discovery does not certify private synchronization"},
			}},
		},
		Credential: credential, SyncPosture: planningsync.SyncPostureBound, PrivacyMode: mode,
	}
	if err := planningsync.ValidateBinding(setup.Binding); err != nil {
		return planningsync.SaveBindingRequest{}, err
	}
	if err := planningsync.ValidateCapabilities(setup.Capabilities); err != nil {
		return planningsync.SaveBindingRequest{}, err
	}
	return planningsync.SaveBindingRequest{SchemaVersion: 1, Setup: setup}, nil
}
