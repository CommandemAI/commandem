package registry

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectConfigModes(t *testing.T) {
	periodic := ProjectConfig{CheckCommand: "make check"}
	if !periodic.IsPeriodic() || periodic.IsLongRunning() {
		t.Error("check_command should be periodic, not long-running")
	}
	longrun := ProjectConfig{ProcessPattern: "train.py"}
	if longrun.IsPeriodic() || !longrun.IsLongRunning() {
		t.Error("process_pattern should be long-running, not periodic")
	}
	empty := ProjectConfig{}
	if empty.IsPeriodic() || empty.IsLongRunning() {
		t.Error("empty config is neither mode")
	}
}

func TestLoadFrom(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("zeta.toml", `name = "Zeta"
working_dir = "/tmp/zeta"
check_command = "make test"
check_interval_minutes = 30
`)
	write("alpha.toml", `name = "Alpha"
working_dir = "/tmp/alpha"
process_pattern = "trainer.py"
log_glob = "logs/*.log"
completion_marker = "DONE"
`)
	// Non-toml + a dir should be ignored.
	write("notes.txt", "ignore me")
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	configs, err := LoadFrom(dir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(configs) != 2 {
		t.Fatalf("expected 2 configs, got %d", len(configs))
	}
	// Sorted by Name: Alpha before Zeta.
	if configs[0].Name != "Alpha" || configs[1].Name != "Zeta" {
		t.Errorf("not sorted by name: %v", []string{configs[0].Name, configs[1].Name})
	}
	if !configs[0].IsLongRunning() {
		t.Error("Alpha should be long-running")
	}
	if !configs[1].IsPeriodic() || configs[1].CheckIntervalMinutes != 30 {
		t.Errorf("Zeta periodic/interval wrong: %+v", configs[1])
	}
	if configs[0].ConfigPath == "" {
		t.Error("ConfigPath should be populated")
	}
}

func TestLoadFrom_MissingDir(t *testing.T) {
	// A missing registry dir is "no projects yet", not an error
	// (caller falls back to beacon).
	configs, err := LoadFrom(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Errorf("missing dir should not error, got %v", err)
	}
	if configs != nil {
		t.Errorf("expected nil configs, got %v", configs)
	}
}

func TestLoadFrom_RequiredFields(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.toml"),
		[]byte(`name = "NoWorkingDir"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFrom(dir); err == nil {
		t.Error("expected error when working_dir is missing")
	}
}

func TestToProjects(t *testing.T) {
	configs := []ProjectConfig{
		{Name: "A", WorkingDir: "/a", CheckCommand: "x"},
		{Name: "B", WorkingDir: "/b", ProcessPattern: "p"},
	}
	ps := ToProjects(configs)
	if len(ps) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(ps))
	}
	if ps[0].Name != "A" || ps[0].WorkingDir != "/a" || !ps[0].IsPeriodic {
		t.Errorf("A mapped wrong: %+v", ps[0])
	}
	if ps[1].IsPeriodic {
		t.Error("B (process_pattern) should not be IsPeriodic")
	}
}
