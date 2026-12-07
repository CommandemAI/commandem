package e2e

import (
	"context"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPhaseTraceOverlayPreservesCommands(t *testing.T) {
	for _, path := range []string{"internal/workbench/busy.go", "internal/workbench/reserve.go", "internal/squadron/autoclose.go", "internal/squadron/gitstate.go"} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", path))
			if err != nil {
				t.Fatal(err)
			}
			source := string(data)
			transformed, err := instrumentPhaseSource(path, source, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := parser.ParseFile(token.NewFileSet(), path, transformed, parser.AllErrors); err != nil {
				t.Fatal(err)
			}
			calls := strings.Count(source, ".Output()")
			if strings.Count(transformed, ".Output()") != calls {
				t.Fatal("instrument changed subprocess calls")
			}
			want := 1
			if strings.HasSuffix(path, "reserve.go") {
				want = 2
			}
			if strings.Count(transformed, "e2eFinish(err)") != want {
				t.Fatal("missing completion observation")
			}
			// Every existing statement stays in order, including deadlines, safety
			// checks and return values. Only imports, probes and helpers are added.
			rest := transformed
			for _, line := range strings.Split(source, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				i := strings.Index(rest, line)
				if i < 0 {
					t.Fatalf("original statement lost: %s", line)
				}
				rest = rest[i+len(line):]
			}
			if _, err := instrumentPhaseSource(path, transformed, t.TempDir()); err == nil {
				t.Fatal("duplicate instrumentation accepted")
			}
			drifted := strings.ReplaceAll(source, ".Output()", ".CombinedOutput()")
			if _, err := instrumentPhaseSource(path, drifted, t.TempDir()); err == nil {
				t.Fatal("source drift accepted")
			}
		})
	}
}

func TestPhaseTraceOverlayOptInAndComposition(t *testing.T) {
	t.Setenv("COMMANDEM_E2E_PHASE_TRACE_DIR", "")
	replacements := map[string]string{"unrelated": "preserved"}
	if err := addPhaseTraceOverlay(t.TempDir(), replacements); err != nil || len(replacements) != 1 {
		t.Fatalf("disabled instrument changed overlay: %v", err)
	}
	t.Setenv("COMMANDEM_E2E_PHASE_TRACE_DIR", "relative")
	if err := addPhaseTraceOverlay(t.TempDir(), replacements); err == nil {
		t.Fatal("relative output directory accepted")
	}
	t.Setenv("COMMANDEM_E2E_PHASE_TRACE_DIR", t.TempDir())
	if err := addPhaseTraceOverlay(t.TempDir(), replacements); err != nil {
		t.Fatal(err)
	}
	if len(replacements) != 5 || replacements["unrelated"] != "preserved" {
		t.Fatal("lost existing overlay or phase source")
	}
}

// Compile only the emitted observer, never the CLI or a production package.
// These controls distinguish a pre-exhausted shared budget from a deadline
// reached during a call and from an ordinary error with a live context.
func TestPhaseTraceRuntimeControls(t *testing.T) {
	// Exercise the helper that panicked in ObserveGit's nil-context path.
	data, err := os.ReadFile("../../internal/squadron/gitstate.go")
	if err != nil {
		t.Fatal(err)
	}
	traceDir := t.TempDir()
	source, err := instrumentPhaseSource("gitstate.go", string(data), traceDir)
	if err != nil {
		t.Fatal(err)
	}
	helper := source[strings.Index(source, "func e2ePhasegitstate"):]
	dir := t.TempDir()
	program := `package trace
import ("context"; "fmt"; "os"; "time")
` + helper
	controls := `package trace
import ("context"; "errors"; "testing"; "time")
type controlledContext struct { context.Context; expired bool }
func (c *controlledContext) Err() error { if c.expired { return context.DeadlineExceeded }; return nil }
func TestControls(t *testing.T) {
 e2ePhasegitstate(context.Background(), "success")(nil)
 e2ePhasegitstate(context.Background(), "ordinary-error")(errors.New("fixture"))
 expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
 defer cancel()
 e2ePhasegitstate(expired, "already-expired")(expired.Err())
 during := &controlledContext{Context: context.Background()}
 finish := e2ePhasegitstate(during, "expired-during")
 during.expired = true
 finish(during.Err())
 e2ePhasegitstate(nil, "nil-success")(nil)
 e2ePhasegitstate(nil, "nil-error")(errors.New("fixture"))
}
`
	for name, body := range map[string]string{"trace.go": program, "trace_test.go": controls} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-p", "2", "-count=1", "trace.go", "trace_test.go")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("observer controls: %v\n%s", err, out)
	}
	files, err := filepath.Glob(filepath.Join(traceDir, "phase-*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("trace files: %v %v", files, err)
	}
	log, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected six observations: %s", log)
	}
	for i, want := range []string{
		`context_before="<nil>" context_after="<nil>" failed=false`,
		`context_before="<nil>" context_after="<nil>" failed=true`,
		`context_before="context deadline exceeded" context_after="context deadline exceeded" failed=true`,
		`context_before="<nil>" context_after="context deadline exceeded" failed=true`,
		`bounded=false remaining_ns=0 context_before="<nil>" context_after="<nil>" failed=false`,
		`bounded=false remaining_ns=0 context_before="<nil>" context_after="<nil>" failed=true`,
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("control %d: %s", i, lines[i])
		}
	}
	if !strings.Contains(lines[2], "remaining_ns=-") {
		t.Error("pre-exhausted budget not recorded")
	}
}
