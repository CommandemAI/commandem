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
	// The baseline names every level it still uses. "unknown" had one user,
	// local default Usage, which now has evidence (2026-12-04); the level stays
	// valid and encodable for the next claim nobody can grade yet.
	for _, level := range []string{"supported", "degraded", "unavailable"} {
		if !strings.Contains(string(a), `"level":"`+level+`"`) {
			t.Fatalf("wire fixture omits %s", level)
		}
	}
	if !validLevel(Unknown) {
		t.Fatal("unknown must remain a valid level")
	}
	if u, err := json.Marshal(Support{Level: Unknown, Detail: "x"}); err != nil || !strings.Contains(string(u), `"level":"unknown"`) {
		t.Fatalf("unknown does not encode: %s %v", u, err)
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

// Local token counts are saved on the turn and read by the all-agents archive
// (internal/tokens, internal/localchat), so default-profile local Usage is no
// longer "unknown": it is degraded (reported only when the model server sends
// usage; no quota, no dollars) and names that evidence. Named local profiles
// stay unavailable.
func TestLocalUsageIsDegradedWithArchiveEvidence(t *testing.T) {
	c := Baseline()
	got, err := c.Resolve(Usage, Identity{Provider: "local", Profile: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Level != Degraded || !strings.Contains(got.Evidence, "internal/tokens/archive_test.go") || !strings.Contains(got.Evidence, "internal/localchat/saved_usage_test.go") {
		t.Fatalf("local default Usage = %+v, want degraded with the archive and saved-line tests as evidence", got)
	}
	named, _ := c.Resolve(Usage, Identity{Provider: "local", Profile: "named-fixture"})
	if named.Level != Unavailable {
		t.Fatalf("named local Usage = %+v, want unavailable", named)
	}
}

// Antigravity and Grok are not parity providers yet. The reason is part of the
// table (UnmodeledProviders), not only a commit message, and a provider is
// never in both lists.
func TestUnmodeledProvidersAreRecordedWithAReason(t *testing.T) {
	for _, name := range []string{"antigravity", "grok"} {
		reason, ok := UnmodeledProviders[name]
		if !ok || strings.TrimSpace(reason) == "" {
			t.Errorf("%s has no recorded reason for being outside Providers", name)
		}
		if contains(Providers, name) {
			t.Errorf("%s is in both Providers and UnmodeledProviders", name)
		}
	}
}
