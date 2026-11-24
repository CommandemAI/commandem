package managedhook

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	marker = "commandem test-hook"
	script = "#!/bin/sh\n# commandem test-hook v2\nexit 0\n"
)

func TestInstallUpdateRemove(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hooks")
	if got := Inspect(dir, "pre-commit", marker, script); got != Missing {
		t.Fatalf("empty dir: %s", got)
	}
	if err := Install(dir, "pre-commit", marker, script); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(dir, "pre-commit", marker, script); got != Current {
		t.Fatalf("after install: %s", got)
	}
	p := filepath.Join(dir, "pre-commit")
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("hook must be executable: %v %v", fi, err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n# commandem test-hook v1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(dir, "pre-commit", marker, script); got != Outdated {
		t.Fatalf("stale marked copy: %s", got)
	}
	if err := Install(dir, "pre-commit", marker, script); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(p); string(data) != script {
		t.Fatal("update in place did not land the current script")
	}
	if ok, err := Remove(dir, "pre-commit", marker); !ok || err != nil {
		t.Fatalf("remove ours: %v %v", ok, err)
	}
	if ok, err := Remove(dir, "pre-commit", marker); ok || err != nil {
		t.Fatalf("remove when absent must be a quiet no-op: %v %v", ok, err)
	}
}

func TestForeignHookIsNeverTouched(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "pre-commit")
	foreign := "#!/bin/sh\necho mine\n"
	if err := os.WriteFile(p, []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(dir, "pre-commit", marker, script); got != Foreign {
		t.Fatalf("foreign: %s", got)
	}
	if err := Install(dir, "pre-commit", marker, script); !errors.Is(err, ErrForeign) {
		t.Fatalf("install over a foreign hook: %v", err)
	}
	if ok, err := Remove(dir, "pre-commit", marker); ok || !errors.Is(err, ErrForeign) {
		t.Fatalf("remove a foreign hook: %v %v", ok, err)
	}
	if data, _ := os.ReadFile(p); string(data) != foreign {
		t.Fatal("foreign hook changed")
	}
}
