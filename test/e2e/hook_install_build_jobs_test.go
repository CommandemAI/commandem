package e2e

// These controls call the actual CLI producer and app builder in owned scratch
// directories. Shared fake Go/lipo tools exercise receipts without compiling;
// fake SwiftPM stops before bundle wrapping, signing or installation.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func installJobsSourceRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("INSTRUMENT_INVALID: cannot locate tracked install scripts")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

func installJobsRun(t *testing.T, dir string, env map[string]string, argv ...string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("INSTRUMENT_INVALID: owned install fixture exceeded bound: %s", out)
	}
	if err == nil {
		return 0, string(out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("INSTRUMENT_INVALID: owned install fixture did not start: %v", err)
	}
	return exit.ExitCode(), string(out)
}

type installJobsFixture struct {
	Root              string            `json:"root"`
	FakeBin           string            `json:"fake_bin"`
	Log               string            `json:"log"`
	Env               map[string]string `json:"env"`
	PreparationBuilds int               `json:"preparation_builds"`
	ScratchGitOnly    bool              `json:"scratch_git_only"`
	destination       string
}

func installJobsNewFixture(t *testing.T) installJobsFixture {
	t.Helper()
	// Receipt guards require physical paths: /var is a macOS symlink.
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := installJobsSourceRoot(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	_, raw := installJobsRun(t, folder, map[string]string{"PATH": os.Getenv("PATH")},
		python, "-B", filepath.Join(root, "scripts", "cli_receipt_test_fixture.py"), "--prepare-go-make-harness", folder)
	var f installJobsFixture
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatalf("INSTRUMENT_INVALID: fixture manifest: %v\n%s", err, raw)
	}
	if f.PreparationBuilds != 0 || !f.ScratchGitOnly || f.Root == "" || f.Log == "" {
		t.Fatalf("INSTRUMENT_INVALID: preparation must use scratch Git and perform no builds: %s", raw)
	}
	// The unchanged producer has no shared resolver. Copy a resolver only when
	// it exists, so a missing future dependency cannot manufacture the RED.
	for _, name := range []string{"go_package_jobs.py"} {
		data, err := os.ReadFile(filepath.Join(root, "scripts", name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.Root, "scripts", name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.Env["COMMANDEM_SUPPORT_DIR"] = filepath.Join(folder, "support")
	f.Env["COMMANDEM_HOME"] = filepath.Join(folder, "support")
	f.Env["CFFIXED_USER_HOME"] = f.Env["HOME"]
	f.destination = filepath.Join(f.FakeBin, "commandem")
	if calls := f.buildCalls(t); len(calls) != 0 {
		t.Fatalf("INSTRUMENT_INVALID: fixture preparation built: %q", calls)
	}
	return f
}

func (f installJobsFixture) run(t *testing.T, action string, extra map[string]string) (int, string) {
	t.Helper()
	env := make(map[string]string, len(f.Env)+len(extra))
	for key, value := range f.Env {
		env[key] = value
	}
	for key, value := range extra {
		env[key] = value
	}
	return installJobsRun(t, f.Root, env, "python3", "-B", filepath.Join(f.Root, "scripts", "cli-install-receipt.py"),
		action, "--repo", f.Root, "--destination", f.destination)
}

func (f installJobsFixture) buildCalls(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile(f.Log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var call struct {
			Tool string   `json:"tool"`
			Argv []string `json:"argv"`
		}
		if err := json.Unmarshal(line, &call); err != nil {
			t.Fatalf("INSTRUMENT_INVALID: malformed fake-tool log: %v", err)
		}
		if call.Tool == "fake-go" && len(call.Argv) > 0 && call.Argv[0] == "build" {
			calls = append(calls, call.Argv)
		}
	}
	return calls
}

func installJobsRequirePackageCap(t *testing.T, args []string, want string) {
	t.Helper()
	var values []string
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "-p":
			if i+1 >= len(args) {
				t.Fatalf("actual build has an incomplete package cap: %q", args)
			}
			i++
			values = append(values, args[i])
		case strings.HasPrefix(args[i], "-p="):
			values = append(values, strings.TrimPrefix(args[i], "-p="))
		case strings.HasPrefix(args[i], "-p") && len(args[i]) > 2 && args[i][2] >= '0' && args[i][2] <= '9':
			values = append(values, args[i][2:])
		}
	}
	t.Logf("OWNED_INSTALL_GO_BUILD_ARGV %q", args)
	if !reflect.DeepEqual(values, []string{want}) {
		t.Errorf("actual CLI build package caps = %q, want exactly [%s]; argv=%q", values, want, args)
	}
}

func TestHookInstallBuildJobsCLIPackageCap(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"default", nil, "4"},
		{"quiet_machine", map[string]string{"COMMANDEM_GO_JOBS": "8"}, "8"},
		{"lower_goflags", map[string]string{"COMMANDEM_GO_JOBS": "8", "GOFLAGS": "-p=2"}, "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := installJobsNewFixture(t)
			if code, out := f.run(t, "install-native", tc.env); code != 0 {
				t.Fatalf("actual CLI producer failed (%d): %s", code, out)
			}
			calls := f.buildCalls(t)
			if len(calls) != 1 {
				t.Fatalf("want exactly one actual native fake-Go build, got %q", calls)
			}
			installJobsRequirePackageCap(t, calls[0], tc.want)
			if code, out := f.run(t, "verify", tc.env); code != 0 {
				t.Fatalf("complete producer receipt must verify (%d): %s", code, out)
			}
			if got := len(f.buildCalls(t)); got != 1 {
				t.Errorf("receipt verification rebuilt the CLI: %d builds", got)
			}
		})
	}
}

func TestHookInstallBuildJobsCLIOverrideDoesNotInvalidateReceipt(t *testing.T) {
	f := installJobsNewFixture(t)
	if code, out := f.run(t, "install-native", nil); code != 0 {
		t.Fatalf("default producer failed (%d): %s", code, out)
	}
	if code, out := f.run(t, "verify", map[string]string{"COMMANDEM_GO_JOBS": "8"}); code != 0 {
		t.Fatalf("concurrency-only override invalidated existing artifact (%d): %s", code, out)
	}
	if got := len(f.buildCalls(t)); got != 1 {
		t.Errorf("concurrency-only verification rebuilt the CLI: %d builds", got)
	}
}

func TestHookInstallBuildJobsCLIInvalidRefusesBeforeBuild(t *testing.T) {
	for _, value := range []string{"0", "-1", "not-a-number"} {
		t.Run(value, func(t *testing.T) {
			f := installJobsNewFixture(t)
			old := []byte("owned previous CLI\n")
			if err := os.WriteFile(f.destination, old, 0700); err != nil {
				t.Fatal(err)
			}
			code, out := f.run(t, "install-native", map[string]string{"COMMANDEM_GO_JOBS": value})
			if code == 0 || !strings.Contains(out, "COMMANDEM_GO_JOBS") {
				t.Errorf("invalid cap must refuse and name its setting, got %d: %s", code, out)
			}
			if calls := f.buildCalls(t); len(calls) != 0 {
				t.Errorf("invalid cap dispatched actual Go build: %q", calls)
			}
			got, err := os.ReadFile(f.destination)
			if err != nil || !bytes.Equal(got, old) {
				t.Errorf("invalid cap replaced old installed CLI: %q, %v", got, err)
			}
		})
	}
}

func TestHookInstallBuildJobsCLIBuildFailurePreservesInstalledBinary(t *testing.T) {
	f := installJobsNewFixture(t)
	old := []byte("owned previous CLI\n")
	if err := os.WriteFile(f.destination, old, 0700); err != nil {
		t.Fatal(err)
	}
	config := f.Env["CLI_RECEIPT_FAKE_CONFIG"]
	raw, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]interface{}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	settings["build_failure"] = true
	raw, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if code, out := f.run(t, "install-native", nil); code == 0 || !strings.Contains(out, "inspection/build command failed") {
		t.Errorf("actual fake build failure must refuse install, got %d: %s", code, out)
	}
	if got := len(f.buildCalls(t)); got != 1 {
		t.Errorf("failure control did not reach exactly one actual fake build: %d", got)
	}
	got, err := os.ReadFile(f.destination)
	if err != nil || !bytes.Equal(got, old) {
		t.Errorf("failed build replaced old installed CLI: %q, %v", got, err)
	}
}

func TestHookInstallBuildJobsSwiftBuilder(t *testing.T) {
	for _, tc := range []struct {
		name, value, want string
		set, invalid      bool
	}{
		{name: "default", want: "4"},
		{name: "empty", set: true, want: "4"},
		{name: "lower", value: "2", set: true, want: "2"},
		{name: "quiet_machine", value: "8", set: true, want: "8"},
		{name: "zero", value: "0", set: true, invalid: true},
		{name: "negative", value: "-1", set: true, invalid: true},
		{name: "text", value: "not-a-number", set: true, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder := t.TempDir()
			for _, name := range []string{"menubar", "bin", "home", "tmp", "support"} {
				if err := os.Mkdir(filepath.Join(folder, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			work := filepath.Join(folder, "menubar")
			source, err := os.ReadFile(filepath.Join(installJobsSourceRoot(t), "menubar", "build.sh"))
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"build.sh":               string(source),
				"signing-identity.sh":    "commandem_codesign_identity() { touch \"$CM_INSTALL_ARM/signing-called\"; return 99; }\n",
				"swiftpm-build-guard.sh": "#!/bin/bash\nset -euo pipefail\nprintf '%s\\0' \"$@\" > \"$CM_INSTALL_ARM/guard-argv\"\nexec \"$@\"\n",
				"swiftpm.sh":             "#!/bin/bash\nprintf '%s\\0' \"$@\" > \"$CM_INSTALL_ARM/swift-argv\"\nexit 73\n",
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(work, name), []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			env := map[string]string{
				"PATH": filepath.Join(folder, "bin") + ":/usr/bin:/bin", "HOME": filepath.Join(folder, "home"),
				"TMPDIR": filepath.Join(folder, "tmp"), "COMMANDEM_SUPPORT_DIR": filepath.Join(folder, "support"),
				"COMMANDEM_HOME": filepath.Join(folder, "support"), "CM_INSTALL_ARM": folder,
			}
			if tc.set {
				env["COMMANDEM_SWIFT_JOBS"] = tc.value
			}
			code, out := installJobsRun(t, work, env, "/bin/bash", filepath.Join(work, "build.sh"), "release")
			if tc.invalid {
				if code == 0 || code == 73 || !strings.Contains(out, "COMMANDEM_SWIFT_JOBS") {
					t.Errorf("invalid cap must refuse before SwiftPM and name its setting, got %d: %s", code, out)
				}
				for _, name := range []string{"swift-argv", "guard-argv"} {
					if _, err := os.Stat(filepath.Join(folder, name)); !os.IsNotExist(err) {
						t.Errorf("invalid cap dispatched %s: %v", name, err)
					}
				}
			} else {
				if code != 73 {
					t.Fatalf("INSTRUMENT_INVALID: actual builder must reach sentinel73, got %d: %s", code, out)
				}
				want := []string{"build", "-c", "release", "--jobs", tc.want}
				for name, expected := range map[string][]string{"swift-argv": want, "guard-argv": append([]string{"./swiftpm.sh"}, want...)} {
					raw, err := os.ReadFile(filepath.Join(folder, name))
					if err != nil {
						t.Fatalf("INSTRUMENT_INVALID: no %s: %v", name, err)
					}
					got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
					t.Logf("OWNED_INSTALL_%s %q", name, got)
					if !reflect.DeepEqual(got, expected) {
						t.Errorf("actual %s = %q, want %q", name, got, expected)
					}
				}
			}
			for _, path := range []string{filepath.Join(work, ".build"), filepath.Join(folder, "signing-called")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("builder crossed the pre-wrap/sign/install boundary: %s (%v)", path, err)
				}
			}
			if strings.Contains(out, "Wrapping") {
				t.Errorf("builder reached wrapping after Swift failure: %s", out)
			}
		})
	}
}
