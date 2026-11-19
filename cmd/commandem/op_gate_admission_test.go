package main

// Additional command-boundary controls use existing APIs and mutate only
// isolated fixture files. The original four semantic-RED tests stay unchanged.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/operation"
)

func TestOpMissionGateStartRefusesDriftBeforeProvider(t *testing.T) {
	for _, change := range []string{"authored", "deleted", "expired", "identity", "added"} {
		t.Run(change, func(t *testing.T) {
			opGateFixtureEnv(t)
			root := opGateFixtureProject(t, "gatedrift", "m-0000000a", "file-a.txt", "")
			var contract gatecontract.GateContract
			if change != "added" {
				contract = opGateFixtureContract(t, root, "gatedrift", "m-0000000a", "outcome.json", "test -f file-a.txt")
			}
			id, _ := opGateStage(t)
			path := filepath.Join(root, ".commandem", "gates", "outcome.json")
			switch change {
			case "authored":
				contract.Claims[0].Checks[0].Command += "\ntrue"
			case "deleted":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "expired":
				contract.Preflight.StartedAt = time.Now().Add(-49 * time.Hour)
				contract.Preflight.FinishedAt = time.Now().Add(-48 * time.Hour)
			case "identity":
				contract.ID = "replacement-outcome"
			case "added":
				opGateFixtureContract(t, root, "gatedrift", "m-0000000a", "outcome.json", "test -f file-a.txt")
			}
			if change != "deleted" && change != "added" {
				if err := gatecontract.Save(path, contract); err != nil {
					t.Fatal(err)
				}
			}
			// Keep the checkout clean: refusal must come from gate admission,
			// not the integrator's independent dirty-checkout protection.
			if change != "added" {
				opGateGit(t, root, "add", "-A")
				opGateGit(t, root, "commit", "-qm", "test: change current gate metadata")
			}
			fake, marker := opFakeClaudeNeverCalled(t)
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
			if code == 0 {
				t.Errorf("%s gate drift must refuse before execution: %s", change, out)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("%s drift reached provider before refusal: %v", change, err)
			}
		})
	}
}

func TestOpMissionGatePlanRefusesUnusableAttachments(t *testing.T) {
	for _, change := range []string{"ambiguous", "outside-symlink", "future-schema", "stale-revision", "needs-review", "project-mismatch", "wrong-Mission-ID"} {
		t.Run(change, func(t *testing.T) {
			opGateFixtureEnv(t)
			root := opGateFixtureProject(t, "gateinvalid", "m-0000000a", "file-a.txt", "")
			contract := opGateFixtureContract(t, root, "gateinvalid", "m-0000000a", "outcome.json", "test -f file-a.txt")
			path := filepath.Join(root, ".commandem", "gates", "outcome.json")
			switch change {
			case "ambiguous":
				if err := gatecontract.Save(filepath.Join(root, ".commandem", "gates", "second.json"), contract); err != nil {
					t.Fatal(err)
				}
			case "outside-symlink":
				outside := filepath.Join(t.TempDir(), "outside.json")
				if err := os.Rename(path, outside); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			case "future-schema":
				contract.SchemaVersion++
			case "stale-revision":
				contract.Claims[0].Checks[0].Command += "\ntrue"
			case "needs-review":
				contract.Provenance.Reviewed = false
			case "project-mismatch":
				contract.Project = "other-project"
			case "wrong-Mission-ID":
				contract.ID = "m-0000000a"
				contract.MissionRef = "gateinvalid@m-0000000b"
			}
			if change != "ambiguous" && change != "outside-symlink" {
				if err := gatecontract.Save(path, contract); err != nil {
					t.Fatal(err)
				}
			}
			fake, marker := opFakeClaudeNeverCalled(t)
			t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
			code, out := execVerb(t, "op", "plan", "--stage", "--json")
			if code == 0 {
				t.Errorf("%s attachment must not silently fall back or bind: %s", change, out)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("invalid attachment caused provider execution: %v", err)
			}
		})
	}
}

func TestOpMissionGateDefaultIsNotMissionAttachment(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "gatedefault", "m-0000000a", "file-a.txt", "")
	contract := opGateFixtureContract(t, root, "gatedefault", "m-0000000b", "default.json", "test -f file-a.txt")
	contract.ID = "default"
	contract.MissionRef = ""
	// This unscoped project gate need not be armed: it must never be selected
	// for an unrelated Mission, even when it is the only contract present.
	if err := gatecontract.Save(filepath.Join(root, ".commandem", "gates", "default.json"), contract); err != nil {
		t.Fatal(err)
	}
	_, out := opGateStage(t)
	var wire opGatePlanWire
	if err := json.Unmarshal([]byte(out), &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Plan.Operation.Stages) != 1 || len(wire.Plan.Operation.Stages[0].Lanes) != 1 {
		t.Fatalf("expected one ordinary review-only Mission: %s", out)
	}
	if wire.Plan.Operation.Stages[0].Lanes[0].GateContract != nil || !strings.Contains(out, "vacuous_gate") {
		t.Errorf("unscoped default was presented as a Mission outcome: %s", out)
	}
}

func opGateSetFutureSchema(t *testing.T, id string) {
	t.Helper()
	path := filepath.Join(operation.Open().Dir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	raw["schema_version"] = operation.CurrentSchemaVersion + 1
	data, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpMissionGateFutureSchemaRefusedBeforeProvider(t *testing.T) {
	opGateFixtureEnv(t)
	opRouteFixturePrivateClaudeCatalog(t)
	opGateFixtureProject(t, "gatefuture", "m-0000000a", "file-a.txt", "")
	id, _ := opGateStage(t)
	if code, out := execVerb(t, "op", "start", id, "--yes", "--json"); code != 0 {
		t.Fatalf("authorize: exit %d: %s", code, out)
	}
	opGateSetFutureSchema(t, id)
	fake, marker := opFakeClaudeNeverCalled(t)
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	code, out := execVerbStdout(t, "op", "start", id, "--execute", "--yes", "--json")
	if code == 0 {
		t.Errorf("future operation was executed: %s", out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("future schema reached provider before write ceiling refused: %v", err)
	}
}

func TestOpMissionGateFutureSchemaRefusedBeforeMerge(t *testing.T) {
	opGateFixtureEnv(t)
	root := opGateFixtureProject(t, "gatemerge", "m-0000000a", "file-a.txt", "")
	id, _ := opGateStage(t)
	opGateGit(t, root, "checkout", "-qb", "fixture-lane")
	if err := os.WriteFile(filepath.Join(root, "file-a.txt"), []byte("deliverable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opGateGit(t, root, "add", "file-a.txt")
	opGateGit(t, root, "commit", "-qm", "test: complete fixture lane")
	opGateGit(t, root, "checkout", "-q", "main")
	if err := operation.Open().Update(id, func(op *operation.Operation) error {
		op.Status = operation.StatusScheduled
		op.AutoIntegrate = true
		lane := &op.Stages[0].Lanes[0]
		lane.State, lane.Branch, lane.Reason = operation.LaneDispatched, "fixture-lane", "sentinel"
		lane.Verify = "test -f file-a.txt"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	opGateSetFutureSchema(t, id)
	before := opGateGit(t, root, "rev-parse", "HEAD")
	marker := filepath.Join(t.TempDir(), "merge-fired")
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "post-merge"), []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	code, out := execVerbStdout(t, "op", "integrate", id, "--execute", "--json")
	if code == 0 {
		t.Errorf("future operation integration succeeded: %s", out)
	}
	if after := opGateGit(t, root, "rev-parse", "HEAD"); after != before {
		t.Errorf("future operation merged before write ceiling refused: %s -> %s", before, after)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("future operation fired merge hook before refusal: %v", err)
	}
}
