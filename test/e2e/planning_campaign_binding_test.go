package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/planningsync/githubadapter"
	"github.com/CommandemAI/commandem/internal/registry"
)

type campaignDiscoveryFixture struct{}

func (campaignDiscoveryFixture) Run(_ context.Context, args ...string) ([]byte, error) {
	if args[1] == "user" {
		return []byte("fixture-login\n"), nil
	}
	if args[1] == "graphql" {
		return []byte(`{"data":{"repository":{"nameWithOwner":"fixture/private","isPrivate":true,"hasIssuesEnabled":true,"projectsV2":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`), nil
	}
	return []byte(`[{"number":3,"node_id":"MI_3","title":"Release","state":"open"}]`), nil
}

func TestGitHubCampaignBindingPrepareAndSharedSave(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("CampaignDemo")
	if _, stderr, code := c.run("roadmap", "CampaignDemo", "--add-campaign", "Release"); code != 0 {
		t.Fatalf("Campaign fixture: %s", stderr)
	}
	manifest, err := registry.LoadManifest(dir)
	if err != nil || len(manifest.Campaigns) != 1 {
		t.Fatalf("Campaign identity: %v", err)
	}
	discovery, err := githubadapter.Discover(context.Background(), campaignDiscoveryFixture{}, "fixture/private", "fixture-login", "work")
	if err != nil {
		t.Fatal(err)
	}
	request := githubadapter.CampaignBindingRequest{SchemaVersion: 1, Discovery: discovery,
		Mapping:      githubadapter.CampaignMapping{CampaignID: manifest.Campaigns[0].Id, DestinationKind: "milestone", RemoteID: "3", EvidenceRevision: discovery.EvidenceRevision},
		LocalProject: "CampaignDemo", BindingID: "demo-campaign", Credential: collabsync.CredentialReference{Profile: "work"},
	}
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.runStdin(string(input), "sync", "planning", "--prepare-github-campaign", "-", "--json")
	if code != 0 {
		t.Fatalf("prepare: %s", stderr)
	}
	var envelope struct {
		SchemaVersion   int                             `json:"schema_version"`
		CampaignBinding planningsync.SaveBindingRequest `json:"campaign_binding"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.SchemaVersion != 1 || envelope.CampaignBinding.Setup.Binding.RemoteObject.Source.ID != request.Mapping.CampaignID {
		t.Fatal("CLI lost exact Campaign identity")
	}
	store := collabsync.NewOperationsStore(filepath.Join(c.home, "Library", "Application Support", "Commandem", "collaboration-operations.json"), nil)
	before, _, err := collabsync.InspectOperationsState(store)
	if err != nil || len(before.CapabilityBindings) != 0 {
		t.Fatalf("prepare wrote binding state: %+v / %v", before, err)
	}
	prepared, err := json.Marshal(envelope.CampaignBinding)
	if err != nil {
		t.Fatal(err)
	}
	for replay := 0; replay < 2; replay++ {
		out, stderr, code = c.runStdin(string(prepared), "sync", "planning", "--save-binding", "-", "--json")
		if code != 0 {
			t.Fatalf("shared save: %s", stderr)
		}
		var saved struct {
			Binding collabsync.CapabilityBinding `json:"binding"`
		}
		if err := json.Unmarshal([]byte(out), &saved); err != nil {
			t.Fatal(err)
		}
		if saved.Binding.PushEnabled || saved.Binding.Account != "fixture-login" || saved.Binding.Profile != "work" {
			t.Fatalf("save activated writes or switched identity: %+v", saved.Binding)
		}
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 1 || len(state.CapabilityOutbox) != 0 {
		t.Fatalf("wrong shared runtime footprint: %+v / %v", state, err)
	}
	request.Mapping.CampaignID = "c-ffffffff"
	input, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, code := c.runStdin(string(input), "sync", "planning", "--prepare-github-campaign", "-", "--json"); code == 0 {
		t.Fatal("missing local Campaign accepted")
	}
	if _, _, code := c.runStdin(string(input), "sync", "notion", "--prepare-github-campaign", "-", "--json"); code == 0 {
		t.Fatal("wrong target accepted")
	}
	request.Mapping.CampaignID = manifest.Campaigns[0].Id
	input, err = json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "commandem.toml")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := fmt.Sprintf("\n[[campaign]]\nid = %q\ntitle = \"Conflicting identity\"\n", request.Mapping.CampaignID)
	writeF(t, path, string(original)+duplicate)
	if _, _, code := c.runStdin(string(input), "sync", "planning", "--prepare-github-campaign", "-", "--json"); code == 0 {
		t.Fatal("duplicate local Campaign identity accepted")
	}
}
