package lanecapacity

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCapacityVerdicts(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		change func(*Report)
		want   string
	}{
		{"room", func(*Report) {}, "available"},
		{"slots occupied", func(r *Report) { r.RunningBuilds = []Build{{Slot: 0}, {Slot: 1}} }, "busy"},
		{"fast reserved", func(r *Report) { r.RunningBuilds = []Build{{Slot: 0, Lane: "fast"}} }, "available"},
		{"three build lanes", func(r *Report) { r.BuildSlots = 4; r.RunningBuilds = []Build{{Slot: 0}, {Slot: 1}, {Slot: 2}} }, "busy"},
		{"claude cutoff", func(r *Report) {
			r.Workbenches[0].Provider = "claude"
			r.Accounts[0].Provider = "claude"
			v := 75.
			r.Accounts[0].UsedPct = &v
		}, "busy"},
		{"disk low", func(r *Report) { v := uint64(1); r.FreeDiskBytes = &v }, "busy"},
		{"unknown disk", func(r *Report) { r.FreeDiskBytes = nil }, "unknown"},
		{"full pool", func(r *Report) { r.Workbenches[0].Existing = 8; r.Workbenches[0].Reusable = 0 }, "busy"},
		{"overcap reusable", func(r *Report) { r.Workbenches[0].Existing = 9; r.Workbenches[0].Reusable = 1 }, "available"},
		{"weekly stop", func(r *Report) { v := 95.; r.Accounts[0].UsedPct = &v }, "busy"},
		{"stale account", func(r *Report) { r.Accounts[0].AsOf = now.Add(-2 * time.Hour).Format(time.RFC3339) }, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			load := 0.5
			disk := uint64(40 << 30)
			usage := 83.
			r := Report{BuildSlots: 2, LoadPerCore: &load, FreeDiskBytes: &disk,
				Workbenches: []Pool{{Project: "fixture", Provider: "codex"}},
				Accounts:    []Account{{Provider: "codex", Account: "fixture", UsedPct: &usage, AsOf: now.Format(time.RFC3339), FiveHourEvidence: "not_applicable"}}}
			tc.change(&r)
			got := Derive(r, now)
			if got.Verdict != tc.want {
				t.Fatalf("got %s (%s), want %s", got.Verdict, got.Reason, tc.want)
			}
		})
	}
}

func TestVMHeadroomIsSeparate(t *testing.T) {
	now := time.Now().UTC()
	for _, gb := range []uint64{19, 20, 59, 60} {
		load, used := 0.2, 50.
		disk := gb << 30
		r := Derive(Report{BuildSlots: 2, LoadPerCore: &load, FreeDiskBytes: &disk,
			Workbenches: []Pool{{Project: "fixture", Provider: "codex"}},
			Accounts:    []Account{{Provider: "codex", UsedPct: &used, AsOf: now.Format(time.RFC3339), FiveHourEvidence: "not_applicable"}}}, now)
		vm := "busy"
		if gb >= 60 {
			vm = "available"
		}
		overall := "available"
		if gb < 20 {
			overall = "busy"
		}
		if r.Verdict != overall || r.VMHeadroomVerdict != vm {
			t.Fatalf("%d GiB: lane %s, VM %s", gb, r.Verdict, r.VMHeadroomVerdict)
		}
	}
}

func TestFrozenCapacitySchemaKeys(t *testing.T) {
	raw, err := os.ReadFile("../../contract/schema/capacity.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Definitions map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]any{"Report": Report{}, "Build": Build{}, "Pool": Pool{}, "Account": Account{}, "Squadron": Squadron{}} {
		typ := reflect.TypeOf(value)
		expected := map[string]bool{}
		for i := 0; i < typ.NumField(); i++ {
			parts := strings.Split(typ.Field(i).Tag.Get("json"), ",")
			expected[parts[0]] = true
			if _, ok := schema.Definitions[name].Properties[parts[0]]; !ok {
				t.Errorf("schema omits %s.%s", name, parts[0])
			}
		}
		if len(expected) != len(schema.Definitions[name].Properties) {
			t.Errorf("schema contains stale %s keys", name)
		}
	}
}
