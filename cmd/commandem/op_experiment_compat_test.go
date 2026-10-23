package main

// Registered metadata remains optional for ordinary preparation. The approved
// routing contract now refuses unregistered projects at authorization; these
// cases preserve both the supersession and the healthy metadata advisory.
import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestOpUnboundStartPreservesMissingMetadataCompatibility(t *testing.T) {
	for _, registered := range []bool{false, true} {
		name := "unregistered"
		if registered {
			name = "registered_no_manifest"
		}
		t.Run(name, func(t *testing.T) {
			opDispatchFixtureEnv(t)
			bin, marker := opFakeClaudeNeverCalled(t)
			for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
				t.Setenv(key, bin)
			}
			if registered {
				if _, err := registry.Register(registry.ProjectConfig{Name: "ordinary-project", WorkingDir: t.TempDir()}); err != nil {
					t.Fatal(err)
				}
				opRouteFixturePrivateClaudeCatalog(t)
			}
			op := operation.New("ordinary operation", "2026-W42", time.Now())
			op.Stages = []operation.Stage{{Index: 0, Lanes: []operation.Lane{{ID: "s0-l1", Project: "ordinary-project", MissionRef: "ordinary-project@m-0000000a", Task: "Ordinary preparation", State: operation.LanePlanned}}}}
			if err := operation.Open().Create(op); err != nil {
				t.Fatal(err)
			}
			before := opGateCompatBytes(t, op.ID)
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if !registered {
				if code == 0 {
					t.Errorf("unregistered project must refuse at authorization: %s", out)
				}
				for _, required := range []string{"ordinary-project", "re-register", "replan"} {
					if !strings.Contains(strings.ToLower(out), required) {
						t.Errorf("missing-project refusal omits project/action %q: %s", required, out)
					}
				}
				if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
					t.Error("unregistered refusal changed durable operation bytes/status/events")
				}
				opExperimentAssertNoDispatch(t, marker)
				return
			}
			if code != 0 {
				t.Fatalf("registered unbound ordinary work gained a metadata prerequisite: %d %s", code, out)
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Status != operation.StatusScheduled {
				t.Errorf("ordinary status=%s; want scheduled", loaded.Status)
			}
			if !strings.Contains(out, "study_metadata_unavailable") {
				t.Errorf("registered missing-metadata success lost its named advisory: %s", out)
			}
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpBoundStudyMissingMetadataRefuses(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		name := "missing_manifest"
		if corrupt {
			name = "malformed_manifest"
		}
		t.Run(name, func(t *testing.T) {
			dir, marker := opExperimentFixture(t, opExperimentHealthyTOML)
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code != 0 {
				t.Fatalf("stage: %d %s", code, out)
			}
			id := opExperimentDecodePlan(t, out).Plan.Operation.ID
			path := filepath.Join(operation.Open().Dir(), id+".json")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			manifest := registry.ManifestPath(dir)
			if corrupt {
				err = os.WriteFile(manifest, []byte("[[experiment\n"), 0o600)
			} else {
				err = os.Remove(manifest)
			}
			if err != nil {
				t.Fatal(err)
			}
			code, out = execVerb(t, "op", "start", id, "--yes", "--json")
			if code == 0 {
				t.Errorf("bound study was allowed with unreadable metadata: %s", out)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Error("refused bound study changed durable bytes/status/events")
			}
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

// Treatment-only disclosure check. The compatibility success opposite above
// can pass unchanged before the hook; this separately checks the additive wire
// shape so advisory stderr cannot corrupt combined JSON capture.
func TestOpUnboundMetadataAdvisoryJSONIsNamed(t *testing.T) {
	opDispatchFixtureEnv(t)
	bin, marker := opFakeClaudeNeverCalled(t)
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, bin)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "ordinary-project", WorkingDir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	opRouteFixturePrivateClaudeCatalog(t)
	op := operation.New("ordinary operation", "2026-W42", time.Now())
	op.Stages = []operation.Stage{{Index: 0, Lanes: []operation.Lane{{ID: "s0-l1", Project: "ordinary-project", MissionRef: "ordinary-project@m-0000000a", Task: "Ordinary preparation", State: operation.LanePlanned}}}}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
	if code != 0 {
		t.Fatalf("ordinary start: %d %s", code, out)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("advisory corrupted JSON: %v\n%s", err, out)
	}
	if len(envelope["operation"]) == 0 || !strings.Contains(string(envelope["study_warnings"]), "study_metadata_unavailable") {
		t.Errorf("missing named advisory/operation: %s", out)
	}
	opExperimentAssertNoDispatch(t, marker)
}
