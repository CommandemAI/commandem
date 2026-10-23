package main

// These controls compile against the pre-route-edit command API. Missing flags
// are one explicit FEATURE_GAP; dependent controls skip with that cause rather
// than pretending a parser refusal exercised a route authorization guard.
import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/operation"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
)

var opRouteAdjustFlags = []string{"lane", "agent", "model", "account", "if-route-revision"}

type opRouteAdjustLaneWire struct {
	ID            string `json:"id"`
	Agent         string `json:"agent"`
	Model         string `json:"model"`
	Account       string `json:"account"`
	RouteRevision string `json:"route_revision"`
}

type opRouteAdjustOperationWire struct {
	ID     string           `json:"id"`
	Status operation.Status `json:"status"`
	Stages []struct {
		Lanes []opRouteAdjustLaneWire `json:"lanes"`
	} `json:"stages"`
}

type opRouteAdjustFixture struct {
	id       string
	laneID   string
	sibling  string
	path     string
	marker   string
	provider *int
	preview  opRouteAdjustOperationWire
}

func opRouteAdjustMissingFlags(t *testing.T) []string {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"op"})
	if err != nil || cmd == root {
		t.Fatalf("INVALID fixture: op command absent: %v", err)
	}
	var missing []string
	for _, name := range opRouteAdjustFlags {
		if cmd.Flags().Lookup(name) == nil {
			missing = append(missing, name)
		}
	}
	return missing
}

func opRouteAdjustRequireFeature(t *testing.T, f opRouteAdjustFixture) opRouteAdjustOperationWire {
	t.Helper()
	// New features are checked only after private state, catalog, draft and
	// no-spawn witnesses have been admitted by opRouteAdjustNewFixture.
	if missing := opRouteAdjustMissingFlags(t); len(missing) != 0 {
		t.Skipf("FEATURE_GAP: route-edit flags absent (%s); dependent edit guard not exercised", strings.Join(missing, ","))
	}
	wire := opRouteAdjustShow(t, f.id)
	if opRouteAdjustFind(t, wire, f.laneID).RouteRevision == "" {
		t.Fatal("FEATURE_GAP: saved draft/show has no nonempty opaque lane.route_revision; dependent edit guard not exercised")
	}
	return wire
}

func opRouteAdjustNewFixture(t *testing.T) opRouteAdjustFixture {
	t.Helper()
	opDispatchFixtureEnv(t)
	for _, key := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME"} {
		if os.Getenv(key) != "" {
			t.Fatalf("INVALID fixture: inherited provider/authority environment %s was not scrubbed", key)
		}
	}
	for _, key := range []string{"HOME", "COMMANDEM_HOME"} {
		root, err := filepath.EvalSymlinks(os.Getenv(key))
		if err != nil || root == "" {
			t.Fatalf("INVALID fixture: private %s unavailable: %v", key, err)
		}
	}
	marker := filepath.Join(t.TempDir(), "route-adjust-provider-called")
	bin := filepath.Join(t.TempDir(), "route-adjust-provider-refuses")
	quoted := "'" + strings.ReplaceAll(marker, "'", "'\\''") + "'"
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf called > "+quoted+"\nexit 93\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN", "COMMANDEM_GOOSE_BIN", "COMMANDEM_ANTIGRAVITY_BIN"} {
		t.Setenv(key, bin)
	}
	calls := 0
	old := routeRoleProvider
	routeRoleProvider = func(roleRow) (llm.Provider, error) {
		calls++
		return nil, errors.New("synthetic route adjustment must not request a provider")
	}
	t.Cleanup(func() { routeRoleProvider = old })
	profile, err := agentaccount.Add("claude", "route-work")
	if err != nil {
		t.Fatal(err)
	}
	managed, err := filepath.EvalSymlinks(profile.Home)
	if err != nil {
		t.Fatalf("INVALID fixture: managed Profile home unavailable: %v", err)
	}
	private, err := filepath.EvalSymlinks(os.Getenv("COMMANDEM_HOME"))
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(private, managed)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatal("INVALID fixture: managed Profile home is outside the private support root")
	}
	catalogDir := filepath.Join(profile.Home, "cache", "model-catalog")
	if err := os.MkdirAll(catalogDir, 0o700); err != nil {
		t.Fatal(err)
	}
	catalog := `{"version":2,"fetchedAt":1791941286198,"catalog":{"surface":"cc","config":{"models":[{"short_name":"sonnet","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"high"}]}},{"short_name":"opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"high"}]}}]}}}`
	if err := os.WriteFile(filepath.Join(catalogDir, "route-adjust-cc.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	admitted, err := claudesrc.ModelsAt(profile.Home)
	if err != nil || !reflect.DeepEqual(admitted.Models, []string{"sonnet", "opus"}) || !reflect.DeepEqual(admitted.Efforts["sonnet"], []string{"low", "high"}) {
		t.Fatalf("INVALID fixture: existing passive catalog API did not admit both synthetic selectors: %+v, %v", admitted, err)
	}
	opWriteProject(t, "route-adjust", nil, []string{"m-0000000a", "m-0000000b"},
		"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Synthetic route edit target\"\nstatus = \"now\"\n\n[[mission]]\nid = \"m-0000000b\"\ntitle = \"Synthetic untouched sibling\"\nstatus = \"now\"\n")
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("INVALID fixture: ordinary private draft creation failed: %d %s", code, out)
	}
	var envelope struct {
		Plan struct {
			Operation opRouteAdjustOperationWire `json:"operation"`
			Staged    bool                       `json:"staged"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil || !envelope.Plan.Staged || envelope.Plan.Operation.Status != operation.StatusDraft {
		t.Fatalf("INVALID fixture: preview did not return the stored ordinary draft: %v %s", err, out)
	}
	wire := envelope.Plan.Operation
	if len(wire.Stages) != 1 || len(wire.Stages[0].Lanes) != 2 || wire.ID == "" {
		t.Fatalf("INVALID fixture: expected two independently admitted private lanes: %s", out)
	}
	f := opRouteAdjustFixture{id: wire.ID, laneID: wire.Stages[0].Lanes[0].ID, sibling: wire.Stages[0].Lanes[1].ID,
		path: filepath.Join(operation.DefaultDir(), wire.ID+".json"), marker: marker, provider: &calls, preview: wire}
	saved, err := operation.Open().Load(f.id)
	if err != nil || saved.Status != operation.StatusDraft || saved.LaneCount() != 2 {
		t.Fatalf("INVALID fixture: actual store readback did not admit the intended draft: %+v %v", saved, err)
	}
	opRouteAdjustNoSpawn(t, f)
	t.Cleanup(func() { opRouteAdjustNoSpawn(t, f) })
	return f
}

func opRouteAdjustNoSpawn(t *testing.T, f opRouteAdjustFixture) {
	t.Helper()
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Errorf("route preview/adjust invoked a provider executable: %v", err)
	}
	if *f.provider != 0 {
		t.Errorf("route preview/adjust requested provider routing %d times", *f.provider)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Errorf("INVALID fixture: private AgentRun store unreadable: %v", err)
		return
	}
	if len(store.ListRuns()) != 0 {
		t.Error("route preview/adjust created AgentRuns")
	}
}

func opRouteAdjustShow(t *testing.T, id string) opRouteAdjustOperationWire {
	t.Helper()
	code, out := execVerb(t, "op", "show", id, "--json")
	var envelope struct {
		Operation opRouteAdjustOperationWire `json:"operation"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &envelope) != nil || envelope.Operation.ID != id {
		t.Fatalf("INVALID fixture: ordinary stored operation show failed: %d %s", code, out)
	}
	return envelope.Operation
}

func opRouteAdjustFind(t *testing.T, wire opRouteAdjustOperationWire, id string) opRouteAdjustLaneWire {
	t.Helper()
	for _, stage := range wire.Stages {
		for _, lane := range stage.Lanes {
			if lane.ID == id {
				return lane
			}
		}
	}
	t.Fatalf("INVALID fixture: target lane %q absent from returned record", id)
	return opRouteAdjustLaneWire{}
}

func opRouteAdjustBytes(t *testing.T, f opRouteAdjustFixture) []byte {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatalf("INVALID fixture: actual operation bytes unavailable: %v", err)
	}
	return data
}

func opRouteAdjustUnchangedFields(t *testing.T, data []byte, target string) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("INVALID fixture: stored operation JSON malformed: %v", err)
	}
	// The route tuple, its revision and the append-only adjustment event are
	// the only admitted changes. Keep every sibling, cap, task, gate and
	// unrelated operation field in the actual full JSON comparison.
	delete(record, "events")
	for _, rawStage := range record["stages"].([]any) {
		for _, rawLane := range rawStage.(map[string]any)["lanes"].([]any) {
			lane := rawLane.(map[string]any)
			if lane["id"] == target {
				for _, key := range []string{"agent", "model", "account", "route_revision"} {
					delete(lane, key)
				}
			}
		}
	}
	return record
}

func opRouteAdjustAssertEventAppend(t *testing.T, before, after []byte) {
	t.Helper()
	var a, b operation.Operation
	if err := json.Unmarshal(before, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(after, &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Events) != len(a.Events)+1 || !reflect.DeepEqual(a.Events, b.Events[:len(a.Events)]) || b.Events[len(a.Events)].Kind != operation.EventLaneAdjusted {
		t.Fatal("healthy route edit must append exactly one adjustment event without changing prior evidence")
	}
}

func opRouteAdjustAdmitHealthyEdit(t *testing.T, f opRouteAdjustFixture) opRouteAdjustLaneWire {
	t.Helper()
	wire := opRouteAdjustRequireFeature(t, f)
	initial := opRouteAdjustFind(t, wire, f.laneID)
	saved := opRouteAdjustRun(t, f, initial.RouteRevision, "--agent", "claude", "--model", "sonnet", "--account", "route-work")
	chosen := opRouteAdjustFind(t, saved, f.laneID)
	if chosen.Agent != "claude" || chosen.Model != "sonnet" || chosen.Account != "route-work" || chosen.RouteRevision == "" {
		t.Fatalf("INVALID guard admission: healthy full route edit did not deliver the known tuple: %+v", chosen)
	}
	return chosen
}

func opRouteAdjustRun(t *testing.T, f opRouteAdjustFixture, revision string, flags ...string) opRouteAdjustOperationWire {
	t.Helper()
	args := append([]string{"op", "adjust", f.id, "--lane", f.laneID, "--if-route-revision", revision, "--json"}, flags...)
	code, out := execVerb(t, args...)
	var envelope struct {
		Operation opRouteAdjustOperationWire `json:"operation"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &envelope) != nil || envelope.Operation.ID != f.id {
		t.Fatalf("route edit must return the actual saved operation, not a confirmation stub: %d %s", code, out)
	}
	stored := opRouteAdjustShow(t, f.id)
	if !reflect.DeepEqual(envelope.Operation, stored) {
		t.Fatalf("successful adjust response differs from actual stored show: response=%+v stored=%+v", envelope.Operation, stored)
	}
	return stored
}

func opRouteAdjustAssertRefusedUnchanged(t *testing.T, f opRouteAdjustFixture, causes []string, flags ...string) {
	t.Helper()
	before := opRouteAdjustBytes(t, f)
	code, out := execVerb(t, append([]string{"op", "adjust", f.id, "--json"}, flags...)...)
	if code == 0 {
		t.Errorf("invalid route edit must refuse, output %s", out)
	}
	for _, cause := range causes {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(cause)) {
			t.Errorf("route refusal must name cause %q, got %s", cause, out)
		}
	}
	if !bytes.Equal(before, opRouteAdjustBytes(t, f)) {
		t.Error("refused route edit changed actual operation file bytes")
	}
	opRouteAdjustNoSpawn(t, f)
}

func TestOpRouteAdjustFeatureRegistrationAndPreviewRevision(t *testing.T) {
	f := opRouteAdjustNewFixture(t)
	for _, name := range opRouteAdjustMissingFlags(t) {
		t.Errorf("FEATURE_GAP: op is missing route-edit flag --%s", name)
	}
	if opRouteAdjustFind(t, f.preview, f.laneID).RouteRevision == "" {
		t.Error("FEATURE_GAP: staged preview lane lacks its opaque route_revision")
	}
	if opRouteAdjustFind(t, opRouteAdjustShow(t, f.id), f.laneID).RouteRevision == "" {
		t.Error("FEATURE_GAP: draft/show lane lacks its opaque route_revision")
	}
}

func TestOpRouteAdjustPartialEditAndRevisionReplay(t *testing.T) {
	f := opRouteAdjustNewFixture(t)
	wire := opRouteAdjustRequireFeature(t, f)
	initial := opRouteAdjustFind(t, wire, f.laneID)
	sibling := opRouteAdjustFind(t, wire, f.sibling)
	before := opRouteAdjustBytes(t, f)
	first := opRouteAdjustRun(t, f, initial.RouteRevision, "--agent", "claude", "--model", "sonnet", "--account", "route-work")
	chosen := opRouteAdjustFind(t, first, f.laneID)
	if chosen.Agent != "claude" || chosen.Model != "sonnet" || chosen.Account != "route-work" || chosen.RouteRevision == "" || chosen.RouteRevision == initial.RouteRevision {
		t.Fatalf("actual saved draft must carry the selected tuple and a changed revision: %+v", chosen)
	}
	if !reflect.DeepEqual(sibling, opRouteAdjustFind(t, first, f.sibling)) {
		t.Fatal("editing one lane changed its sibling route")
	}
	if bytes.Equal(before, opRouteAdjustBytes(t, f)) {
		t.Fatal("healthy edit did not change the actual operation file")
	}
	if !reflect.DeepEqual(opRouteAdjustUnchangedFields(t, before, f.laneID), opRouteAdjustUnchangedFields(t, opRouteAdjustBytes(t, f), f.laneID)) {
		t.Fatal("healthy route edit changed a cap, task, gate, sibling or unrelated operation field")
	}
	opRouteAdjustAssertEventAppend(t, before, opRouteAdjustBytes(t, f))
	afterFirst := opRouteAdjustBytes(t, f)
	second := opRouteAdjustRun(t, f, chosen.RouteRevision, "--model", "opus")
	partial := opRouteAdjustFind(t, second, f.laneID)
	if partial.Agent != "claude" || partial.Model != "opus" || partial.Account != "route-work" || partial.RouteRevision == "" || partial.RouteRevision == chosen.RouteRevision {
		t.Fatalf("partial model edit lost omitted agent/Profile or revision advancement: %+v", partial)
	}
	if !reflect.DeepEqual(sibling, opRouteAdjustFind(t, second, f.sibling)) {
		t.Fatal("partial edit changed its untouched sibling")
	}
	if !reflect.DeepEqual(opRouteAdjustUnchangedFields(t, before, f.laneID), opRouteAdjustUnchangedFields(t, opRouteAdjustBytes(t, f), f.laneID)) {
		t.Fatal("partial route edit changed a cap, task, gate, sibling or unrelated operation field")
	}
	opRouteAdjustAssertEventAppend(t, afterFirst, opRouteAdjustBytes(t, f))
	opRouteAdjustAssertRefusedUnchanged(t, f, []string{"revision"}, "--lane", f.laneID, "--if-route-revision", chosen.RouteRevision, "--model", "sonnet")
}

func TestOpRouteAdjustRefusesAuthorizedAndNonPendingTargets(t *testing.T) {
	for _, scenario := range []string{"scheduled", "paused", "finished", "stage-dispatched", "lane-dispatched", "lane-skipped"} {
		t.Run(scenario, func(t *testing.T) {
			f := opRouteAdjustNewFixture(t)
			opRouteAdjustAdmitHealthyEdit(t, f)
			if err := operation.Open().Update(f.id, func(op *operation.Operation) error {
				switch scenario {
				case "scheduled":
					op.Status = operation.StatusScheduled
				case "paused":
					op.Status = operation.StatusScheduled
					now := time.Now()
					op.PausedAt = &now
				case "finished":
					op.Status = operation.StatusFinished
					for i := range op.Stages[0].Lanes {
						op.Stages[0].Lanes[i].State = operation.LaneSkipped
					}
				case "stage-dispatched":
					now := time.Now()
					op.Stages[0].DispatchedAt = &now
				case "lane-dispatched":
					op.Stages[0].Lanes[0].State = operation.LaneDispatched
				case "lane-skipped":
					op.Stages[0].Lanes[0].State = operation.LaneSkipped
				}
				return nil
			}); err != nil {
				t.Fatalf("INVALID fixture: target state mutation refused: %v", err)
			}
			revision := opRouteAdjustFind(t, opRouteAdjustShow(t, f.id), f.laneID).RouteRevision
			if revision == "" {
				t.Fatal("INVALID fixture: admitted state lost existing route revision")
			}
			causes := []string{"draft"}
			if strings.HasPrefix(scenario, "stage-") {
				causes = []string{"stage"}
			} else if strings.HasPrefix(scenario, "lane-") {
				causes = []string{"lane"}
			}
			opRouteAdjustAssertRefusedUnchanged(t, f, causes, "--lane", f.laneID, "--if-route-revision", revision, "--model", "opus")
		})
	}
}

func TestOpRouteAdjustRefusesInvalidOrMixedEditWithoutWrites(t *testing.T) {
	for _, scenario := range []string{"unknown-lane", "missing-revision", "stale-revision", "with-drop", "with-add"} {
		t.Run(scenario, func(t *testing.T) {
			f := opRouteAdjustNewFixture(t)
			chosen := opRouteAdjustAdmitHealthyEdit(t, f)
			flags := []string{"--lane", f.laneID, "--if-route-revision", chosen.RouteRevision, "--model", "opus"}
			var causes []string
			switch scenario {
			case "unknown-lane":
				flags[1] = "s0-l-does-not-exist"
				causes = []string{"lane"}
			case "missing-revision":
				flags = []string{"--lane", f.laneID, "--model", "opus"}
				causes = []string{"revision"}
			case "stale-revision":
				flags[3] = "synthetic-stale-revision"
				causes = []string{"revision"}
			case "with-drop":
				flags = append(flags, "--drop-lane", f.sibling)
				causes = []string{"route"}
			case "with-add":
				flags = append(flags, "--add-lane", "route-adjust=synthetic added task", "--stage-index", "0")
				causes = []string{"route"}
			}
			opRouteAdjustAssertRefusedUnchanged(t, f, causes, flags...)
		})
	}
}
