package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
)

const campaignPreviewManifest = `name = "Campaign Preview Fixture"
[[campaign]]
id = "c-1234abcd"
title = "Release"
why = "Audited release"
status = "next"
due = "2026-10-09"
design = "docs/design-fixture.md"
[[campaign.comment]]
text = "thread-only-content"
at = "2026-10-03T10:00:00Z"
[[campaign]]
id = "c-11111111"
title = "Release"
why = "Different Campaign with the same presentation title"
`

func campaignPreviewFixture(t *testing.T) (string, campaignPlanningPreviewRequest) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(campaignPreviewManifest), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "Campaign Preview Fixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	_, binding, caps := planningSyncFixture()
	binding.LocalProject = "Campaign Preview Fixture"
	binding.Mapping.Kinds[planningsync.KindCampaign] = binding.Mapping.Kinds[planningsync.KindMission]
	delete(binding.Mapping.Kinds, planningsync.KindMission)
	caps.Kinds[planningsync.KindCampaign] = caps.Kinds[planningsync.KindMission]
	delete(caps.Kinds, planningsync.KindMission)
	binding.RemoteObject = &planningsync.RemoteObjectRef{
		Source:     planningsync.ObjectRef{Project: binding.LocalProject, Kind: planningsync.KindCampaign, ID: "c-1234abcd"},
		RemoteKind: "work_item", RemoteID: "42",
	}
	return dir, campaignPlanningPreviewRequest{SchemaVersion: 1, LocalProject: binding.LocalProject,
		CampaignID: "c-1234abcd", Binding: binding, Capabilities: caps, Operation: planningsync.OperationUpdate}
}

func TestPlanningCampaignPreviewUsesCommonPlannerAndNeverAuthorizesIncognito(t *testing.T) {
	dir, request := campaignPreviewFixture(t)
	manifestPath := filepath.Join(dir, registry.ManifestName)
	before, _ := os.ReadFile(manifestPath)
	// Existing shared state must stay byte-inert as well as an absent store.
	operations := filepath.Join(os.Getenv("COMMANDEM_HOME"), "collaboration-operations.json")
	sentinel := []byte("existing-operation-state\n")
	if err := os.WriteFile(operations, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	path := writePlanningSyncFixture(t, "campaign.json", request)
	code, out := execVerb(t, "sync", "planning", "--preview-campaign", path, "--json")
	if code != 0 {
		t.Fatalf("preview exit=%d output=%s", code, out)
	}
	var response planningSyncResponse
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Preview == nil || response.CampaignSource == nil || response.MissionSource != nil {
		t.Fatalf("incomplete Campaign response %s / %v", out, err)
	}
	if response.CampaignSource.Source.Fields[planningsync.FieldDescription] != "Audited release" || len(response.CampaignSource.Omissions) != 1 || len(response.Preview.Losses) == 0 || strings.Contains(out, "thread-only-content") {
		t.Fatalf("source/comment/loss contract wrong: %s", out)
	}
	want, err := planningsync.PreviewProjection(response.CampaignSource.Source, request.Binding, request.Capabilities, request.Operation)
	if err != nil || response.Preview.Digest != want.Digest {
		t.Fatal("Campaign CLI introduced another planner")
	}
	if _, replay := execVerb(t, "sync", "planning", "--preview-campaign", path, "--json"); replay != out {
		t.Fatal("unchanged source output is not byte-stable")
	}
	if code, text := execVerb(t, "sync", "planning", "--preview-campaign", path); code != 0 || !strings.Contains(text, "Omitted campaign_comments") || !strings.Contains(text, "Separate privacy review") {
		t.Fatalf("human output hides boundary: %s", text)
	}
	for _, mode := range []struct {
		posture planningsync.SyncPosture
		privacy privacy.Mode
	}{
		{planningsync.SyncPostureBound, privacy.ModeIncognito},
		{planningsync.SyncPostureLocalOnly, privacy.ModeStandard},
	} {
		review, err := planningsync.ReviewOutbound(*response.Preview, planningsync.PrivacyReviewInput{
			SyncPosture: mode.posture, PrivacyMode: mode.privacy,
			ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationInternal}, ProviderPosture: privacy.StatusLocal,
			SourceVisibility: collabsync.VisibilityProject, DestinationVisibility: collabsync.VisibilityProject,
		})
		if err != nil || review.Allowed {
			t.Fatalf("pure preview became privacy authorization: %+v / %v", review, err)
		}
	}
	after, _ := os.ReadFile(manifestPath)
	state, _ := os.ReadFile(operations)
	if !bytes.Equal(before, after) || !bytes.Equal(state, sentinel) {
		t.Fatal("preview mutated authored or operations state")
	}
	request.ExpectedSourceRevision = response.CampaignSource.Source.Revision
	if _, _, err := previewRegisteredCampaign(request); err != nil {
		t.Fatal("exact source revision refused", err)
	}
	if err := os.WriteFile(manifestPath, []byte(strings.Replace(campaignPreviewManifest, "thread-only-content", "amended-thread-only-content", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := previewRegisteredCampaign(request); err == nil {
		t.Fatal("stale source revision survived omitted comment edit")
	}
	request.ExpectedSourceRevision = ""
	_, changed, err := previewRegisteredCampaign(request)
	if err != nil || changed.Digest == want.Digest {
		t.Fatal("comment edit did not change preview digest")
	}
}

func TestPlanningCampaignPreviewRefusesInvalidSourceAndBinding(t *testing.T) {
	dir, request := campaignPreviewFixture(t)
	for _, edit := range []func(*campaignPlanningPreviewRequest){
		func(r *campaignPlanningPreviewRequest) { r.LocalProject = "Campaign Preview" },
		func(r *campaignPlanningPreviewRequest) { r.CampaignID = "Release" },
		func(r *campaignPlanningPreviewRequest) { r.CampaignID = "1" },
		func(r *campaignPlanningPreviewRequest) { r.CampaignID = "c-ffffffff" },
		func(r *campaignPlanningPreviewRequest) { r.SchemaVersion++ },
		func(r *campaignPlanningPreviewRequest) { r.Binding.LocalProject = "Other" },
		func(r *campaignPlanningPreviewRequest) { r.Binding.RemoteObject.Source.ID = "c-11111111" },
		func(r *campaignPlanningPreviewRequest) { r.ExpectedSourceRevision = "invalid" },
		func(r *campaignPlanningPreviewRequest) {
			cap := r.Capabilities.Kinds[planningsync.KindCampaign]
			cap.Operations = nil
			r.Capabilities.Kinds[planningsync.KindCampaign] = cap
		},
	} {
		raw, _ := json.Marshal(request)
		var edited campaignPlanningPreviewRequest
		if err := json.Unmarshal(raw, &edited); err != nil {
			t.Fatal(err)
		}
		edit(&edited)
		if _, _, err := previewRegisteredCampaign(edited); err == nil {
			t.Fatal("unsafe Campaign preview accepted")
		}
	}
	for _, raw := range []string{
		campaignPreviewManifest + "\n[[campaign]]\nid = \"c-1234abcd\"\ntitle = \"Duplicate\"\n",
		"broken = [",
	} {
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := previewRegisteredCampaign(request); err == nil {
			t.Fatal("duplicate or malformed authored source accepted")
		}
	}
}

func TestPlanningCampaignPreviewFlagScopeAndModes(t *testing.T) {
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-campaign", "-"},
		{"sync", "notion", "--preview-campaign", "-"},
		{"sync", "planning", "--preview-campaign", "-", "--preview-mission", "-"},
		{"sync", "planning", "--preview-campaign", "-", "--prepare-github-campaign", "-"},
		{"sync", "planning", "--preview-campaign", "-", "--save-binding", "-"},
		{"sync", "planning", "--preview-campaign", ""},
	} {
		if code, _ := execVerb(t, args...); code != 2 {
			t.Fatalf("flag scope/modes accepted %v exit=%d", args, code)
		}
	}
}
