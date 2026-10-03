package providerparity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBaselineCoversEveryProviderProfileSurface(t *testing.T) {
	c := Baseline()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, identity := range FixtureIdentities() {
		for _, surface := range Surfaces {
			got, err := c.Resolve(surface, identity)
			if err != nil {
				t.Fatalf("%+v/%s: %v", identity, surface, err)
			}
			if !validLevel(got.Level) || got.Detail == "" {
				t.Fatalf("%+v/%s returned incomplete support: %+v", identity, surface, got)
			}
		}
	}
}

func TestResolveRefusesImplicitClaudeAndProfileDefaults(t *testing.T) {
	c := Baseline()
	for _, identity := range []Identity{
		{Profile: "default"},
		{Provider: "claude"},
		{Provider: "unknown", Profile: "default"},
	} {
		if _, err := c.Resolve(HistoryList, identity); err == nil {
			t.Fatalf("accepted incomplete identity: %+v", identity)
		}
	}
}

func TestContractWireIsDeterministicAndNamesHonestLevels(t *testing.T) {
	a, err := json.Marshal(Baseline())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(Baseline())
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatal("baseline serialization changed between calls")
	}
	for _, level := range []string{"supported", "degraded", "unavailable", "unknown"} {
		if !strings.Contains(string(a), `"level":"`+level+`"`) {
			t.Fatalf("wire fixture omits %s", level)
		}
	}
}

func TestMemoryParityTracksProviderProfileCoverage(t *testing.T) {
	contract := Baseline()
	for _, identity := range []Identity{
		{Provider: "claude", Profile: "default"},
		{Provider: "codex", Profile: "named-fixture"},
		{Provider: "gemini", Profile: "named-fixture"},
		{Provider: "local", Profile: "default"},
	} {
		got, err := contract.Resolve(Memory, identity)
		if err != nil || got.Level != Supported {
			t.Fatalf("Memory %+v = %+v, %v; want supported", identity, got, err)
		}
	}
	got, err := contract.Resolve(Memory, Identity{Provider: "local", Profile: "named-fixture"})
	if err != nil || got.Level != Unavailable {
		t.Fatalf("named local Memory = %+v, %v; want unavailable", got, err)
	}
}

func TestTraceAndContinuityClaimsTrackLandedOwnershipEvidence(t *testing.T) {
	contract := Baseline()
	for _, identity := range FixtureIdentities() {
		for _, surface := range []Surface{Trace, Replay, Continuity} {
			got, err := contract.Resolve(surface, identity)
			if err != nil {
				t.Fatal(err)
			}
			want := Degraded
			if surface == Continuity && identity.Provider == "claude" {
				want = Supported
			}
			if identity.Provider == "local" && identity.NamedProfile() {
				want = Unavailable
			}
			if got.Level != want {
				t.Errorf("%+v/%s = %s, want %s", identity, surface, got.Level, want)
			}
			if got.Level == Degraded && got.Evidence == "" {
				t.Errorf("%+v/%s has no evidence", identity, surface)
			}
			if surface == Continuity && want == Degraded && !strings.Contains(got.Detail, "unknown") {
				t.Errorf("non-Claude classification limits were hidden: %+v", got)
			}
		}
	}
}

func TestIncognitoParityNamesEachProviderMechanism(t *testing.T) {
	contract := Baseline()
	for _, provider := range Providers {
		got, err := contract.Resolve(Incognito, Identity{Provider: provider, Profile: "default"})
		if err != nil {
			t.Fatal(err)
		}
		if provider == "claude" {
			if got.Level != Supported || !strings.Contains(got.Detail, "purge") {
				t.Fatalf("claude Incognito = %+v", got)
			}
		} else if got.Level != Unavailable || got.Evidence == "" {
			t.Fatalf("%s Incognito = %+v, want evidenced unavailable", provider, got)
		}
	}
}
