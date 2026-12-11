//go:build darwin

package landing

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

func TestLandingGateConfinesCandidateAndPreservesArgv(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if !sandbox.Available() {
		t.Skip("macOS Seatbelt is unavailable")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"workspace", "primary", "support", "cache", "modules"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	workspace := filepath.Join(root, "workspace")
	fake := filepath.Join(root, "fixture-go")
	script := `#!/bin/sh
set -eu
test "$HOME" != '` + root + `'
test "$TMPDIR" != '` + root + `'
touch "$HOME/fixture-home" "$TMPDIR/fixture-tmp" "$GOCACHE/fixture-cache" "$GOMODCACHE/fixture-module"
if (touch '` + filepath.Join(root, "primary", "probe") + `') 2>/dev/null; then exit 91; fi
if (touch '` + filepath.Join(root, "support", "probe") + `') 2>/dev/null; then exit 92; fi
printf '[%s]\n' "$@"
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	const filter = `^TestFixture/(a|b)$`
	err = RunGate(t.Context(), GateOptions{
		Workspace: workspace, Go: fake, Cache: filepath.Join(root, "cache"),
		ModuleCache: filepath.Join(root, "modules"), Packages: []string{"./internal/rules"},
		Filter: filter,
	}, &log)
	if err != nil {
		t.Fatalf("gate: %v\n%s", err, &log)
	}
	for _, want := range []string{"[build]\n[./...]", "[test]", "[-run]\n[" + filter + "]", "[./internal/rules]"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("missing fixed argument sequence %q in %s", want, &log)
		}
	}
	for _, path := range []string{"primary/probe", "support/probe"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Errorf("gate wrote outside its grants: %s: %v", path, err)
		}
	}
}
