package githublegacy

import (
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

func TestBuildPlanPreservesLegacyIdentityAndStamp(t *testing.T) {
	mission := registry.Mission{
		Id: "m-12345678", Title: "Sync me", Status: "now", Due: "2026-10-01", Issue: 42,
		Tasks: []registry.MissionTask{{Title: "One", Done: true}},
	}
	mission.SyncHash = roadmap.MissionFingerprint(mission)
	mission.SyncedAt = "2026-09-27T12:00:00Z"

	plan, err := BuildPlan("Commandem", "owner/private", []registry.Mission{mission}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blocked || len(plan.Entries) != 1 || plan.Entries[0].Disposition != DispositionCreate {
		t.Fatalf("plan = %+v", plan)
	}
	seed := plan.Entries[0].Seed
	if seed == nil || seed.Source.ID != mission.Id || seed.RemoteID != "42" || seed.RemoteContainer != "owner/private" {
		t.Fatalf("seed identity = %+v", seed)
	}
	if seed.LegacySyncHash != mission.SyncHash || seed.LegacySyncedAt != mission.SyncedAt || seed.NeedsReconcile {
		t.Fatalf("seed stamp = %+v", seed)
	}

	again, err := BuildPlan("Commandem", "owner/private", []registry.Mission{mission}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan, again) {
		t.Fatalf("migration plan is not deterministic:\n%+v\n%+v", plan, again)
	}
}

func TestBuildPlanMarksUnstampedOrLocallyChangedLinksForReconcile(t *testing.T) {
	unstamped := registry.Mission{Id: "m-a", Title: "A", Status: "now", Issue: 1}
	changed := registry.Mission{Id: "m-b", Title: "B", Status: "now", Issue: 2, SyncHash: "old"}
	plan, err := BuildPlan("Commandem", "owner/repo", []registry.Mission{unstamped, changed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range plan.Entries {
		if entry.Seed == nil || !entry.Seed.NeedsReconcile {
			t.Fatalf("entry did not preserve reconcile need: %+v", entry)
		}
	}
}

func TestBuildPlanReusesExactExistingBindingWithoutDuplicate(t *testing.T) {
	mission := registry.Mission{Id: "m-a", Title: "A", Status: "now", Issue: 7}
	existing := []ExistingBinding{{
		BindingID:       "kept-id",
		Source:          planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-a"},
		RemoteContainer: "owner/repo", RemoteKind: RemoteKindIssue, RemoteID: "7",
	}}
	plan, err := BuildPlan("Commandem", "owner/repo", []registry.Mission{mission}, existing)
	if err != nil {
		t.Fatal(err)
	}
	entry := plan.Entries[0]
	if entry.Disposition != DispositionReuse || entry.Seed == nil || entry.Seed.BindingID != "kept-id" {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestBuildPlanBlocksAmbiguousLegacyAndExistingIdentity(t *testing.T) {
	tests := []struct {
		name     string
		missions []registry.Mission
		existing []ExistingBinding
		want     string
	}{
		{
			name: "duplicate legacy issue",
			missions: []registry.Mission{
				{Id: "m-a", Title: "A", Status: "now", Issue: 7},
				{Id: "m-b", Title: "B", Status: "now", Issue: 7},
			},
			want: "linked by both",
		},
		{
			name:     "source changed remote",
			missions: []registry.Mission{{Id: "m-a", Title: "A", Status: "now", Issue: 7}},
			existing: []ExistingBinding{{
				BindingID: "old", Source: planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-a"},
				RemoteContainer: "owner/repo", RemoteKind: RemoteKindIssue, RemoteID: "8",
			}},
			want: "already binds",
		},
		{
			name:     "remote owned elsewhere",
			missions: []registry.Mission{{Id: "m-a", Title: "A", Status: "now", Issue: 7}},
			existing: []ExistingBinding{{
				BindingID: "old", Source: planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-other"},
				RemoteContainer: "owner/repo", RemoteKind: RemoteKindIssue, RemoteID: "7",
			}},
			want: "already binds",
		},
		{
			name:     "missing durable id",
			missions: []registry.Mission{{Title: "A", Status: "now", Issue: 7}},
			want:     "no durable id",
		},
		{
			name: "duplicate durable id",
			missions: []registry.Mission{
				{Id: "m-a", Title: "A", Status: "now", Issue: 7},
				{Id: "m-a", Title: "B", Status: "now", Issue: 8},
			},
			want: "appears more than once",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := BuildPlan("Commandem", "owner/repo", tc.missions, tc.existing)
			if err != nil {
				t.Fatal(err)
			}
			if !plan.Blocked || len(plan.Entries) == 0 || !strings.Contains(plan.Entries[len(plan.Entries)-1].Reason, tc.want) {
				t.Fatalf("plan = %+v, want conflict containing %q", plan, tc.want)
			}
		})
	}
}

func TestBuildPlanRejectsExistingBindingWithoutRemoteIdentity(t *testing.T) {
	_, err := BuildPlan("Commandem", "owner/repo", nil, []ExistingBinding{{
		BindingID: "broken",
		Source:    planningsync.ObjectRef{Project: "Commandem", Kind: planningsync.KindMission, ID: "m-a"},
	}})
	if err == nil || !strings.Contains(err.Error(), "incomplete remote identity") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuildPlanSkipsUnlinkedAndRefusesUnknownRepository(t *testing.T) {
	plan, err := BuildPlan("Commandem", "owner/repo", []registry.Mission{{Id: "m-a", Title: "Local", Status: "now"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blocked || plan.Entries[0].Disposition != DispositionSkip {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := BuildPlan("Commandem", "", nil, nil); err == nil || !strings.Contains(err.Error(), "not globally unique") {
		t.Fatalf("repository error = %v", err)
	}
	for _, invalid := range []string{"owner", "owner/repo/extra", "owner/repo.git", "owner/has space"} {
		if _, err := BuildPlan("Commandem", invalid, nil, nil); err == nil || !strings.Contains(err.Error(), "owner/repo") {
			t.Fatalf("repository %q error = %v", invalid, err)
		}
	}
}
