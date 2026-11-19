package templates

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func deepResearcherRuntime(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX descriptor-relative checker; no Windows runtime claim")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python3 unavailable: semantic checker controls unqualified")
	}
}

func deepResearcherWrite(t *testing.T, root, path string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0600); err != nil {
		t.Fatal(err)
	}
}

const deepResearcherTestCallSeconds = 10

func deepResearcherRun(t *testing.T, root, report, fixture, mode string) gatecontract.CommandExecution {
	t.Helper()
	command, err := DeepResearcherGateScript(report)
	if err != nil {
		t.Fatal(err)
	}
	return gatecontract.RunControl(context.Background(), root,
		gatecontract.GateCheck{ID: "private-check", Command: command, WorkingDirectory: ".", TimeoutSeconds: deepResearcherTestCallSeconds}, fixture, mode)
}

func deepResearcherExpect(t *testing.T, run gatecontract.CommandExecution, success bool, category string) {
	t.Helper()
	if run.StartError != nil || run.TimedOut || (run.ExitCode == 0) != success || !strings.Contains(string(run.Output), category) {
		t.Fatalf("checker result exit=%d timedout=%t start_error=%v output=%q", run.ExitCode, run.TimedOut, run.StartError, run.Output)
	}
}

func TestDeepResearcherBundleIdentityAndContract(t *testing.T) {
	b, err := RenderDeepResearcherGateBundle("fixture-project", "research/exact-report.md")
	if err != nil {
		t.Fatal(err)
	}
	if b.SchemaVersion != 1 || b.Template != "deep-researcher" || b.TemplateVersion != 1 || b.Project != "fixture-project" || b.EvidencePath != "research/exact-report.md" || b.Status != "authored_unreviewed_not_written" {
		t.Fatal("wrong bundle identity or disclosure")
	}
	if b.TemplateSHA256 != "f3fb62f6fc3da787016f61e748365715b3df5e36a0e4965c40bcdd2b99eba820" || b.CheckerSHA256 != "e369684c6b3ea06dcd0f10d670372d3ccaf9e24b4979d5240310b59f790999e2" || b.CheckerSHA256 != deepResearcherSHA(deepResearcherGateSource) {
		t.Fatal("builtin/checker source identity drift")
	}
	if len(b.Files) != 2 || b.Files[0].Path != deepResearcherFixtureDir+"red.md" || b.Files[1].Path != deepResearcherFixtureDir+"green.md" ||
		b.Files[0].SHA256 != "626fc162c6b6cc2215f425ed98a17fb57f5b7e17426e19342ceb7b0710cc7820" || b.Files[1].SHA256 != "ab787040b450a027763cb39256799e0fd3efbd4396c21b9054beddaeacc5ba48" {
		t.Fatal("fixture order or exact bytes drift")
	}
	for _, f := range b.Files {
		if f.SHA256 != deepResearcherSHA(f.Content) {
			t.Fatal("fixture hash does not cover exported content")
		}
	}
	c := b.Contract
	if len(gatecontract.ValidateContract(c)) != 0 || c.Preflight != nil || c.Provenance.Reviewed || c.Provenance.ReviewedAt != nil || c.Provenance.Source != gatecontract.ProvenanceProjectDefault || c.BaseRevision != "" || c.MissionRef != "" || c.FailurePolicy != gatecontract.FailureRequirePerson {
		t.Fatal("unsafe or invalid gate contract")
	}
	want := gatecontract.MutationPolicy{Add: []string{b.EvidencePath}, Change: []string{b.EvidencePath}}
	if !reflect.DeepEqual(c.MutationPolicy, want) || c.Claims[0].Evidence[0].Path != b.EvidencePath || c.Claims[0].Checks[0].Kind != gatecontract.CheckCommand {
		t.Fatal("report-only binding/mutation policy drift")
	}
	check := c.Claims[0].Checks[0]
	if check.NegativeControl.Fixture != b.Files[0].Path || check.NegativeControl.FixtureSHA256 != b.Files[0].SHA256 || check.PositiveControl.Fixture != b.Files[1].Path || check.PositiveControl.FixtureSHA256 != b.Files[1].SHA256 {
		t.Fatal("contract controls do not bind exported fixtures")
	}
	other, err := RenderDeepResearcherGateBundle("fixture-project", "research/different.md")
	if err != nil {
		t.Fatal(err)
	}
	if other.CheckerSHA256 != b.CheckerSHA256 || other.Contract.Revision == c.Revision || other.Contract.Claims[0].Checks[0].Command == check.Command {
		t.Fatal("fixed source identity confused with exact path-bound revision")
	}
	raw, err := json.Marshal(b)
	if err != nil || !strings.Contains(string(raw), `"contract":`) || !strings.Contains(string(raw), `"files":`) || len(b.Limits) == 0 || b.NextStep == "" {
		t.Fatal("bundle serialization or limits missing", err)
	}
}

func TestDeepResearcherBundleEvidencePathAdmission(t *testing.T) {
	bad := []string{"", " ", "report.md ", "/tmp/report.md", `C:\report.md`, `a\b.md`, "a:b.md", "./report.md", "a/../report.md", "a//b.md", "a/", ".commandem/report.md", "a/.COMMANDem/report.md", "a/{{date}}.md", "a/{{slug}}.md", "a/}}.md", "a/*.md", "a/?.md", "a/[x].md", "a/\x00.md", "a/\n.md", "a/\x7f.md", string([]byte{0xff}), strings.Repeat("x", 1025)}
	for _, path := range bad {
		if err := ValidateDeepResearcherEvidencePath(path); err == nil {
			t.Fatalf("unsafe path admitted: %q", path)
		} else if strings.Contains(err.Error(), path) && path != "" && len(path) > 10 {
			t.Fatal("path validation echoed submitted bytes")
		}
	}
	for _, path := range []string{"research/report.md", "report \"quoted\";$(touch marker)-π.md", "reports/line\u2028name.md", strings.Repeat("x", 1024)} {
		if err := ValidateDeepResearcherEvidencePath(path); err != nil {
			t.Fatal("literal safe path refused", err)
		}
	}
}

func TestDeepResearcherBundleUnreviewedDoesNotExecute(t *testing.T) {
	b, err := RenderDeepResearcherGateBundle("fixture-project", "report.md")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	result := gatecontract.Preflight(context.Background(), b.Contract, t.TempDir(), time.Now(), func(context.Context, string, gatecontract.GateCheck, string, string) gatecontract.CommandExecution {
		calls++
		return gatecontract.CommandExecution{}
	})
	if calls != 0 || result.Status != gatecontract.PreflightFailed || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != "needs_review" {
		t.Fatal("unreviewed export executed or gained trust")
	}
}

func TestDeepResearcherBundleRealFrozenControls(t *testing.T) {
	deepResearcherRuntime(t)
	b, err := RenderDeepResearcherGateBundle("fixture-project", "report.md")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, f := range b.Files {
		deepResearcherWrite(t, root, f.Path, []byte(f.Content))
	}
	// TEST-ONLY explicit review; the exported value itself stays unreviewed.
	c := b.Contract
	c.Provenance.Reviewed = true
	c, err = c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	result := gatecontract.Preflight(context.Background(), c, root, time.Now(), nil)
	if result.Status != gatecontract.PreflightPassed || len(result.Checks) != 1 || result.Checks[0].Negative == nil || result.Checks[0].Positive == nil || result.Checks[0].Negative.Observed != gatecontract.ControlRed || result.Checks[0].Positive.Observed != gatecontract.ControlGreen {
		t.Fatalf("actual exported controls did not discriminate: %+v", result)
	}
	if b.Contract.Provenance.Reviewed || b.Contract.Preflight != nil {
		t.Fatal("test-only copy changed exported trust")
	}
}

func TestDeepResearcherBundleExecutionReadsConcretePath(t *testing.T) {
	deepResearcherRuntime(t)
	for _, path := range []string{"explicit/report.md", "report \"quoted\";$(touch marker)-π.md", "line\u2028name.md"} {
		root := t.TempDir()
		deepResearcherWrite(t, root, path, []byte(deepResearcherGreen))
		deepResearcherWrite(t, root, "research/report.md", []byte(deepResearcherRed))
		deepResearcherExpect(t, deepResearcherRun(t, root, path, "", "execution"), true, "structure matched")
		deepResearcherExpect(t, deepResearcherRun(t, root, path, "missing-ignored-fixture.md", "execution"), true, "structure matched")
		if _, err := os.Stat(filepath.Join(root, "marker")); !os.IsNotExist(err) {
			t.Fatal("shell-looking path caused an action", err)
		}
		deepResearcherWrite(t, root, path, []byte(deepResearcherRed))
		deepResearcherExpect(t, deepResearcherRun(t, root, path, "", "execution"), false, "missing Confidence & gaps")
	}
	root := t.TempDir()
	deepResearcherWrite(t, root, "research/report.md", []byte(deepResearcherGreen))
	deepResearcherExpect(t, deepResearcherRun(t, root, "explicit/missing.md", "", "execution"), false, "report unavailable")
}

// deepResearcherFIFORelease is a test-only cleanup guard on the owned FIFO.
// The platform helper uses explicit NONBLOCK/no-follow open and a tiny raw
// nonblocking write. Keep its reader+writer fd through call completion, or a
// cleanup bound longer than the configured call budget, so a delayed buggy
// reader can still open and eventually receive EOF. No latency is asserted.
func deepResearcherFIFORelease(t *testing.T, path string) func() {
	t.Helper()
	original, err := os.Lstat(path)
	if err != nil || original.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("invalid owned FIFO release fixture", err)
	}
	f := deepResearcherOpenOwnedFIFO(t, path, original)
	cancel := make(chan struct{})
	done := make(chan struct{})
	var closeErr error
	go func() {
		defer close(done)
		timer := time.NewTimer(time.Duration(deepResearcherTestCallSeconds+5) * time.Second)
		defer timer.Stop()
		select {
		case <-cancel:
		case <-timer.C:
		}
		closeErr = f.Close()
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			close(cancel)
			<-done
			if closeErr != nil {
				t.Error("owned FIFO release close failed; cleanup criterion unqualified")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func TestDeepResearcherBundleDirectReaderRefusesUnsafeInputs(t *testing.T) {
	deepResearcherRuntime(t)
	root := t.TempDir()
	outside := t.TempDir()
	deepResearcherWrite(t, outside, "outside.md", []byte(deepResearcherGreen+"\nOUTSIDE_CANARY"))
	if err := os.Symlink(filepath.Join(outside, "outside.md"), filepath.Join(root, "leaf.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "ancestor")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "directory.md"), 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{"leaf.md", "ancestor/outside.md", "directory.md"}
	if _, err := exec.LookPath("mkfifo"); err != nil {
		t.Fatal("POSIX FIFO discriminator unavailable; unsafe-reader criterion unqualified")
	}
	if out, err := exec.Command("mkfifo", filepath.Join(root, "fifo.md")).CombinedOutput(); err != nil {
		t.Fatal("invalid owned FIFO instrument", err, string(out))
	}
	paths = append(paths, "fifo.md", "fifo.md/child.md")
	for _, path := range paths {
		release := func() {}
		if strings.HasPrefix(path, "fifo.md") {
			release = deepResearcherFIFORelease(t, filepath.Join(root, "fifo.md"))
		}
		result := deepResearcherRun(t, root, path, "", "execution")
		release() // Join before any semantic assertion can abort the test.
		deepResearcherExpect(t, result, false, "report unavailable")
		if strings.Contains(string(result.Output), "OUTSIDE_CANARY") {
			t.Fatal("unsafe input contents echoed")
		}
	}
}

func TestDeepResearcherBundleReaderByteAndUTF8Bounds(t *testing.T) {
	deepResearcherRuntime(t)
	root := t.TempDir()
	const limit = 1024 * 1024
	data := []byte(deepResearcherGreen + strings.Repeat(" ", limit-len(deepResearcherGreen)))
	deepResearcherWrite(t, root, "report.md", data)
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "execution"), true, "structure matched")
	deepResearcherWrite(t, root, "report.md", append(data, 'x'))
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "execution"), false, "report unavailable")
	deepResearcherWrite(t, root, "report.md", append([]byte(deepResearcherGreen), 0xff))
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "execution"), false, "report unavailable")
}

func TestDeepResearcherBundleControlOperandAndMissingPython(t *testing.T) {
	deepResearcherRuntime(t)
	root := t.TempDir()
	deepResearcherWrite(t, root, "report.md", []byte(deepResearcherGreen))
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "negative"), false, "control fixture required")
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "unsupported"), false, "invalid control mode")
	outside := t.TempDir()
	deepResearcherWrite(t, outside, "outside.md", []byte(deepResearcherGreen))
	deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", filepath.Join(outside, "outside.md"), "positive"), false, "report unavailable")
	// A private PATH without Python makes the shell return127. This is an
	// existing ControlRed classification, NOT typed infrastructure evidence.
	t.Setenv("PATH", t.TempDir())
	b, err := RenderDeepResearcherGateBundle("fixture-project", "report.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Files {
		deepResearcherWrite(t, root, f.Path, []byte(f.Content))
	}
	c := b.Contract
	c.Provenance.Reviewed = true
	c, err = c.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	result := gatecontract.Preflight(context.Background(), c, root, time.Now(), nil)
	if result.Status != gatecontract.PreflightFailed || len(result.Checks) != 1 || result.Checks[0].Negative == nil || result.Checks[0].Positive == nil || result.Checks[0].Negative.Observed != gatecontract.ControlRed || result.Checks[0].Positive.Observed != gatecontract.ControlRed || *result.Checks[0].Positive.ExitCode != 127 {
		t.Fatal("missing Python was misclassified or allowed a passing pair", result)
	}
}

func TestDeepResearcherBundleReturnedOwnership(t *testing.T) {
	first, err := RenderDeepResearcherGateBundle("fixture-project", "report.md")
	if err != nil {
		t.Fatal(err)
	}
	first.Files[0].Content = "changed"
	first.Limits[0] = "changed"
	first.Contract.Limitations[0] = "changed"
	first.Contract.MutationPolicy.Add[0] = "changed"
	*first.Contract.Claims[0].Checks[0].Expected.ExitCode = 99
	second, err := RenderDeepResearcherGateBundle("fixture-project", "report.md")
	if err != nil || second.Files[0].Content != deepResearcherRed || second.Limits[0] == "changed" || second.Contract.Limitations[0] == "changed" || second.Contract.MutationPolicy.Add[0] != "report.md" || *second.Contract.Claims[0].Checks[0].Expected.ExitCode != 0 {
		t.Fatal("mutable result aliases shipped or future bundle state", err)
	}
}

// This pre-treatment discriminator targets the ACTUAL exported command. It
// writes only an owned marker if Python imports project code before our reader.
// Invocation isolation is a hypothesis until the first runtime result.
func TestDeepResearcherBundleProjectModuleShadowing(t *testing.T) {
	deepResearcherRuntime(t)
	t.Run("healthy-no-project-module", func(t *testing.T) {
		root := t.TempDir()
		deepResearcherWrite(t, root, "report.md", []byte(deepResearcherGreen))
		deepResearcherExpect(t, deepResearcherRun(t, root, "report.md", "", "execution"), true, "structure matched")
	})
	t.Run("project-unicodedata-must-not-execute", func(t *testing.T) {
		root := t.TempDir()
		deepResearcherWrite(t, root, "report.md", []byte(deepResearcherRed))
		deepResearcherWrite(t, root, "unicodedata.py", []byte("with open('module-shadow-marker', 'w') as f:\n    f.write('owned synthetic module canary')\nraise RuntimeError('owned synthetic module shadow executed')\n"))
		run := deepResearcherRun(t, root, "report.md", "", "execution")
		if _, err := os.Stat(filepath.Join(root, "module-shadow-marker")); !os.IsNotExist(err) {
			t.Fatal("PROJECT_MODULE_EXECUTED_BEFORE_CONFINED_READER", err)
		}
		deepResearcherExpect(t, run, false, "missing Confidence & gaps")
	})
}
