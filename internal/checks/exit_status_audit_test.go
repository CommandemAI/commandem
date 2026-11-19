package checks

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/registry"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditNonzeroCheckCannotPassWithAllOKJSON(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "fixture", WorkingDir: t.TempDir(), CheckCommand: `printf '[{"name":"claimed-pass","ok":true}]'; exit 7`}
	report, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if report.ExitCode != 7 || len(report.Results) != 1 || !report.Results[0].OK {
		t.Fatal("actual nonzero/JSON fixture not delivered")
	}
	if report.AllOK() {
		t.Error("nonzero check is reported as passing")
	}
}

func TestAuditSchedulerPersistsAndReportsNonzeroJSONFailure(t *testing.T) {
	cfg := registry.ProjectConfig{Name: "fixture", WorkingDir: t.TempDir(), CheckCommand: `printf '[{"name":"claimed-pass","ok":true}]'; exit 7`}
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "checks.json"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	scheduler := Scheduler{Store: store, LogFn: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }}
	scheduler.runOne(context.Background(), cfg)
	report := store.Get("fixture")
	if report == nil || report.ExitCode != 7 || report.AllOK() {
		t.Error("scheduler stored a passing verdict for nonzero exit")
	}
	if !strings.Contains(strings.Join(lines, "\n"), "fixture: FAIL") {
		t.Error("scheduler did not report the failure")
	}
}
