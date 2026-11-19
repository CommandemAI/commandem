//go:build darwin || linux

package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentcapabilities"
	"github.com/CommandemAI/commandem/internal/providerparity"
	"golang.org/x/sys/unix"
)

type capabilityInspectionRequest753 struct {
	Scope         agentcapabilities.Scope         `json:"scope"`
	Capability    agentcapabilities.Capability    `json:"capability"`
	Qualification agentcapabilities.Qualification `json:"qualification"`
}

type capabilityInspectionResponse753 struct {
	Format        string                         `json:"format"`
	SchemaVersion int                            `json:"schema_version"`
	Mode          string                         `json:"mode"`
	Request       capabilityInspectionRequest753 `json:"request"`
	Declaration   agentcapabilities.Declaration  `json:"declaration"`
	Claim         agentcapabilities.Claim        `json:"claim"`
	Provenance    string                         `json:"provenance"`
	Authorization string                         `json:"authorization"`
}

type capabilityInspectionCLI753 struct {
	c                                            *cli
	support, tools, declarationPath, requestPath string
	declaration                                  agentcapabilities.Declaration
	request                                      capabilityInspectionRequest753
}

func newCapabilityInspectionCLI753(t *testing.T) capabilityInspectionCLI753 {
	t.Helper()
	c := newCLI(t)
	f := capabilityInspectionCLI753{c: c, support: filepath.Join(c.home, "support"), tools: filepath.Join(c.home, "tools"),
		declarationPath: filepath.Join(c.home, "selected-declaration.json"), requestPath: filepath.Join(c.home, "independent-request.json")}
	scope := agentcapabilities.Scope{Engine: "synthetic-engine", VendorVersion: "1.0.0", Transport: "fixture-stdio",
		ProtocolVersion: "1", AdapterRevision: "fixture-v1", Profile: "fixture-profile", Platform: "fixture-platform"}
	f.declaration = agentcapabilities.Declaration{SchemaVersion: 1, Scope: scope, Claims: []agentcapabilities.Claim{
		{Capability: agentcapabilities.Streaming, Level: providerparity.Supported, Detail: "Synthetic declared evidence, not operation authority.",
			Evidence: agentcapabilities.Evidence{Basis: agentcapabilities.Fixture, Reference: "fixture://never-open-this-reference",
				ArtifactSHA256: strings.Repeat("a", 64), Delivered: true}},
	}}
	f.request = capabilityInspectionRequest753{Scope: scope, Capability: agentcapabilities.Streaming, Qualification: agentcapabilities.FixtureQualification}
	f.save(t)
	if err := os.MkdirAll(f.tools, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "npm", "brew", "git", "open", "osascript", "ollama"} {
		path := filepath.Join(f.tools, tool)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"), 0700); err != nil {
			t.Fatal(err)
		}
		check := exec.Command("/bin/sh", "-c", `command -v "$1"`, "capability-inspection-path-check", tool)
		check.Env = []string{"HOME=" + c.home, "PATH=" + f.tools}
		out, err := check.Output()
		if err != nil || strings.TrimSpace(string(out)) != path {
			t.Fatal("provider tripwire is not available on the selected child PATH")
		}
	}
	return f
}

func (f capabilityInspectionCLI753) save(t *testing.T) {
	t.Helper()
	localAdapterWrite610(t, f.declarationPath, localAdapterJSON610(t, f.declaration))
	localAdapterWrite610(t, f.requestPath, localAdapterJSON610(t, f.request))
}

func (f capabilityInspectionCLI753) args() []string {
	return []string{"clis", "--inspect-capabilities", f.declarationPath, "--capability-request", f.requestPath, "--json"}
}

func (f capabilityInspectionCLI753) run(t *testing.T, input []byte, args ...string) (string, string, int) {
	t.Helper()
	return localAdapterRun610(t, f.c, []string{"PATH=" + f.tools, "COMMANDEM_HOME=" + f.support,
		"COMMANDEM_CLAUDE_BIN=" + filepath.Join(f.tools, "claude")}, input, args...)
}

func (f capabilityInspectionCLI753) requireUnchanged(t *testing.T, before map[string]collaborationFileModesEntry) {
	t.Helper()
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
		t.Fatal("capability inspection changed its selected inputs, private state or provider tripwire")
	}
}

// %q preserves raw string bytes, including invalid UTF-8, and escapes field
// separators. Sorted paths make the witness independent of map iteration.
func capabilityInspectionTreeHash753(tree map[string]collaborationFileModesEntry) string {
	paths := make([]string, 0, len(tree))
	for path := range tree {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	hash := sha256.New()
	for _, path := range paths {
		entry := tree[path]
		fmt.Fprintf(hash, "%q %o %d %q %q\n", path, entry.Mode, entry.ModTime, entry.Content, entry.Link)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func requireCapabilityInspectionResponse753(t *testing.T, f capabilityInspectionCLI753, out, diagnostics string, code int) {
	t.Helper()
	var response capabilityInspectionResponse753
	var envelope map[string]json.RawMessage
	if code != 0 || diagnostics != "" || json.Unmarshal([]byte(out), &response) != nil || json.Unmarshal([]byte(out), &envelope) != nil || len(envelope) != 8 {
		t.Fatal("actual capability inspection did not return its exact successful envelope", code)
	}
	if response.Format != "commandem.cli-capability-inspection" || response.SchemaVersion != 1 || response.Mode != "read_only" ||
		response.Authorization != "none" || response.Provenance != "caller_declared_evidence_not_authenticated" ||
		!reflect.DeepEqual(response.Declaration, f.declaration) || response.Claim != f.declaration.Claims[0] || response.Request != f.request {
		t.Fatal("actual CLI changed independent metadata or promoted caller provenance to operation authority")
	}
	t.Logf("real consumer delivered selected metadata: stdout_sha256=%x request_matches=true claim_matches=true authorization_none=true", sha256.Sum256([]byte(out)))
}

func requireCapabilityInspectionRefusal753(t *testing.T, out, diagnostics string, code, want int, category string) {
	t.Helper()
	if code != want || out != "" || diagnostics != "commandem: capability_inspect "+category+"\n" {
		t.Fatal("actual capability refusal was successful, partial, misclassified or exposed caller content", code, category)
	}
}

func TestClisCapabilityInspectionRealBinaryMetadata(t *testing.T) {
	t.Parallel()
	f := newCapabilityInspectionCLI753(t)
	before := collaborationFileModesTree(t, f.c.home)
	for _, source := range []string{"files", "declaration-stdin", "request-stdin"} {
		t.Run(source, func(t *testing.T) {
			args := f.args()
			var input []byte
			switch source {
			case "declaration-stdin":
				args[2], input = "-", localAdapterJSON610(t, f.declaration)
			case "request-stdin":
				args[4], input = "-", localAdapterJSON610(t, f.request)
			}
			out, diagnostics, code := f.run(t, input, args...)
			requireCapabilityInspectionResponse753(t, f, out, diagnostics, code)
			f.requireUnchanged(t, before)
		})
	}
	// Changing the explicitly selected metadata must be reflected in output;
	// neither the digest nor its reference is opened or authenticated here.
	f.declaration.Claims[0].Evidence.Reference = "fixture://changed-unopened-reference"
	f.declaration.Claims[0].Evidence.ArtifactSHA256 = strings.Repeat("b", 64)
	f.save(t)
	before = collaborationFileModesTree(t, f.c.home)
	out, diagnostics, code := f.run(t, nil, f.args()...)
	requireCapabilityInspectionResponse753(t, f, out, diagnostics, code)
	f.requireUnchanged(t, before)
	f.declaration.Claims[0].Evidence.Basis = agentcapabilities.Live
	f.request.Qualification = agentcapabilities.LiveQualification
	f.save(t)
	before = collaborationFileModesTree(t, f.c.home)
	out, diagnostics, code = f.run(t, nil, f.args()...)
	requireCapabilityInspectionResponse753(t, f, out, diagnostics, code)
	f.requireUnchanged(t, before)
}

func TestClisCapabilityInspectionIndependentScope(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"engine", "vendor_version", "transport", "protocol_version", "adapter_revision", "profile", "platform"} {
		t.Run(name, func(t *testing.T) {
			f := newCapabilityInspectionCLI753(t)
			fields := map[string]*string{"engine": &f.request.Scope.Engine, "vendor_version": &f.request.Scope.VendorVersion,
				"transport": &f.request.Scope.Transport, "protocol_version": &f.request.Scope.ProtocolVersion,
				"adapter_revision": &f.request.Scope.AdapterRevision, "profile": &f.request.Scope.Profile, "platform": &f.request.Scope.Platform}
			*fields[name] += "-different"
			if f.request.Scope.Validate() != nil || f.request.Scope == f.declaration.Scope {
				t.Fatal("independent scope control was not a valid differing request")
			}
			f.save(t)
			before := collaborationFileModesTree(t, f.c.home)
			raw := localAdapterJSON610(t, f.request)
			t.Logf("independent request delivered: changed_field=%s request_sha256=%x", name, sha256.Sum256(raw))
			out, diagnostics, code := f.run(t, nil, f.args()...)
			requireCapabilityInspectionRefusal753(t, out, diagnostics, code, 1, "scope_mismatch")
			f.requireUnchanged(t, before)
		})
	}
}

func TestClisCapabilityInspectionAdmissionRefusal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"fixture-to-live", "undeclared", "degraded", "unknown-grade", "invalid-unrelated-claim", "duplicate-declaration-key"} {
		t.Run(name, func(t *testing.T) {
			f := newCapabilityInspectionCLI753(t)
			category := "not_qualified"
			switch name {
			case "fixture-to-live":
				f.request.Qualification = agentcapabilities.LiveQualification
			case "undeclared":
				f.request.Capability, category = agentcapabilities.Images, "capability_undeclared"
			case "degraded":
				f.declaration.Claims[0].Level = providerparity.Degraded
			case "unknown-grade":
				f.declaration.Claims[0].Level = providerparity.Unknown
			case "invalid-unrelated-claim":
				f.declaration.Claims = append(f.declaration.Claims, agentcapabilities.Claim{Capability: agentcapabilities.Images, Level: providerparity.Supported, Detail: "Unqualified unrelated claim."})
				category = "declaration_invalid"
			case "duplicate-declaration-key":
				category = "declaration_invalid"
			}
			f.save(t)
			if name == "duplicate-declaration-key" {
				raw := localAdapterJSON610(t, f.declaration)
				raw = bytes.Replace(raw, []byte(`"schema_version":1`), []byte(`"schema_version":1,"schema_version":1`), 1)
				localAdapterWrite610(t, f.declarationPath, raw)
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, diagnostics, code := f.run(t, nil, f.args()...)
			requireCapabilityInspectionRefusal753(t, out, diagnostics, code, 1, category)
			f.requireUnchanged(t, before)
		})
	}
}

func TestClisCapabilityInspectionRequestAndInputRefusal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"duplicate-request", "escaped-duplicate", "unknown-key", "unknown-capability", "scope-null", "invalid-utf8", "surrogate", "trailing", "request-cap-plus-one", "declaration-cap-plus-one", "symlink", "fifo", "directory", "missing"} {
		t.Run(name, func(t *testing.T) {
			f := newCapabilityInspectionCLI753(t)
			raw := localAdapterJSON610(t, f.request)
			category, want := "request_invalid", 2
			switch name {
			case "duplicate-request":
				raw = bytes.Replace(raw, []byte(`"capability":"streaming"`), []byte(`"capability":"streaming","capability":"launch"`), 1)
			case "escaped-duplicate":
				raw = bytes.Replace(raw, []byte(`"capability":"streaming"`), []byte(`"capability":"streaming","\u0063apability":"launch"`), 1)
			case "unknown-key":
				raw = append([]byte(`{"private-request-key-canary":null,`), raw[1:]...)
			case "unknown-capability":
				raw = bytes.Replace(raw, []byte(`"capability":"streaming"`), []byte(`"capability":"private-capability-canary"`), 1)
			case "scope-null":
				raw = []byte(`{"scope":null,"capability":"streaming","qualification":"fixture"}`)
			case "invalid-utf8":
				raw = bytes.Replace(raw, []byte("synthetic-engine"), []byte{0xff}, 1)
			case "surrogate":
				raw = bytes.Replace(raw, []byte("synthetic-engine"), []byte(`\ud800`), 1)
			case "trailing":
				raw = append(raw, []byte(" {}")...)
			case "request-cap-plus-one":
				raw = append(bytes.Repeat([]byte(" "), 8193-len(raw)), raw...)
				category, want = "input_failed", 1
			case "declaration-cap-plus-one":
				localAdapterWrite610(t, f.declarationPath, bytes.Repeat([]byte(" "), agentcapabilities.MaxDeclarationBytes+1))
				category, want = "input_failed", 1
			case "symlink", "fifo", "directory", "missing":
				path := filepath.Join(f.c.home, "selected-special-input")
				var err error
				switch name {
				case "symlink":
					err = os.Symlink(f.requestPath, path)
				case "fifo":
					err = unix.Mkfifo(path, 0600)
				case "directory":
					err = os.Mkdir(path, 0700)
				}
				if err != nil {
					t.Fatal("could not deliver selected special input")
				}
				f.requestPath, category, want = path, "input_failed", 1
			}
			if name != "symlink" && name != "fifo" && name != "directory" && name != "missing" {
				localAdapterWrite610(t, f.requestPath, raw)
			}
			before := collaborationFileModesTree(t, f.c.home)
			// This tree observer reads regular files only. The FIFO also needs
			// its distinct type/identity treatment checked before invoking main.
			if name == "fifo" {
				pipeBefore, err := os.Lstat(f.requestPath)
				if err != nil || pipeBefore.Mode()&os.ModeNamedPipe == 0 {
					t.Fatal("nonblocking special-input treatment was not a FIFO")
				}
				out, diagnostics, code := f.run(t, nil, f.args()...)
				requireCapabilityInspectionRefusal753(t, out, diagnostics, code, want, category)
				after, err := os.Lstat(f.requestPath)
				if err != nil || !os.SameFile(pipeBefore, after) || pipeBefore.Mode() != after.Mode() || !pipeBefore.ModTime().Equal(after.ModTime()) {
					t.Fatal("selected FIFO changed")
				}
				f.requireUnchanged(t, before)
				return
			}
			out, diagnostics, code := f.run(t, nil, f.args()...)
			requireCapabilityInspectionRefusal753(t, out, diagnostics, code, want, category)
			f.requireUnchanged(t, before)
		})
	}
}

func TestClisCapabilityInspectionStartupPreservation(t *testing.T) {
	t.Parallel()
	// This fixture is demonstrably eligible for the real main's normal cleanup.
	opposite := newCapabilityInspectionCLI753(t)
	root := seedAbandonedAdapterFixture610(t, opposite.support)
	_, _, code := opposite.run(t, nil, "version")
	if code != 0 {
		t.Fatal("normal startup opposite did not complete")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("normal startup did not receive the abandoned-root treatment")
	}
	t.Log("opposite real main delivered normal abandoned-root cleanup")
	// An actual executable invocation must deliver the observer's opposite
	// event. Do this on a separate fixture so preservation has an absent event.
	tripwire := newCapabilityInspectionCLI753(t)
	command := exec.Command(filepath.Join(tripwire.tools, "claude"))
	command.Env = []string{"HOME=" + tripwire.c.home, "PATH=" + tripwire.tools}
	err := command.Run()
	var exit *exec.ExitError
	event, readErr := os.ReadFile(filepath.Join(tripwire.c.home, "provider-called"))
	if !errors.As(err, &exit) || exit.ExitCode() != 97 || readErr != nil || string(event) != "invoked\n" {
		t.Fatal("synthetic provider tripwire control did not deliver its distinct event and exit")
	}
	t.Log("provider tripwire opposite delivered: event_count=1 exit=97")
	for _, name := range []string{"success", "help", "mixed-flags", "request-only", "missing-input-flag", "missing-verb", "two-stdin"} {
		t.Run(name, func(t *testing.T) {
			f := newCapabilityInspectionCLI753(t)
			seedAbandonedAdapterFixture610(t, f.support)
			for _, path := range []string{filepath.Join(f.support, "settings.toml"), filepath.Join(f.c.home, "Library", "Application Support", "polaris", "settings.toml"), filepath.Join(f.c.home, ".env")} {
				localAdapterWrite610(t, path, []byte("PRIVATE_UNRELATED_STARTUP_CANARY_753\n"))
			}
			args := f.args()
			switch name {
			case "help":
				args = []string{"clis", "--inspect-capabilities=-", "--help"}
			case "mixed-flags":
				args = append(args, "--update=false")
			case "request-only":
				args = []string{"clis", "--capability-request=-", "--json"}
			case "missing-input-flag":
				args = []string{"clis", "--inspect-capabilities"}
			case "missing-verb":
				args = f.args()[1:]
			case "two-stdin":
				args[2], args[4] = "-", "-"
			}
			before := collaborationFileModesTree(t, f.c.home)
			out, diagnostics, code := f.run(t, []byte("PRIVATE_UNREAD_STDIN_CANARY_753"), args...)
			after := collaborationFileModesTree(t, f.c.home)
			t.Logf("startup child observed: exit=%d unchanged_tree=%t before_sha256=%s after_sha256=%s", code,
				reflect.DeepEqual(before, after), capabilityInspectionTreeHash753(before), capabilityInspectionTreeHash753(after))
			f.requireUnchanged(t, before)
			switch name {
			case "success":
				requireCapabilityInspectionResponse753(t, f, out, diagnostics, code)
			case "help":
				if code != 0 || diagnostics != "" || !strings.Contains(out, "not authenticated; no operation authorization") || strings.Contains(out, "PRIVATE_UNREAD") {
					t.Fatal("inspection help reached normal probes or private input")
				}
			default:
				requireCapabilityInspectionRefusal753(t, out, diagnostics, code, 2, "invalid_invocation")
			}
		})
	}
}
