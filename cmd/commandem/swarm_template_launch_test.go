package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/swarm"
)

func templateLaunchRoster() []swarm.Worker {
	return []swarm.Worker{
		{Project: "synthetic-alpha", Task: "inspect first", Role: "worker", Agent: "codex", Model: "declared-model", Effort: "high", Account: "declared-profile"},
		{Project: "synthetic-beta", Task: "inspect second", Agent: "claude", Verify: "explicit-worker-gate"},
	}
}
func templateLaunchAssertHeader(t *testing.T, rec *swarm.Swarm, spec *swarmSpec, caps swarm.Caps, verify string) {
	t.Helper()
	if rec.ID != spec.id || rec.Origin != spec.origin || rec.Name != spec.name || rec.Goal != spec.goal || rec.Verify != verify || rec.Caps != caps || rec.AuthorizedCaps == nil || *rec.AuthorizedCaps != caps {
		t.Error("template provenance changed existing launch identity, header or caps")
	}
	roster := templateLaunchRoster()
	if len(rec.Workers) != len(roster) {
		t.Fatal("real private record lost its roster")
	}
	for i, w := range rec.Workers {
		want := roster[i]
		if want.Verify == "" {
			want.Verify = verify
		}
		if w.Project != want.Project || w.Task != want.Task || w.Role != want.Role || w.Agent != want.Agent || w.Model != want.Model || w.Effort != want.Effort || w.Account != want.Account || w.Verify != want.Verify || w.State != swarm.WorkerPending {
			t.Error("template reference changed roster routing or verification")
		}
	}
	if rec.PlanRevision == "" || rec.PlanRevision != swarm.PlanRevision(rec.Workers) {
		t.Error("template reference changed plan revision")
	}
	if rec.Launcher == nil || rec.Launcher.PID != os.Getpid() {
		t.Error("existing launcher identity was not retained")
	}
}
func TestBeginSwarmPinsTemplateReference(t *testing.T) {
	swarmTestHome(t)
	want := swarm.TemplateRef{Name: "synthetic-review", Version: 2, Revision: strings.Repeat("a", 64)}
	source := want
	spec := newSwarmSpec(swarm.OriginTemplate, "template fixture", "sw-1700000000-010203040506", "inspect without dispatch")
	spec.template = &source
	caps := swarm.Caps{MaxTurns: 3, MaxBudgetUSD: 0.25, Fanout: 2}
	verify := "synthetic-verify-never-executed"
	launch, err := beginSwarm(spec, templateLaunchRoster(), caps, verify)
	if err != nil || launch == nil {
		t.Fatal("private beginSwarm fixture failed before provenance observation")
	}
	rec, err := swarm.Open().Load(launch.id)
	if err != nil {
		t.Fatal("actual private launch record unavailable")
	}
	if rec.Template == nil || *rec.Template != want {
		t.Error("real beginSwarm record did not persist the exact supplied template name/version/revision")
	}
	templateLaunchAssertHeader(t, rec, spec, caps, verify)
	if source != want {
		t.Error("beginSwarm changed its supplied template reference")
	}
	path := filepath.Join(swarm.DefaultDir(), launch.id+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source.Name = "mutated-after-launch"
	source.Version = 99
	source.Revision = strings.Repeat("b", 64)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := swarm.Open().Load(launch.id)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || !reflect.DeepEqual(rec.Template, reloaded.Template) {
		t.Error("later source pointer mutation changed the durable launch snapshot")
	}
	if launch.workerFor(0) != "w1" || launch.workerFor(1) != "w2" || spec.launch != launch {
		t.Error("template reference changed existing assignment/launch binding")
	}
}
func TestBeginSwarmTemplateNilOpposites(t *testing.T) {
	t.Run("nil_spec_creates_no_store", func(t *testing.T) {
		swarmTestHome(t)
		got, err := beginSwarm(nil, templateLaunchRoster(), swarm.Caps{}, "")
		if got != nil || err != nil {
			t.Error("nil spec no longer stays unstamped")
		}
		if _, err := os.Lstat(swarm.DefaultDir()); !os.IsNotExist(err) {
			t.Error("nil spec unexpectedly has a durable swarm store")
		}
	})
	for _, origin := range []swarm.Origin{swarm.OriginConduct, swarm.OriginBroadcast, swarm.OriginRecipe} {
		t.Run(string(origin), func(t *testing.T) {
			swarmTestHome(t)
			spec := newSwarmSpec(origin, "legacy fixture", "sw-1700000000-112233445566", "legacy goal")
			caps := swarm.Caps{MaxTurns: 2, MaxBudgetUSD: 0.1, Fanout: 1}
			launch, err := beginSwarm(spec, templateLaunchRoster(), caps, "legacy-verify")
			if err != nil || launch == nil {
				t.Fatal("legacy launch failed")
			}
			rec, err := swarm.Open().Load(launch.id)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Template != nil {
				t.Error("legacy nil-template launch invented provenance")
			}
			templateLaunchAssertHeader(t, rec, spec, caps, "legacy-verify")
			raw, err := os.ReadFile(filepath.Join(swarm.DefaultDir(), launch.id+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte(`"template"`)) {
				t.Error("nil-template record gained a new JSON field")
			}
		})
	}
}
