package collabsync

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDestinationPlansReusePrivacyAndAuthorityContract(t *testing.T) {
	tests := []struct {
		mode      DestinationMode
		posture   SyncPosture
		authority AuthorityMode
		local     bool
		binding   bool
		review    bool
	}{
		{DestinationLocalOnly, SyncPostureLocalOnly, "", true, false, false},
		{DestinationLocalAndTracker, SyncPostureBound, AuthorityLocalPrimary, true, true, true},
		{DestinationTrackerOnly, SyncPostureBound, AuthorityExternalPrimary, false, true, true},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode), func(t *testing.T) {
			plan, err := PlanDestination(tt.mode)
			if err != nil {
				t.Fatal(err)
			}
			if plan.SyncPosture != tt.posture || plan.Authority != tt.authority || plan.PersistLocal != tt.local || plan.RequiresBinding != tt.binding || plan.RequiresOutboundReview != tt.review {
				t.Fatalf("plan=%+v", plan)
			}
			if plan.CreatesRemoteObject {
				t.Fatal("destination selection must not create or promote a remote object")
			}
		})
	}
	if _, err := PlanDestination("github"); err == nil {
		t.Fatal("provider-specific destination was accepted")
	}
}

func TestDestinationDefaultsResolveProjectThenGlobalThenLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "destinations.json")
	store := NewDestinationDefaultsStore(path)
	assertDestination(t, store, "Commandem", DestinationLocalOnly, DestinationSourceBuiltIn)
	if err := store.SetGlobal(DestinationLocalAndTracker); err != nil {
		t.Fatal(err)
	}
	assertDestination(t, store, "Commandem", DestinationLocalAndTracker, DestinationSourceGlobal)
	if err := store.SetProject("Commandem", DestinationTrackerOnly); err != nil {
		t.Fatal(err)
	}
	assertDestination(t, store, "Commandem", DestinationTrackerOnly, DestinationSourceProject)
	assertDestination(t, store, "Beacon", DestinationLocalAndTracker, DestinationSourceGlobal)
	changed, err := store.RenameProject("Commandem", "Commandem Next")
	if err != nil || !changed {
		t.Fatalf("rename changed=%v err=%v", changed, err)
	}
	assertDestination(t, store, "Commandem Next", DestinationTrackerOnly, DestinationSourceProject)
	assertDestination(t, store, "Commandem", DestinationLocalAndTracker, DestinationSourceGlobal)
	if err := store.ClearProject("Commandem Next"); err != nil {
		t.Fatal(err)
	}
	assertDestination(t, store, "Commandem Next", DestinationLocalAndTracker, DestinationSourceGlobal)
	if err := store.ClearGlobal(); err != nil {
		t.Fatal(err)
	}
	assertDestination(t, store, "Commandem", DestinationLocalOnly, DestinationSourceBuiltIn)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
}

func TestDestinationDefaultsQuarantineInvalidAndRefuseFutureWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "destinations.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"global":"github"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewDestinationDefaultsStore(path)
	resolution, report, err := store.Resolve("Commandem")
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Mode != DestinationLocalOnly || report.QuarantinedPath == "" {
		t.Fatalf("resolution=%+v report=%+v", resolution, report)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":2,"global":"local_only"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.SetGlobal(DestinationLocalOnly); err == nil {
		t.Fatal("future-schema write succeeded")
	}
}

func assertDestination(t *testing.T, store *DestinationDefaultsStore, project string, mode DestinationMode, source DestinationPreferenceSource) {
	t.Helper()
	resolution, _, err := store.Resolve(project)
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Mode != mode || resolution.Source != source || resolution.Project != project {
		t.Fatalf("resolution=%+v, want mode=%q source=%q project=%q", resolution, mode, source, project)
	}
}
