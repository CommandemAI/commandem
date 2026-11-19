package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// The original strict no-effects assertions remain unchanged after repair.
// TestMain changes HOME before m.Run. Restore only explicitly named, checked
// private fixture paths here; never change product startup or its test guard.
func TestSwarmStartupEffectsChild(t *testing.T) {
	mode := os.Getenv("CM_STARTUP_EFFECT_MODE")
	if mode == "" {
		return
	}
	if mode == "live-owner" {
		fmt.Fprintln(os.Stdout, "owned-owner-ready")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	top := os.Getenv("CM_STARTUP_EFFECT_TOP")
	home := os.Getenv("CM_STARTUP_EFFECT_HOME")
	selected := os.Getenv("CM_STARTUP_EFFECT_SUPPORT")
	witness := os.Getenv("CM_STARTUP_EFFECT_WITNESS")
	for _, path := range []string{home, witness} {
		rel, err := filepath.Rel(top, path)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || !filepath.IsAbs(path) {
			t.Fatal("invalid private helper ancestry")
		}
	}
	if selected != "" {
		rel, err := filepath.Rel(top, selected)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatal("invalid private support ancestry")
		}
	}
	if err := os.Setenv("HOME", home); err != nil {
		t.Fatal(err)
	}
	_ = os.Setenv("USERPROFILE", home)
	_ = os.Setenv("COMMANDEM_HOME", selected)
	_ = os.Setenv("POLARIS_HOME", "")
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("CM_STARTUP_EFFECT_ARGS")), &args); err != nil {
		t.Fatal(err)
	}
	entry := map[string]any{"mode": mode, "home": os.Getenv("HOME"), "support": os.Getenv("COMMANDEM_HOME"), "args": args, "pid": os.Getpid()}
	raw, _ := json.Marshal(entry)
	if err := os.WriteFile(witness, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if mode == "main" {
		os.Args = append([]string{"commandem"}, args...)
		main()
		t.Fatal("main unexpectedly returned")
	}
	if mode == "execute" {
		os.Exit(execute(args))
	}
	if mode != "handler" || len(args) < 2 || args[0] != "swarm" {
		t.Fatal("invalid helper mode or action")
	}
	// Standalone flags avoid newRootCmd/execute preference reads. The actual
	// production handler still performs all source selection and projection.
	cmd := &cobra.Command{}
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	cmd.Flags().Bool("json", true, "")
	cmd.Flags().Int("version", 0, "")
	cmd.Flags().StringArray("param", nil, "")
	cmd.Flags().Bool("execute", false, "")
	cmd.Flags().Bool("detach", false, "")
	cmd.Flags().String("from", "", "")
	if args[1] == "run" {
		os.Exit(withSwarmInspectionScope(false, func() int { return swarmTemplateRun(cmd, args[2:]) }))
	}
	if args[1] == "template" {
		os.Exit(withSwarmInspectionScope(false, func() int { return swarmTemplateAction(cmd, args[2:]) }))
	}
	t.Fatal("unsupported direct handler action")
}

type startupEffectFixture struct {
	top, measured, home, support, selected, control, marker, bin string
	extraEnv, expectedProjects                                   []string
}

func newStartupEffectFixture(t *testing.T, kind string, legacyPrefs bool) startupEffectFixture {
	t.Helper()
	top := t.TempDir()
	f := startupEffectFixture{top: top, measured: filepath.Join(top, "data"), control: filepath.Join(top, "control")}
	f.home = filepath.Join(f.measured, "home")
	f.support = filepath.Join(f.home, "support", "commandem")
	f.selected = f.support
	if kind != "explicit" {
		name := "commandem"
		if kind == "legacy" {
			name = "polaris"
		}
		f.support = filepath.Join(f.home, "Library", "Application Support", name)
		f.selected = ""
	}
	f.bin, f.marker = filepath.Join(f.control, "bin"), filepath.Join(f.control, "forbidden-process")
	for _, path := range []string{f.home, f.bin, filepath.Join(f.control, "bootstrap"), filepath.Join(f.control, "tmp"), filepath.Join(f.support, "projects"), filepath.Join(f.support, "swarm_templates", "startup-fixture"), filepath.Join(f.measured, "project")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string, mode fs.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(f.support, "projects", "fixture.toml"), fmt.Sprintf("name='StartupFixture'\nworking_dir=%q\ncheck_command=%q\n", filepath.Join(f.measured, "project"), "must-not-run"), 0600)
	write(filepath.Join(f.support, "swarm_templates", "startup-fixture", "v1.toml"), "name='startup-fixture'\n[targets]\nprojects=['StartupFixture']\n[task]\ntext='startup delivery {{project}}'\n", 0600)
	if legacyPrefs {
		write(filepath.Join(f.support, "preferences.json"), `{"default_mode":"plan","lang":"en"}`, 0600)
	} else {
		write(filepath.Join(f.support, "settings.toml"), "default_mode='plan'\nlang='en'\n", 0600)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$0\" >> '" + f.marker + "'\nexit 93\n"
	for _, name := range []string{"claude", "codex", "gemini", "gh", "git", "terminal-notifier", "osascript", "notify-send"} {
		write(filepath.Join(f.bin, name), script, 0700)
	}
	return f
}

func (f startupEffectFixture) childEnv(mode string, args []string) []string {
	raw, _ := json.Marshal(args)
	return append([]string{
		"HOME=" + filepath.Join(f.control, "bootstrap"), "USERPROFILE=" + filepath.Join(f.control, "bootstrap"),
		"TMPDIR=" + filepath.Join(f.control, "tmp"), "PATH=" + f.bin + ":/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C",
		"CM_STARTUP_EFFECT_MODE=" + mode, "CM_STARTUP_EFFECT_TOP=" + f.top, "CM_STARTUP_EFFECT_HOME=" + f.home,
		"CM_STARTUP_EFFECT_SUPPORT=" + f.selected, "CM_STARTUP_EFFECT_WITNESS=" + filepath.Join(f.control, "witness.json"),
		"CM_STARTUP_EFFECT_ARGS=" + string(raw),
	}, f.extraEnv...)
}

type startupEffectNode struct {
	Mode  fs.FileMode `json:"mode"`
	Mtime int64       `json:"mtime_unix_nano"`
	Size  int64       `json:"size"`
	Bytes string      `json:"bytes,omitempty"`
}

func startupEffectTree(t *testing.T, root string) map[string]startupEffectNode {
	t.Helper()
	nodes := map[string]startupEffectNode{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unexpected fixture symlink: %s", path)
		}
		rel, _ := filepath.Rel(root, path)
		n := startupEffectNode{Mode: info.Mode(), Mtime: info.ModTime().UnixNano(), Size: info.Size()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			n.Bytes = string(data)
		}
		nodes[rel] = n
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return nodes
}

func startupEffectDelta(before, after map[string]startupEffectNode) map[string]any {
	result := map[string]any{}
	keys := map[string]bool{}
	for path := range before {
		keys[path] = true
	}
	for path := range after {
		keys[path] = true
	}
	for path := range keys {
		a, aok := before[path]
		b, bok := after[path]
		if aok != bok || !reflect.DeepEqual(a, b) {
			result[path] = map[string]any{"before_exists": aok, "after_exists": bok, "before": a, "after": b}
		}
	}
	return result
}

func startupEffectOwnedOwner(t *testing.T, f startupEffectFixture, dead bool) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwarmStartupEffectsChild$")
	cmd.Env = f.childEnv("live-owner", nil)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready [18]byte
	if _, err := io.ReadFull(stdout, ready[:]); err != nil || string(ready[:]) != "owned-owner-ready\n" {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatal("owned owner delivery invalid")
	}
	var once sync.Once
	join := func() {
		once.Do(func() {
			_ = stdin.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("owned owner wait: %v", err)
			}
		})
	}
	t.Cleanup(join)
	if dead {
		join()
	}
	probe, findErr := os.FindProcess(cmd.Process.Pid)
	if findErr != nil {
		t.Fatal(findErr)
	}
	err = probe.Signal(syscall.Signal(0))
	_ = probe.Release()
	if dead && !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("owned dead owner not confirmed absent: %v", err)
	}
	if !dead && err != nil {
		t.Fatalf("owned live owner unavailable: %v", err)
	}
	return cmd.Process.Pid
}

func (f startupEffectFixture) run(t *testing.T, mode string, args []string, expectSuccess bool) {
	t.Helper()
	before := startupEffectTree(t, f.measured)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSwarmStartupEffectsChild$")
	cmd.Env = f.childEnv(mode, args)
	cmd.Dir = filepath.Join(f.measured, "project")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("instrument_invalid child timeout: %v", ctx.Err())
	}
	witness, witnessErr := os.ReadFile(filepath.Join(f.control, "witness.json"))
	var w struct {
		Home, Support, Mode string
		Args                []string
	}
	if witnessErr != nil || json.Unmarshal(witness, &w) != nil || w.Home != f.home || w.Support != f.selected || w.Mode != mode || !reflect.DeepEqual(w.Args, args) {
		t.Fatalf("instrument_invalid main/handler environment delivery: %v %s", witnessErr, witness)
	}
	if expectSuccess {
		if err != nil {
			t.Fatalf("instrument_invalid invocation failed: %v stdout=%s stderr=%s", err, stdout.String(), stderr.String())
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(stdout.Bytes(), &payload) != nil {
			t.Fatalf("instrument_invalid JSON: %s", stdout.String())
		}
		key := "swarm_plan"
		_, pos, _, _, _ := swarmInspectionSelection(args)
		if len(pos) > 0 && pos[0] == "template" {
			key = "templates"
			if len(pos) > 1 && pos[1] == "show" {
				key = "template"
			}
			if len(pos) > 1 && pos[1] == "history" {
				key = "template_history"
			}
		}
		if key == "swarm_plan" && f.expectedProjects != nil {
			var plan struct {
				Workers []struct {
					Project string `json:"project"`
				} `json:"workers"`
			}
			if err := json.Unmarshal(payload[key], &plan); err != nil {
				t.Fatal(err)
			}
			got := []string{}
			for _, w := range plan.Workers {
				got = append(got, w.Project)
			}
			if !reflect.DeepEqual(got, f.expectedProjects) {
				t.Fatalf("workspace delivery got %q want %q", got, f.expectedProjects)
			}
		}
		if _, ok := payload[key]; !ok {
			t.Fatalf("instrument_invalid missing delivered %s: %s", key, stdout.String())
		}
		if key == "swarm_plan" && !strings.Contains(stdout.String(), "startup delivery StartupFixture") {
			t.Fatalf("instrument_invalid task delivery: %s", stdout.String())
		}
	} else if err == nil || stdout.Len() != 0 || !strings.Contains(stderr.String(), "commandem:") {
		t.Fatalf("instrument_invalid refusal: %v stdout=%s stderr=%s", err, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(f.marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("instrument_invalid forbidden process marker")
	}
	after := startupEffectTree(t, f.measured)
	delta := startupEffectDelta(before, after)
	report := map[string]any{"instrument_validity": true, "strict_whole_process_readonly": len(delta) == 0, "mode": mode, "witness": json.RawMessage(witness), "changed_paths": delta, "stdout": stdout.String(), "stderr": stderr.String()}
	raw, _ := json.Marshal(report)
	t.Logf("STARTUP_EFFECT_REPORT %s", raw)
	if len(delta) > 0 {
		paths := make([]string, 0, len(delta))
		for path := range delta {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		// Preserve exact migrated values as a delivery witness, not just an added filename.
		if _, err := os.Stat(filepath.Join(f.support, "preferences.json")); err == nil {
			data, err := os.ReadFile(filepath.Join(f.support, "settings.toml"))
			if err == nil {
				var prefs support.Preferences
				if toml.Unmarshal(data, &prefs) != nil || prefs.DefaultMode != "plan" || prefs.Lang != "en" {
					t.Fatal("instrument_invalid migrated sentinel values")
				}
			}
		}
		t.Errorf("strict whole-process read-only NOT MET; changed synthetic paths: %s", strings.Join(paths, ", "))
	}
}

func TestSwarmStartupEffectsStrictReadOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("owned PID signal-zero witness requires Unix; no Windows runtime claim")
	}
	for _, tc := range []struct {
		name, kind, mode                string
		prefs, abandoned, live, invalid bool
	}{
		{name: "main_legacy_preferences", kind: "explicit", mode: "main", prefs: true},
		{name: "handler_legacy_preferences_opposite", kind: "explicit", mode: "handler", prefs: true},
		{name: "main_abandoned_owner", kind: "explicit", mode: "main", abandoned: true},
		{name: "main_live_owner_opposite", kind: "explicit", mode: "main", live: true},
		{name: "main_modern_default_opposite", kind: "modern", mode: "main"},
		{name: "main_explicit_root_opposite", kind: "explicit", mode: "main"},
		{name: "invalid_flag_prehandler", kind: "explicit", mode: "main", prefs: true, abandoned: true, invalid: true},
		{name: "main_legacy_directory", kind: "legacy", mode: "main"},
		{name: "handler_nested_legacy_directory", kind: "legacy", mode: "handler"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.kind != "explicit" && runtime.GOOS != "darwin" {
				t.Skip("default and legacy macOS support paths require Darwin")
			}
			f := newStartupEffectFixture(t, tc.kind, tc.prefs)
			if tc.abandoned || tc.live {
				pid := startupEffectOwnedOwner(t, f, tc.abandoned)
				path := filepath.Join(f.support, "incognito", "owned-startup-fixture")
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
				raw := fmt.Sprintf(`{"schema_version":1,"id":"owned-startup-fixture","pid":%d,"state":"active"}`, pid)
				if err := os.WriteFile(filepath.Join(path, "tombstone.json"), []byte(raw), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "sentinel"), []byte("owned synthetic incognito bytes"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "main_explicit_root_opposite" {
				path := filepath.Join(f.home, "Library", "Application Support", "polaris")
				if err := os.MkdirAll(path, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "untouched"), []byte("unused legacy sibling"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"swarm", "run", "startup-fixture", "--json"}
			if tc.mode == "handler" {
				args = []string{"swarm", "run", "startup-fixture"}
			}
			if tc.name == "handler_nested_legacy_directory" {
				args = []string{"swarm", "template", "ls"}
			}
			if tc.invalid {
				args = append(args, "--not-a-swarm-flag")
			}
			f.run(t, tc.mode, args, !tc.invalid)
		})
	}
}

// Pure typed parsing proves that a value or separator cannot select the
// inspection path or silently enable a global workspace bypass.
func TestSwarmInspectionTypedSelection(t *testing.T) {
	for _, tc := range []struct {
		name              string
		args              []string
		handled, all, bad bool
		pos               []string
	}{
		{"before", []string{"swarm", "--json", "run", "fixture"}, true, false, false, []string{"run", "fixture"}},
		{"between", []string{"swarm", "run", "--json", "fixture"}, true, false, false, []string{"run", "fixture"}},
		{"after", []string{"swarm", "run", "fixture", "--json"}, true, false, false, []string{"run", "fixture"}},
		{"version", []string{"swarm", "--version", "1", "template", "show", "fixture"}, true, false, false, []string{"template", "show", "fixture"}},
		{"short-operand", []string{"swarm", "-n", "run", "template", "ls"}, true, false, true, nil},
		{"short-attached", []string{"swarm", "-nrun", "template", "ls"}, true, false, true, nil},
		{"param-value", []string{"swarm", "--param", "run", "template", "ls"}, true, false, false, []string{"template", "ls"}},
		{"worker-value", []string{"swarm", "--worker", "run", "template", "ls"}, true, false, false, []string{"template", "ls"}},
		{"file-value", []string{"swarm", "--file", "template", "run", "fixture"}, true, false, false, []string{"run", "fixture"}},
		{"global-param-value", []string{"swarm", "--param", "--all-workspaces", "run", "fixture"}, true, false, false, []string{"run", "fixture"}},
		{"global-param-equals", []string{"swarm", "--param=x=--all-workspaces", "run", "fixture"}, true, false, false, []string{"run", "fixture"}},
		{"param-equals", []string{"swarm", "run", "fixture", "--param", "x=later=equals"}, true, false, false, []string{"run", "fixture"}},
		{"param-newline", []string{"swarm", "run", "fixture", "--param", "x=run\ntemplate save"}, true, false, false, []string{"run", "fixture"}},
		{"unknown-before", []string{"swarm", "--unknown", "run", "fixture"}, true, false, true, nil},
		{"unknown-after", []string{"swarm", "run", "fixture", "--unknown"}, true, false, true, nil},
		{"version-missing", []string{"swarm", "template", "show", "fixture", "--version"}, true, false, true, nil},
		{"param-missing", []string{"swarm", "run", "fixture", "--param"}, true, false, true, nil},
		{"save-file-value", []string{"swarm", "--file", "run", "template", "save", "dest"}, false, false, false, nil},
		{"save-from-value", []string{"swarm", "--from", "template", "template", "save", "dest"}, false, false, false, nil},
		{"save-file", []string{"swarm", "template", "save", "dest", "--file", "fixture.toml"}, false, false, false, nil},
		{"save-from", []string{"swarm", "template", "save", "dest", "--from", "sw-1234567890-abcdef012345"}, false, false, false, nil},
		{"rm", []string{"swarm", "template", "rm", "dest", "--yes"}, false, false, false, nil},
		{"stop", []string{"swarm", "stop", "fixture"}, false, false, false, nil},
		{"steer", []string{"swarm", "steer", "fixture", "run", "--yes"}, false, false, false, nil},
		{"unknown-action", []string{"swarm", "future", "run"}, false, false, false, nil},
		{"other-verb", []string{"tell", "run", "swarm template"}, false, false, false, nil},
		{"other-global", []string{"--all-workspaces", "tell", "run", "swarm template"}, false, false, false, nil},
		{"separator-name", []string{"swarm", "template", "show", "--", "--json"}, true, false, false, []string{"template", "show", "--json"}},
		{"separator-global", []string{"swarm", "run", "fixture", "--", "--all-workspaces"}, true, false, false, []string{"run", "fixture", "--all-workspaces"}},
		{"separator-mutation", []string{"swarm", "--", "template", "save", "dest", "--file", "fixture.toml"}, false, false, false, nil},
		{"separator-read", []string{"swarm", "--", "template", "ls"}, true, false, false, []string{"template", "ls"}},
		{"global-before", []string{"--all-workspaces", "swarm", "run", "fixture"}, true, true, false, []string{"run", "fixture"}},
		{"global-between", []string{"swarm", "--all-workspaces", "run", "fixture"}, true, true, false, []string{"run", "fixture"}},
		{"global-after", []string{"swarm", "run", "fixture", "--all-workspaces"}, true, true, false, []string{"run", "fixture"}},
		{"global-repeated", []string{"--all-workspaces", "swarm", "run", "fixture", "--all-workspaces"}, true, true, false, []string{"run", "fixture"}},
		{"global-false", []string{"swarm", "run", "fixture", "--all-workspaces=false"}, true, false, true, nil},
		{"global-file-value", []string{"swarm", "--file", "--all-workspaces", "template", "save", "dest"}, false, false, false, nil},
		{"true-execute", []string{"swarm", "run", "fixture", "--execute", "--yes"}, false, false, false, nil},
		{"explicit-true-execute", []string{"swarm", "run", "fixture", "--execute=true"}, false, false, false, nil},
		{"false-execute", []string{"swarm", "run", "fixture", "--execute=false"}, true, false, false, []string{"run", "fixture"}},
		{"invalid-execute", []string{"swarm", "run", "fixture", "--execute=nope"}, true, false, true, nil},
		{"detach", []string{"swarm", "run", "fixture", "--detach"}, true, false, false, []string{"run", "fixture"}},
		{"false-detach", []string{"swarm", "run", "fixture", "--detach=false"}, true, false, false, []string{"run", "fixture"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := os.Environ()
			_, pos, all, handled, err := swarmInspectionSelection(tc.args)
			if handled != tc.handled || all != tc.all || (err != nil) != tc.bad || !reflect.DeepEqual(pos, tc.pos) {
				t.Fatalf("handled=%t all=%t error=%v pos=%q", handled, all, err, pos)
			}
			if !reflect.DeepEqual(before, os.Environ()) {
				t.Fatal("pure classifier changed environment")
			}
		})
	}
}

func TestSwarmInspectionScopeRestoresEnvironment(t *testing.T) {
	for _, name := range []string{"canonical-workspace", "legacy-workspace", "empty-workspace", "canonical-home", "legacy-home", "all-set", "all-absent-flag", "all-empty-legacy", "error-restoration"} {
		t.Run(name, func(t *testing.T) {
			for _, key := range []string{"COMMANDEM_HOME", "POLARIS_HOME", "COMMANDEM_WORKSPACE", "POLARIS_WORKSPACE", "COMMANDEM_ALL_WORKSPACES", "POLARIS_ALL_WORKSPACES"} {
				t.Setenv(key, "")
				_ = os.Unsetenv(key)
			}
			base := filepath.Join(t.TempDir(), "commandem")
			t.Setenv("COMMANDEM_HOME", base)
			wantWorkspace, all := "", false
			switch name {
			case "canonical-workspace":
				t.Setenv("COMMANDEM_WORKSPACE", "canonical")
				t.Setenv("POLARIS_WORKSPACE", "legacy")
				wantWorkspace = "canonical"
			case "legacy-workspace":
				t.Setenv("POLARIS_WORKSPACE", "legacy")
				wantWorkspace = "legacy"
			case "empty-workspace":
				t.Setenv("COMMANDEM_WORKSPACE", "")
				t.Setenv("POLARIS_WORKSPACE", "legacy")
			case "canonical-home":
				t.Setenv("POLARIS_HOME", filepath.Join(t.TempDir(), "commandem"))
			case "legacy-home":
				_ = os.Unsetenv("COMMANDEM_HOME")
				t.Setenv("POLARIS_HOME", base)
			case "all-set":
				t.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
				all = true
			case "all-absent-flag":
				all = true
			case "all-empty-legacy":
				t.Setenv("COMMANDEM_ALL_WORKSPACES", "")
				t.Setenv("POLARIS_ALL_WORKSPACES", "1")
			}
			before := os.Environ()
			code := withSwarmInspectionScope(all, func() int {
				if support.Path() != base || os.Getenv("COMMANDEM_WORKSPACE") != wantWorkspace {
					t.Fatal("inspection root/alias precedence changed")
				}
				if all && os.Getenv("COMMANDEM_ALL_WORKSPACES") != "1" {
					t.Fatal("missing temporary all-workspaces")
				}
				if !all && name == "all-empty-legacy" && os.Getenv("COMMANDEM_ALL_WORKSPACES") != "" {
					t.Fatal("empty canonical lost")
				}
				if name == "error-restoration" {
					cmd := newSwarmCobra()
					cmd.SetOut(io.Discard)
					cmd.SetErr(io.Discard)
					if err := cmd.ParseFlags([]string{"run", "absent-template", "--json"}); err != nil {
						t.Fatal(err)
					}
					if err := cmd.RunE(cmd, cmd.Flags().Args()); err == nil {
						t.Fatal("missing source unexpectedly succeeded")
					}
				}
				return 37
			})
			if code != 37 {
				t.Fatal("callback status changed")
			}
			after := os.Environ()
			sort.Strings(before)
			sort.Strings(after)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("set/unset environment was not restored")
			}
		})
	}
}

func TestSwarmInspectionNestedMainAndExecute(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support-directory contrast requires Darwin")
	}
	for _, name := range []string{"list", "show", "history", "recipe", "malformed-recipe-permissive", "missing-recipe", "raw-git-recipe", "static-group", "persisted-workspace", "canonical-workspace", "legacy-workspace", "global-workspace", "corrupt-workspace", "null-workspace", "missing-workspace", "bad-group", "smart-group", "corrupt-template", "future-template", "missing-root", "execute-entry", "leading-global", "dotenv-not-loaded", "false-execute", "false-detach"} {
		t.Run(name, func(t *testing.T) {
			f := newStartupEffectFixture(t, "legacy", true)
			write := func(path, data string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			raw := "name='startup-fixture'\n[targets]\nprojects=['StartupFixture']\n[task]\ntext='startup delivery {{project}}'\n"
			templatePath := filepath.Join(f.support, "swarm_templates", "startup-fixture", "v1.toml")
			args, success, mode := []string{"swarm", "run", "startup-fixture", "--json"}, true, "main"
			switch name {
			case "list":
				args = []string{"swarm", "template", "ls", "--json"}
			case "show":
				args = []string{"swarm", "--version", "1", "template", "show", "startup-fixture", "--json"}
			case "history":
				args = []string{"swarm", "template", "history", "startup-fixture", "--json"}
			case "recipe", "malformed-recipe-permissive", "missing-recipe", "raw-git-recipe":
				raw = "name='startup-fixture'\n[targets]\nprojects=['StartupFixture']\n[task]\nrecipe='startup-raw'\n"
				recipe := "startup delivery {{project}}\n"
				if name == "malformed-recipe-permissive" {
					recipe = "---\n: [broken\n---\nstartup delivery {{project}}\n"
				}
				if name == "raw-git-recipe" {
					recipe = "{{status}} startup delivery {{project}}\n"
					success = false
				}
				if name == "missing-recipe" {
					success = false
				} else {
					write(filepath.Join(f.support, "recipes", "startup-raw.md"), recipe)
				}
			case "static-group", "persisted-workspace", "canonical-workspace", "legacy-workspace", "global-workspace", "corrupt-workspace", "null-workspace", "missing-workspace", "bad-group", "smart-group":
				write(filepath.Join(f.support, "projects", "other.toml"), fmt.Sprintf("name='OtherFixture'\nworking_dir=%q\ntags=['review']\n", filepath.Join(f.measured, "other")))
				write(filepath.Join(f.support, "projects", "fixture.toml"), fmt.Sprintf("name='StartupFixture'\nworking_dir=%q\ntags=['review']\n", filepath.Join(f.measured, "project")))
				raw = "name='startup-fixture'\n[targets]\ntag='review'\n[task]\ntext='startup delivery {{project}}'\n"
				write(filepath.Join(f.support, "workspaces.json"), `{"schema_version":1,"active":"narrow","workspaces":[{"name":"narrow","projects":["StartupFixture"]},{"name":"other","projects":["OtherFixture"]}]}`)
				f.expectedProjects = []string{"StartupFixture"}
				if name == "static-group" || name == "bad-group" || name == "smart-group" {
					raw = strings.Replace(raw, "tag='review'", "group='chosen'", 1)
					group := "name='chosen'\nmembers=['StartupFixture','OtherFixture']\n"
					if name == "bad-group" {
						group = "name=["
						success = false
					}
					if name == "smart-group" {
						group += "filter='dirty'\n"
						success = false
					}
					write(filepath.Join(f.support, "groups", "chosen.toml"), group)
				}
				if name == "canonical-workspace" {
					f.extraEnv = []string{"COMMANDEM_WORKSPACE=narrow", "POLARIS_WORKSPACE=other"}
				}
				if name == "legacy-workspace" {
					f.extraEnv = []string{"POLARIS_WORKSPACE=narrow"}
				}
				if name == "global-workspace" {
					args = append(args, "--all-workspaces")
					f.expectedProjects = []string{"OtherFixture", "StartupFixture"}
				}
				if name == "corrupt-workspace" {
					write(filepath.Join(f.support, "workspaces.json"), `{"schema_version":`)
					success = false
				}
				if name == "null-workspace" {
					write(filepath.Join(f.support, "workspaces.json"), `null`)
					success = false
				}
				if name == "missing-workspace" {
					write(filepath.Join(f.support, "workspaces.json"), `{"schema_version":1,"active":"missing","workspaces":[]}`)
					success = false
				}
			case "corrupt-template":
				raw = "name=["
				success = false
			case "future-template":
				raw += "[future_v9]\nunknown=true\n"
				success = false
			case "execute-entry":
				mode = "execute"
			case "leading-global":
				args = append([]string{"--all-workspaces"}, args...)
			case "dotenv-not-loaded":
				write(filepath.Join(f.support, ".env"), "COMMANDEM_WORKSPACE=missing-dotenv-only\n")
			case "false-execute":
				args = append(args, "--execute=false")
				success = false
			case "false-detach":
				args = append(args, "--detach=false")
				success = false
			}
			write(templatePath, raw)
			if name == "missing-root" {
				if err := os.RemoveAll(f.support); err != nil {
					t.Fatal(err)
				}
				success = false
			}
			f.run(t, mode, args, success)
		})
	}
}

func TestSwarmInspectionTrueExecuteRetainsNormalStartup(t *testing.T) {
	// Foreground execution exists, but Loadout execution remains unsupported.
	// This TRUE request must retain normal preferences startup before refusal.
	for _, mode := range []string{"main", "execute"} {
		t.Run(mode, func(t *testing.T) {
			f := newStartupEffectFixture(t, "explicit", true)
			path := filepath.Join(f.support, "swarm_templates", "startup-fixture", "v1.toml")
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if err := os.WriteFile(path, append(raw, []byte("[routing]\nloadout=\"unsupported-startup-opposite\"\n")...), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSwarmStartupEffectsChild$")
			cmd.Env, cmd.Dir = f.childEnv(mode, []string{"swarm", "run", "startup-fixture", "--execute", "--yes", "--json"}), filepath.Join(f.measured, "project")
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil || err == nil || !strings.Contains(string(out), "template Loadout execution is unsupported") {
				t.Fatalf("normal Loadout refusal delivery invalid: %v %s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(f.support, "settings.toml"))
			if err != nil {
				t.Fatalf("normal startup not delivered: %v", err)
			}
			var prefs support.Preferences
			if toml.Unmarshal(data, &prefs) != nil || prefs.DefaultMode != "plan" || prefs.Lang != "en" {
				t.Fatal("normal preferences migration sentinel lost")
			}
			if _, err := os.Stat(f.marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("forbidden helper ran")
			}
		})
	}
}

func TestSwarmInspectionParseAndFallthroughLeaveEnvironment(t *testing.T) {
	for _, args := range [][]string{{"swarm", "run", "fixture", "--unknown"}, {"swarm", "template", "save", "dest", "--file", "run"}, {"swarm", "run", "fixture", "--execute=true"}, {"--all-workspaces", "other", "run"}} {
		before := os.Environ()
		_, _ = trySwarmInspection(args)
		after := os.Environ()
		sort.Strings(before)
		sort.Strings(after)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("parse/refusal/fallthrough changed environment")
		}
	}
}
