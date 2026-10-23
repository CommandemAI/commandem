package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
)

func opGateCompatOperation(t *testing.T, project string, contract *gatecontract.GateContract) *operation.Operation {
	t.Helper()
	op := operation.New("ordinary authorization compatibility", "2026-W42", time.Now())
	op.Stages = []operation.Stage{{Index: 0, Lanes: []operation.Lane{{
		ID: "s0-l1", Project: project, MissionRef: project + "@m-0000000a",
		Task: "Ordinary preparation", State: operation.LanePlanned, GateContract: contract,
	}}}}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	return op
}

func opGateCompatBytes(t *testing.T, id string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(operation.Open().Dir(), id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Registration is now an authorization prerequisite for every route. The
// owner-approved routing contract supersedes the old unbound scheduling
// exception; both missing-project cases refuse before any durable mutation.
// The bound-gate arm keeps its original refusal and byte-preservation checks.
func TestOpMissionGateUnregisteredAuthorizationRefusesBeforeDispatch(t *testing.T) {
	for _, bound := range []bool{false, true} {
		name := "ordinary_unbound"
		if bound {
			name = "frozen_gate_bound"
		}
		t.Run(name, func(t *testing.T) {
			opGateFixtureEnv(t)
			root := opGateFixtureProject(t, "gatecompat", "m-0000000a", "file-a.txt", "")
			var contract *gatecontract.GateContract
			if bound {
				frozen := opGateFixtureContract(t, root, "gatecompat", "m-0000000a", "outcome.json", "test -f file-a.txt")
				contract = &frozen
			}
			op := opGateCompatOperation(t, "gatecompat", contract)
			if _, err := registry.Remove("gatecompat"); err != nil {
				t.Fatal(err)
			}
			before := opGateCompatBytes(t, op.ID)
			fake, marker := opFakeClaudeNeverCalled(t)
			for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
				t.Setenv(key, fake)
			}
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if bound {
				if code == 0 {
					t.Errorf("missing frozen-gate project must refuse authorization: %s", out)
				}
				if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
					t.Error("refused frozen binding changed durable operation bytes")
				}
			} else {
				if code == 0 {
					t.Errorf("unregistered ordinary project must now refuse at authorization: %s", out)
				}
				if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
					t.Error("refused unbound authorization changed durable operation bytes")
				}
				loaded, err := operation.Open().Load(op.ID)
				if err != nil {
					t.Fatal(err)
				}
				if loaded.Status != operation.StatusDraft || loaded.Stages[0].Lanes[0].GateContract != nil {
					t.Errorf("unregistered ordinary refusal lost its exact unbound draft state: %+v", loaded)
				}
				// The execute form also refuses before provider or mutation; it
				// cannot regain the superseded unregistered scheduling exception.
				if code, out := execVerbStdout(t, "op", "start", op.ID, "--execute", "--yes", "--json"); code == 0 {
					t.Errorf("unregistered ordinary work was dispatched: %s", out)
				}
				if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
					t.Error("refused unbound execute changed durable operation bytes")
				}
			}
			for _, required := range []string{"gatecompat", "re-register", "replan"} {
				if !strings.Contains(strings.ToLower(out), required) {
					t.Errorf("missing-project authorization refusal omits project/action %q: %s", required, out)
				}
			}
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpMissionGateUnboundRegisteredCatalogStillGuards(t *testing.T) {
	for _, change := range []string{"added_binding", "malformed_catalog"} {
		t.Run(change, func(t *testing.T) {
			opGateFixtureEnv(t)
			root := opGateFixtureProject(t, "gatecatalog", "m-0000000a", "file-a.txt", "")
			id, _ := opGateStage(t)
			if change == "added_binding" {
				opGateFixtureContract(t, root, "gatecatalog", "m-0000000a", "outcome.json", "test -f file-a.txt")
			} else {
				gateDir := filepath.Join(root, ".commandem", "gates")
				if err := os.MkdirAll(gateDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(gateDir, "outcome.json"), []byte("{broken JSON\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				opGateGit(t, root, "add", ".commandem")
				opGateGit(t, root, "commit", "-qm", "test: corrupt current gate catalog")
			}
			before := opGateCompatBytes(t, id)
			fake, marker := opFakeClaudeNeverCalled(t)
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			if code, out := execVerb(t, "op", "start", id, "--yes", "--json"); code == 0 {
				t.Errorf("registered ordinary lane bypassed %s admission: %s", change, out)
			}
			if after := opGateCompatBytes(t, id); !bytes.Equal(before, after) {
				t.Error("refused catalog admission changed durable operation bytes")
			}
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}

func TestOpMissionGateUnregisteredDoesNotHideRegistryOrSchemaErrors(t *testing.T) {
	for _, failure := range []string{"registry_load", "future_schema"} {
		t.Run(failure, func(t *testing.T) {
			opGateFixtureEnv(t)
			op := opGateCompatOperation(t, "gateunregistered", nil)
			if failure == "future_schema" {
				opGateSetFutureSchema(t, op.ID)
			} else {
				if err := os.MkdirAll(filepath.Dir(registry.Dir()), 0o755); err != nil {
					t.Fatal(err)
				}
				// ReadDir on a regular file is a genuine load error, distinct
				// from a registry that loaded successfully without this project.
				if err := os.WriteFile(registry.Dir(), []byte("not a directory\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := opGateCompatBytes(t, op.ID)
			fake, marker := opFakeClaudeNeverCalled(t)
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code == 0 {
				t.Errorf("ordinary compatibility hid %s refusal: %s", failure, out)
			}
			if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
				t.Error("refused operation changed durable bytes")
			}
			opExperimentAssertNoDispatch(t, marker)
		})
	}
}
