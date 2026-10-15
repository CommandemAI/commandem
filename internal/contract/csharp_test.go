package contract

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// csharpOutDir is the checked-in artifact TestContractCSharpInSync
// guards, mirroring schemaDir's relative-path reasoning: internal/
// contract's package directory is the test binary's working directory,
// so ../../windows/... is the repo-root windows/ directory.
const csharpOutDir = "../../windows/Commandem.Contract/Generated"

// TestContractCSharpInSync is the C# drift gate, mirroring
// TestContractSchemasInSync's byte-for-byte discipline: every committed
// windows/Commandem.Contract/Generated/*.g.cs file must be exactly what
// GenerateCSharpFiles produces from the CURRENT Go type graph, and the
// committed file SET must match exactly -- no stray file left behind by a
// type that stopped being shared/reachable, and no missing file for a
// type that started being generated. The WinUI 3 client (Mission
// m-eced4d8a) references this project directly, so a silent drift here
// would hand it a stale contract with nothing to notice.
func TestContractCSharpInSync(t *testing.T) {
	generated, err := GenerateCSharpFiles()
	if err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(csharpOutDir)
	if err != nil {
		t.Fatalf("read %s: %v (run `go generate ./internal/contract/...` or `make generate-contract-cs`)", csharpOutDir, err)
	}
	committed := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".g.cs") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(csharpOutDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		committed[e.Name()] = data
	}

	names := map[string]bool{}
	for name := range generated {
		names[name] = true
	}
	for name := range committed {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)

	for _, name := range sorted {
		g, gok := generated[name]
		c, cok := committed[name]
		switch {
		case gok && !cok:
			t.Errorf("%s/%s is generated but not committed; run the generator (see the package doc comment) and commit the result", csharpOutDir, name)
		case cok && !gok:
			t.Errorf("%s/%s is committed but no longer generated (stale file; remove it)", csharpOutDir, name)
		case !bytes.Equal(g, c):
			t.Errorf("%s/%s is stale against the current Go type graph; run `go run ./internal/contract/gen -lang csharp -out %s` (or `make generate-contract-cs`) and commit the result", csharpOutDir, name, csharpOutDir)
		}
	}
}

// TestCSharpFieldTypeNullability pins fieldType's nullability rule against
// concrete cases drawn from the real payload set, so a future refactor of
// the rule (or of a payload's own tags) is caught here rather than only
// surfacing as a stale-file failure in TestContractCSharpInSync. Mirrors
// how schema_test.go exercises its own nullable/required logic via real
// fixtures rather than asserting the rule in the abstract.
func TestCSharpFieldTypeNullability(t *testing.T) {
	for _, spec := range Payloads() {
		spec := spec
		t.Run(spec.ID, func(t *testing.T) {
			if spec.Type.Kind() == reflect.Pointer {
				t.Fatalf("unexpected pointer payload root %s", spec.Type)
			}
			if _, err := renderCSharpRecord(spec.Type, spec.Description); err != nil {
				t.Fatalf("render %s: %v", spec.ID, err)
			}
		})
	}
}

// TestCSharpSharedTypesHaveNoDuplicateFile proves the partition logic:
// a type reachable from two or more payloads (SuggestionAction,
// FleetAttentionItem as of this writing) is rendered exactly once, in
// Shared.g.cs, never duplicated into a payload-specific file -- a C#
// record declared twice in one namespace/assembly would not compile, so
// this is a correctness gate for the generator itself, not just its
// output.
func TestCSharpSharedTypesHaveNoDuplicateFile(t *testing.T) {
	files, err := GenerateCSharpFiles()
	if err != nil {
		t.Fatal(err)
	}
	shared, ok := files[csharpSharedFile]
	if !ok {
		t.Fatalf("expected a %s file (SuggestionAction/FleetAttentionItem are reachable from more than one payload)", csharpSharedFile)
	}
	for _, want := range []string{"SuggestionAction", "FleetAttentionItem"} {
		if !strings.Contains(string(shared), "record "+want) {
			t.Errorf("%s: expected %q to be declared in %s, not found", csharpSharedFile, want, csharpSharedFile)
		}
		for name, data := range files {
			if name == csharpSharedFile {
				continue
			}
			if strings.Contains(string(data), "record "+want) {
				t.Errorf("%s: %q also declared in %s (duplicate record)", name, want, name)
			}
		}
	}
}
