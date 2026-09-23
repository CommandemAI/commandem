package experiment

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListIncludesPendingExternalAndReplayCells(t *testing.T) {
	root := t.TempDir()
	results := filepath.Join(root, "results.jsonl")
	if err := os.WriteFile(results, []byte(
		"{\"run_id\":\"known\",\"unit\":\"u1\",\"arm\":\"a\",\"model\":\"m\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n"+
			"{\"run_id\":\"archived\",\"unit\":\"u2\",\"arm\":\"b\",\"model\":\"m\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte(
		"[[experiment]]\nname='paired'\nmetric='pass'\narms=['a','b']\nresults=['results.jsonl']\npaired=true\ndecision='adopt'\nprotocol_hash='wrong'\n"+
			"[[experiment]]\nname='people'\nmetric='comprehension'\narms=['control','receipt']\nresults=[]\nunit_kind='human'\ndecision='pending'\nexternal=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List(manifest, map[string]bool{"known": true})
	if err != nil {
		t.Fatal(err)
	}
	if got.SchemaVersion != 1 || len(got.Suites) != 2 {
		t.Fatalf("index = %+v", got)
	}
	paired := got.Suites[0]
	if paired.Name != "paired" || !paired.Drift || paired.Claim != "descriptive" || len(paired.Cells) != 2 {
		t.Fatalf("paired suite = %+v", paired)
	}
	if paired.Cells[0].OpenReplay != "commandem://replay/known" || paired.Cells[0].Archived != "" {
		t.Fatalf("known cell = %+v", paired.Cells[0])
	}
	if paired.Cells[1].OpenReplay != "" || paired.Cells[1].Archived != "results.jsonl#L2" {
		t.Fatalf("archived cell = %+v", paired.Cells[1])
	}
	pending := got.Suites[1]
	if pending.Name != "people" || pending.UnitKind != "human" || len(pending.Cells) != 0 || pending.Decision != "pending" {
		t.Fatalf("pending suite = %+v", pending)
	}
}

func TestProtocolHashDetectsSourceEdit(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "study.py")
	if err := os.WriteFile(script, []byte("print('frozen')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	declaration := Declaration{Name: "study", Scripts: []string{"study.py"}}
	first, err := ComputeProtocolHash(root, declaration)
	if err != nil || first == "" {
		t.Fatalf("first hash = %q, %v", first, err)
	}
	if err := os.WriteFile(script, []byte("print('changed')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := ComputeProtocolHash(root, declaration)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("editing a protocol source did not change its revision")
	}
}

func TestListLinksResolvablePairsToStructuralReplayComparison(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "results.jsonl"), []byte(
		"{\"run_id\":\"left\",\"unit\":\"u1\",\"pair_id\":\"p1\",\"arm\":\"a\",\"model\":\"m\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n"+
			"{\"run_id\":\"right\",\"unit\":\"u1\",\"pair_id\":\"p1\",\"arm\":\"b\",\"model\":\"m\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte(
		"[[experiment]]\nname='paired'\nmetric='pass'\narms=['a','b']\nresults=['results.jsonl']\npaired=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List(manifest, map[string]bool{"left": true, "right": true})
	if err != nil {
		t.Fatal(err)
	}
	cells := got.Suites[0].Cells
	if len(cells) != 2 || cells[0].PairID != "p1" || cells[0].CompareReplay != "commandem://replay/left?compare=right" {
		t.Fatalf("paired cells = %+v", cells)
	}
	if cells[1].CompareReplay != "" {
		t.Fatalf("comparison link should be emitted once per pair: %+v", cells)
	}
}
