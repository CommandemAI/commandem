package planningsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordMissionPollObservationRoundTripsAndOverwritesSameBinding(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if got := LoadMissionPollHealthObservations(); len(got) != 0 {
		t.Fatalf("fresh ledger not empty: %#v", got)
	}
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", "read_unavailable"); err != nil {
		t.Fatal(err)
	}
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-two", "ok"); err != nil {
		t.Fatal(err)
	}
	got := LoadMissionPollHealthObservations()
	if len(got) != 2 {
		t.Fatalf("expected two bindings recorded: %#v", got)
	}
	// A later "ok" for the SAME binding overwrites the earlier failure --
	// the "a successful poll clears it" contract -- rather than appending a
	// second row.
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", "ok"); err != nil {
		t.Fatal(err)
	}
	got = LoadMissionPollHealthObservations()
	if len(got) != 2 {
		t.Fatalf("overwrite duplicated instead of updating: %#v", got)
	}
	for _, obs := range got {
		if obs.BindingID == "binding-one" && obs.Result != "ok" {
			t.Fatalf("binding-one did not clear: %#v", obs)
		}
	}
}

func TestRecordMissionPollObservationRefusesUnknownResultAndMissingIdentity(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", "not_a_real_code"); err == nil {
		t.Fatal("unclassified result accepted")
	}
	if err := RecordMissionPollObservation("", "fixture-login", "work", "binding-one", "ok"); err == nil {
		t.Fatal("missing provider accepted")
	}
	if err := RecordMissionPollObservation("github", "", "work", "binding-one", "ok"); err == nil {
		t.Fatal("missing account accepted")
	}
	if err := RecordMissionPollObservation("github", "fixture-login", "", "binding-one", "ok"); err == nil {
		t.Fatal("missing profile accepted")
	}
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "", "ok"); err == nil {
		t.Fatal("missing binding id accepted")
	}
	if got := LoadMissionPollHealthObservations(); len(got) != 0 {
		t.Fatalf("a refused record wrote something: %#v", got)
	}
}

func TestRecordMissionPollObservationAcceptsEveryKnownFailureCode(t *testing.T) {
	for _, code := range []string{"read_unavailable", "repository_is_fork", "login_mismatch", "rate_limited"} {
		t.Run(code, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", code); err != nil {
				t.Fatalf("known code %q refused: %v", code, err)
			}
		})
	}
}

func TestMissionPollHealthRefusesRewritingNewerSchema(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", "ok"); err != nil {
		t.Fatal(err)
	}
	path := missionPollHealthPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state missionPollHealthState
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	state.SchemaVersion = MissionPollHealthSchemaVersion + 1
	future, _ := json.Marshal(state)
	if err := os.WriteFile(path, future, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-two", "ok"); err == nil {
		t.Fatal("future-schema ledger was rewritten")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(future) {
		t.Fatal("refused write still changed the future-schema file")
	}
}

func TestMissionPollHealthQuarantinesCorruptLedger(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	path := missionPollHealthPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadMissionPollHealthObservations(); len(got) != 0 {
		t.Fatalf("corrupt ledger did not self-heal empty: %#v", got)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes were not quarantined: %v", err)
	}
	// A subsequent write must not be blocked by the quarantined corrupt file.
	if err := RecordMissionPollObservation("github", "fixture-login", "work", "binding-one", "ok"); err != nil {
		t.Fatalf("record after quarantine: %v", err)
	}
	if got := LoadMissionPollHealthObservations(); len(got) != 1 {
		t.Fatalf("post-quarantine record missing: %#v", got)
	}
}

func TestDefaultRuntimeWiresPollHealthButNewRuntimeDoesNot(t *testing.T) {
	store := DefaultRuntime()
	if store.PollHealth == nil {
		t.Fatal("DefaultRuntime did not wire the real Mission poll health ledger")
	}
	hermetic := NewRuntime(nil)
	if hermetic.PollHealth != nil {
		t.Fatal("NewRuntime must never reach the real support directory on its own")
	}
}
