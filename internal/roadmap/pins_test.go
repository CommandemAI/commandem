package roadmap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TestPinMissionRoundTrip pins a Mission, confirms it's reported pinned,
// unpins it, and confirms it's gone -- both operations idempotent.
func TestPinMissionRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if refs := PinnedMissionRefs(); len(refs) != 0 {
		t.Fatalf("expected no pins before any Pin call, got %v", refs)
	}
	if err := PinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("PinMission: %v", err)
	}
	refs := PinnedMissionRefs()
	if !refs["Demo@m-deadbeef"] {
		t.Fatalf("expected Demo@m-deadbeef pinned, got %v", refs)
	}
	// Idempotent: pinning again is a no-op, not an error.
	if err := PinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("re-pin should be a no-op: %v", err)
	}
	if err := UnpinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("UnpinMission: %v", err)
	}
	if refs := PinnedMissionRefs(); len(refs) != 0 {
		t.Fatalf("expected no pins after unpin, got %v", refs)
	}
	// Idempotent: unpinning something not pinned is a no-op, not an error.
	if err := UnpinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("re-unpin should be a no-op: %v", err)
	}
}

// TestPinCampaignRoundTrip mirrors TestPinMissionRoundTrip for Campaigns,
// and proves a Mission pin and a Campaign pin never collide even when
// their projects+ids happen to share nothing but the store file.
func TestPinCampaignRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := PinCampaign("Demo", "c-deadbeef"); err != nil {
		t.Fatalf("PinCampaign: %v", err)
	}
	if err := PinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("PinMission: %v", err)
	}
	mRefs, cRefs := PinnedMissionRefs(), PinnedCampaignRefs()
	if !mRefs["Demo@m-deadbeef"] || len(mRefs) != 1 {
		t.Fatalf("mission pins = %v, want exactly Demo@m-deadbeef", mRefs)
	}
	if !cRefs["Demo@c-deadbeef"] || len(cRefs) != 1 {
		t.Fatalf("campaign pins = %v, want exactly Demo@c-deadbeef", cRefs)
	}
	if err := UnpinCampaign("Demo", "c-deadbeef"); err != nil {
		t.Fatalf("UnpinCampaign: %v", err)
	}
	if refs := PinnedCampaignRefs(); len(refs) != 0 {
		t.Fatalf("expected no campaign pins after unpin, got %v", refs)
	}
	if refs := PinnedMissionRefs(); !refs["Demo@m-deadbeef"] {
		t.Fatalf("unpinning the campaign must not touch the mission pin, got %v", refs)
	}
}

// TestPinRejectsMalformedRef proves the validation at the write boundary:
// an empty project or a malformed id is refused before anything is ever
// written to the store, rather than silently entering it.
func TestPinRejectsMalformedRef(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cases := []struct {
		project, id string
	}{
		{"", "m-deadbeef"},
		{"Demo", "deadbeef"},
		{"Demo", "m-xyz"},
		{"Demo", ""},
	}
	for _, c := range cases {
		if err := PinMission(c.project, c.id); err == nil {
			t.Errorf("PinMission(%q, %q) should be refused", c.project, c.id)
		}
	}
	if refs := PinnedMissionRefs(); len(refs) != 0 {
		t.Fatalf("a refused pin must never reach the store, got %v", refs)
	}
}

// TestPinSurvivesReorder is the whole point of keying by durable id rather
// than position: pin Mission at index 1, then simulate --move having
// reordered the underlying slice (same id, new position), and confirm the
// pin still matches via AnnotatePinned.
func TestPinSurvivesReorder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := PinMission("Demo", "m-deadbeef"); err != nil {
		t.Fatalf("PinMission: %v", err)
	}
	before := []MissionView{
		{Mission: registry.Mission{Id: "m-deadbeef", Title: "First"}},
		{Mission: registry.Mission{Id: "m-cafebabe", Title: "Second"}},
	}
	AnnotatePinned("Demo", before, nil)
	if !before[0].Pinned || before[1].Pinned {
		t.Fatalf("pre-reorder pin state wrong: %+v", before)
	}

	// Simulate a --move: the same two missions, same ids, swapped position.
	after := []MissionView{before[1], before[0]}
	after[0].Pinned, after[1].Pinned = false, false // re-derive, don't carry over stale annotation
	AnnotatePinned("Demo", after, nil)
	if after[0].Pinned {
		t.Errorf("Second (m-cafebabe) should not be pinned after reorder, got pinned")
	}
	if !after[1].Pinned {
		t.Errorf("First (m-deadbeef) should STILL be pinned after reorder (ref survives the move), got unpinned")
	}
}

// TestPinCorruptQuarantines mirrors cmd/commandem's TestLoadStateCorruptQuarantines:
// a corrupt roadmap_pins.json is quarantined (preserved as .corrupt) and the
// store self-heals empty rather than failing every roadmap/board call.
func TestPinCorruptQuarantines(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := pinsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{ not json")
	if err := os.WriteFile(p, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := loadPins()
	if err != nil {
		t.Fatalf("loadPins should self-heal a corrupt file, not error: %v", err)
	}
	if d == nil || len(d.Missions) != 0 || len(d.Campaigns) != 0 {
		t.Fatalf("expected empty pins after quarantine, got %+v", d)
	}
	got, rerr := os.ReadFile(p + ".corrupt")
	if rerr != nil {
		t.Fatalf("corrupt roadmap_pins.json was not quarantined: %v", rerr)
	}
	if string(got) != string(corrupt) {
		t.Errorf("quarantined bytes differ:\n got: %s", got)
	}
	if _, serr := os.Stat(p); !os.IsNotExist(serr) {
		t.Errorf("corrupt file should have been renamed away from %s", p)
	}
}

// TestPinFutureSchemaRefusesWriteBack: a future-schema file (valid JSON,
// higher version) parses fine on read (unknown keys ignored by contract)
// but a write-back through mutatePins must refuse rather than clobber it.
func TestPinFutureSchemaRefusesWriteBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	p := pinsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema_version":999,"missions":{},"campaigns":{}}`)
	if err := os.WriteFile(p, future, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadPins(); err != nil {
		t.Fatalf("loadPins should read a future-version file fine: %v", err)
	}
	if _, serr := os.Stat(p + ".corrupt"); serr == nil {
		t.Error("a future-schema (valid JSON) file must not be quarantined")
	}
	if err := PinMission("Demo", "m-deadbeef"); err == nil {
		t.Error("PinMission should refuse to write back over a newer-schema pins file")
	}
	// The file itself must be untouched (still the future-schema content).
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(got, &raw); err != nil {
		t.Fatalf("file corrupted by the refused write: %v", err)
	}
	if v, _ := raw["schema_version"].(float64); v != 999 {
		t.Errorf("schema_version mutated by a refused write: %v", raw["schema_version"])
	}
}

// TestPruneStalePins proves the opportunistic GC: a pin whose project WAS
// scanned this pass but no longer contains the id is removed; a pin whose
// project was NOT scanned this pass (e.g. a transient manifest read
// failure) is left alone rather than being deleted on missing evidence.
func TestPruneStalePins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	if err := PinMission("Live", "m-11111111"); err != nil {
		t.Fatal(err)
	}
	if err := PinMission("Removed", "m-22222222"); err != nil {
		t.Fatal(err)
	}
	if err := PinMission("Unscanned", "m-33333333"); err != nil {
		t.Fatal(err)
	}

	liveM := map[string]bool{"Live@m-11111111": true}
	scanned := map[string]bool{"Live": true, "Removed": true} // "Unscanned" absent on purpose
	PruneStalePins(liveM, map[string]bool{}, scanned)

	refs := PinnedMissionRefs()
	if !refs["Live@m-11111111"] {
		t.Error("a still-live pin must survive prune")
	}
	if refs["Removed@m-22222222"] {
		t.Error("a pin for a removed Mission in a SCANNED project should be pruned")
	}
	if !refs["Unscanned@m-33333333"] {
		t.Error("a pin for an UNSCANNED project must be left alone, not deleted on missing evidence")
	}
}

// TestAnnotatePinnedJSONOmitsWhenUnset proves the wire contract is additive:
// an unpinned item's JSON carries no "pinned" key at all (omitempty), so an
// older client's parser sees byte-identical output to before this feature.
func TestAnnotatePinnedJSONOmitsWhenUnset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	views := []MissionView{{Mission: registry.Mission{Id: "m-11111111", Title: "A"}}}
	AnnotatePinned("Demo", views, nil)
	b, err := json.Marshal(views[0])
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["pinned"]; ok {
		t.Errorf("unpinned MissionView must omit the pinned key entirely, got %s", b)
	}

	if err := PinMission("Demo", "m-11111111"); err != nil {
		t.Fatal(err)
	}
	AnnotatePinned("Demo", views, nil)
	b2, err := json.Marshal(views[0])
	if err != nil {
		t.Fatal(err)
	}
	var raw2 map[string]any
	if err := json.Unmarshal(b2, &raw2); err != nil {
		t.Fatal(err)
	}
	if pinned, ok := raw2["pinned"].(bool); !ok || !pinned {
		t.Errorf("pinned MissionView must carry \"pinned\":true, got %s", b2)
	}
}
