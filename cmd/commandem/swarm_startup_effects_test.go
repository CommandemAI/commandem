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

// This is the strict intended-negative instrument, not a startup repair.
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
		os.Exit(swarmTemplateRun(cmd, args[2:]))
	}
	if args[1] == "template" {
		os.Exit(swarmTemplateAction(cmd, args[2:]))
	}
	t.Fatal("unsupported direct handler action")
}

type startupEffectFixture struct {
	top, measured, home, support, selected, control, marker, bin string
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
	return []string{
		"HOME=" + filepath.Join(f.control, "bootstrap"), "USERPROFILE=" + filepath.Join(f.control, "bootstrap"),
		"TMPDIR=" + filepath.Join(f.control, "tmp"), "PATH=" + f.bin + ":/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C", "LC_ALL=C",
		"CM_STARTUP_EFFECT_MODE=" + mode, "CM_STARTUP_EFFECT_TOP=" + f.top, "CM_STARTUP_EFFECT_HOME=" + f.home,
		"CM_STARTUP_EFFECT_SUPPORT=" + f.selected, "CM_STARTUP_EFFECT_WITNESS=" + filepath.Join(f.control, "witness.json"),
		"CM_STARTUP_EFFECT_ARGS=" + string(raw),
	}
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
		if len(args) > 2 && args[1] == "template" {
			key = "templates"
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
