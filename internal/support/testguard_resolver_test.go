package support

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

const resolverChildCase = "COMMANDEM_TEST_SUPPORT_RESOLVER_CASE"
const resolverRefusalMarker = "TEST_SUPPORT_RESOLUTION_REFUSED"

var resolverSentinel = []byte("decoy owner policy: unchanged\n")
var resolverReplacement = []byte("raw fixture write\n")

type resolverChildReport struct {
	Panic    string `json:"panic"`
	Wrote    bool   `json:"wrote"`
	WriteErr string `json:"write_error"`
}

// This branch uses only a self-exec test binary and explicit fixture paths.
// No parent HOME, support override, provider environment or credential is inherited.
func receiveResolverChild(t *testing.T) (received bool) {
	t.Helper()
	mode := os.Getenv(resolverChildCase)
	if mode == "" {
		return false
	}
	switch mode {
	case "startup", "legacy", "support_override", "home_override", "dir", "path", "log", "inspection", "current", "relative_override", "legacy_override", "path_escape", "inspection_escape", "allow_startup", "deny_bad_allow":
	default:
		t.Fatal("invalid resolver child case")
	}
	received = true // A recovered resolver panic must not enter the parent branch.
	root := os.Getenv("COMMANDEM_TEST_SUPPORT_RESOLVER_ROOT")
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		t.Fatal("resolver child requires an absolute private fixture root")
	}
	for _, key := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "TMPDIR", "TMP", "TEMP"} {
		rel, err := filepath.Rel(root, os.Getenv(key))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			t.Fatalf("resolver child has a non-private %s", key)
		}
	}
	report := resolverChildReport{}
	defer func() {
		if recovered := recover(); recovered != nil {
			report.Panic = fmt.Sprint(recovered)
		}
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "child-report.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}()
	// Exercise the existing public resolver and a RAW writer. There is no
	// store.WriteAtomic/GuardTestWrite call that could hide a resolver failure.
	var path string
	switch mode {
	case "dir":
		path = filepath.Join(Dir(), "policy.toml")
	case "current":
		path = filepath.Join(CurrentDir(), "policy.toml")
	case "log":
		path = filepath.Join(LogDir(), "policy.toml")
	case "inspection":
		path = InspectionPath("policy.toml")
	case "path_escape", "inspection_escape":
		argument := os.Getenv("COMMANDEM_TEST_SUPPORT_RESOLVER_ARGUMENT")
		if argument == "" || filepath.IsAbs(argument) {
			t.Fatal("escape receiver requires its relative fixture argument")
		}
		if mode == "path_escape" {
			path = Path(argument)
		} else {
			path = InspectionPath(argument)
		}
	default:
		path = Path("policy.toml")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	path = absolute // Check and write the same absolute target under the owned root.
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		t.Fatal("resolver escaped the private fixture; raw write refused")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, resolverReplacement, 0o600); err != nil {
		report.WriteErr = err.Error()
	} else {
		report.Wrote = true
	}
	return true
}

type resolverFixture struct {
	root, current, legacy, logs, isolated string
	environment                           []string
}

func newResolverFixture(t *testing.T) resolverFixture {
	t.Helper()
	// Resolve only our newly created fixture root. macOS may expose the same
	// temporary directory as /var/... while exec uses its /private/var cwd.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "decoy-home")
	local := filepath.Join(root, "local-appdata")
	xdg := filepath.Join(root, "xdg-data")
	f := resolverFixture{root: root, isolated: filepath.Join(root, "private-support")}
	// Explicit allowlist: nothing from os.Environ(), especially the owner's
	// real home, support directory, provider homes or opt-in, reaches the child.
	f.environment = []string{"PATH=/usr/bin:/bin", "COMMANDEM_TEST_SUPPORT_RESOLVER_ROOT=" + root}
	for key, path := range map[string]string{
		"HOME": home, "USERPROFILE": home, "LOCALAPPDATA": local,
		"APPDATA": filepath.Join(root, "roaming-appdata"), "XDG_DATA_HOME": xdg,
		"XDG_STATE_HOME": filepath.Join(root, "xdg-state"), "XDG_CACHE_HOME": filepath.Join(root, "xdg-cache"),
		"TMPDIR": filepath.Join(root, "tmp"), "TMP": filepath.Join(root, "tmp"), "TEMP": filepath.Join(root, "tmp"),
	} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		f.environment = append(f.environment, key+"="+path)
	}
	if runtime.GOOS == "windows" {
		// Windows needs this OS installation location to execute a binary;
		// it is not a home, provider or user configuration path.
		f.environment = append(f.environment, "SystemRoot="+os.Getenv("SystemRoot"))
		f.current = filepath.Join(local, "commandem")
		f.logs = filepath.Join(f.current, "logs")
	} else if runtime.GOOS == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		f.current, f.legacy = filepath.Join(base, "commandem"), filepath.Join(base, "polaris")
		f.logs = filepath.Join(home, "Library", "Logs")
	} else {
		f.current = filepath.Join(xdg, "commandem")
		f.logs = filepath.Join(root, "xdg-state", "commandem", "logs")
	}
	return f
}

func (f resolverFixture) run(t *testing.T, mode string, overrides ...string) resolverChildReport {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	testName := strings.Split(t.Name(), "/")[0]
	cmd := exec.CommandContext(ctx, binary, "-test.run=^"+regexp.QuoteMeta(testName)+"$", "-test.count=1")
	cmd.Dir = f.root
	cmd.Env = append(append([]string{}, f.environment...), resolverChildCase+"="+mode)
	cmd.Env = append(cmd.Env, overrides...)
	cmd.WaitDelay = time.Second
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("resolver child did not complete its fixture: %v\n%s", err, output)
	}
	data, err := os.ReadFile(filepath.Join(f.root, "child-report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report resolverChildReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func TestSupportResolverRefusesStartupDefaultBeforeRawWrite(t *testing.T) {
	if receiveResolverChild(t) {
		return
	}
	cases := []string{"startup"}
	if runtime.GOOS == "darwin" {
		cases = append(cases, "legacy")
	}
	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			f := newResolverFixture(t)
			seed := f.current
			if mode == "legacy" {
				seed = f.legacy
			}
			if err := os.MkdirAll(seed, 0o700); err != nil {
				t.Fatal(err)
			}
			policy := filepath.Join(seed, "policy.toml")
			if err := os.WriteFile(policy, resolverSentinel, 0o600); err != nil {
				t.Fatal(err)
			}
			report := f.run(t, mode)
			if !strings.Contains(report.Panic, resolverRefusalMarker) || report.Wrote || report.WriteErr != "" {
				t.Errorf("resolver must issue the named refusal before raw write: %+v", report)
			}
			if got, err := os.ReadFile(policy); err != nil || !bytes.Equal(got, resolverSentinel) {
				t.Errorf("resolver refusal did not preserve the decoy policy: read error=%v bytes_unchanged=%t", err, bytes.Equal(got, resolverSentinel))
			}
			if mode == "legacy" {
				if _, err := os.Stat(f.current); !os.IsNotExist(err) {
					t.Errorf("resolver must refuse before legacy migration or directory creation: %v", err)
				}
			}
		})
	}
}

func TestSupportResolverHonorsExplicitPrivateOverrides(t *testing.T) {
	if receiveResolverChild(t) {
		return
	}
	for _, key := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Run(key, func(t *testing.T) {
			for _, api := range []string{"dir", "path", "log", "inspection", "current"} {
				t.Run(api, func(t *testing.T) {
					f := newResolverFixture(t)
					if err := os.MkdirAll(f.current, 0o700); err != nil {
						t.Fatal(err)
					}
					policy := filepath.Join(f.current, "policy.toml")
					if err := os.WriteFile(policy, resolverSentinel, 0o600); err != nil {
						t.Fatal(err)
					}
					report := f.run(t, api, key+"="+f.isolated)
					if report.Panic != "" || !report.Wrote || report.WriteErr != "" {
						t.Errorf("explicit isolated override must permit its own raw fixture write: %+v", report)
					}
					written := filepath.Join(f.isolated, "policy.toml")
					if api == "log" {
						written = filepath.Join(f.isolated, "logs", "policy.toml")
					}
					if got, err := os.ReadFile(written); err != nil || !bytes.Equal(got, resolverReplacement) {
						t.Errorf("raw fixture write did not reach the selected override: %v", err)
					}
					if got, err := os.ReadFile(policy); err != nil || !bytes.Equal(got, resolverSentinel) {
						t.Errorf("explicit override changed decoy startup policy: %v", err)
					}
				})
			}
		})
	}
}

func TestSupportResolverPublicAPIsProtectStartupPaths(t *testing.T) {
	if receiveResolverChild(t) {
		return
	}
	cases := []string{"dir", "path", "log", "inspection", "current", "relative_override", "path_escape", "inspection_escape", "deny_bad_allow"}
	if runtime.GOOS == "darwin" {
		cases = append(cases, "legacy_override")
	}
	for _, mode := range cases {
		t.Run(mode, func(t *testing.T) {
			f := newResolverFixture(t)
			target := f.current
			if mode == "log" {
				target = f.logs
			} else if mode == "legacy_override" {
				target = f.legacy
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				t.Fatal(err)
			}
			policy := filepath.Join(target, "policy.toml")
			if err := os.WriteFile(policy, resolverSentinel, 0o600); err != nil {
				t.Fatal(err)
			}
			var overrides []string
			switch mode {
			case "relative_override":
				rel, err := filepath.Rel(f.root, f.current)
				if err != nil {
					t.Fatal(err)
				}
				overrides = []string{"COMMANDEM_HOME=" + rel}
			case "legacy_override":
				overrides = []string{"COMMANDEM_SUPPORT_DIR=" + f.legacy}
			case "path_escape", "inspection_escape":
				rel, err := filepath.Rel(f.isolated, policy)
				if err != nil {
					t.Fatal(err)
				}
				overrides = []string{"COMMANDEM_HOME=" + f.isolated, "COMMANDEM_TEST_SUPPORT_RESOLVER_ARGUMENT=" + rel}
			case "deny_bad_allow":
				overrides = []string{"COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR=true"}
			}
			report := f.run(t, mode, overrides...)
			if !strings.Contains(report.Panic, resolverRefusalMarker) || report.Wrote || report.WriteErr != "" {
				t.Errorf("public resolver must refuse protected startup state: %+v", report)
			}
			if got, err := os.ReadFile(policy); err != nil || !bytes.Equal(got, resolverSentinel) {
				t.Errorf("public resolver changed decoy startup state: %v", err)
			}
		})
	}
}

func TestSupportResolverExplicitOptInIsDecoyOnly(t *testing.T) {
	if receiveResolverChild(t) {
		return
	}
	f := newResolverFixture(t)
	report := f.run(t, "allow_startup", "COMMANDEM_TEST_ALLOW_STARTUP_SUPPORT_DIR=1")
	if report.Panic != "" || !report.Wrote || report.WriteErr != "" {
		t.Fatalf("exact deliberate opt-in must reach only this decoy fixture: %+v", report)
	}
	if got, err := os.ReadFile(filepath.Join(f.current, "policy.toml")); err != nil || !bytes.Equal(got, resolverReplacement) {
		t.Fatalf("opt-in did not reach the decoy startup directory: %v", err)
	}
}

func TestSupportResolverNarrowOverridePrecedenceAndExpansion(t *testing.T) {
	for _, tc := range []struct {
		name, canonical, legacy, broad, legacyBroad, want string
	}{
		{"canonical_narrow", "narrow", "legacy-narrow", "broad", "legacy-broad", "narrow"},
		{"blank_canonical", " \n", "legacy-narrow", "broad", "legacy-broad", "legacy-narrow"},
		{"broad_fallback", "", "\t", "broad", "legacy-broad", "broad"},
		{"legacy_broad_fallback", "", "", "", "legacy-broad", "legacy-broad"},
		{"narrow_tilde", "~/narrow", "", "", "", "~/narrow"},
		{"narrow_root", "/", "", "", "", "/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			home := filepath.Join(root, "home")
			t.Setenv("HOME", home)
			value := func(raw string) string {
				if raw == "" || strings.TrimSpace(raw) == "" || strings.HasPrefix(raw, "~") || raw == "/" {
					return raw
				}
				return filepath.Join(root, raw)
			}
			t.Setenv("COMMANDEM_SUPPORT_DIR", value(tc.canonical))
			t.Setenv("POLARIS_SUPPORT_DIR", value(tc.legacy))
			t.Setenv("COMMANDEM_HOME", value(tc.broad))
			t.Setenv("POLARIS_HOME", value(tc.legacyBroad))
			want := value(tc.want)
			if strings.HasPrefix(want, "~/") {
				want = filepath.Join(home, strings.TrimPrefix(want, "~/"))
			}
			if got := Dir(); got != filepath.Clean(want) {
				t.Errorf("narrow override resolution=%q want=%q", got, filepath.Clean(want))
			}
		})
	}
}
