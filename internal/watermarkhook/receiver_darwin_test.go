//go:build darwin

package watermarkhook

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func activeFixture(t *testing.T, program, mode string) (ownedFixture, string, string) {
	t.Helper()
	f := fixture(t)
	program = "#!/bin/sh\n: > " + shellQuote(f.marker) + "\n" + strings.TrimPrefix(program, "#!/bin/sh\n")
	if err := os.WriteFile(f.python, []byte(program), 0700); err != nil {
		t.Fatal("INSTRUMENT_INVALID: fake interpreter source unavailable")
	}
	if _, err := Bind(f.root, f.bundle, f.python); err != nil {
		t.Fatal("INSTRUMENT_INVALID: owned synthetic binding not admitted")
	}
	if _, err := SetMode(f.root, mode); err != nil {
		t.Fatal("INSTRUMENT_INVALID: explicit synthetic mode not admitted")
	}
	_, raw, path, err := readConfig(f.root)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: fixture generation unavailable")
	}
	return f, path, digest(raw)
}
func payloadFor(path string) string {
	raw, _ := json.Marshal(map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Write", "tool_input": map[string]string{"file_path": path, "content": "OWNER_CONTENT_MUST_NOT_REACH_HOOK"}, "tool_response": map[string]bool{"success": true}})
	return string(raw)
}
func target(t *testing.T, f ownedFixture) string {
	t.Helper()
	path := filepath.Join(f.root, "owned-file.txt")
	if os.WriteFile(path, []byte("owned inert target\n"), 0600) != nil {
		t.Fatal("INSTRUMENT_INVALID: target unavailable")
	}
	return path
}
func tripwireProgram() string { return "#!/bin/sh\nexit 93\n" }
func refuse(t *testing.T, result Result) {
	t.Helper()
	if result.ExitCode == 0 || result.Stdout != "" || result.Stderr == "" {
		t.Fatal("WATERMARK_REFUSAL_FALSE_SUCCESS")
	}
}

func TestBoundPinMutationDisarmsReceiver(t *testing.T) {
	for _, kind := range []string{"source", "interpreter", "added_dependency"} {
		t.Run(kind, func(t *testing.T) {
			f, path, generation := activeFixture(t, tripwireProgram(), "check")
			file := target(t, f)
			var changed string
			switch kind {
			case "source":
				changed = filepath.Join(f.bundle, "service", "scripts", "audit_lib.py")
			case "interpreter":
				changed = f.python
			default:
				changed = filepath.Join(f.bundle, "service", "scripts", "new_dependency.py")
			}
			if os.WriteFile(changed, []byte("# changed pin\n"), 0700) != nil {
				t.Fatal("INSTRUMENT_INVALID: mutation not delivered")
			}
			s := Inspect(f.root)
			if s.State != "unavailable" || s.Mode != "check" {
				t.Fatal("WATERMARK_MUTATED_PIN_REMAINED_READY")
			}
			if command, err := Spawn(f.root, "/owned/commandem"); err == nil || command != "" {
				t.Fatal("WATERMARK_MUTATED_PIN_SPAWNED")
			}
			refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(file))))
			if _, err := SetMode(f.root, "clean"); err == nil {
				t.Fatal("WATERMARK_MUTATED_PIN_REARMED")
			}
			if _, err := SetMode(f.root, "off"); err != nil || Inspect(f.root).Mode != "off" {
				t.Fatal("WATERMARK_MUTATED_PIN_COULD_NOT_DISARM")
			}
			noExecution(t, f)
		})
	}
}

func TestScopedTargetRefusalsNeverExecute(t *testing.T) {
	for _, kind := range []string{"outside", "dotdot", "symlink", "directory", "noncanonical"} {
		t.Run(kind, func(t *testing.T) {
			f, path, generation := activeFixture(t, tripwireProgram(), "check")
			file := target(t, f)
			bad := file
			switch kind {
			case "outside":
				bad = filepath.Join(filepath.Dir(f.root), "outside.txt")
				if os.WriteFile(bad, []byte("owned outside control"), 0600) != nil {
					t.Fatal("INSTRUMENT_INVALID: outside fixture unavailable")
				}
			case "dotdot":
				bad = f.root + "/../" + filepath.Base(f.root) + "/" + filepath.Base(file)
			case "symlink":
				bad = filepath.Join(f.root, "target-link")
				if os.Symlink(file, bad) != nil {
					t.Fatal("INSTRUMENT_INVALID: link not delivered")
				}
			case "directory":
				bad = f.root
			case "noncanonical":
				bad = f.root + "/./" + filepath.Base(file)
			}
			refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(bad))))
			noExecution(t, f)
		})
	}
}

func TestPayloadRefusalsNeverExecute(t *testing.T) {
	for _, kind := range []string{"malformed", "oversize", "wrong_event", "wrong_tool", "tool_error", "missing_response", "trailing"} {
		t.Run(kind, func(t *testing.T) {
			f, path, generation := activeFixture(t, tripwireProgram(), "check")
			file := target(t, f)
			raw := payloadFor(file)
			switch kind {
			case "malformed":
				raw = "{"
			case "oversize":
				raw = strings.Repeat("x", maxPayload+1)
			case "wrong_event":
				raw = strings.Replace(raw, "PostToolUse", "PreToolUse", 1)
			case "wrong_tool":
				raw = strings.Replace(raw, "Write", "Bash", 1)
			case "tool_error":
				refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(strings.Replace(raw, `"success":true`, `"success":false`, 1))))
				raw = strings.Replace(raw, `"success":true`, `"is_error":true`, 1)
			case "missing_response":
				var p map[string]any
				_ = json.Unmarshal([]byte(raw), &p)
				delete(p, "tool_response")
				b, _ := json.Marshal(p)
				raw = string(b)
			case "trailing":
				raw += " {}"
			}
			refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(raw)))
			noExecution(t, f)
		})
	}
}

func TestReceiverRequiresCurrentGenerationAndMode(t *testing.T) {
	for _, kind := range []string{"stale_generation", "off", "wrong_config"} {
		t.Run(kind, func(t *testing.T) {
			f, path, generation := activeFixture(t, tripwireProgram(), "check")
			file := target(t, f)
			switch kind {
			case "stale_generation":
				generation = strings.Repeat("0", 64)
			case "off":
				if _, err := SetMode(f.root, "off"); err != nil {
					t.Fatal("INSTRUMENT_INVALID: Off not delivered")
				}
				_, raw, _, err := readConfig(f.root)
				if err != nil {
					t.Fatal("INSTRUMENT_INVALID: Off generation unavailable")
				}
				generation = digest(raw)
			default:
				path = filepath.Join(f.state, "foreign.json")
			}
			refuse(t, Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(file))))
			noExecution(t, f)
		})
	}
}

// The fake interpreter is a shell program that receives, records and verifies
// argv/stdin. It deliberately does not interpret -I/-B/-S or run Python code.
// This proves Go adapter delivery/admission, not Python isolation/imports or
// upstream detector correctness. No upstream source is used in these tests.
func fakeProgram(f ownedFixture, body string) string {
	return "#!/bin/sh\nset -eu\n" +
		"printf '%s\\000' \"$@\" > " + shellQuote(f.marker+".argv") + "\n" +
		"printf '%s\\n' \"$$\" > " + shellQuote(f.marker+".pid") + "\n" +
		"/bin/cat > " + shellQuote(f.marker+".stdin") + "\n" +
		"printf '%s\\n' \"$PATH\" \"$HOME\" \"$TMPDIR\" \"${WATERMARKS_HOOK_MODE-unset}\" \"${CLAUDE_PLUGIN_OPTION_HOOK_MODE-unset}\" > " + shellQuote(f.marker+".env") + "\n" +
		": > " + shellQuote(f.marker) + "\n" + body + "\n"
}
func witnessedFixture(t *testing.T, body, mode string) (ownedFixture, string, string, string) {
	t.Helper()
	f := fixture(t)
	program := fakeProgram(f, body)
	if os.WriteFile(f.python, []byte(program), 0700) != nil {
		t.Fatal("INSTRUMENT_INVALID: fake source unavailable")
	}
	if _, err := Bind(f.root, f.bundle, f.python); err != nil {
		t.Fatal("INSTRUMENT_INVALID: fake binding unavailable")
	}
	if _, err := SetMode(f.root, mode); err != nil {
		t.Fatal("INSTRUMENT_INVALID: fake mode unavailable")
	}
	_, raw, path, err := readConfig(f.root)
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: fake config unavailable")
	}
	return f, path, digest(raw), target(t, f)
}
func delivered(t *testing.T, f ownedFixture, file, mode string) {
	t.Helper()
	deliveredInputs(t, f, file, mode)
	closedFake(t, f)
}
func deliveredInputs(t *testing.T, f ownedFixture, file, mode string) {
	t.Helper()
	if _, err := os.Lstat(f.marker); err != nil {
		t.Fatal("INSTRUMENT_INVALID: fake runtime was not delivered; sandbox/platform may be unavailable")
	}
	raw, err := os.ReadFile(f.marker + ".argv")
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: argv witness missing")
	}
	parts := bytes.Split(raw, []byte{0})
	var args []string
	for _, p := range parts[:len(parts)-1] {
		args = append(args, string(p))
	}
	expected := []string{"-I", "-B", "-S", "-c", driverSource, filepath.Join(f.bundle, "service", "scripts"), mode, f.root, file}
	if !reflect.DeepEqual(args, expected) {
		t.Fatal("INSTRUMENT_INVALID: pinned runtime argv differs")
	}
	raw, err = os.ReadFile(f.marker + ".stdin")
	if err != nil || strings.Contains(string(raw), "OWNER_CONTENT_MUST_NOT_REACH_HOOK") || strings.Contains(string(raw), "tool_response") {
		t.Fatal("WATERMARK_PAYLOAD_CONTENT_LEAK")
	}
	var p map[string]any
	if json.Unmarshal(raw, &p) != nil || p["hook_event_name"] != "PostToolUse" || p["tool_name"] != "Write" || p["cwd"] != f.root {
		t.Fatal("INSTRUMENT_INVALID: exact fake payload not delivered")
	}
	input, ok := p["tool_input"].(map[string]any)
	if !ok || input["file_path"] != file || input["notebook_path"] != file || len(input) != 2 || len(p) != 4 {
		t.Fatal("INSTRUMENT_INVALID: sanitized target delivery differs")
	}
	raw, err = os.ReadFile(f.marker + ".env")
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if err != nil || len(lines) != 5 || lines[0] != "/nonexistent" || lines[1] == "" || lines[1] != lines[2] || lines[1] == os.Getenv("HOME") || lines[3] != "unset" || lines[4] != "unset" {
		t.Fatal("WATERMARK_AMBIENT_RUNTIME_ENV_RETAINED")
	}
}
func closedFake(t *testing.T, f ownedFixture) {
	t.Helper()
	raw, err := os.ReadFile(f.marker + ".pid")
	pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || parseErr != nil || pid <= 1 {
		t.Fatal("INSTRUMENT_INVALID: fake PID witness missing")
	}
	if syscall.Kill(pid, 0) != syscall.ESRCH || syscall.Kill(-pid, 0) != syscall.ESRCH {
		t.Fatal("WATERMARK_FAKE_RUNTIME_NOT_CLOSED: observed fake PID/group remain or identity is unknown")
	}
}

func TestSyntheticRunnerWitnessesFixedOutcomes(t *testing.T) {
	for _, kind := range []string{"unsupported", "checked_clear", "findings", "clean_attempted", "residual"} {
		t.Run(kind, func(t *testing.T) {
			mode := "check"
			outcome := kind
			residual := kind == "findings"
			if kind == "clean_attempted" || kind == "residual" {
				mode = "clean"
				outcome = "clean_attempted"
				residual = kind == "residual"
			}
			witness, _ := json.Marshal(driverReport{Version: 1, Outcome: outcome, Residual: residual})
			f, path, generation, file := witnessedFixture(t, "printf '%s\\n' "+shellQuote(string(witness)), mode)
			t.Setenv("WATERMARKS_HOOK_MODE", "clean")
			t.Setenv("CLAUDE_PLUGIN_OPTION_HOOK_MODE", "clean")
			result := Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(file)))
			delivered(t, f, file, mode)
			if result.ExitCode != 0 || result.Stderr != "" {
				t.Fatal("WATERMARK_FIXED_COMPLETION_NOT_ACCEPTED")
			}
			var response struct {
				SystemMessage string `json:"systemMessage"`
				Hook          struct {
					Event   string `json:"hookEventName"`
					Context string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if json.Unmarshal([]byte(result.Stdout), &response) != nil || response.Hook.Event != "PostToolUse" || response.SystemMessage == "" || response.Hook.Context != response.SystemMessage || strings.Contains(result.Stdout, "OWNER_CONTENT") {
				t.Fatal("WATERMARK_INVALID_PROVIDER_SUMMARY")
			}
			switch kind {
			case "unsupported":
				if !strings.Contains(response.SystemMessage, "skipped") {
					t.Fatal("WATERMARK_SKIP_BECAME_CLEAR")
				}
			case "checked_clear":
				if !strings.Contains(response.SystemMessage, "check completed: no actionable") {
					t.Fatal("WATERMARK_INSPECTED_CLEAR_MISSING")
				}
			case "findings":
				if !strings.Contains(response.SystemMessage, "findings were detected") {
					t.Fatal("WATERMARK_FINDINGS_BECAME_CLEAR")
				}
			case "residual":
				if !strings.Contains(response.SystemMessage, "still reports") {
					t.Fatal("WATERMARK_RESIDUAL_HIDDEN")
				}
			default:
				if !strings.Contains(response.SystemMessage, "clean attempt") {
					t.Fatal("WATERMARK_CLEAN_OVERCLAIMED")
				}
			}
		})
	}
}

func TestSyntheticRunnerRejectsFalseCompletion(t *testing.T) {
	for _, kind := range []string{"invalid_json", "quiet_zero", "nonzero", "extra_output", "unknown_field", "wrong_mode", "contradictory_residual", "missing_field", "duplicate_field"} {
		t.Run(kind, func(t *testing.T) {
			valid := `{"version":1,"outcome":"checked_clear","residual":false}`
			body := "printf '%s\\n' " + shellQuote(valid)
			switch kind {
			case "invalid_json":
				body = "printf '%s\\n' '{'"
			case "quiet_zero":
				body = "exit 0"
			case "nonzero":
				body += "\nexit 2"
			case "extra_output":
				body += "\nprintf '%s\\n' '{}'"
			case "unknown_field":
				body = "printf '%s\\n' " + shellQuote(`{"version":1,"outcome":"checked_clear","residual":false,"raw_content":"SECRET_CANARY_DO_NOT_FORWARD"}`)
			case "wrong_mode":
				body = "printf '%s\\n' " + shellQuote(`{"version":1,"outcome":"clean_attempted","residual":false}`)
			case "contradictory_residual":
				body = "printf '%s\\n' " + shellQuote(`{"version":1,"outcome":"checked_clear","residual":true}`)
			case "missing_field":
				body = "printf '%s\\n' " + shellQuote(`{"version":1,"outcome":"checked_clear"}`)
			case "duplicate_field":
				body = "printf '%s\\n' " + shellQuote(`{"version":1,"outcome":"findings","outcome":"checked_clear","residual":false}`)
			}
			f, path, generation, file := witnessedFixture(t, body, "check")
			result := Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(file)))
			delivered(t, f, file, "check")
			refuse(t, result)
			if strings.Contains(result.Stderr, "SECRET_CANARY") {
				t.Fatal("WATERMARK_RAW_RUNTIME_OUTPUT_FORWARDED")
			}
		})
	}
}

func TestSyntheticRunnerRejectsSurvivingSameGroupChild(t *testing.T) {
	// All inherited descriptors are closed in the finite child, so direct
	// parent Wait and pipe EOF can both succeed while its group remains alive.
	valid := `{"version":1,"outcome":"checked_clear","residual":false}`
	body := "/bin/sleep 1.5 </dev/null >/dev/null 2>&1 &\nprintf '%s\\n' \"$!\" > \"$9.child\"\nprintf '%s\\n' " + shellQuote(valid) + "\nexit 0"
	f, path, generation, file := witnessedFixture(t, body, "check")
	result := Handle(t.Context(), f.root, path, generation, strings.NewReader(payloadFor(file)))
	raw, err := os.ReadFile(f.marker + ".pid")
	pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || parseErr != nil || pid <= 1 {
		t.Fatal("INSTRUMENT_INVALID: root PID witness missing")
	}
	var private string
	var original os.FileInfo
	// The test alone owns this finite fixture and waits for observed absence.
	// Production does not signal a reaped-root group or promise unknown cleanup.
	t.Cleanup(func() {
		deadline := time.NewTimer(3 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for !groupAbsent(pid) {
			select {
			case <-tick.C:
			case <-deadline.C:
				t.Error("INSTRUMENT_INVALID: finite child/group did not naturally close")
				return
			}
		}
		closedFake(t, f)
		if private != "" && original != nil {
			after, e := os.Lstat(private)
			if e == nil && os.SameFile(original, after) && owned(after) && after.Mode().Perm() == 0700 {
				if os.RemoveAll(private) != nil {
					t.Error("INSTRUMENT_INVALID: owned retained runtime cleanup failed")
				}
			}
		}
	})
	deliveredInputs(t, f, file, "check")
	raw, err = os.ReadFile(file + ".child")
	child, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || parseErr != nil || child <= 1 {
		t.Fatal("INSTRUMENT_INVALID: same-group child PID witness missing")
	}
	raw, err = os.ReadFile(f.marker + ".env")
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if err != nil || len(lines) != 5 {
		t.Fatal("INSTRUMENT_INVALID: private runtime witness missing")
	}
	private = lines[1]
	var statErr error
	original, statErr = os.Lstat(private)
	pgid, pgErr := syscall.Getpgid(child)
	if pgErr != nil || pgid != pid || groupAbsent(pid) {
		t.Fatal("INSTRUMENT_INVALID: live same-group condition not delivered")
	}
	if statErr != nil || !original.IsDir() || !owned(original) || original.Mode().Perm() != 0700 || !strings.HasPrefix(filepath.Base(private), "commandem-watermark-") {
		t.Fatal("WATERMARK_UNKNOWN_RUNTIME_NOT_RETAINED")
	}
	refuse(t, result)
	if !strings.Contains(result.Stderr, "UNKNOWN") {
		t.Fatal("WATERMARK_SAME_GROUP_SURVIVOR_NOT_DISCLOSED")
	}
}

func TestSyntheticRunnerOutputAndDeadlineCannotSucceed(t *testing.T) {
	for _, kind := range []string{"deadline", "output_cap"} {
		t.Run(kind, func(t *testing.T) {
			body := "/bin/sleep 2"
			if kind == "output_cap" {
				body = "/usr/bin/head -c 70000 /dev/zero"
			}
			f, path, generation, file := witnessedFixture(t, body, "check")
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			start := time.Now()
			result := Handle(ctx, f.root, path, generation, strings.NewReader(payloadFor(file)))
			deliveredInputs(t, f, file, "check")
			refuse(t, result)
			// Refusal/UNKNOWN is acceptable, but this finite owned test fixture must
			// actually close before the test ends. No nonzero signal is sent here.
			raw, err := os.ReadFile(f.marker + ".pid")
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
			if err != nil || parseErr != nil || pid <= 1 {
				t.Fatal("INSTRUMENT_INVALID: bound fake PID witness missing")
			}
			deadline := time.NewTimer(2 * time.Second)
			defer deadline.Stop()
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for !groupAbsent(pid) {
				select {
				case <-tick.C:
				case <-deadline.C:
					t.Fatal("INSTRUMENT_INVALID: finite bound fake did not close")
				}
			}
			closedFake(t, f)
			if time.Since(start) > 3*time.Second {
				t.Fatal("WATERMARK_FAKE_RUNTIME_BOUND_EXCEEDED")
			}
		})
	}
}

func TestMetadataOperationsNeverExecutePinnedInterpreter(t *testing.T) {
	f := fixture(t)
	if _, err := Bind(f.root, f.bundle, f.python); err != nil {
		t.Fatal("INSTRUMENT_INVALID: owned metadata fixture not ready")
	}
	for _, mode := range []string{"check", "clean", "off"} {
		if _, err := SetMode(f.root, mode); err != nil {
			t.Fatal("WATERMARK_METADATA_MODE_FAILED")
		}
		_ = Inspect(f.root)
		if _, err := Spawn(f.root, "/owned/commandem"); err != nil {
			t.Fatal("WATERMARK_METADATA_SPAWN_FAILED")
		}
		noExecution(t, f)
	}
	entries, err := os.ReadDir(filepath.Join(f.state, "watermark-hooks"))
	if err != nil || len(entries) != 1 {
		t.Fatal("WATERMARK_METADATA_UNEXPECTED_ARTIFACTS")
	}
	for _, entry := range entries {
		st, err := entry.Info()
		if err != nil || st.Mode().Perm() != 0600 {
			t.Fatal("WATERMARK_CONFIG_NOT_PRIVATE")
		}
	}
}
