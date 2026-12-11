package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These commands need only the real Go CLI and private filesystem state.
// An empty owned PATH makes accidental vendor/GitHub execution impossible;
// registration uses a minimal manifest with no commands and needs no Git repo.
func newPolicySourceCLI(t *testing.T) *cli {
	t.Helper()
	c := newCLI(t)
	if err := os.MkdirAll(filepath.Join(c.home, "empty-provider-path"), 0700); err != nil {
		t.Fatal(err)
	}
	return c
}

func policySourceRun(c *cli, args ...string) (string, string, int) {
	c.t.Helper()
	return c.runEnv([]string{"COMMANDEM_NO_DOTENV=1", "PATH=" + filepath.Join(c.home, "empty-provider-path")}, args...)
}

func policySourceProject(t *testing.T, c *cli, name string) string {
	t.Helper()
	root := filepath.Join(c.home, "projects", name)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "commandem.toml")
	raw := fmt.Sprintf("name = %q\nworking_dir = \".\"\n[policy]\n", name)
	if err := os.WriteFile(manifest, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, diagnostic, code := policySourceRun(c, "add", root); code != 0 {
		t.Fatalf("INSTRUMENT_INVALID: register private project: code=%d diagnostic=%q", code, diagnostic)
	}
	return manifest
}

func policySourceCommands(project string) [][]string {
	list := []string{"policy", "ls"}
	test := []string{"policy", "test", "printf harmless"}
	if project != "" {
		list = append(list, project)
		test = append(test, project)
	}
	return [][]string{append(list, "--json"), append(test, "--json")}
}

func policySourceRefuses(t *testing.T, c *cli, project, sourcePath string, fragments ...string) {
	t.Helper()
	for _, args := range policySourceCommands(project) {
		out, diagnostic, code := policySourceRun(c, args...)
		if code == 0 || strings.TrimSpace(out) != "" {
			t.Errorf("unavailable policy produced successful CLI payload: args=%v code=%d out=%q", args, code, out)
		}
		if !strings.Contains(diagnostic, sourcePath) {
			t.Errorf("POLICY_SOURCE_DIAGNOSTIC_MISSING: args=%v lacks exact source path %q: %q", args, sourcePath, diagnostic)
		}
		for _, fragment := range fragments {
			text := diagnostic
			if fragment == "repair" {
				// The test name (and therefore TempDir path) can itself contain
				// "Repair". A source path is evidence of location, not a repair hint.
				text = strings.ToLower(strings.ReplaceAll(text, sourcePath, ""))
			}
			if !strings.Contains(text, fragment) {
				t.Errorf("POLICY_SOURCE_DIAGNOSTIC_MISSING: args=%v lacks %q: %q", args, fragment, diagnostic)
			}
		}
	}
}

func policySourceDefaults(t *testing.T, c *cli, project string) {
	t.Helper()
	for _, tc := range []struct {
		command, want string
		exit          int
	}{{"printf harmless", "allow", 0}, {"ssh fixture-host", "deny", 1}} {
		args := []string{"policy", "test", tc.command}
		if project != "" {
			args = append(args, project)
		}
		args = append(args, "--json")
		out, diagnostic, code := policySourceRun(c, args...)
		if code != tc.exit {
			t.Fatalf("INSTRUMENT_INVALID: healthy policy CLI: args=%v code=%d want=%d diagnostic=%q", args, code, tc.exit, diagnostic)
		}
		var payload struct {
			Verdict    string `json:"verdict"`
			Unattended string `json:"unattended_verdict"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("INSTRUMENT_INVALID: policy JSON: %v", err)
		}
		if payload.Verdict != tc.want || payload.Unattended != tc.want {
			t.Errorf("healthy %q verdict=%q unattended=%q, want %q", tc.command, payload.Verdict, payload.Unattended, tc.want)
		}
	}
	args := policySourceCommands(project)[0]
	out, diagnostic, code := policySourceRun(c, args...)
	if code != 0 {
		t.Fatalf("INSTRUMENT_INVALID: healthy policy ls: code=%d diagnostic=%q", code, diagnostic)
	}
	var list struct {
		Effective struct {
			ReadErrors []string          `json:"read_errors"`
			Deny       []json.RawMessage `json:"deny"`
		} `json:"effective"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Effective.ReadErrors) != 0 || len(list.Effective.Deny) == 0 {
		t.Errorf("healthy policy ls lost defaults or gained an error: %s", out)
	}
}

func TestPolicyCLIInvalidOwnerFileNamesCauseAndRefuses(t *testing.T) {
	c := newPolicySourceCLI(t)
	policySourceProject(t, c, "source-a")
	policySourceProject(t, c, "source-b")
	path := supportPath(c.home, "policy.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	// Owner unavailability applies globally and to each otherwise healthy project.
	for _, project := range []string{"", "source-a", "source-b"} {
		policySourceRefuses(t, c, project, path, "global policy", "invalid TOML", "repair")
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(bad) {
			t.Errorf("invalid owner bytes changed: %v", err)
		}
	}
}

func TestPolicyCLIInvalidProjectFileIsIsolatedAndNamesRepair(t *testing.T) {
	c := newPolicySourceCLI(t)
	broken := policySourceProject(t, c, "source-broken")
	healthy := policySourceProject(t, c, "source-healthy")
	healthyBefore, err := os.ReadFile(healthy)
	if err != nil {
		t.Fatal(err)
	}
	owner := supportPath(c.home, "policy.toml")
	if err := os.MkdirAll(filepath.Dir(owner), 0700); err != nil {
		t.Fatal(err)
	}
	ownerBytes := []byte("# valid owner policy\n")
	if err := os.WriteFile(owner, ownerBytes, 0600); err != nil {
		t.Fatal(err)
	}
	bad := []byte("[policy]\nask = [\"unterminated\n")
	if err := os.WriteFile(broken, bad, 0600); err != nil {
		t.Fatal(err)
	}
	policySourceRefuses(t, c, "source-broken", broken, "project policy", "invalid TOML", "repair")
	// An error in one manifest cannot poison a different project or global-only read.
	policySourceDefaults(t, c, "source-healthy")
	policySourceDefaults(t, c, "")
	for path, want := range map[string][]byte{broken: bad, healthy: healthyBefore, owner: ownerBytes} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(want) {
			t.Errorf("policy read changed owned source %s: %v", path, err)
		}
	}
}

func TestPolicyCLIMissingAndValidSourcesKeepFirstRunDefaults(t *testing.T) {
	for _, ownerPresent := range []bool{false, true} {
		for _, projectPresent := range []bool{false, true} {
			t.Run(fmt.Sprintf("owner-valid=%v/project-valid=%v", ownerPresent, projectPresent), func(t *testing.T) {
				c := newPolicySourceCLI(t)
				manifest := policySourceProject(t, c, "first-run")
				// Register while valid, then model an optional missing project manifest.
				if !projectPresent {
					if err := os.Remove(manifest); err != nil {
						t.Fatal(err)
					}
				}
				owner := supportPath(c.home, "policy.toml")
				ownerBytes := []byte("# valid empty owner policy\n")
				if ownerPresent {
					if err := os.WriteFile(owner, ownerBytes, 0600); err != nil {
						t.Fatal(err)
					}
				}
				policySourceDefaults(t, c, "")
				policySourceDefaults(t, c, "first-run")
				if ownerPresent {
					got, err := os.ReadFile(owner)
					if err != nil || string(got) != string(ownerBytes) {
						t.Errorf("valid owner bytes changed: %v", err)
					}
				} else if _, err := os.Lstat(owner); !os.IsNotExist(err) {
					t.Errorf("missing owner read created source: %v", err)
				}
				if !projectPresent {
					if _, err := os.Lstat(manifest); !os.IsNotExist(err) {
						t.Errorf("missing project read created source: %v", err)
					}
				}
			})
		}
	}
}

func TestPolicyCLIUnreadableSourcesNameCauseAndRepair(t *testing.T) {
	for _, source := range []string{"owner", "project"} {
		t.Run(source, func(t *testing.T) {
			c := newPolicySourceCLI(t)
			manifest := policySourceProject(t, c, "unreadable-source")
			path, label, project := supportPath(c.home, "policy.toml"), "global policy", ""
			if source == "project" {
				path, label, project = manifest, "project policy", "unreadable-source"
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			// Directory-as-source is deterministic even for privileged test users;
			// mode-only chmod unreadability is not. No real support path is touched.
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			policySourceRefuses(t, c, project, path, label, "cannot be read", "repair")
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() {
				t.Errorf("unreadable source was removed/replaced: %v", err)
			}
		})
	}
}

func TestPolicyCLIUnavailableOwnerKeepsObservationAndOwnedRepairReachable(t *testing.T) {
	c := newPolicySourceCLI(t)
	// Status requires a registered source. Register owned, command-free state
	// before corrupting policy; the empty PATH still prevents vendor execution.
	policySourceProject(t, c, "observation-source")
	source := supportPath(c.home, "policy.toml")
	bad := []byte("allow = [\"unterminated\n")
	if err := os.WriteFile(source, bad, 0600); err != nil {
		t.Fatal(err)
	}
	policySourceRefuses(t, c, "", source, "global policy", "invalid TOML", "repair")

	out, diagnostic, code := policySourceRun(c, "status", "--json")
	if code != 0 {
		t.Fatalf("observation blocked by corrupt owner policy: status code=%d stderr=%q", code, diagnostic)
	}
	var status map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &status); err != nil {
		t.Fatalf("status not readable JSON: %v", err)
	}
	if status["sources"] == nil || status["summary"] == nil {
		t.Fatalf("status shape not delivered: %s", out)
	}

	out, diagnostic, code = policySourceRun(c, "doctor", "--json")
	// Doctor may report findings with exit 1; successful observation means its
	// structured report arrived, not that this scratch machine has no findings.
	if code != 0 && code != 1 {
		t.Fatalf("doctor did not complete its report: code=%d stderr=%q", code, diagnostic)
	}
	var doctor struct {
		Checked *int `json:"checked"`
	}
	if err := json.Unmarshal([]byte(out), &doctor); err != nil {
		t.Fatalf("doctor not readable JSON: %v (stderr=%q)", err, diagnostic)
	}
	if doctor.Checked == nil || *doctor.Checked != 1 {
		t.Fatalf("doctor did not inspect the owned fixture project: %s", out)
	}
	after, err := os.ReadFile(source)
	if err != nil || string(after) != string(bad) {
		t.Fatalf("observation changed malformed source: %v", err)
	}

	// This is an explicit fixture repair action, never automatic quarantine.
	// Moving owner policy aside removes its custom restrictions and restores
	// shipped defaults. Retain evidence and make that consequence explicit.
	backup := source + ".invalid-test-backup"
	if err := os.Rename(source, backup); err != nil {
		t.Fatal(err)
	}
	policySourceDefaults(t, c, "")
	if _, err := os.Lstat(source); !os.IsNotExist(err) {
		t.Errorf("default read recreated owner source: %v", err)
	}
	saved, err := os.ReadFile(backup)
	if err != nil || string(saved) != string(bad) {
		t.Errorf("owned repair backup lost: %v", err)
	}
}

// The human readout of a corrupt owner file keeps exit 1 and the stderr
// diagnostic, says the source is unavailable, and never lists shipped defaults
// as if they were the owner's rules (the file holds a deny and a git push lift).
func TestPolicyCLIHumanReadoutOfUnavailableSourceDoesNotMisstateRules(t *testing.T) {
	c := newPolicySourceCLI(t)
	policySourceProject(t, c, "readout-source")
	path := supportPath(c.home, "policy.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("deny = [\"terraform apply\"]\nunsafe_allow = [\"git push\"]\nallow = [\"unterminated\n")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"", "readout-source"} {
		args := []string{"policy", "ls"}
		if project != "" {
			args = append(args, project)
		}
		out, diagnostic, code := policySourceRun(c, args...)
		if code != 1 || !strings.HasPrefix(diagnostic, "commandem: ") || !strings.Contains(diagnostic, path) {
			t.Errorf("args=%v code=%d stderr=%q", args, code, diagnostic)
		}
		if !strings.Contains(out, "UNAVAILABLE  owner rules") {
			t.Errorf("args=%v readout lacks the unavailable source: %q", args, out)
		}
		for _, bogus := range []string{"Default-floor", "git push", "(floor)", "never (deny)"} {
			if strings.Contains(out, bogus) {
				t.Errorf("args=%v readout shows %q as the owner's rules: %q", args, bogus, out)
			}
		}
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(bad) {
		t.Errorf("corrupt owner bytes changed: %v", err)
	}
}
