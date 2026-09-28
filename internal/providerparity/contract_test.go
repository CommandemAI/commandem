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
