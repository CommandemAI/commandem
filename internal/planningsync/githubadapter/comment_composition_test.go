package githubadapter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func missionCommentFixture(t *testing.T) (collabsync.CapabilityBinding, MissionCommentRequest, planningsync.Binding) {
	t.Helper()
	binding := planningsync.Binding{
		ID: "planning-mission", LocalProject: "demo", RemoteContainer: "octo/repository",
		Connection:   planningsync.ConnectionRef{Provider: Provider, Account: "octo", Profile: "work"},
		RemoteObject: &planningsync.RemoteObjectRef{Source: planningsync.ObjectRef{Project: "demo", Kind: planningsync.KindMission, ID: "m-12345678"}, RemoteKind: "issue", RemoteID: "42"},
	}
	contract, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	planning := collabsync.CapabilityBinding{ID: binding.ID, Capability: planningsync.RuntimeCapability, Provider: Provider, Account: "octo", Profile: "work", LocalProject: "demo", RemoteContainer: binding.RemoteContainer, Contract: contract}
	req := MissionCommentRequest{Forge: "github", StateDir: t.TempDir(), Operation: collabsync.OperationCreate, PrivacyMode: privacy.ModeStandard, Acknowledged: true,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "comment-1", Revision: "rev-1", Body: "Comment content", Visibility: collabsync.VisibilityShared, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}, Target: collabsync.TargetRef{Kind: collabsync.TargetMission, ProjectID: "demo", ObjectID: "m-12345678"}},
	}
	return planning, req, binding
}

func TestComposeMissionCommentWriteReusesPlanningConnection(t *testing.T) {
	planning, req, _ := missionCommentFixture(t)
	// No executable can be found: preparation must never authenticate or run gh.
	t.Setenv("PATH", t.TempDir())
	composed, composition, err := ComposeMissionCommentWrite(planning, req)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(planning.ID))
	want := collabsync.ForgeCommentWriteRequest{SchemaVersion: collabsync.ForgeCommentWriteSchemaVersion, BindingID: "planning-comments-" + hex.EncodeToString(digest[:])[:12], Forge: req.Forge, StateDir: req.StateDir, Account: planning.Account, Profile: planning.Profile, Owner: "octo", Repo: "repository", Issue: 42, Source: req.Source, Operation: req.Operation, PrivacyMode: req.PrivacyMode, Acknowledged: req.Acknowledged, PrivateSyncEnabled: req.PrivateSyncEnabled}
	if !reflect.DeepEqual(composed, want) {
		t.Fatalf("composed request differs: %+v", composed)
	}
	plan, err := collabsync.PrepareForgeCommentWrite(composed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Request, composed) || !plan.Review.Allowed {
		t.Fatalf("request changed or blocked: %+v", plan.Review)
	}
	wantRows := CommentComposition{Capabilities: []CommentCapabilityRow{{Capability: "issue_comments", Provider: collabsync.ForgeGitHubProvider, Support: "supported"}, {Capability: "discussions", Support: "unavailable"}, {Capability: "attachments", Support: "unsupported"}}}
	if !reflect.DeepEqual(composition, wantRows) {
		t.Fatalf("capability disclosure = %+v", composition)
	}
	again, rows, err := ComposeMissionCommentWrite(planning, req)
	if err != nil || !reflect.DeepEqual(again, composed) || !reflect.DeepEqual(rows, composition) {
		t.Fatal("composition is not deterministic")
	}
	entries, err := os.ReadDir(req.StateDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("preparation wrote state: %v / %v", entries, err)
	}
}

func TestComposeMissionCommentWriteRefusals(t *testing.T) {
	targetError := "Mission comment composition requires a Mission target; Task and Campaign targets are unsupported"
	tests := []struct {
		name, message string
		mutate        func(*collabsync.CapabilityBinding, *MissionCommentRequest, *planningsync.Binding)
	}{
		{"Task", targetError, func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.Source.Kind = planningsync.KindTask
		}},
		{"Campaign", targetError, func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Target.Kind = collabsync.TargetCampaign
		}},
		{"Task target", targetError, func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Target.Kind = "task"
		}},
		{"Campaign binding", targetError, func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.Source.Kind = planningsync.KindCampaign
		}},
		{"unbound", "Mission comment composition requires an already-bound remote issue", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject = nil
		}},
		{"remote kind", "Mission comment composition requires an already-bound remote issue", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.RemoteKind = "discussion"
		}},
		{"attachments", "Mission comment composition does not support attachments", func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Attachments = []collabsync.AttachmentRef{{ID: "attachment"}}
		}},
		{"Mission mismatch", "Mission comment composition requires the exact bound Mission and project", func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Target.ObjectID = "m-87654321"
		}},
		{"project mismatch", "Mission comment composition requires the exact bound Mission and project", func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Target.ProjectID = "other"
		}},
		{"remote project mismatch", "Mission comment composition requires the exact bound Mission and project", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.Source.Project = "other"
		}},
		{"issue number", "Mission comment composition requires a positive issue number", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.RemoteID = "node-id"
		}},
		{"zero issue", "Mission comment composition requires a positive issue number", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.RemoteObject.RemoteID = "0"
		}},
		{"connection mismatch", "Mission comment composition requires matching durable Planning connection and contract identities", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.Connection.Profile = "other"
		}},
		{"import-only binding", "Mission comment composition requires an outbound-capable Planning binding; an import-only binding is refused", func(_ *collabsync.CapabilityBinding, _ *MissionCommentRequest, b *planningsync.Binding) {
			b.Direction = planningsync.DirectionImport
		}},
		{"wrong capability", "Mission comment composition requires a durable GitHub Planning binding", func(p *collabsync.CapabilityBinding, _ *MissionCommentRequest, _ *planningsync.Binding) {
			p.Capability = collabsync.CollaborationCapability
		}},
		{"Note", "Mission comment composition requires a Comment source", func(_ *collabsync.CapabilityBinding, r *MissionCommentRequest, _ *planningsync.Binding) {
			r.Source.Kind = collabsync.ArtifactNote
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			planning, req, binding := missionCommentFixture(t)
			tt.mutate(&planning, &req, &binding)
			contract, err := json.Marshal(binding)
			if err != nil {
				t.Fatal(err)
			}
			planning.Contract = contract
			got, rows, err := ComposeMissionCommentWrite(planning, req)
			if err == nil || err.Error() != tt.message {
				t.Fatalf("error = %v, want %q", err, tt.message)
			}
			if !reflect.DeepEqual(got, collabsync.ForgeCommentWriteRequest{}) || len(rows.Capabilities) != 3 {
				t.Fatal("refusal returned a write or omitted disclosure")
			}
		})
	}
}
