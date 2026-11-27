package contract

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeNpx stands in for npx: it writes a stub to the -o path, and fails for
// the schema named in FAKE_NPX_FAIL. It lets the generator recipe be tested
// without a network or Node.
const fakeNpx = `#!/bin/sh
src=""; out=""
while [ $# -gt 0 ]; do
	case "$1" in
	-o) out="$2"; shift ;;
	*.v1.json) src="$1" ;;
	esac
	shift
done
case "$src" in
*"/$FAKE_NPX_FAIL.v1.json") echo "Error: s.codePointAt is not a function." >&2; exit 1 ;;
esac
echo "// generated from $src" > "$out"
`

func runKotlinGenerate(t *testing.T, failSchema string) (outDir, output string, err error) {
	t.Helper()
	if _, lookErr := exec.LookPath("make"); lookErr != nil {
		t.Skip("make not available")
	}
	root, wdErr := filepath.Abs("../..")
	if wdErr != nil {
		t.Fatal(wdErr)
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bin")
	if mkErr := os.MkdirAll(bin, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wErr := os.WriteFile(filepath.Join(bin, "npx"), []byte(fakeNpx), 0o755); wErr != nil {
		t.Fatal(wErr)
	}
	gen := filepath.Join(tmp, "gen")
	outDir = filepath.Join(gen, "kotlin")
	if mkErr := os.MkdirAll(outDir, 0o755); mkErr != nil {
		t.Fatal(mkErr)
	}
	// Stand-ins for existing generated files, tracked or gitignored alike (a
	// failed run must delete neither kind): one for a schema that exists,
	// one for a schema that no longer does.
	for name, body := range map[string]string{"health.kt": "OLD health\n", "gone_schema.kt": "OLD gone\n"} {
		if wErr := os.WriteFile(filepath.Join(outDir, name), []byte(body), 0o644); wErr != nil {
			t.Fatal(wErr)
		}
	}
	cmd := exec.Command("make", "--no-print-directory", "generate-contract-kotlin",
		"CONTRACT_GEN_DIR="+gen, "GOBINDIR="+filepath.Join(tmp, "unused-bin"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE_NPX_FAIL="+failSchema)
	out, runErr := cmd.CombinedOutput()
	return outDir, string(out), runErr
}

// A quicktype failure on one schema must leave every existing generated file
// untouched and name the failing schema. Trigger: 2026-11-27, org_board_view
// failed and the old recipe had already deleted the tracked *.kt files.
func TestGenerateContractKotlinFailureLeavesFilesIntact(t *testing.T) {
	outDir, output, err := runKotlinGenerate(t, "org_board_view")
	if err == nil {
		t.Fatalf("expected non-zero exit when quicktype fails; output:\n%s", output)
	}
	if !strings.Contains(output, "quicktype failed for org_board_view") {
		t.Errorf("error does not name the failing schema:\n%s", output)
	}
	for name, want := range map[string]string{"health.kt": "OLD health\n", "gone_schema.kt": "OLD gone\n"} {
		got, readErr := os.ReadFile(filepath.Join(outDir, name))
		if readErr != nil {
			t.Errorf("%s was deleted by a failed run: %v", name, readErr)
			continue
		}
		if string(got) != want {
			t.Errorf("%s changed by a failed run: %q", name, got)
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(outDir, ".stage*")); len(matches) > 0 {
		t.Errorf("staging directory left behind: %v", matches)
	}
}

// With no failure every schema is generated, old files are replaced, and
// files for schemas that no longer exist are dropped.
func TestGenerateContractKotlinSuccessReplacesFiles(t *testing.T) {
	outDir, output, err := runKotlinGenerate(t, "")
	if err != nil {
		t.Fatalf("generate failed: %v\n%s", err, output)
	}
	got, readErr := os.ReadFile(filepath.Join(outDir, "health.kt"))
	if readErr != nil || !strings.HasPrefix(string(got), "// generated from") {
		t.Errorf("health.kt not regenerated: %q %v", got, readErr)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "org_board_view.kt")); statErr != nil {
		t.Errorf("org_board_view.kt missing: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "gone_schema.kt")); statErr == nil {
		t.Error("stale gone_schema.kt was not removed")
	}
	if matches, _ := filepath.Glob(filepath.Join(outDir, ".stage*")); len(matches) > 0 {
		t.Errorf("staging directory left behind: %v", matches)
	}
}
