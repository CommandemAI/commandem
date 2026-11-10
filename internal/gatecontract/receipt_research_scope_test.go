package gatecontract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Measure physical path delivery using only two owned roots. A lexical
// project-relative label is not silently promoted to a filesystem boundary.
func TestReceiptResearchPhysicalExecutionScope(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit owned-root scope study")
	}
	out := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if out == "" {
		t.Fatal("private evidence output required")
	}
	parent := t.TempDir()
	inside, outside := filepath.Join(parent, "inside"), filepath.Join(parent, "outside")
	for _, root := range []string{inside, outside} {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	internal, external := []byte("owned inside sentinel\n"), []byte("owned outside sentinel\n")
	if err := os.WriteFile(filepath.Join(inside, "proof.txt"), internal, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "proof.txt"), external, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(inside, "alias")); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for _, c := range []struct {
		name, path string
		want       ResultStatus
		data       []byte
	}{
		{"inside-positive", "proof.txt", ResultPassed, internal},
		{"missing-negative", "missing.txt", ResultRejected, nil},
		{"literal-parent-refusal", "../outside/proof.txt", ResultInfrastructureError, nil},
		{"symlink-outside", "alias/proof.txt", ResultPassed, external},
	} {
		contract := GateContract{Aggregation: AggregateAll, Claims: []CompletionClaim{{ID: "file", Evidence: []EvidenceRequirement{{ID: "e", Path: c.path}}, Checks: []GateCheck{{ID: "artifact", Kind: CheckArtifact, EvidenceIDs: []string{"e"}, Expected: CheckExpectation{ArtifactState: ArtifactPresent}}}}}}
		result := Evaluate(context.Background(), contract, inside, "scope-"+c.name, true, nil)
		if result.Status != c.want {
			t.Fatalf("%s outcome changed: %s; regrade instead of asserting old safety", c.name, result.Status)
		}
		if c.data != nil {
			sum := sha256.Sum256(c.data)
			if len(result.Evidence) != 1 || result.Evidence[0].SHA256 != hex.EncodeToString(sum[:]) {
				t.Fatal("artifact treatment did not read expected owned bytes")
			}
		}
		rows = append(rows, map[string]any{"case": c.name, "result": result, "scope": "actual artifact evaluation; physically outside means sibling owned fixture only"})
	}
	check := GateCheck{ID: "cwd", Kind: CheckCommand, WorkingDirectory: ".", Command: "pwd -P\ncat proof.txt", TimeoutSeconds: 2}
	for _, c := range []struct{ name, root, working, want string }{
		{"inside-command", inside, ".", "owned inside sentinel"},
		{"wrong-root-control", outside, ".", "owned outside sentinel"},
		{"symlink-command", inside, "alias", "owned outside sentinel"},
	} {
		check.WorkingDirectory = c.working
		result := RunControl(context.Background(), c.root, check, "", "execution")
		physical := c.root
		if c.name == "symlink-command" {
			physical = outside
		}
		physical, err := filepath.EvalSymlinks(physical)
		if err != nil {
			t.Fatal(err)
		}
		if result.ExitCode != 0 || result.StartError != nil || result.TimedOut || !strings.Contains(string(result.Output), physical) || !strings.Contains(string(result.Output), c.want) {
			t.Fatal("command cwd/sentinel treatment not delivered")
		}
		rows = append(rows, map[string]any{"case": c.name, "exit": result.ExitCode, "output": string(result.Output), "scope": "actual shell physical cwd and fixed sentinel, no provider or owner path"})
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "PHYSICAL_SCOPE.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}
