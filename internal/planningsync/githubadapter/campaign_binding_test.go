package githubadapter

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

func campaignBindingRequest(t *testing.T) CampaignBindingRequest {
	t.Helper()
	d, err := Discover(context.Background(), &fakeRunner{
		projectErr: context.Canceled,
		milestones: []byte(`[{"number":3,"node_id":"MI_3","title":"Release","state":"open"}]`),
	}, "owner/private", "selected-account", "work")
	if err != nil {
		t.Fatal(err)
	}
	return CampaignBindingRequest{SchemaVersion: 1, Discovery: d,
		Mapping:      CampaignMapping{CampaignID: "c-12345678", DestinationKind: "milestone", RemoteID: "3", EvidenceRevision: d.EvidenceRevision},
		LocalProject: "Demo", BindingID: "campaign-binding", Credential: collabsync.CredentialReference{Profile: "work"},
	}
}

func TestCampaignBindingUsesSharedRuntimeWithoutEnablingWrites(t *testing.T) {
	request := campaignBindingRequest(t)
	prepared, err := PrepareCampaignBinding(request)
	if err != nil {
		t.Fatal(err)
	}
	again, err := PrepareCampaignBinding(request)
	if err != nil || !reflect.DeepEqual(prepared, again) {
		t.Fatalf("not deterministic: %v", err)
	}
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), nil)
	runtime := planningsync.NewRuntime(store)
	for replay := 0; replay < 2; replay++ {
		stored, err := runtime.SaveBinding(prepared.Setup)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Provider != "github" || stored.Account != "selected-account" || stored.Profile != "work" || stored.PushEnabled || !stored.PullEnabled {
			t.Fatalf("wrong binding: %+v", stored)
		}
		var binding planningsync.Binding
		if err := json.Unmarshal(stored.Contract, &binding); err != nil {
			t.Fatal(err)
		}
		if binding.RemoteObject.Source.ID != request.Mapping.CampaignID || binding.RemoteObject.RemoteID != "3" {
			t.Fatalf("lost exact target: %+v", binding)
		}
	}
	state, _, err := store.Load()
	if err != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 0 {
		t.Fatalf("wrong replay footprint: %+v / %v", state, err)
	}
	_, err = planningsync.PreviewProjection(planningsync.PlanningObject{Ref: prepared.Setup.Binding.RemoteObject.Source, Revision: "local-1", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "Changed"}}, prepared.Setup.Binding, prepared.Setup.Capabilities, planningsync.OperationUpdate)
	if err == nil {
		t.Fatal("read discovery activated a provider mutation")
	}
}

func TestCampaignBindingRejectsStaleRetargetedOrPrivateModeEvidence(t *testing.T) {
	for _, mutate := range []func(*CampaignBindingRequest){
		func(r *CampaignBindingRequest) { r.Discovery.SchemaVersion = 2 },
		func(r *CampaignBindingRequest) { r.Discovery.Account = "other" },
		func(r *CampaignBindingRequest) { r.Mapping.RemoteID = "99" },
		func(r *CampaignBindingRequest) { r.Mapping.CampaignID = "Release" },
		func(r *CampaignBindingRequest) { r.Credential.Profile = "other" },
		func(r *CampaignBindingRequest) { r.Credential.Reference = "UNUSED_CREDENTIAL_REFERENCE" },
		func(r *CampaignBindingRequest) { r.PrivacyMode = privacy.ModeIncognito },
		func(r *CampaignBindingRequest) { r.Mapping.DestinationKind = "project_v2" },
		func(r *CampaignBindingRequest) { r.Mapping.DestinationKind = "local_only"; r.Mapping.RemoteID = "" },
	} {
		request := campaignBindingRequest(t)
		mutate(&request)
		if _, err := PrepareCampaignBinding(request); err == nil {
			t.Fatalf("invalid mapping accepted: %+v", request.Mapping)
		}
	}
}

func TestCampaignBindingKeepsProjectNodeDistinctFromMilestoneNumber(t *testing.T) {
	request := campaignBindingRequest(t)
	d, err := Discover(context.Background(), &fakeRunner{
		projects:   []byte(`{"data":{"repository":{"nameWithOwner":"owner/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[{"id":"PVT_2","number":2,"title":"Release","public":false,"owner":{"login":"owner"}}],"pageInfo":{"hasNextPage":false}}}}}`),
		milestones: []byte(`[{"number":2,"node_id":"MI_2","title":"Release","state":"open"}]`),
	}, "owner/private", "selected-account", "work")
	if err != nil {
		t.Fatal(err)
	}
	request.Discovery = d
	request.Mapping = CampaignMapping{CampaignID: "c-12345678", DestinationKind: "project_v2", RemoteID: "PVT_2", EvidenceRevision: d.EvidenceRevision}
	prepared, err := PrepareCampaignBinding(request)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Setup.Binding.RemoteObject.RemoteKind != "project_v2" || prepared.Setup.Binding.RemoteObject.RemoteID != "PVT_2" {
		t.Fatal("Project was confused with the similarly named Milestone")
	}
	request.Mapping.RemoteID = "2"
	if _, err := PrepareCampaignBinding(request); err == nil {
		t.Fatal("Milestone number accepted as Project node")
	}
}
