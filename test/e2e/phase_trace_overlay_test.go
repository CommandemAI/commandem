package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Opt-in, build-only instrumentation. It never changes deadlines, commands,
// results, or the shipped source. Alternate CLI overlays receive it too.
func addPhaseTraceOverlay(dir string, replacements map[string]string) error {
	traceDir := os.Getenv("COMMANDEM_E2E_PHASE_TRACE_DIR")
	if traceDir == "" {
		return nil
	}
	if !filepath.IsAbs(traceDir) {
		return fmt.Errorf("phase trace directory must be absolute")
	}
	info, err := os.Stat(traceDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("phase trace destination must be a directory")
	}
	for _, path := range []string{"internal/workbench/busy.go", "internal/workbench/reserve.go", "internal/squadron/autoclose.go", "internal/squadron/gitstate.go"} {
		source, err := filepath.Abs(filepath.Join("..", "..", path))
		if err != nil {
			return err
		}
		input := source
		if existing := replacements[source]; existing != "" {
			input = existing
		}
		data, err := os.ReadFile(input)
		if err != nil {
			return err
		}
		result, err := instrumentPhaseSource(path, string(data), traceDir)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, "phase-"+filepath.Base(path))
		if err := os.WriteFile(target, []byte(result), 0o600); err != nil {
			return err
		}
		replacements[source] = target
	}
	return nil
}

func instrumentPhaseSource(path, source, traceDir string) (string, error) {
	if strings.Contains(source, "e2eFinish :=") {
		return "", fmt.Errorf("phase trace %s: already instrumented", path)
	}
	type probe struct{ line, ctx, phase string }
	var probes []probe
	switch filepath.Base(path) {
	case "busy.go":
		probes = []probe{{`out, err := exec.CommandContext(cctx, lsof, "-d", "cwd").Output()`, "cctx", `"lsof.cwd"`}}
	case "reserve.go":
		probes = []probe{
			{`out, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()`, "ctx", `"ps.start"`},
			{`out, err := exec.CommandContext(ctx, "ps", "-o", field+"=", "-p", strconv.Itoa(cur)).Output()`, "ctx", `"ps.owner."+field`},
		}
	case "autoclose.go":
		probes = []probe{{`out, err := gitro.Apply(cmd).Output()`, "p.ctx", `"git.autoclose"+e2ePhaseGitLabel(args)`}}
	case "gitstate.go":
		probes = []probe{{`out, err := cmd.Output()`, "ctx", `"git.state"+e2ePhaseGitLabel(args)`}}
	default:
		return "", fmt.Errorf("unsupported phase trace source %s", path)
	}
	name := "e2ePhase" + strings.TrimSuffix(filepath.Base(path), ".go")
	for _, p := range probes {
		if strings.Count(source, p.line) != 1 {
			return "", fmt.Errorf("phase trace %s: expected exactly one %s", path, p.phase)
		}
		source = strings.Replace(source, p.line, "e2eFinish := "+name+"("+p.ctx+", "+p.phase+")\n\t"+p.line+"\n\te2eFinish(err)", 1)
	}
	for _, imp := range []string{"fmt", "os", "time"} {
		if !strings.Contains(source, "\""+imp+"\"") {
			source = strings.Replace(source, "import (", "import (\n\""+imp+"\"", 1)
		}
	}
	// Distinguish inherited exhausted budgets from time spent in this call.
	// No argv, repository paths, process inventory, or subprocess output is logged.
	source += fmt.Sprintf(`
func %s(ctx context.Context, phase string) func(error) {
 // ObserveGit passes nil for unbounded commands. Normalize only this
 // observer's local copy; the subprocess still receives its original context.
 if ctx == nil { ctx = context.Background() }
 start := time.Now()
 deadline, bounded := ctx.Deadline()
 remaining := time.Duration(0)
 if bounded { remaining = deadline.Sub(start) }
 before := ctx.Err()
 return func(err error) {
  elapsed := time.Since(start)
  after := ctx.Err()
  file, openErr := os.OpenFile(%s+fmt.Sprintf("/phase-%%d.log", os.Getpid()), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
  if openErr != nil { fmt.Fprintln(os.Stderr, "e2e phase trace write failed:", openErr); return }
  _, writeErr := fmt.Fprintf(file, "phase=%%s elapsed_ns=%%d bounded=%%t remaining_ns=%%d context_before=%%q context_after=%%q failed=%%t\n", phase, elapsed.Nanoseconds(), bounded, remaining.Nanoseconds(), fmt.Sprint(before), fmt.Sprint(after), err != nil)
  closeErr := file.Close()
  if writeErr != nil || closeErr != nil { fmt.Fprintln(os.Stderr, "e2e phase trace write failed:", writeErr, closeErr) }
 }
}
`, name, strconv.Quote(traceDir))
	if filepath.Base(path) == "autoclose.go" {
		source += `
func e2ePhaseGitLabel(args []string) string {
 for _, arg := range args { if arg == "--git-common-dir" { return ".common-dir" } }
 return ".other"
}
`
	}
	return source, nil
}
