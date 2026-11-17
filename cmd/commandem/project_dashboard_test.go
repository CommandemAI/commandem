package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProjectsDashboardCommandRegistered(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"projects", "dashboard"})
	if err != nil || cmd == nil || cmd.Name() != "dashboard" {
		t.Fatalf("missing additive read-only projects dashboard command: cmd=%v err=%v", cmd, err)
	}
}

func TestProjectsDashboardEarlyMalformedAndHelp(t *testing.T) {
	for _, args := range [][]string{{"projects", "dashboard"}, {"projects", "dashboard", "target", "--bad"}, {"--bad", "projects", "dashboard"}, {"projects", "--bad", "dashboard"}, {"projects", "dashboard", "--help"}, {"help", "projects", "dashboard"}, {"ls", "dashboard", "--help"}} {
		var out, err bytes.Buffer
		handled, code := projectsDashboardEarly(args, &out, &err)
		if !handled {
			t.Fatalf("route escaped read-only early dispatch: %q", args)
		}
		if code != 0 && code != 2 {
			t.Fatalf("unexpected code %d", code)
		}
	}
	var out, err bytes.Buffer
	if handled, _ := projectsDashboardEarly([]string{"projects", "--json"}, &out, &err); handled {
		t.Fatal("legacy projects command intercepted")
	}
}
func TestProjectsDashboardRealBinaryPreservesAbandonedAndLegacyState(t *testing.T) {
	binary := os.Getenv("COMMANDEM_DASHBOARD_TEST_BINARY")
	if binary == "" {
		binary = activityNewsRealBinary(t)
	}
	home := t.TempDir()
	supportRoot := filepath.Join(home, "Library", "Application Support", "polaris")
	dead := filepath.Join(supportRoot, "incognito", "dead-fixture")
	if err := os.MkdirAll(dead, 0700); err != nil {
		t.Fatal(err)
	}
	tombstone := filepath.Join(dead, "tombstone.json")
	payload := []byte(`{"schema_version":1,"id":"dead-fixture","provider":"claude","pid":1073741824,"state":"active"}`)
	if err := os.WriteFile(tombstone, payload, 0600); err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(supportRoot, "projects")
	os.MkdirAll(registry, 0700)
	repo := t.TempDir()
	os.WriteFile(filepath.Join(registry, "fixture.toml"), []byte("name='fixture'\nworking_dir="+strconv.Quote(repo)+"\n"), 0600)

	snapshot := func() map[string]string {
		t.Helper()
		facts := map[string]string{}
		err := filepath.WalkDir(home, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(home, p)
			if d.IsDir() {
				facts[rel] = fmt.Sprintf("dir:%o", info.Mode().Perm())
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			facts[rel] = fmt.Sprintf("%o:%x", info.Mode().Perm(), sha256.Sum256(b))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return facts
	}
	before := snapshot()
	// Both explicit override (abandoned cleanup) and legacy HOME-only resolution
	// are exercised by the actual entry point. No provider or app is launched.
	for _, override := range []bool{true, false} {
		if !override && runtime.GOOS != "darwin" {
			// The HOME-only leg resolves the legacy macOS support dir
			// (~/Library/Application Support/polaris); internal/support only
			// consults it on darwin, so elsewhere there is no registry to find.
			t.Log("legacy HOME-only resolution is macOS-only; override leg still verified")
			continue
		}
		for _, args := range [][]string{{"projects", "dashboard", "fixture", "--json"}, {"projects", "dashboard", "--help"}, {"help", "projects", "dashboard"}, {"projects", "dashboard", "fixture", "--invalid"}, {"projects", "--json", "dashboard", "fixture"}, {"--all-workspaces", "projects", "dashboard", "fixture", "--json"}} {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			cmd := exec.CommandContext(ctx, binary, args...)
			env := []string{}
			for _, v := range os.Environ() {
				key := strings.SplitN(v, "=", 2)[0]
				if key != "HOME" && key != "COMMANDEM_HOME" && key != "POLARIS_HOME" && key != "XDG_DATA_HOME" && key != "COMMANDEM_SUPPORT_DIR" && key != "POLARIS_SUPPORT_DIR" {
					env = append(env, v)
				}
			}
			env = append(env, "HOME="+home, "COMMANDEM_NO_DOTENV=1")
			if override {
				env = append(env, "COMMANDEM_HOME="+supportRoot)
			}
			cmd.Env = env
			output, runErr := cmd.CombinedOutput()
			cancel()
			if ctx.Err() != nil && ctx.Err() != context.Canceled {
				t.Fatalf("INVALID bounded child: %v", ctx.Err())
			}
			after, err := os.ReadFile(tombstone)
			if err != nil || !bytes.Equal(after, payload) {
				t.Fatalf("dashboard startup changed abandoned evidence (override=%v argv=%q): %v", override, args, err)
			}
			if _, err := os.Stat(filepath.Join(home, "Library", "Application Support", "commandem")); !os.IsNotExist(err) {
				t.Fatalf("dashboard migrated legacy state: %v", err)
			}

			if !reflect.DeepEqual(before, snapshot()) {
				t.Fatalf("dashboard changed fixture paths/bytes/modes (override=%v argv=%q)", override, args)
			}
			t.Logf("read-only boundary observed: override=%v argv=%q", override, args)
			expected := 0
			if args[len(args)-1] == "--invalid" || (args[0] != "help" && (args[0] != "projects" || args[1] != "dashboard")) {
				expected = 2
			}
			actual := 0
			if runErr != nil {
				var exitErr *exec.ExitError
				if errors.As(runErr, &exitErr) {
					actual = exitErr.ExitCode()
				} else {
					t.Fatalf("INVALID child launch: %v", runErr)
				}
			}
			if actual != expected {
				t.Fatalf("actual CLI exit %d, want %d: %s", actual, expected, output)
			}
			if expected == 0 && args[len(args)-1] == "--json" {
				var wire struct {
					SchemaVersion int `json:"schema_version"`
					Project       struct {
						Name string `json:"name"`
					} `json:"project"`
				}
				if json.Unmarshal(output, &wire) != nil || wire.SchemaVersion != 1 || wire.Project.Name != "fixture" {
					t.Fatalf("actual dashboard transport missing: %s", output)
				}
			}
		}
	}
}

func TestProjectsDashboardEarlyDoesNotMatchOtherCommandFlagValues(t *testing.T) {
	for _, args := range [][]string{{"status", "--tag", "projects", "--group", "dashboard", "--json"}, {"status", "--group", "projects", "--tag", "dashboard"}, {"activity", "--kind", "projects", "--significance", "dashboard"}, {"projects", "--json"}, {"status", "projects", "dashboard"}} {
		var out, err bytes.Buffer
		if handled, _ := projectsDashboardEarly(args, &out, &err); handled {
			t.Fatalf("unrelated command or its data hijacked: %q", args)
		}
	}
}
