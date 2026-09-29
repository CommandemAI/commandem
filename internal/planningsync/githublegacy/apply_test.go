package githublegacy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func applyFixture(t *testing.T, missions []registry.Mission) (*collabsync.OperationsStore, Plan, ApplyOptions) {
	t.Helper()
	plan, err := BuildPlan("Commandem", "owner/private", missions, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.NewOperationsStore(filepath.Join(t.TempDir(), "operations.json"), fixedClock{time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)})
	options := ApplyOptions{
		Connection: planningsync.ConnectionRef{Provider: Provider, Account: "github-work", Profile: "release"},
		Credential: collabsync.CredentialReference{Profile: "release", Reference: "GITHUB_TOKEN"},
	}
	return store, plan, options
}

func TestApplyPlanPreservesIdentityStampsTasksAndAppWinsIdempotently(t *testing.T) {
	mission := registry.Mission{Id: "m-12345678", Title: "Ship", Status: "now", Issue: 42, Tasks: []registry.MissionTask{{Title: "Audit", Done: true}}}
	mission.SyncHash = roadmap.MissionFingerprint(mission)
	mission.SyncedAt = "2026-09-27T12:00:00Z"
	store, plan, options := applyFixture(t, []registry.Mission{mission, {Id: "m-local", Title: "Local only", Status: "next"}})

	report, err := ApplyPlan(store, plan, options)
	if err != nil || report.Created != 1 || report.Reused != 0 || report.Skipped != 1 {
		t.Fatalf("first apply = %+v, %v", report, err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("state = %#v", state)
	}
	stored := state.CapabilityBindings[0]
	if stored.Provider != Provider || stored.RemoteContainer != "owner/private" || stored.Authority != string(planningsync.AuthorityLocalPrimary) || !stored.PushEnabled || !stored.PullEnabled || stored.Credential.Reference != "GITHUB_TOKEN" {
		t.Fatalf("binding envelope = %+v", stored)
	}
	var contract StoredContract
	if err := json.Unmarshal(stored.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	wantRevision := roadmap.MissionFingerprint(mission)
	if contract.RemoteObject.Source.ID != mission.Id || contract.RemoteObject.RemoteID != "42" || contract.Legacy.SyncHash != mission.SyncHash || contract.Legacy.SyncedAt != mission.SyncedAt || contract.Legacy.CurrentLocalRevision != wantRevision || contract.Legacy.NeedsReconcile || contract.Legacy.ConflictPolicy != ConflictPolicy {
		t.Fatalf("stored contract = %+v", contract)
	}
	var generic planningsync.Binding
	if err := json.Unmarshal(stored.Contract, &generic); err != nil || generic.ID != stored.ID {
		t.Fatalf("generic planning decode = %+v, %v", generic, err)
	}
	before, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	report, err = ApplyPlan(store, plan, options)
	if err != nil || report.Created != 0 || report.Reused != 1 || report.Skipped != 1 {
		t.Fatalf("replay = %+v, %v", report, err)
	}
	after, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("exact replay changed durable schema-v4 state")
	}
}

func TestApplyPlanRefusesDuplicateIssueAtomically(t *testing.T) {
	store, plan, options := applyFixture(t, []registry.Mission{
		{Id: "m-a", Title: "A", Status: "now", Issue: 1},
		{Id: "m-b", Title: "B", Status: "now", Issue: 2},
	})
	plan.Entries[1].Seed.RemoteID = "1"
	if _, err := ApplyPlan(store, plan, options); err == nil || !strings.Contains(err.Error(), "already owned") {
		t.Fatalf("collision error = %v", err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(state.CapabilityBindings) != 0 || len(state.Checkpoints) != 0 {
		t.Fatalf("failed batch partially wrote state: %#v", state)
	}
}

func TestApplyPlanRefusesStampOrAccountDriftWithoutOverwriting(t *testing.T) {
	mission := registry.Mission{Id: "m-a", Title: "A", Status: "now", Issue: 7, SyncHash: "old", SyncedAt: "2026-09-27T12:00:00Z"}
	store, plan, options := applyFixture(t, []registry.Mission{mission})
	if _, err := ApplyPlan(store, plan, options); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(store.Path())

	drifted := plan
	drifted.Entries = append([]Entry(nil), plan.Entries...)
	seed := *plan.Entries[0].Seed
	seed.LegacySyncHash = "different"
	drifted.Entries[0].Seed = &seed
	if _, err := ApplyPlan(store, drifted, options); err == nil || !strings.Contains(err.Error(), "different state") {
		t.Fatalf("stamp drift error = %v", err)
	}
	changedAccount := options
	changedAccount.Connection.Account = "other"
	if _, err := ApplyPlan(store, plan, changedAccount); err == nil || !strings.Contains(err.Error(), "different state") {
		t.Fatalf("account drift error = %v", err)
	}
	after, _ := os.ReadFile(store.Path())
	if string(before) != string(after) {
		t.Fatal("refused drift changed durable state")
	}
}

func TestApplyPlanFailsClosedOnOpaqueExistingGitHubBinding(t *testing.T) {
	store, plan, options := applyFixture(t, []registry.Mission{{Id: "m-a", Title: "A", Status: "now", Issue: 7}})
	opaque := collabsync.CapabilityBinding{
		ID: "opaque", Capability: planningsync.RuntimeCapability, Provider: Provider, Account: "github-work", Profile: "release",
		LocalProject: "Commandem", RemoteContainer: "owner/private", Direction: "bidirectional", Authority: "local_primary",
		PushEnabled: true, PullEnabled: true, MappingVersion: "other", CapabilityRevision: "caps",
		Credential: collabsync.CredentialReference{Profile: "release"}, Contract: json.RawMessage(`{"id":"opaque"}`),
	}
	if err := store.SaveCapabilityBinding(opaque); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPlan(store, plan, options); err == nil || !strings.Contains(err.Error(), "no reviewable legacy object identity") {
		t.Fatalf("opaque identity error = %v", err)
	}
}

func TestExistingBindingsDecodesExactIdentityAndRejectsOpaqueContract(t *testing.T) {
	store, plan, options := applyFixture(t, []registry.Mission{{Id: "m-a", Title: "A", Status: "now", Issue: 7}})
	if _, err := ApplyPlan(store, plan, options); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	existing, err := ExistingBindings(state.CapabilityBindings, "Commandem", "owner/private")
	if err != nil || len(existing) != 1 || existing[0].BindingID != plan.Entries[0].Seed.BindingID || existing[0].RemoteID != "7" || existing[0].Source.ID != "m-a" {
		t.Fatalf("existing=%#v err=%v", existing, err)
	}
	opaque := state.CapabilityBindings[0]
	opaque.Contract = json.RawMessage(`{"id":"` + opaque.ID + `"}`)
	if _, err := ExistingBindings([]collabsync.CapabilityBinding{opaque}, "Commandem", "owner/private"); err == nil || !strings.Contains(err.Error(), "inconsistent envelope identity") {
		t.Fatalf("opaque error=%v", err)
	}
}

func TestExistingBindingsIncludesSourceAndRemoteCollisionDomains(t *testing.T) {
	store, plan, options := applyFixture(t, []registry.Mission{{Id: "m-a", Title: "A", Status: "now", Issue: 7}})
	if _, err := ApplyPlan(store, plan, options); err != nil {
		t.Fatal(err)
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	binding := state.CapabilityBindings[0]

	sameSourceOtherRepo := binding
	sameSourceOtherRepo.RemoteContainer = "owner/other"
	var contract StoredContract
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	contract.RemoteContainer = sameSourceOtherRepo.RemoteContainer
	contract.RemoteObject.RemoteID = "8"
	sameSourceOtherRepo.Contract, _ = json.Marshal(contract)
	sameSourceOtherRepo.ContractDigest = ""

	sameRepoOtherProject := binding
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	sameRepoOtherProject.LocalProject = "Other"
	contract.LocalProject = "Other"
	contract.RemoteObject.Source.Project = "Other"
	contract.RemoteObject.Source.ID = "m-other"
	sameRepoOtherProject.Contract, _ = json.Marshal(contract)
	sameRepoOtherProject.ContractDigest = ""

	unrelated := sameSourceOtherRepo
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	unrelated.LocalProject = "Unrelated"
	unrelated.RemoteContainer = "owner/unrelated"
	contract.LocalProject = "Unrelated"
	contract.RemoteContainer = "owner/unrelated"
	contract.RemoteObject.Source.Project = "Unrelated"
	unrelated.Contract, _ = json.Marshal(contract)
	unrelated.ContractDigest = ""

	existing, err := ExistingBindings([]collabsync.CapabilityBinding{sameSourceOtherRepo, sameRepoOtherProject, unrelated}, "Commandem", "owner/private")
	if err != nil || len(existing) != 2 {
		t.Fatalf("collision-domain bindings=%#v err=%v", existing, err)
	}
}
