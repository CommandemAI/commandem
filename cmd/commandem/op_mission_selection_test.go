package main

// Existing API calls intentionally compile before the
// selector exists; unsupported --mission is a semantic feature gap, not proof
// that requested refs were resolved or refused correctly.
import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opSelectionWire struct {
	Plan struct {
		Operation operation.Operation `json:"operation"`
		Staged    bool                `json:"staged"`
		Deferred  []struct {
			MissionRef string `json:"MissionRef"`
		} `json:"deferred"`
		Warnings []struct {
			MissionRef string `json:"MissionRef"`
			Kind       string `json:"Kind"`
			Detail     string `json:"Detail"`
		} `json:"warnings"`
	} `json:"plan"`
}

func opSelectionFixture(t *testing.T) string {
	t.Helper()
	opDispatchFixtureEnv(t)
	marker := filepath.Join(t.TempDir(), "selection-provider-dispatched")
	bin := filepath.Join(t.TempDir(), "selection-provider-must-not-run")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n: > \"$COMMANDEM_OP_SELECTION_MARKER\"\nexit 93\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_OP_SELECTION_MARKER", marker)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	t.Cleanup(func() {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Errorf("cleanup witness: fake dispatch marker must remain absent: %v", err)
		}
		runs, err := agents.LoadStore()
		if err != nil {
			t.Errorf("cleanup run-store witness: %v", err)
			return
		}
		if len(runs.ListRuns()) != 0 {
			t.Errorf("cleanup witness: preview/refusal dispatched or queued AgentRuns")
		}
		swarms, err := swarm.Open().List()
		if err != nil {
			t.Errorf("cleanup Swarm-store witness: %v", err)
			return
		}
		if len(swarms) != 0 {
			t.Errorf("cleanup witness: preview/refusal created %d Swarms", len(swarms))
		}
	})
	return marker
}

func opSelectionProject(t *testing.T, name string, tags, eligible []string, body string) string {
	t.Helper()
	root := opWriteProject(t, name, tags, eligible, body)
	path := filepath.Join(root, registry.ManifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Codex has no supplied weekly planner budget; the selection instrument
	// does not depend on an inherited Claude harvest or guessed headroom.
	if err := os.WriteFile(path, opSelectionUpsertAgent(data), 0o600); err != nil {
		t.Fatal(err)
	}
	registration, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: root, Tags: tags, Agent: "codex"})
	if err != nil {
		t.Fatal(err)
	}
	// The registry encoder may emit a default agent key. Upsert the actual
	// top-level input instead of introducing a duplicate TOML definition.
	registered, err := os.ReadFile(registration)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registration, opSelectionUpsertAgent(registered), 0o600); err != nil {
		t.Fatal(err)
	}
	configs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, config := range configs {
		if config.Name != name {
			continue
		}
		info, err := os.Stat(config.WorkingDir)
		if err != nil || !os.SameFile(rootInfo, info) {
			continue
		}
		if config.Agent != "codex" {
			t.Fatalf("SETUP_INVALID: actual registry agent=%q, want codex", config.Agent)
		}
		matched++
	}
	if matched != 1 {
		t.Fatalf("SETUP_INVALID: actual registry delivered %d exact synthetic project/root matches, want 1", matched)
	}
	return root
}

func opSelectionUpsertAgent(data []byte) []byte {
	var out []string
	inserted, topLevel := false, true
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if topLevel && strings.HasPrefix(trimmed, "[") {
			if !inserted {
				out = append(out, `agent = "codex"`)
				inserted = true
			}
			topLevel = false
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if topLevel && len(parts) == 2 && strings.TrimSpace(parts[0]) == "agent" {
			if !inserted {
				out = append(out, `agent = "codex"`)
				inserted = true
			}
			continue
		}
		out = append(out, line)
	}
	if !inserted {
		out = append(out, `agent = "codex"`)
	}
	return []byte(strings.Join(out, "\n"))
}

func opSelectionMission(id, status, depends string) string {
	body := fmt.Sprintf("[[mission]]\nid = %q\ntitle = %q\nstatus = %q\n", id, "Synthetic selected work "+id, status)
	if depends != "" {
		body += fmt.Sprintf("depends_on = [%q]\n", depends)
	}
	return body
}

func opSelectionRequireSupported(t *testing.T, code int, out string) {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"op"})
	if err != nil || cmd == root {
		t.Fatalf("SETUP_INVALID: actual op command missing: %v", err)
	}
	if cmd.Flags().Lookup("mission") != nil {
		return
	}
	// execVerb does not capture Cobra's returned parser error. Read the
	// actual flag table and parser, not an assumed stderr representation.
	parseErr := cmd.ParseFlags([]string{"--mission", "synthetic-project@m-0000000a"})
	if parseErr == nil || !strings.Contains(parseErr.Error(), "unknown flag: --mission") {
		t.Fatalf("SETUP_INVALID: missing selector flag has unexpected parser behavior: %v", parseErr)
	}
	t.Fatalf("FEATURE_GAP_UNSUPPORTED_SELECTOR: actual op flag table lacks mission; parser=%v; execution_code=%d; captured_output=%q. No ref/action validation verdict.", parseErr, code, out)
}

func opSelectionDecode(t *testing.T, code int, out string) opSelectionWire {
	t.Helper()
	if code != 0 {
		t.Fatalf("op plan exit=%d: %s", code, out)
	}
	var wire opSelectionWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatalf("decode actual op plan JSON: %v\n%s", err, out)
	}
	if wire.Plan.Operation.ID == "" || wire.Plan.Operation.Status != operation.StatusDraft {
		t.Fatalf("missing actual draft preview identity/status: %s", out)
	}
	return wire
}

func opSelectionRefs(op operation.Operation) []string {
	var refs []string
	for _, stage := range op.Stages {
		for _, lane := range stage.Lanes {
			refs = append(refs, lane.MissionRef)
		}
	}
	sort.Strings(refs)
	return refs
}

func opSelectionAssertNoDispatchAndDrafts(t *testing.T, marker string, wantDrafts int) []*operation.Operation {
	t.Helper()
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("fake dispatch marker must be absent: %v", err)
	}
	runs, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(runs.ListRuns()); got != 0 {
		t.Fatalf("preview/stage queued %d AgentRuns", got)
	}
	swarms, err := swarm.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	if len(swarms) != 0 {
		t.Fatalf("preview/stage created %d Swarms", len(swarms))
	}
	drafts, err := operation.Open().List()
	if err != nil {
		t.Fatal(err)
	}
	if len(drafts) != wantDrafts {
		t.Fatalf("Operation records=%d, want %d", len(drafts), wantDrafts)
	}
	for _, draft := range drafts {
		if draft.Status != operation.StatusDraft {
			t.Fatalf("unexpected operation authorization/status: %+v", draft)
		}
	}
	return drafts
}

func TestOpMissionSelectionPreviewStageAndLegacyOpposite(t *testing.T) {
	marker := opSelectionFixture(t)
	for i, name := range []string{"alpha", "beta", "gamma"} {
		id := fmt.Sprintf("m-%08x", i+10)
		opSelectionProject(t, name, nil, []string{id}, opSelectionMission(id, "now", ""))
	}
	code, out := execVerb(t, "op", "plan", "--json")
	legacy := opSelectionDecode(t, code, out)
	all := []string{"alpha@m-0000000a", "beta@m-0000000b", "gamma@m-0000000c"}
	if got := opSelectionRefs(legacy.Plan.Operation); !reflect.DeepEqual(got, all) {
		t.Fatalf("SETUP_INVALID: no-selector delivery=%v, want %v", got, all)
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
	want := all[:2]
	code, out = execVerb(t, "op", "plan", "--mission", want[0], "--mission", want[1], "--json")
	opSelectionRequireSupported(t, code, out)
	preview := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(preview.Plan.Operation); !reflect.DeepEqual(got, want) {
		t.Fatalf("selected preview=%v, want exactly %v", got, want)
	}
	if preview.Plan.Staged {
		t.Fatal("preview incorrectly reports staged")
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
	code, out = execVerb(t, "op", "plan", "--mission", want[0], "--mission", want[1], "--stage", "--json")
	opSelectionRequireSupported(t, code, out)
	staged := opSelectionDecode(t, code, out)
	if !staged.Plan.Staged || !reflect.DeepEqual(opSelectionRefs(staged.Plan.Operation), want) {
		t.Fatalf("stage did not repeat the selected planning request: %s", out)
	}
	drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
	if drafts[0].ID != staged.Plan.Operation.ID || !reflect.DeepEqual(opSelectionRefs(*drafts[0]), want) {
		t.Fatalf("persisted draft differs from selected stage result: %+v", drafts[0])
	}
}

func TestOpMissionSelectionSameProjectIsExactNotProjectWide(t *testing.T) {
	marker := opSelectionFixture(t)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000a", "m-0000000b", "m-0000000c"},
		opSelectionMission("m-0000000a", "now", "")+opSelectionMission("m-0000000b", "next", "")+opSelectionMission("m-0000000c", "now", ""))
	code, out := execVerb(t, "op", "plan", "--json")
	if got := opSelectionRefs(opSelectionDecode(t, code, out).Plan.Operation); len(got) != 3 {
		t.Fatalf("SETUP_INVALID: eligible same-project census=%v", got)
	}
	code, out = execVerb(t, "op", "plan", "--mission", "alpha@m-0000000b", "--mission", "alpha@m-0000000a", "--stage", "--json")
	opSelectionRequireSupported(t, code, out)
	got := opSelectionDecode(t, code, out)
	want := []string{"alpha@m-0000000a", "alpha@m-0000000b"}
	if !reflect.DeepEqual(opSelectionRefs(got.Plan.Operation), want) {
		t.Fatalf("selection widened to the whole project: %s", out)
	}
	drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
	if !reflect.DeepEqual(opSelectionRefs(*drafts[0]), want) {
		t.Fatalf("stored same-project selection widened: %+v", drafts[0])
	}
}

func TestOpMissionSelectionInvalidRefsDoNotWriteDrafts(t *testing.T) {
	cases := []struct {
		name          string
		refs, filters []string
		reasonAny     []string
	}{
		{"empty", []string{""}, nil, []string{"empty", "required"}},
		{"malformed", []string{"alpha"}, nil, []string{"format", "reference", "ref"}},
		{"ordinal", []string{"alpha@1"}, nil, []string{"durable", "id", "ordinal", "format"}},
		{"wildcard", []string{"alpha@m-*"}, nil, []string{"durable", "format", "wildcard", "invalid"}},
		{"duplicate", []string{"alpha@m-0000000a", "alpha@m-0000000a"}, nil, []string{"duplicate"}},
		{"unknown_project", []string{"missing@m-0000000a"}, nil, []string{"unknown", "not registered", "not found"}},
		{"fuzzy_project", []string{"alp@m-0000000a"}, nil, []string{"unknown", "not registered", "not found"}},
		{"project_case_is_exact", []string{"ALPHA@m-0000000a"}, nil, []string{"unknown", "exact", "not found", "not registered"}},
		{"stale_mission", []string{"alpha@m-ffffffff"}, nil, []string{"stale", "unknown", "not found"}},
		{"opt_out", []string{"delta@m-0000000d"}, nil, []string{"eligib", "opt"}},
		{"later_status", []string{"epsilon@m-0000000e"}, nil, []string{"status", "later", "eligib"}},
		{"done_status", []string{"zeta@m-0000000f"}, nil, []string{"status", "done", "eligib"}},
		{"tag_excluded", []string{"eta@m-00000010"}, []string{"--tag", "wanted"}, []string{"tag", "filter", "exclud"}},
		{"theater_excluded", []string{"theta@m-00000011"}, []string{"--theater", "wanted"}, []string{"theater", "filter", "exclud"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			marker := opSelectionFixture(t)
			campaign := "[[campaign]]\ntitle = \"Synthetic audience\"\ntheater = \"wanted\"\n\n"
			opSelectionProject(t, "alpha", []string{"wanted"}, []string{"m-0000000a"}, campaign+opSelectionMission("m-0000000a", "now", "")+"campaign = \"Synthetic audience\"\n")
			opSelectionProject(t, "delta", nil, nil, opSelectionMission("m-0000000d", "now", ""))
			opSelectionProject(t, "epsilon", nil, []string{"m-0000000e"}, opSelectionMission("m-0000000e", "later", ""))
			opSelectionProject(t, "zeta", nil, []string{"m-0000000f"}, opSelectionMission("m-0000000f", "done", ""))
			opSelectionProject(t, "eta", []string{"other"}, []string{"m-00000010"}, opSelectionMission("m-00000010", "now", ""))
			opSelectionProject(t, "theta", nil, []string{"m-00000011"}, "[[campaign]]\ntitle = \"Other audience\"\ntheater = \"other\"\n\n"+opSelectionMission("m-00000011", "now", "")+"campaign = \"Other audience\"\n")
			baselineArgs := append([]string{"op", "plan", "--json"}, tc.filters...)
			code, out := execVerb(t, baselineArgs...)
			legacy := opSelectionDecode(t, code, out)
			foundAlpha := false
			for _, ref := range opSelectionRefs(legacy.Plan.Operation) {
				foundAlpha = foundAlpha || ref == "alpha@m-0000000a"
			}
			if !foundAlpha {
				t.Fatalf("SETUP_INVALID: healthy alpha did not survive existing filters: %s", out)
			}
			args := []string{"op", "plan", "--stage", "--json"}
			for _, ref := range tc.refs {
				args = append(args, "--mission", ref)
			}
			args = append(args, tc.filters...)
			code, out = execVerb(t, args...)
			opSelectionRequireSupported(t, code, out)
			if code == 0 {
				t.Fatalf("invalid requested refs unexpectedly admitted: %s", out)
			}
			if tc.refs[0] != "" && !strings.Contains(out, tc.refs[0]) {
				t.Errorf("refusal omitted exact rejected ref %q: %s", tc.refs[0], out)
			}
			named := false
			for _, word := range tc.reasonAny {
				named = named || strings.Contains(strings.ToLower(out), word)
			}
			if !named {
				t.Errorf("refusal omitted category %v: %s", tc.reasonAny, out)
			}
			opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
		})
	}
}

func TestOpMissionSelectionUnselectedMalformedGateIsNotVisited(t *testing.T) {
	for _, selectedBroken := range []bool{false, true} {
		t.Run(fmt.Sprintf("selected_broken_%v", selectedBroken), func(t *testing.T) {
			marker := opSelectionFixture(t)
			opSelectionProject(t, "alpha", nil, []string{"m-0000000a"}, opSelectionMission("m-0000000a", "now", ""))
			root := opSelectionProject(t, "broken-gates", nil, []string{"m-0000000b"}, opSelectionMission("m-0000000b", "now", ""))
			gateDir := filepath.Join(root, ".commandem", "gates")
			if err := os.MkdirAll(gateDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(gateDir, "invalid.json"), []byte("{\"schema_version\":"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := opLoadGateCatalog(registry.ProjectConfig{Name: "broken-gates", WorkingDir: root}); err == nil {
				t.Fatal("SETUP_INVALID: actual gate catalog reader accepted malformed fixture")
			}
			// Existing no-selector behavior must still refuse the broken catalog.
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code == 0 || !strings.Contains(out, "broken-gates") {
				t.Fatalf("SETUP_INVALID: no-selector did not visit broken gate catalog: %s", out)
			}
			opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			ref := "alpha@m-0000000a"
			if selectedBroken {
				ref = "broken-gates@m-0000000b"
			}
			code, out = execVerb(t, "op", "plan", "--mission", ref, "--stage", "--json")
			opSelectionRequireSupported(t, code, out)
			if selectedBroken {
				if code == 0 || !strings.Contains(out, "broken-gates") || !strings.Contains(strings.ToLower(out), "gate") {
					t.Fatalf("selected invalid gate must refuse with project/category: %s", out)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			} else {
				wire := opSelectionDecode(t, code, out)
				if got := opSelectionRefs(wire.Plan.Operation); !reflect.DeepEqual(got, []string{ref}) {
					t.Fatalf("unselected invalid project affected selected scope: %v", got)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
			}
		})
	}
}

func TestOpMissionSelectionDefersUnselectedDependenciesWithoutExpansion(t *testing.T) {
	marker := opSelectionFixture(t)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000a", "m-0000000b", "m-0000000c"},
		opSelectionMission("m-0000000a", "now", "")+opSelectionMission("m-0000000b", "now", "alpha@m-0000000a")+opSelectionMission("m-0000000c", "now", "alpha@m-0000000b"))
	code, out := execVerb(t, "op", "plan", "--json")
	legacy := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(legacy.Plan.Operation); len(got) != 3 {
		t.Fatalf("SETUP_INVALID: existing complete dependency batch=%v", got)
	}
	code, out = execVerb(t, "op", "plan", "--mission", "alpha@m-0000000b", "--mission", "alpha@m-0000000c", "--stage", "--json")
	opSelectionRequireSupported(t, code, out)
	wire := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(wire.Plan.Operation); len(got) != 0 {
		t.Fatalf("unselected dependency was admitted/implicitly expanded: %v", got)
	}
	var deferred []string
	for _, row := range wire.Plan.Deferred {
		deferred = append(deferred, row.MissionRef)
	}
	sort.Strings(deferred)
	want := []string{"alpha@m-0000000b", "alpha@m-0000000c"}
	if !reflect.DeepEqual(deferred, want) {
		t.Fatalf("selected dependent cascade=%v, want %v: %s", deferred, want, out)
	}
	namedDependency := false
	for _, warning := range wire.Plan.Warnings {
		namedDependency = namedDependency || (warning.MissionRef == "alpha@m-0000000b" && strings.Contains(warning.Detail, "alpha@m-0000000a") && strings.Contains(strings.ToLower(warning.Kind+" "+warning.Detail), "depend"))
	}
	if !namedDependency {
		t.Fatalf("deferred selected lane lacks its exact missing-dependency reason: %s", out)
	}
	drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
	if got := opSelectionRefs(*drafts[0]); len(got) != 0 {
		t.Fatalf("stored draft silently admitted deferred dependency work: %v", got)
	}
}

func TestOpMissionSelectionAdmittedDependenciesKeepOrder(t *testing.T) {
	marker := opSelectionFixture(t)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000a", "m-0000000b"}, opSelectionMission("m-0000000a", "now", "")+opSelectionMission("m-0000000b", "now", "alpha@m-0000000a"))
	code, out := execVerb(t, "op", "plan", "--mission", "alpha@m-0000000b", "--mission", "alpha@m-0000000a", "--json")
	opSelectionRequireSupported(t, code, out)
	wire := opSelectionDecode(t, code, out)
	positions := map[string]int{}
	for i, stage := range wire.Plan.Operation.Stages {
		for _, lane := range stage.Lanes {
			positions[lane.MissionRef] = i
		}
	}
	a, aOK := positions["alpha@m-0000000a"]
	b, bOK := positions["alpha@m-0000000b"]
	if !aOK || !bOK || len(positions) != 2 || a >= b || len(wire.Plan.Deferred) != 0 {
		t.Fatalf("selected dependency order was lost: stages=%+v deferred=%+v", wire.Plan.Operation.Stages, wire.Plan.Deferred)
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
}

func TestOpMissionSelectionLegacyMissingDependencyStillWarnsAndIncludes(t *testing.T) {
	marker := opSelectionFixture(t)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000b", "m-0000000c"},
		opSelectionMission("m-0000000a", "now", "")+opSelectionMission("m-0000000b", "now", "alpha@m-0000000a")+opSelectionMission("m-0000000c", "now", "alpha@m-0000000b"))
	code, out := execVerb(t, "op", "plan", "--json")
	legacy := opSelectionDecode(t, code, out)
	want := []string{"alpha@m-0000000b", "alpha@m-0000000c"}
	if got := opSelectionRefs(legacy.Plan.Operation); !reflect.DeepEqual(got, want) {
		t.Fatalf("SETUP_INVALID or legacy policy regression: no-selector missing-dependency batch=%v, want warn-and-include %v", got, want)
	}
	warned := false
	for _, warning := range legacy.Plan.Warnings {
		warned = warned || (warning.MissionRef == want[0] && warning.Kind == "out_of_batch_dependency" && strings.Contains(warning.Detail, "alpha@m-0000000a"))
	}
	if !warned {
		t.Fatalf("SETUP_INVALID: no-selector out-of-batch dependency warning not delivered: %s", out)
	}
	code, out = execVerb(t, "op", "plan", "--mission", want[0], "--mission", want[1], "--json")
	opSelectionRequireSupported(t, code, out)
	selected := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(selected.Plan.Operation); len(got) != 0 {
		t.Fatalf("explicit-only conservative deferral was not applied: %v", got)
	}
	var deferred []string
	for _, row := range selected.Plan.Deferred {
		deferred = append(deferred, row.MissionRef)
	}
	sort.Strings(deferred)
	if !reflect.DeepEqual(deferred, want) {
		t.Fatalf("explicit-only deferred cascade=%v, want %v", deferred, want)
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
}

func TestOpMissionSelectionReadsChangedCanonicalManifestWithoutReregister(t *testing.T) {
	for _, requestedOld := range []bool{true, false} {
		t.Run(fmt.Sprintf("request_old_%v", requestedOld), func(t *testing.T) {
			marker := opSelectionFixture(t)
			root := opSelectionProject(t, "alpha", nil, []string{"m-0000000a"}, opSelectionMission("m-0000000a", "now", ""))
			beforeCandidates, _, err := opCandidates("", "", 0.5)
			if err != nil || len(beforeCandidates) != 1 || beforeCandidates[0].MissionRef != "alpha@m-0000000a" {
				t.Fatalf("SETUP_INVALID: original actual candidate snapshot not delivered: %+v %v", beforeCandidates, err)
			}
			registered, err := registry.Load()
			if err != nil || len(registered) != 1 || registered[0].ConfigPath == "" {
				t.Fatalf("SETUP_INVALID: exact registration not found: %+v %v", registered, err)
			}
			registrationBefore, err := os.ReadFile(registered[0].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			// Do not re-register. The same process retains the previous candidate
			// snapshot, while the authoritative manifest replaces A with new B.
			fresh := fmt.Sprintf("agent = \"codex\"\nname = \"alpha\"\nworking_dir = %q\n[op]\nmissions = [\"m-0000000b\"]\n\n", root) + opSelectionMission("m-0000000b", "now", "")
			if err := os.WriteFile(filepath.Join(root, registry.ManifestName), []byte(fresh), 0o600); err != nil {
				t.Fatal(err)
			}
			manifest, err := registry.LoadManifest(root)
			if err != nil || len(manifest.Missions) != 1 || manifest.Missions[0].Id != "m-0000000b" {
				t.Fatalf("SETUP_INVALID: new canonical manifest was not delivered: %+v %v", manifest, err)
			}
			if beforeCandidates[0].MissionRef != "alpha@m-0000000a" {
				t.Fatal("SETUP_INVALID: original in-memory candidate snapshot did not remain stale")
			}
			ref := "alpha@m-0000000b"
			if requestedOld {
				ref = "alpha@m-0000000a"
			}
			code, out := execVerb(t, "op", "plan", "--mission", ref, "--stage", "--json")
			opSelectionRequireSupported(t, code, out)
			if requestedOld {
				if code == 0 || !strings.Contains(out, ref) {
					t.Fatalf("stale A selection was admitted or lost its exact ref: %s", out)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			} else {
				wire := opSelectionDecode(t, code, out)
				if got := opSelectionRefs(wire.Plan.Operation); !reflect.DeepEqual(got, []string{ref}) {
					t.Fatalf("fresh B not present in previous candidate snapshot was not selected: %v", got)
				}
				drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
				if !reflect.DeepEqual(opSelectionRefs(*drafts[0]), []string{ref}) {
					t.Fatalf("saved draft did not use fresh canonical B: %+v", drafts[0])
				}
			}
			registrationAfter, err := os.ReadFile(registered[0].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(registrationAfter) != string(registrationBefore) {
				t.Fatal("selection unexpectedly refreshed/rewrote the registration")
			}
		})
	}
}

func TestOpMissionSelectionDuplicateExactProjectNamesAreScoped(t *testing.T) {
	for _, selectDuplicate := range []bool{true, false} {
		t.Run(fmt.Sprintf("select_duplicate_%v", selectDuplicate), func(t *testing.T) {
			marker := opSelectionFixture(t)
			firstRoot := opSelectionProject(t, "same-project", nil, []string{"m-0000000b"}, opSelectionMission("m-0000000b", "now", ""))
			firstConfigs, err := registry.Load()
			if err != nil || len(firstConfigs) != 1 || firstConfigs[0].ConfigPath == "" {
				t.Fatalf("SETUP_INVALID: first actual registration missing: %+v %v", firstConfigs, err)
			}
			firstBytes, err := os.ReadFile(firstConfigs[0].ConfigPath)
			if err != nil {
				t.Fatal(err)
			}
			secondRoot := opSelectionProject(t, "same-project", nil, []string{"m-0000000c"}, opSelectionMission("m-0000000c", "now", ""))
			if firstRoot == secondRoot {
				t.Fatal("SETUP_INVALID: duplicate project roots must differ")
			}
			// Register normally uses a name-derived filename. A second real file
			// recreates the ambiguous on-disk registry state Load actually admits.
			if err := os.WriteFile(filepath.Join(registry.Dir(), "same-project-first.toml"), firstBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			opSelectionProject(t, "alpha", nil, []string{"m-0000000a"}, opSelectionMission("m-0000000a", "now", ""))
			configs, err := registry.Load()
			if err != nil {
				t.Fatal(err)
			}
			roots := map[string]bool{}
			duplicates := 0
			for _, config := range configs {
				if config.Name == "same-project" {
					duplicates++
					roots[config.WorkingDir] = true
				}
			}
			if duplicates != 2 || len(roots) != 2 {
				t.Fatalf("SETUP_INVALID: actual registry did not deliver two exact-name distinct roots: %+v", configs)
			}
			ref := "alpha@m-0000000a"
			if selectDuplicate {
				ref = "same-project@m-0000000c"
			}
			code, out := execVerb(t, "op", "plan", "--mission", ref, "--stage", "--json")
			opSelectionRequireSupported(t, code, out)
			if selectDuplicate {
				lower := strings.ToLower(out)
				if code == 0 || !strings.Contains(out, "same-project") || (!strings.Contains(lower, "ambig") && !strings.Contains(lower, "duplicate")) {
					t.Fatalf("exact duplicate name must refuse with named ambiguity, never choose a root: %s", out)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			} else {
				wire := opSelectionDecode(t, code, out)
				if got := opSelectionRefs(wire.Plan.Operation); !reflect.DeepEqual(got, []string{ref}) {
					t.Fatalf("unselected duplicate project poisoned/widened healthy selection: %v", got)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
			}
		})
	}
}

func TestOpMissionSelectionIsRejectedOnNonPlanAction(t *testing.T) {
	marker := opSelectionFixture(t)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000a"}, opSelectionMission("m-0000000a", "now", ""))
	code, out := execVerb(t, "op", "ls", "--json")
	if code != 0 {
		t.Fatalf("SETUP_INVALID: unchanged op ls failed: %s", out)
	}
	code, out = execVerb(t, "op", "ls", "--mission", "alpha@m-0000000a", "--json")
	opSelectionRequireSupported(t, code, out)
	if code == 0 || !strings.Contains(out, "--mission") || !strings.Contains(strings.ToLower(out), "plan") {
		t.Fatalf("non-plan op action must reject an ignored selection and name plan-only scope: %s", out)
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
}

func TestOpMissionSelectionUnselectedFailingStudyIsNotPrepared(t *testing.T) {
	for _, selectedBroken := range []bool{false, true} {
		t.Run(fmt.Sprintf("selected_broken_%v", selectedBroken), func(t *testing.T) {
			marker := opSelectionFixture(t)
			opSelectionProject(t, "alpha", nil, []string{"m-0000000a"}, opSelectionMission("m-0000000a", "now", ""))
			study := strings.Replace(opExperimentHealthyTOML, "mission_id = \"m-0000000a\"", "mission_id = \"m-0000000b\"", 1)
			opSelectionProject(t, "broken-study", nil, []string{"m-0000000b"}, opSelectionMission("m-0000000b", "now", "")+study)
			// The declaration is globally parseable, but its explicitly requested
			// sample lacks the declared PREREGISTRATION.md. Exercise the actual
			// source and Mission-specific prerequisite resolver to convict delivery.
			source, err := opLoadExperimentSource("broken-study")
			if err != nil || !source.registered {
				t.Fatalf("SETUP_INVALID: study source not delivered: %+v %v", source, err)
			}
			if _, _, _, err := opStudyIntents(source, "broken-study", "m-0000000b"); err == nil {
				t.Fatal("SETUP_INVALID: actual requested study resolver accepted missing prerequisite")
			}
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code == 0 || !strings.Contains(out, "broken-study") || !strings.Contains(out, "synthetic-study") {
				t.Fatalf("SETUP_INVALID: current no-selector preparation did not refuse delivered bad study: %s", out)
			}
			opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			ref := "alpha@m-0000000a"
			if selectedBroken {
				ref = "broken-study@m-0000000b"
			}
			code, out = execVerb(t, "op", "plan", "--mission", ref, "--stage", "--json")
			opSelectionRequireSupported(t, code, out)
			if selectedBroken {
				if code == 0 || !strings.Contains(out, "broken-study") || !strings.Contains(out, "synthetic-study") {
					t.Fatalf("selected failing study must still refuse with exact source identity: %s", out)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
			} else {
				wire := opSelectionDecode(t, code, out)
				if got := opSelectionRefs(wire.Plan.Operation); !reflect.DeepEqual(got, []string{ref}) {
					t.Fatalf("unselected failing study affected healthy selection: %v", got)
				}
				opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
			}
		})
	}
}

func TestOpMissionSelectionSameProjectUnselectedStudyPrerequisiteIsNotPrepared(t *testing.T) {
	marker := opSelectionFixture(t)
	study := strings.Replace(opExperimentHealthyTOML, "mission_id = \"m-0000000a\"", "mission_id = \"m-0000000b\"", 1)
	opSelectionProject(t, "alpha", nil, []string{"m-0000000a", "m-0000000b"}, opSelectionMission("m-0000000a", "now", "")+opSelectionMission("m-0000000b", "now", "")+study)
	source, err := opLoadExperimentSource("alpha")
	if err != nil || !source.registered {
		t.Fatalf("SETUP_INVALID: selected project's complete study metadata must remain parseable: %+v %v", source, err)
	}
	if _, _, _, err := opStudyIntents(source, "alpha", "m-0000000b"); err == nil {
		t.Fatal("SETUP_INVALID: unselected study's actual missing prerequisite not observed")
	}
	if _, _, _, err := opStudyIntents(source, "alpha", "m-0000000a"); err != nil {
		t.Fatalf("SETUP_INVALID: healthy selected Mission incorrectly inherits other Mission's study intent: %v", err)
	}
	code, out := execVerb(t, "op", "plan", "--stage", "--json")
	if code == 0 || !strings.Contains(out, "synthetic-study") {
		t.Fatalf("SETUP_INVALID: legacy no-selector must still include and refuse bad study Mission: %s", out)
	}
	code, out = execVerb(t, "op", "plan", "--mission", "alpha@m-0000000a", "--stage", "--json")
	opSelectionRequireSupported(t, code, out)
	wire := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(wire.Plan.Operation); !reflect.DeepEqual(got, []string{"alpha@m-0000000a"}) {
		t.Fatalf("unselected same-project study prerequisite affected exact healthy Mission: %v", got)
	}
	drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
	if got := opSelectionRefs(*drafts[0]); !reflect.DeepEqual(got, []string{"alpha@m-0000000a"}) {
		t.Fatalf("stored draft contains unselected study Mission: %v", got)
	}
}

func TestOpMissionSelectionLegacyNoSelectorHealthy(t *testing.T) {
	marker := opSelectionFixture(t)
	for i, name := range []string{"alpha", "beta", "gamma"} {
		id := fmt.Sprintf("m-%08x", i+10)
		opSelectionProject(t, name, nil, []string{id}, opSelectionMission(id, "now", ""))
	}
	want := []string{"alpha@m-0000000a", "beta@m-0000000b", "gamma@m-0000000c"}
	code, out := execVerb(t, "op", "plan", "--json")
	preview := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(preview.Plan.Operation); !reflect.DeepEqual(got, want) || preview.Plan.Staged {
		t.Fatalf("legacy fleet preview regression or invalid healthy calibration: %s", out)
	}
	opSelectionAssertNoDispatchAndDrafts(t, marker, 0)
	code, out = execVerb(t, "op", "plan", "--stage", "--json")
	staged := opSelectionDecode(t, code, out)
	if got := opSelectionRefs(staged.Plan.Operation); !reflect.DeepEqual(got, want) || !staged.Plan.Staged {
		t.Fatalf("legacy fleet stage regression or invalid healthy calibration: %s", out)
	}
	drafts := opSelectionAssertNoDispatchAndDrafts(t, marker, 1)
	if drafts[0].ID != staged.Plan.Operation.ID || !reflect.DeepEqual(opSelectionRefs(*drafts[0]), want) {
		t.Fatalf("legacy stored draft lost actual full-fleet result: %+v", drafts[0])
	}
}
