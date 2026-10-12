package githubadapter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

// MissionCommentRequest supplies collaboration content and review posture only.
// The durable Planning binding owns the connection and destination identities.
type MissionCommentRequest struct {
	Forge              string               `json:"forge"`
	StateDir           string               `json:"state_dir"`
	Source             collabsync.Source    `json:"source"`
	Operation          collabsync.Operation `json:"operation"`
	PrivacyMode        privacy.Mode         `json:"privacy_mode,omitempty"`
	Acknowledged       bool                 `json:"acknowledged"`
	PrivateSyncEnabled bool                 `json:"private_sync_enabled,omitempty"`
}

// CommentCapabilityRow discloses support without including collaboration content.
type CommentCapabilityRow struct {
	Capability string `json:"capability"`
	Provider   string `json:"provider,omitempty"`
	Support    string `json:"support"`
}

type CommentComposition struct {
	Capabilities []CommentCapabilityRow `json:"capabilities"`
}

// ComposeMissionCommentWrite routes Mission comments through the existing Notes
// and Comments review path. It neither probes credentials nor applies a write.
// Exact target checks prevent a Task or Campaign from inheriting a Mission's issue.
// An import-only Planning binding (Direction == DirectionImport) is refused: it
// mirrors PreviewProjection's outbound-direction guard so a comment never pushes
// through a binding the owner configured as inbound-only.
func ComposeMissionCommentWrite(planning collabsync.CapabilityBinding, req MissionCommentRequest) (collabsync.ForgeCommentWriteRequest, CommentComposition, error) {
	composition := CommentComposition{Capabilities: []CommentCapabilityRow{
		{Capability: "issue_comments", Provider: collabsync.ForgeGitHubProvider, Support: "supported"},
		{Capability: "discussions", Support: "unavailable"},
		{Capability: "attachments", Support: "unsupported"},
	}}
	refuse := func(message string) (collabsync.ForgeCommentWriteRequest, CommentComposition, error) {
		return collabsync.ForgeCommentWriteRequest{}, composition, errors.New(message)
	}
	if len(req.Source.Attachments) != 0 {
		return refuse("Mission comment composition does not support attachments")
	}
	if req.Source.Target.Kind != collabsync.TargetMission {
		return refuse("Mission comment composition requires a Mission target; Task and Campaign targets are unsupported")
	}
	if req.Source.Kind != collabsync.ArtifactComment {
		return refuse("Mission comment composition requires a Comment source")
	}
	if planning.Capability != planningsync.RuntimeCapability || planning.Provider != Provider || strings.TrimSpace(planning.ID) == "" || strings.TrimSpace(planning.Account) == "" || strings.TrimSpace(planning.Profile) == "" {
		return refuse("Mission comment composition requires a durable GitHub Planning binding")
	}
	var binding planningsync.Binding
	if json.Unmarshal(planning.Contract, &binding) != nil {
		return refuse("Mission comment composition requires a valid Planning binding contract")
	}
	if binding.RemoteObject == nil {
		return refuse("Mission comment composition requires an already-bound remote issue")
	}
	if binding.ID != planning.ID || binding.Connection.Provider != planning.Provider || binding.Connection.Account != planning.Account || binding.Connection.Profile != planning.Profile || binding.LocalProject != planning.LocalProject || binding.RemoteContainer != planning.RemoteContainer {
		return refuse("Mission comment composition requires matching durable Planning connection and contract identities")
	}
	if binding.Direction == planningsync.DirectionImport {
		return refuse("Mission comment composition requires an outbound-capable Planning binding; an import-only binding is refused")
	}
	remote := binding.RemoteObject
	if remote.Source.Kind != planningsync.KindMission {
		return refuse("Mission comment composition requires a Mission target; Task and Campaign targets are unsupported")
	}
	if remote.RemoteKind != "issue" {
		return refuse("Mission comment composition requires an already-bound remote issue")
	}
	if req.Source.Target.ObjectID == "" || remote.Source.ID != req.Source.Target.ObjectID || req.Source.Target.ProjectID == "" || remote.Source.Project != req.Source.Target.ProjectID || planning.LocalProject != req.Source.Target.ProjectID {
		return refuse("Mission comment composition requires the exact bound Mission and project")
	}
	owner, repo, err := splitRepository(planning.RemoteContainer)
	if err != nil {
		return refuse("Mission comment composition requires an exact owner/repo container")
	}
	issue, err := strconv.Atoi(remote.RemoteID)
	if err != nil || issue <= 0 || strconv.Itoa(issue) != remote.RemoteID {
		return refuse("Mission comment composition requires a positive issue number")
	}
	digest := sha256.Sum256([]byte(planning.ID))
	return collabsync.ForgeCommentWriteRequest{
		SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion,
		BindingID:     "planning-comments-" + hex.EncodeToString(digest[:])[:12],
		Forge:         req.Forge, StateDir: req.StateDir, Account: planning.Account, Profile: planning.Profile,
		Owner: owner, Repo: repo, Issue: issue, Source: req.Source, Operation: req.Operation,
		PrivacyMode: req.PrivacyMode, Acknowledged: req.Acknowledged, PrivateSyncEnabled: req.PrivateSyncEnabled,
	}, composition, nil
}
