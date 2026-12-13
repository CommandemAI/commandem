// Package e2e is polaris's end-to-end harness: it builds the REAL binary once
// and drives actual `polaris <verb>` commands in a fully isolated HOME, then
// asserts on stdout/stderr/exit code. The macOS binary uses a deterministic
// slot-resource sampler fixture. This is the layer the unit tests can't
// reach -- it proves the shipped binary actually parses flags, resolves
// projects, formats output, and exits correctly, rather than assuming the verb
// wiring is sound because the internal logic compiles.
//
// Every run gets its own temp HOME, so the support dir (registry, state),
// ~/.claude sessions, and triggers.toml are all hermetic -- a test can never
// see or mutate your real polaris state. The env is deliberately minimal (HOME
// + a controlled PATH and provider pins), so provider availability and embed
// config are deterministic.
//
// It runs in the normal `go test ./...` suite (and thus pre-commit): the binary
// build is cached by `go test` and only re-runs when the source actually
// changes -- which is exactly when an end-to-end check earns its keep.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/planningsync"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

var binPath string
var sharedGoCacheEnv []string

func TestMain(m *testing.M) {
	// The pinned local Codex/Grok fixture is this test executable, not another
	// CLI test run. Do not recursively rebuild commandem in the fixture's
	// empty/isolated HOME (Grok's own grokbin.EnvAt strips PATH down to the
	// binary's own dir + the OS basics, so "go build" below would fail
	// outright with "go: executable file not found in $PATH" if this guard
	// did not also cover it -- confirmed RED before adding
	// COMMANDEM_E2E_GROK_FIXTURE here).
	if os.Getenv("COMMANDEM_E2E_STEERING_PROVIDER") == "1" || os.Getenv("COMMANDEM_E2E_NOTE_PROVIDER") == "1" || os.Getenv("COMMANDEM_E2E_GROK_FIXTURE") == "1" || os.Getenv("COMMANDEM_E2E_MUSE_FIXTURE") == "1" {
		os.Exit(m.Run())
	}
	// Scrub GIT_* from the test process before anything runs. pre-commit
	// exports GIT_INDEX_FILE while hooks run; inherited, it corrupts the git
	// fixture repos AND makes the `go build` below (buildvcs stamping shells
	// `git` against the real repo) collide with pre-commit's own index lock.
	// This was the whole "fails only under pre-commit" flake class.
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if i := strings.IndexByte(kv, '='); i > 0 {
				os.Unsetenv(kv[:i])
			}
		}
	}
	// Resolve Go paths with the caller's HOME before fixture subprocesses
	// replace it. This also honors the explicit pins from the capped runner.
	cacheJSON, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: resolve shared Go caches:", err)
		os.Exit(1)
	}
	var caches struct{ GOCACHE, GOMODCACHE string }
	if err := json.Unmarshal(cacheJSON, &caches); err != nil || caches.GOCACHE == "" || caches.GOMODCACHE == "" {
		fmt.Fprintln(os.Stderr, "e2e: invalid shared Go cache settings")
		os.Exit(1)
	}
	sharedGoCacheEnv = []string{"GOCACHE=" + caches.GOCACHE, "GOMODCACHE=" + caches.GOMODCACHE}
	dir, err := os.MkdirTemp("", "polaris-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: mktemp:", err)
		os.Exit(1)
	}
	// Windows requires a recognized executable extension on the literal
	// path exec.Command is given -- "go build -o <path>" with an EXPLICIT
	// path (unlike its default package-name-inferred output) does not
	// auto-append ".exe" there, so every test's c.run (os/exec.Command on
	// this exact binPath) failed with "executable file not found in
	// %PATH%" even though the binary had built successfully. Found via a
	// native Windows ARM64 `go test` run, 2026-10-15.
	binName := "polaris"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath = filepath.Join(dir, binName)
	// commandem_testsupport compiles in the private support-root override for
	// the lane-control ledger; production builds (make install, release) never
	// pass it. TestE2EBinaryIsTestSupportBuilt pins this.
	buildArgs := []string{"build", "-tags", "commandem_testsupport", "-o", binPath}
	if runtime.GOOS == "darwin" {
		overlay, err := slotSamplerBuildOverlay(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e: slot sampler overlay:", err)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		buildArgs = append(buildArgs, "-overlay", overlay)
	}
	if runtime.GOOS != "darwin" && os.Getenv("COMMANDEM_E2E_PHASE_TRACE_DIR") != "" {
		overlay, err := writeCLIFixtureOverlay(dir, "internal/workbench/busy.go", func(s string) (string, error) { return s, nil })
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e: phase trace overlay:", err)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		buildArgs = append(buildArgs, "-overlay", overlay)
	}
	build := exec.Command("go", append(buildArgs, "github.com/CommandemAI/commandem/cmd/commandem")...)
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: build failed:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	// Make the test cache key on the sources of the binary just built (see
	// binaryinputs_test.go): a cached pass must not outlive a cmd/commandem change.
	collectInputsForMain()
	// Hermetic agent CLIs: stubs for every agent binary, so no test run
	// executes an installed one (see hermetic_path_test.go).
	if runtime.GOOS != "windows" {
		shim, err := setupHermeticShim(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e: hermetic shim:", err)
			os.RemoveAll(dir)
			os.Exit(1)
		}
		hermeticShimDir = shim
		// Absolute provider pins must also reach direct resolver calls and
		// subprocesses that inherit the test process environment.
		hermeticEnv := appendHermeticAgentPins([]string{"PATH=" + hermeticPATH()})
		for _, entry := range hermeticEnv {
			key, value, _ := strings.Cut(entry, "=")
			if err := os.Setenv(key, value); err != nil {
				fmt.Fprintln(os.Stderr, "e2e: install hermetic agent environment:", err)
				os.RemoveAll(dir)
				os.Exit(1)
			}
		}
	}
	// Opt-in site browser roots share one process-wide mock-keychain
	// Chrome launcher; see installSiteBrowserChrome.
	cleanupChrome := installSiteBrowserChrome()
	code := m.Run()
	cleanupChrome()
	os.RemoveAll(dir)
	os.Exit(code)
}

// cli is one isolated polaris environment.
type cli struct {
	t    *testing.T
	home string
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	readBinaryInputs()
	if runtime.GOOS == "linux" {
		return newCLIInVarTmp(t)
	}
	return &cli{t: t, home: t.TempDir()}
}

func newCLIInVarTmp(t *testing.T) *cli {
	t.Helper()
	home, err := os.MkdirTemp("/var/tmp", "commandem-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	return &cli{t: t, home: home}
}

// supportPath describes the native state layout for a CLI with only HOME
// supplied. It does not call the resolver in the parent test process, whose
// HOME and override environment deliberately differ from the child.
func supportPath(home string, parts ...string) string {
	base := filepath.Join(home, ".local", "share", "commandem")
	if runtime.GOOS == "darwin" {
		base = filepath.Join(home, "Library", "Application Support", "commandem")
	}
	return filepath.Join(append([]string{base}, parts...)...)
}

// baseEnv provides an isolated HOME, controlled PATH, and fake provider
// pins, plus (Windows only) USERPROFILE. os.UserHomeDir() --
// which Dir()/ExpandHome/CollapseHome all go through -- reads USERPROFILE
// on Windows, never HOME, so a subprocess given HOME alone could not
// resolve ANY home-relative path there at all ("could not resolve
// registry directory", confirmed via a native Windows ARM64 run,
// 2026-10-15): this is a real, separately-exec'd binary, not the test
// binary itself, so internal/support's testing.Testing()-gated HOME
// override (testguard.go's testHomeOverride) has no effect on it --
// home resolution failed outright in production code, not just test
// isolation.
func baseEnv(home string) []string {
	// COMMANDEM_NO_WEEK_BG: `week` would otherwise leave a detached background
	// refresh that can write after the test's temp HOME is cleaned up.
	// GH_TELEMETRY: gh can detach a sender that recreates device state after
	// its waited parent exits. Disable that writer without shadowing each
	// test's explicit gh fake or changing the product's telemetry choice.
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "COMMANDEM_NO_WEEK_BG=1",
		"GH_TELEMETRY=0",
		// Fixtures live under the temp HOME; scratch registrations are otherwise
		// (correctly) excluded from attention, which these cases are not about.
		"COMMANDEM_TEMP_ATTENTION=1",
		// The READY done-receipt check inspects the cwd's git branch, which
		// for these cases is the real checkout under test, not a fixture.
		"COMMANDEM_DONE_RECEIPT=off",
		// CFPreferences ignores HOME: point the menubar-defaults migration at a
		// throwaway domain, and mark the run so the real domain is refused.
		"COMMANDEM_APPPREFS_DOMAIN=com.scarcrux.commandem.e2e-throwaway", "COMMANDEM_E2E=1",
		// Slot state follows the real support dir unless told otherwise (a temp
		// HOME falls back to it), so e2e slot cases would share the live fleet's
		// slots and receipts. Keep them in the throwaway HOME's support dir.
		"COMMANDEM_SLOT_SUPPORT_DIR=" + supportPath(home),
		// The slot load hold (internal/buildslot, covered by its own tests)
		// keeps a `slot run` waiting while the machine's 1-minute load is high.
		// These cases test queueing, not the host's load, so a loaded build
		// machine must not stall their fixed deadlines.
		"COMMANDEM_SLOT_MAX_LOAD=off"}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+home)
	}
	// A runner with no kernel sandbox (the Linux test host) opts in to unconfined
	// capture for its disposable fixtures; the child binary refuses without it.
	// Only an explicit "1" from the outer environment passes through.
	if os.Getenv("COMMANDEM_UNCONFINED_CAPTURE") == "1" {
		env = append(env, "COMMANDEM_UNCONFINED_CAPTURE=1")
	}
	return appendHermeticAgentPins(append(env, sharedGoCacheEnv...))
}

// run executes the real binary with the harness environment and returns
// stdout, stderr, and exit code. Host settings and API keys are excluded.
func (c *cli) run(args ...string) (string, string, int) {
	return c.runStdin("", args...)
}

// runStdin is run with a stdin string (for verbs that read a patch, like
// `manifest --write`).
func (c *cli) runStdin(stdin string, args ...string) (string, string, int) {
	c.t.Helper()
	readBinaryInputs()
	cmd := exec.Command(binPath, args...)
	cmd.Env = baseEnv(c.home)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		c.t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// runEnv is run with extra env vars appended to the minimal HOME+PATH base
// (e.g. EDITOR for `prefs --edit`).
func (c *cli) runEnv(extra []string, args ...string) (string, string, int) {
	c.t.Helper()
	return c.runEnvBinary(binPath, extra, args...)
}

func (c *cli) runEnvBinary(binary string, extra []string, args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = append(baseEnv(c.home), extra...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		c.t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// runInDir is run with the subprocess's working directory set to dir (for
// a test that passes a RELATIVE path on the command line) -- otherwise
// identical to run.
func (c *cli) runInDir(dir string, args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Dir = dir
	cmd.Env = baseEnv(c.home)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		c.t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errb.String(), code
}

// gitRepo creates a git repo under ~/Code/<name> with a commandem.toml and a
// source file, then registers it via the real `polaris add`. Returns the path.
func (c *cli) gitRepo(name string) string {
	c.t.Helper()
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	writeF(c.t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf("name = %q\n", name))
	writeF(c.t, filepath.Join(dir, "main.go"),
		"package main\n// the agent single-flight lock serializes concurrent runs with a mutex\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			c.t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		c.t.Fatalf("add %s exited %d: %s", name, code, stderr)
	}
	return dir
}

func TestPlanningSyncContract(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("sync", "planning", "--json")
	if code != 0 {
		t.Fatalf("sync planning exit %d: %s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("sync planning wrote stderr on success: %s", stderr)
	}
	var response struct {
		SchemaVersion int                          `json:"schema_version"`
		Action        planningsync.SurfaceAction   `json:"action"`
		PlanningSync  planningsync.SurfaceSnapshot `json:"planning_sync"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatalf("decode sync planning JSON: %v\n%s", err, out)
	}
	if response.SchemaVersion != planningsync.SurfaceSchemaVersion || response.PlanningSync.Capability != "planning_sync" {
		t.Fatalf("unexpected planning-sync identity: %#v", response)
	}
	if response.PlanningSync.Bindings == nil || response.PlanningSync.Health == nil || response.PlanningSync.Conflicts == nil || response.PlanningSync.Receipts == nil {
		t.Fatalf("empty runtime collections decoded as nil: %#v", response.PlanningSync)
	}
	available := map[planningsync.SurfaceAction]bool{}
	for _, item := range response.PlanningSync.Availability {
		available[item.Action] = item.Available
	}
	for _, action := range []planningsync.SurfaceAction{planningsync.SurfaceBindings, planningsync.SurfacePreview, planningsync.SurfaceApply, planningsync.SurfacePull, planningsync.SurfaceHealth, planningsync.SurfaceConflicts, planningsync.SurfaceReceipts} {
		if !available[action] {
			t.Fatalf("shared runtime surface %s unavailable: %#v", action, available)
		}
	}
}

func TestPlanningSyncDurableReviewLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	binding := planningsync.Binding{ID: "binding-1", Connection: planningsync.ConnectionRef{Provider: "fake", Account: "work", Profile: "default"}, LocalProject: "project-1", RemoteContainer: "private-board", Direction: planningsync.DirectionBidirectional, Authority: planningsync.AuthorityLocalPrimary, Mapping: planningsync.MappingProfile{Version: "mapping-1", Kinds: map[planningsync.ObjectKind]planningsync.KindMapping{planningsync.KindMission: {RemoteKind: "work_item", ProjectionMode: planningsync.ProjectionObject, Fields: map[planningsync.Field]string{planningsync.FieldTitle: "title"}}}}}
	caps := planningsync.Capabilities{Provider: "fake", EvidenceRevision: "caps-1", Kinds: map[planningsync.ObjectKind]planningsync.KindCapability{planningsync.KindMission: {RemoteKinds: []string{"work_item"}, ProjectionModes: []planningsync.ProjectionMode{planningsync.ProjectionObject}, Operations: []planningsync.Operation{planningsync.OperationUpdate}, WritableFields: []string{"title"}, PrivateResources: collabsync.Capability{Support: collabsync.SupportSupported}}}}
	setup := planningsync.SaveBindingRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Setup: planningsync.BindingSetup{Binding: binding, Capabilities: caps, Credential: collabsync.CredentialReference{Profile: "default", Reference: "PLANNING_TEST_KEY"}, SyncPosture: planningsync.SyncPostureBound}}
	setupPath := filepath.Join(c.home, "setup.json")
	writeJSONFile(t, setupPath, setup)
	if _, stderr, code := c.run("sync", "planning", "--save-binding", setupPath, "--json"); code != 0 {
		t.Fatalf("save binding exit %d: %s", code, stderr)
	}
	source := planningsync.PlanningObject{Ref: planningsync.ObjectRef{Project: "project-1", Kind: planningsync.KindMission, ID: "m-1"}, Revision: "local-1", Fields: map[planningsync.Field]string{planningsync.FieldTitle: "Private mission"}}
	preview, err := planningsync.PreviewProjection(source, binding, caps, planningsync.OperationUpdate)
	if err != nil {
		t.Fatal(err)
	}
	review, err := planningsync.ReviewOutbound(preview, planningsync.PrivacyReviewInput{SyncPosture: planningsync.SyncPostureBound, ProjectPolicy: privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential}, ProviderPosture: privacy.StatusLocal, SourceVisibility: collabsync.VisibilityPrivate, DestinationVisibility: collabsync.VisibilityPrivate})
	if err != nil || !review.Allowed {
		t.Fatalf("review=%#v err=%v", review, err)
	}
	reviewPath := filepath.Join(c.home, "review.json")
	writeJSONFile(t, reviewPath, planningsync.SaveReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, Preview: preview, Review: review, ApprovedDigest: review.Digest})
	out, stderr, code := c.run("sync", "planning", "--save-review", reviewPath, "--json")
	if code != 0 {
		t.Fatalf("save review exit %d: %s", code, stderr)
	}
	var saved struct {
		Review collabsync.CapabilityReview `json:"review"`
	}
	if err := json.Unmarshal([]byte(out), &saved); err != nil || saved.Review.ID == "" {
		t.Fatalf("decode saved review: %v\n%s", err, out)
	}
	enqueuePath := filepath.Join(c.home, "enqueue.json")
	writeJSONFile(t, enqueuePath, planningsync.EnqueueReviewRequest{SchemaVersion: planningsync.SurfaceSchemaVersion, ReviewID: saved.Review.ID, ApprovedDigest: review.Digest})
	first, stderr, code := c.run("sync", "planning", "--enqueue-review", enqueuePath, "--json")
	if code != 0 {
		t.Fatalf("enqueue exit %d: %s", code, stderr)
	}
	second, stderr, code := c.run("sync", "planning", "--enqueue-review", enqueuePath, "--json")
	if code != 0 {
		t.Fatalf("enqueue replay exit %d: %s", code, stderr)
	}
	var firstResponse, secondResponse struct {
		Queued  collabsync.CapabilityOperation `json:"queued"`
		Created bool                           `json:"created"`
	}
	if json.Unmarshal([]byte(first), &firstResponse) != nil || json.Unmarshal([]byte(second), &secondResponse) != nil || !firstResponse.Created || secondResponse.Created || firstResponse.Queued.ID == "" || firstResponse.Queued.ID != secondResponse.Queued.ID || firstResponse.Queued.IdempotencyKey != secondResponse.Queued.IdempotencyKey {
		t.Fatalf("non-idempotent enqueue:\nfirst=%s\nsecond=%s", first, second)
	}
}

func writeJSONFile(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	writeF(t, path, string(raw))
}

func TestPrivacyScanUsesCurrentManifestAndDoesNotLeakMatches(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("privacy-demo")
	manifest := "name = \"privacy-demo\"\n\n[privacy]\nclassification = \"confidential\"\nrestricted_paths = [\"private/**\"]\n"
	writeF(t, filepath.Join(dir, "commandem.toml"), manifest)
	if err := os.Mkdir(filepath.Join(dir, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	secret := "AKIA" + "1234567890ABCDEF"
	writeF(t, filepath.Join(dir, "private", "record.txt"), "contact=user@example.test\nkey="+secret+"\n")

	out, stderr, code := c.run("privacy", "scan", "privacy-demo", "--path", "private/record.txt", "--json")
	if code != 0 {
		t.Fatalf("privacy scan exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"classification": "confidential"`) || !strings.Contains(out, `"restricted_context": true`) || !strings.Contains(out, `"credential": 1`) {
		t.Fatalf("privacy result missing policy/findings:\n%s", out)
	}
	if strings.Contains(out, secret) || strings.Contains(out, "user@example.test") {
		t.Fatalf("privacy result leaked matched content:\n%s", out)
	}
}

func TestPrivacyEvaluatePreviewsModeAndRetentionCapability(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("privacy-mode-demo")

	out, stderr, code := c.run("privacy", "evaluate", "privacy-mode-demo", "--agent", "codex", "--mode", "incognito", "--json")
	if code != 3 {
		t.Fatalf("incognito Codex preview exit %d, want blocked 3: %s\n%s", code, stderr, out)
	}
	var result struct {
		PrivacyMode string `json:"privacy_mode"`
		Retention   struct {
			Provider string `json:"provider"`
			Level    string `json:"level"`
			Reason   string `json:"reason"`
		} `json:"retention"`
		Unknowns      []string `json:"unknowns"`
		ModeDecisions map[string]struct {
			Decision string `json:"decision"`
		} `json:"mode_decisions"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.PrivacyMode != "incognito" || result.Retention.Provider != "codex" || result.Retention.Level != "unsupported" || !strings.Contains(result.Retention.Reason, "--ephemeral") {
		t.Fatalf("incomplete retention preview: %+v", result)
	}
	if !slices.Contains(result.Unknowns, "provider_ephemeral_retention_unverified") || !slices.Contains(result.Unknowns, "provider_native_workspace_reads_not_fully_observable") {
		t.Fatalf("preview omitted explicit unknowns: %+v", result.Unknowns)
	}
	if result.ModeDecisions["standard"].Decision != "allow" || result.ModeDecisions["strict"].Decision != "block" {
		t.Fatalf("preview omitted independently recoverable mode decisions: %+v", result.ModeDecisions)
	}

	_, stderr, code = c.run("privacy", "evaluate", "privacy-mode-demo", "--agent", "codex", "--mode", "optimistic", "--json")
	if code != 2 || !strings.Contains(stderr, "invalid privacy mode") {
		t.Fatalf("invalid mode exit=%d stderr=%q", code, stderr)
	}
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// seedClaudeSession writes a synthetic claude transcript for workingDir into the
// isolated ~/.claude/projects, so trace/import/sessions have real data to read.
func (c *cli) seedClaudeSession(workingDir, id string) {
	c.t.Helper()
	enc := nonAlnum.ReplaceAllString(workingDir, "-")
	dir := filepath.Join(c.home, ".claude", "projects", enc)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	lines := []string{
		`{"type":"ai-title","title":"run the tests"}`,
		`{"type":"user","cwd":"` + workingDir + `","timestamp":"2026-06-25T10:00:00Z","uuid":"u1","message":{"role":"user","content":"please run the tests"}}`,
		`{"type":"assistant","timestamp":"2026-06-25T10:00:01Z","uuid":"a1","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"user","timestamp":"2026-06-25T10:00:03Z","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":false}]}}`,
	}
	writeF(c.t, filepath.Join(dir, id+".jsonl"), strings.Join(lines, "\n")+"\n")
}

// seedCodexSession writes a synthetic codex rollout for workingDir into the
// isolated ~/.codex/sessions tree, so chatsearch's cross-engine path has real
// codex data to find.
func (c *cli) seedCodexSession(workingDir, id string) {
	c.t.Helper()
	dir := filepath.Join(c.home, ".codex", "sessions", "2026", "06", "25")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	lines := []string{
		`{"timestamp":"2026-06-25T10:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"` + workingDir + `"}}`,
		`{"timestamp":"2026-06-25T10:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"investigate the codex retry logic"}}`,
		`{"timestamp":"2026-06-25T10:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"the codex path retries thrice"}}`,
	}
	writeF(c.t, filepath.Join(dir, "rollout-"+id+".jsonl"), strings.Join(lines, "\n")+"\n")
}

func writeF(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --- the actual end-to-end checks ---

func TestHelpAndUnknownVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("--help")
	if code != 0 {
		t.Fatalf("--help exit %d", code)
	}
	for _, want := range []string{"Status", "Dispatch", "Agent runtime", "orchestrate", "trace"} {
		if !strings.Contains(out, want) {
			t.Errorf("--help missing %q", want)
		}
	}
	if _, _, code := c.run("definitely-not-a-verb"); code != 2 {
		t.Errorf("unknown verb exit = %d, want 2", code)
	}
}

func TestVersionAndEmptyRegistry(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	if out, _, code := c.run("version"); code != 0 || !strings.Contains(strings.ToLower(out), "commandem") {
		t.Errorf("version exit %d out=%q", code, out)
	}
	// projects on a fresh HOME: no registry, must not crash.
	if _, _, code := c.run("projects"); code != 0 && code != 1 {
		t.Errorf("empty projects exit = %d, want 0 or 1 (clean)", code)
	}
}

func TestAddAndProjects(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	out, _, code := c.run("projects")
	if code != 0 {
		t.Fatalf("projects exit %d", code)
	}
	if !strings.Contains(out, "alpha") {
		t.Errorf("projects did not list the registered repo:\n%s", out)
	}
}

func TestStatusSince(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// --since reads the durable logs (history/receipts), not the registry, so a
	// fresh HOME has nothing to report -- and must NOT error.
	out, _, code := c.run("status", "--since", "24h")
	if code != 0 {
		t.Fatalf("status --since exit %d: %s", code, out)
	}
	if !strings.Contains(out, "No changes") {
		t.Errorf("status --since on a fresh HOME should report no changes:\n%s", out)
	}
}

func TestStatusRuns(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("status"); code != 0 {
		t.Errorf("status exit %d: %s", code, stderr)
	}
	// --json must be a parseable object.
	out, _, code := c.run("status", "--json")
	if code != 0 {
		t.Fatalf("status --json exit %d", code)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("status --json not valid JSON: %v", err)
	}
}

// TestStalledAndNudge drives the stalled-session surface end to end: the
// observation verb's --json contract and the nudge verb's honest boundary (it
// refuses a session polaris does not own, never injecting).
func TestStalledAndNudge(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// stalled --json is an object with a "stalled" ARRAY (never null), empty in
	// a hermetic env with no claude sessions.
	out, _, code := c.run("stalled", "--json")
	if code != 0 {
		t.Fatalf("stalled --json exit %d:\n%s", code, out)
	}
	var v struct {
		Count   int   `json:"count"`
		Stalled []any `json:"stalled"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("stalled --json invalid: %v\n%s", err, out)
	}
	if v.Stalled == nil {
		t.Errorf("stalled --json: 'stalled' must be [] not null:\n%s", out)
	}

	// nudge on a project with no polaris-owned session refuses cleanly (exit 1)
	// and points at `polaris chat` -- it never injects into an unowned session.
	out, stderr, code := c.run("nudge", "alpha", "--yes")
	if code != 1 {
		t.Errorf("nudge with no owned session: exit %d, want 1\nout=%s\nerr=%s", code, out, stderr)
	}
	if !strings.Contains(stderr, "chat") {
		t.Errorf("nudge refusal should point at `polaris chat`:\n%s", stderr)
	}

	// nudge with no args is a usage error (exit 2).
	if _, _, code := c.run("nudge"); code != 2 {
		t.Errorf("nudge no-args exit %d, want 2", code)
	}
}

// TestBoardAndTell drives the cross-project message board end to end: post an
// addressed note from one repo to another, read the recipient's thread, confirm
// unread accounting excludes the sender's own posts, and mark-read clears it.
func TestBoardAndTell(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")

	// A fresh board is empty (not an error).
	out, _, code := c.run("board")
	if code != 0 || !strings.Contains(out, "No messages") {
		t.Fatalf("empty board: exit %d\n%s", code, out)
	}

	// Post a handoff alpha -> beta (explicit --from; the test cwd is outside any
	// repo so cwd-inference would find nothing).
	if out, stderr, code := c.run("tell", "beta", "the checker API changed", "--from", "alpha", "--kind", "handoff"); code != 0 {
		t.Fatalf("tell exit %d\nout=%s\nerr=%s", code, out, stderr)
	}

	// beta's thread shows it, as unread, with its work-context header.
	out, _, code = c.run("board", "beta", "--json")
	if code != 0 {
		t.Fatalf("board beta --json exit %d\n%s", code, out)
	}
	var got struct {
		Scope    string `json:"scope"`
		Messages []struct {
			From, To, Kind, Body string
			Read                 bool
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("board --json invalid: %v\n%s", err, out)
	}
	if got.Scope != "beta" || len(got.Messages) != 1 {
		t.Fatalf("beta thread: scope=%q msgs=%d\n%s", got.Scope, len(got.Messages), out)
	}
	m := got.Messages[0]
	if m.From != "alpha" || m.To != "beta" || m.Kind != "handoff" || m.Read {
		t.Errorf("unexpected message: %+v", m)
	}

	// Unread accounting: beta has 1 unread; alpha (the sender) has 0.
	if out, _, _ := c.run("board", "beta", "--unread", "--json"); !strings.Contains(out, `"body": "the checker API changed"`) {
		t.Errorf("beta unread should carry the note:\n%s", out)
	}
	if out, _, _ := c.run("board", "alpha", "--unread", "--json"); !strings.Contains(out, `"messages": []`) {
		t.Errorf("sender must not see its own post as unread:\n%s", out)
	}

	// The JSON contract returns the exact unread identities it durably marks;
	// Home uses those identities to update its cached rows after Clear all.
	out, _, code = c.run("board", "beta", "--unread", "--mark-read", "--json")
	if code != 0 || !strings.Contains(out, `"body": "the checker API changed"`) {
		t.Errorf("unread mark-read JSON: exit %d\n%s", code, out)
	}
	if out, _, _ := c.run("board", "beta", "--unread"); !strings.Contains(out, "No unread") {
		t.Errorf("after mark-read beta should have no unread:\n%s", out)
	}

	// A project can't post to itself; a bad kind is a usage error.
	if _, _, code := c.run("tell", "alpha", "hi", "--from", "alpha"); code != 2 {
		t.Errorf("self-post should be a usage error (exit 2)")
	}
	if _, _, code := c.run("tell", "beta", "hi", "--from", "alpha", "--kind", "bogus"); code != 2 {
		t.Errorf("bad kind should be a usage error (exit 2)")
	}
}

// TestAgentsRename drives the subagent rename end to end: a .claude/agents file
// is renamed (file + `name:` frontmatter) in one command, prose preserved -- how
// the Computer orchestrator gets a name of the user's choosing.
func TestAgentsRename(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	agentsDir := filepath.Join(repo, ".claude", "agents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: computer\ndescription: the fleet orchestrator\nmodel: claude-opus-4-8\n---\n\nYou are the orchestrator. Do not touch this prose.\n"
	if err := os.WriteFile(filepath.Join(agentsDir, "computer.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := c.run("agents", "alpha", "--rename", "computer", "--to", "HAL 9000")
	if code != 0 {
		t.Fatalf("rename exit %d\nout=%s\nerr=%s", code, out, stderr)
	}
	// The file moved to the normalized name and the old one is gone.
	if _, err := os.Stat(filepath.Join(agentsDir, "hal-9000.md")); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "computer.md")); !os.IsNotExist(err) {
		t.Error("old agent file should be gone after rename")
	}
	data, _ := os.ReadFile(filepath.Join(agentsDir, "hal-9000.md"))
	s := string(data)
	if !strings.Contains(s, "name: hal-9000") {
		t.Errorf("frontmatter name not rewritten:\n%s", s)
	}
	if !strings.Contains(s, "Do not touch this prose.") ||
		!strings.Contains(s, "description: the fleet orchestrator") {
		t.Errorf("prose/other frontmatter must be preserved:\n%s", s)
	}

	// Renaming a nonexistent agent fails cleanly (exit 1).
	if _, _, code := c.run("agents", "alpha", "--rename", "nope", "--to", "x"); code != 1 {
		t.Errorf("renaming a missing agent should exit 1, got %d", code)
	}
	// --rename without --to is a usage error (exit 2).
	if _, _, code := c.run("agents", "alpha", "--rename", "hal-9000"); code != 2 {
		t.Errorf("--rename without --to should exit 2, got %d", code)
	}
}

// Unknown providers fail; Gemini owns validation of cached login or API keys.
func TestChatAgentGating(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// Unknown agent -> usage error, never spawns anything.
	if _, _, code := c.run("chat", "--agent", "bogus", "alpha"); code != 2 {
		t.Errorf("chat --agent bogus: exit %d, want 2", code)
	}
	// A keyless Gemini proxy can become ready without a model request.
	// COMMANDEM_NO_DOTENV=1 guarantees no .env supplies a key regardless of cwd.
	out, stderr, code := c.runEnv([]string{"COMMANDEM_NO_DOTENV=1"}, "chat", "--agent", "gemini", "alpha")
	if code != 0 {
		t.Fatalf("chat --agent gemini (no key): exit %d, want 0\nout=%s\nerr=%s", code, out, stderr)
	}
	if !strings.Contains(out, `"event":"ready"`) {
		t.Errorf("keyless Gemini should reach ready: %s", out)
	}
}

// TestEnvVerb covers the .env trust verb's empty states + JSON contract on a
// fresh HOME (the trust round-trip is unit-tested in internal/support).
func TestEnvVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// --list on a fresh HOME: no trusted dirs, exit 0.
	if out, _, code := c.run("env", "--list"); code != 0 || !strings.Contains(out, "No trusted") {
		t.Errorf("env --list on fresh HOME: exit %d\n%s", code, out)
	}
	// --json is a parseable object.
	out, _, code := c.run("env", "--json")
	if code != 0 {
		t.Fatalf("env --json exit %d:\n%s", code, out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("env --json not valid JSON: %v\n%s", err, out)
	}
}

// TestNewListTemplates: `new --list` shows built-ins + the curated GitHub
// starters + the general owner/repo syntax (the fetch itself is unit-tested in
// internal/scaffold; e2e stays offline).
func TestNewListTemplates(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("new", "--list")
	if code != 0 {
		t.Fatalf("new --list exit %d:\n%s", code, out)
	}
	for _, want := range []string{"Built-in templates", "go", "GitHub starters", "astro", "owner/repo"} {
		if !strings.Contains(out, want) {
			t.Errorf("new --list missing %q:\n%s", want, out)
		}
	}
}

func TestRecipe(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	_ = repo

	out, _, code := c.run("recipe", "ls")
	if code != 0 || !strings.Contains(out, "review-diff") {
		t.Fatalf("recipe ls exit %d, missing builtins:\n%s", code, out)
	}
	// Grouped: analysis recipes under one header, starter blueprints under the
	// other (starters second).
	ai := strings.Index(out, "Analysis (run against an existing project)")
	si := strings.Index(out, "Starters (build a new project type)")
	if ai < 0 || si < 0 || si < ai {
		t.Errorf("recipe ls should group analysis then starters:\n%s", out)
	}
	if !strings.Contains(out, "site-landing") {
		t.Errorf("recipe ls missing the starter blueprints:\n%s", out)
	}
	// run renders the template with the project name substituted.
	out, _, code = c.run("recipe", "run", "review-diff", "alpha")
	if code != 0 {
		t.Fatalf("recipe run exit %d", code)
	}
	if !strings.Contains(out, "alpha") {
		t.Errorf("recipe run did not substitute the project:\n%s", out)
	}

	// FLEET-BROADCAST dry-run: `recipe run <name> --all` plans a per-project
	// dispatch through the guarded fan-out (no --execute => nothing runs).
	// --force bypasses the health gate so the bare test repo is included.
	out, _, code = c.run("recipe", "run", "review-diff", "--all", "--force")
	if code != 0 {
		t.Fatalf("recipe run --all (dry-run) exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "recipe: review-diff") || !strings.Contains(out, "alpha") {
		t.Errorf("recipe broadcast dry-run should name the recipe + the target:\n%s", out)
	}
	// The JSON envelope carries the broadcast descriptor (kind/label), not a goal.
	out, _, code = c.run("recipe", "run", "review-diff", "--all", "--force", "--json")
	if code != 0 {
		t.Fatalf("recipe run --all --json exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, `"kind": "recipe"`) || !strings.Contains(out, `"dry_run": true`) {
		t.Errorf("recipe broadcast --json missing kind/dry_run:\n%s", out)
	}
}

// TestManifestReadWrite drives the convention editor's CLI backend end to
// end: read the fields as JSON, apply a patch from stdin, confirm it landed.
func TestManifestReadWrite(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // writes commandem.toml with name = "alpha"

	// Read (JSON).
	out, _, code := c.run("manifest", "alpha", "--json")
	if code != 0 || !strings.Contains(out, `"manifest"`) {
		t.Fatalf("manifest --json exit %d:\n%s", code, out)
	}

	// Write a patch from stdin, then confirm it round-trips.
	patch := `{"check_command":"go test ./...","tags":["go"]}`
	out, stderr, code := c.runStdin(patch, "manifest", "alpha", "--write", "--json")
	if code != 0 {
		t.Fatalf("manifest --write exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "go test ./...") {
		t.Errorf("write echo missing new check_command:\n%s", out)
	}
	out, _, _ = c.run("manifest", "alpha")
	if !strings.Contains(out, "periodic") || !strings.Contains(out, "go test ./...") {
		t.Errorf("manifest did not persist the patch:\n%s", out)
	}
}

// TestPRVerbValidation exercises the PR verbs' argument contracts (which run
// before any gh call), so they're covered without a GitHub remote.
func TestPRVerbValidation(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// `pr` needs --number.
	if _, _, code := c.run("pr", "alpha"); code != 2 {
		t.Errorf("pr with no --number: want exit 2, got %d", code)
	}
	// A bad --post mode is rejected before gh.
	if _, _, code := c.run("review", "alpha", "--pr", "1", "--post", "bogus"); code != 2 {
		t.Errorf("review --post bogus: want exit 2, got %d", code)
	}
	// --pr with no pattern can't locate a repo.
	if _, _, code := c.run("review", "--pr", "1"); code != 2 {
		t.Errorf("review --pr with no pattern: want exit 2, got %d", code)
	}
	// --post without --pr is refused.
	if _, _, code := c.run("review", "alpha", "--range", "a..b", "--post", "approve"); code != 2 {
		t.Errorf("review --post without --pr: want exit 2, got %d", code)
	}
}

func TestRouteDeterministic(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	// Disable the other CLI-backed routes with fail-closed missing pins.
	// Gemini requires an API key, and this fixture supplies none.
	fake := filepath.Join(c.home, "claude")
	writeF(t, fake, "#!/bin/sh\nexit 99\n")
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(c.home, "missing-agent")
	out, _, code := c.runEnv([]string{
		"COMMANDEM_CLAUDE_BIN=" + fake,
		"COMMANDEM_CODEX_BIN=" + missing,
		"COMMANDEM_ANTIGRAVITY_BIN=" + missing,
	}, "route", "--json", "review the agent runtime for races")
	if code != 0 {
		t.Fatalf("route --json exit %d:\n%s", code, out)
	}
	var v struct {
		Chosen    string `json:"chosen"`
		Providers []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("route --json invalid: %v\n%s", err, out)
	}
	if len(v.Providers) < 1 {
		t.Error("route reported no providers")
	}
	if v.Chosen != "claude" {
		t.Errorf("chosen = %q, want claude (only available provider in the minimal env)", v.Chosen)
	}
}

func TestContextRetrieval(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha") // main.go mentions "single-flight lock ... mutex ... concurrent"
	out, _, code := c.run("context", "alpha", "concurrent mutex lock", "-k", "3")
	if code != 0 {
		t.Fatalf("context exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "main.go") {
		t.Errorf("context did not retrieve the relevant file:\n%s", out)
	}
}

func TestSuggestFromHistory(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	c.seedClaudeSession(repo, "sess-alpha")

	// Retrieval surfaces the developer's own prior prompt.
	out, _, code := c.run("suggest", "alpha")
	if code != 0 {
		t.Fatalf("suggest exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "please run the tests") {
		t.Errorf("suggest did not surface the prior prompt:\n%s", out)
	}

	// --json shape the chat pane decodes.
	out, _, code = c.run("suggest", "alpha", "--json", "-n", "3")
	if code != 0 {
		t.Fatalf("suggest --json exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, `"suggestions"`) || !strings.Contains(out, "please run the tests") {
		t.Errorf("suggest --json missing expected shape:\n%s", out)
	}

	// A project with no history: graceful (exit 0), points at --generate.
	c.gitRepo("bravo")
	out, _, code = c.run("suggest", "bravo")
	if code != 0 || !strings.Contains(out, "--generate") {
		t.Fatalf("suggest (no history) exit %d:\n%s", code, out)
	}
}

func TestTraceAndImport(t *testing.T) {
	t.Parallel()
	newFixture := newCLI
	// Import ignores projects under /tmp and /private/tmp.
	if runtime.GOOS == "darwin" {
		newFixture = newCLIInVarTmp
	}
	c := newFixture(t)
	repo := c.gitRepo("alpha")
	c.seedClaudeSession(repo, "sess-alpha")
	c.seedCodexSession(repo, "sess-codex")

	// trace the registered project's seeded session.
	out, _, code := c.run("trace", "alpha")
	if code != 0 {
		t.Fatalf("trace exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "Bash") || !strings.Contains(out, "go test") {
		t.Errorf("trace did not reconstruct the tool timeline:\n%s", out)
	}

	// Provider/Profile identity and fidelity survive the CLI boundary. Codex
	// has message turns here, but no normalized tool/result evidence; the JSON
	// must say unavailable rather than presenting zero successful tool calls.
	out, _, code = c.run("trace", "alpha", "--agent", "codex", "--account", "default", "--session", "sess-codex", "--json")
	if code != 0 {
		t.Fatalf("Codex trace exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, `"provider": "codex"`) || !strings.Contains(out, `"profile": "default"`) ||
		!strings.Contains(out, `"session_id": "sess-codex"`) || !strings.Contains(out, `"tools": "unavailable"`) ||
		!strings.Contains(out, "investigate the codex retry logic") {
		t.Errorf("Codex trace lost identity, fidelity, or messages:\n%s", out)
	}

	// import: seed a session for an UNREGISTERED dir -> import should offer it.
	unreg := filepath.Join(c.home, "Code", "bravo")
	if err := os.MkdirAll(unreg, 0o755); err != nil {
		t.Fatal(err)
	}
	c.seedClaudeSession(unreg, "sess-bravo")
	out, _, code = c.run("import")
	if code != 0 {
		t.Fatalf("import exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "bravo") {
		t.Errorf("import did not discover the unregistered project:\n%s", out)
	}
}

func TestTriggersLifecycle(t *testing.T) {
	c := newCLI(t)
	// No config -> a helpful hint, exit 0 (this path needs no project source).
	if out, _, code := c.run("triggers"); code != 0 || !strings.Contains(out, "--init") {
		t.Fatalf("triggers (empty) exit %d:\n%s", code, out)
	}
	if _, _, code := c.run("triggers", "--init"); code != 0 {
		t.Fatal("triggers --init failed")
	}
	// Preview fetches a snapshot, so it needs a registered project (same
	// contract as `status`); with one present it reports the loaded rules.
	c.gitRepo("alpha")
	out, _, code := c.run("triggers")
	if code != 0 || !strings.Contains(out, "rule") {
		t.Errorf("triggers preview after init exit %d:\n%s", code, out)
	}

	// verify_failed (Mission 847 follow-up): a rule scoped to that one
	// event must fire for a run whose OWN --verify gate failed
	// (AgentRun.VerifyFailed) and must NOT fire for an ordinary failed run
	// that never carried that flag -- the whole point of the new event is
	// to be a strict subset of run_failed, not an alias for it.
	triggersPath := supportPath(c.home, "triggers.toml")
	rule := "\n[[rule]]\nname  = \"verify-gate-failed\"\nproject = \"alpha\"\nevent = \"verify_failed\"\ndo    = \"notify\"\n"
	existing, err := os.ReadFile(triggersPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(triggersPath, append(existing, rule...), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", c.home)
	t.Setenv("COMMANDEM_HOME", "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.PutRun(&agents.AgentRun{
		RunID: "verify-fail-1", Project: "alpha", Phase: agents.Failed,
		Err: "verify failed: exit status 1", VerifyFailed: true,
		EnqueuedAt: now, StartedAt: now, EndedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: "ordinary-fail-1", Project: "alpha", Phase: agents.Failed,
		Err: "some other error", VerifyFailed: false,
		EnqueuedAt: now, StartedAt: now, EndedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	jsonOut, stderr, code := c.run("triggers", "--json")
	if code != 0 {
		t.Fatalf("triggers --json exit %d: %s\n%s", code, jsonOut, stderr)
	}
	var got struct {
		WouldFire []struct {
			Rule    string `json:"rule"`
			Project string `json:"project"`
			Action  string `json:"action"`
			Reason  string `json:"reason"`
			RunID   string `json:"run_id,omitempty"`
		} `json:"would_fire"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("triggers --json unmarshal: %v\n%s", err, jsonOut)
	}
	var fired, misfired bool
	for _, f := range got.WouldFire {
		if f.Rule == "verify-gate-failed" && f.RunID == "verify-fail-1" {
			fired = true
			if !strings.Contains(f.Reason, "verify") {
				t.Errorf("verify_failed firing reason should mention verify: %q", f.Reason)
			}
		}
		if f.Rule == "verify-gate-failed" && f.RunID == "ordinary-fail-1" {
			misfired = true
		}
	}
	if !fired {
		t.Errorf("verify_failed rule did not fire for the verify-gated failure: %s", jsonOut)
	}
	if misfired {
		t.Errorf("verify_failed rule fired for an ordinary (non-verify) failure: %s", jsonOut)
	}
}

// TestAutopilotAllowEscapeHatch exercises the per-run --allow denylist escape
// hatch WITHOUT ever spawning claude: an unknown tool fails loudly (exit 2)
// before anything runs, and a former hard-floor request is lifted and disclosed
// (logged ACTIVE, then the run aborts at the unanswered confirmation prompt
// with no stdin).
func TestAutopilotAllowEscapeHatch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// A typo / unsupported tool -> exit 2 with the unknown-tool message, before
	// the confirmation prompt or any spawn.
	_, stderr, code := c.run("autopilot", "alpha", "do a thing", "--allow", "bogus")
	if code != 2 {
		t.Errorf("autopilot --allow bogus exit = %d, want 2; stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "unknown tool(s): bogus") {
		t.Errorf("missing unknown-tool message; stderr:\n%s", stderr)
	}

	// An explicit --allow of a former hard-floor entry (aws) is honored and
	// disclosed since 48a3444ab (owner decision 2026-12-06: the owner may lift
	// any floor entry; the invariant is disclosure, not immutability). It must
	// be logged ACTIVE, never reported REFUSED, and the run still aborts at the
	// confirmation prompt (no --yes, no stdin -> not "y", exit 0). Nothing spawns.
	_, stderr, code = c.run("autopilot", "alpha", "do a thing", "--allow", "aws")
	if code != 0 {
		t.Errorf("autopilot --allow aws (aborted at prompt) exit = %d, want 0; stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "--allow ACTIVE this run") || !strings.Contains(stderr, "Bash(aws:*)") {
		t.Errorf("missing disclosure that --allow aws is active; stderr:\n%s", stderr)
	}
	if strings.Contains(stderr, "--allow REFUSED") {
		t.Errorf("--allow aws must no longer be refused as a hard floor; stderr:\n%s", stderr)
	}
}

func TestOrchestrateDryRunAndGuards(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// Dry-run (no --execute): shows the plan, never spawns an agent.
	out, _, code := c.run("orchestrate", "alpha", "--task", "task one", "--task", "task two")
	if code != 0 {
		t.Fatalf("orchestrate dry-run exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "dry run") || !strings.Contains(out, "task one") {
		t.Errorf("orchestrate dry-run output unexpected:\n%s", out)
	}
	// A single task is rejected (use autopilot).
	if _, _, code := c.run("orchestrate", "alpha", "--task", "only one"); code != 2 {
		t.Errorf("orchestrate with one task exit = %d, want 2", code)
	}
}

// TestConductGuards exercises only the conduct paths that fail BEFORE the
// provider call -- unlike orchestrate, conduct's dry-run itself spends an LLM
// call (the plan is model output), so a hermetic test must never reach
// Decompose. Every guard below bails out before the router is even consulted.
func TestConductGuards(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// No goal -> usage error (exit 2).
	if _, stderr, code := c.run("conduct"); code != 2 || !strings.Contains(stderr, "goal") {
		t.Errorf("conduct with no goal exit = %d, want 2; stderr:\n%s", code, stderr)
	}
	// --execute --json WITHOUT --yes -> usage error (exit 2), the pinned
	// stderr message, and a COMPLETELY empty stdout. JSON mode has no
	// interactive confirm, and conduct launches unattended agents, so the
	// confirmation may not be silently waived (stricter than exec's
	// skip-the-prompt). Checked before target resolution, so no registry
	// needed and no model call happens.
	stdout, stderr, code := c.run("conduct", "improve error handling", "--all", "--execute", "--json")
	if code != 2 {
		t.Errorf("conduct --execute --json without --yes exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "conduct --execute --json needs --yes (JSON mode has no interactive confirm).") {
		t.Errorf("missing pinned confirm-rule message; stderr:\n%s", stderr)
	}
	if stdout != "" {
		t.Errorf("conduct --execute --json usage error leaked to stdout:\n%s", stdout)
	}
	// --execute with no registered projects -> clean error on stderr, clean
	// stdout, no agents dispatched, no model call.
	stdout, stderr, code = c.run("conduct", "improve error handling", "--all", "--execute", "--yes")
	if code == 0 {
		t.Errorf("conduct --execute with no projects exit = 0, want non-zero")
	}
	if !strings.Contains(stderr, "commandem:") {
		t.Errorf("conduct error missing polaris: prefix; stderr:\n%s", stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("conduct error leaked to stdout:\n%s", stdout)
	}
	// --assign with a project outside the resolved target set -> usage error
	// (exit 2) with the pinned "--assign project" stderr form, still before
	// any model call (parseAssignments replaces Decompose entirely).
	c.gitRepo("alpha")
	stdout, stderr, code = c.run("conduct", "improve error handling", "--all",
		"--execute", "--yes", "--assign", "nosuch=do something")
	if code != 2 {
		t.Errorf("conduct --assign unknown project exit = %d, want 2", code)
	}
	if !strings.Contains(stderr, "commandem: --assign project") {
		t.Errorf("missing --assign project stderr form; stderr:\n%s", stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("conduct --assign error leaked to stdout:\n%s", stdout)
	}
}

// TestNodeBootstrap exercises the Outpost node's bootstrap path end to end
// WITHOUT the network: it clones from a LOCAL git repo used as the "remote", so
// the harness stays hermetic. It proves node clones -> scaffolds a manifest ->
// registers, and that the guard rails (no repos, missing token) fire.
func TestNodeBootstrap(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// A bare-ish local repo to act as the clone source (git can clone a normal
	// repo by path). Deliberately NOT registered -- it's the "remote".
	remote := filepath.Join(c.home, "remote-src")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(remote, "main.go"), "package main\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", remote}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}

	ws := filepath.Join(c.home, "workspace")
	// name=<local path> form; --bootstrap-only exits after clone (no serve, no token).
	out, stderr, code := c.run("node", "--bootstrap-only", "--workspace", ws, "--repos", "hosted="+remote)
	if code != 0 {
		t.Fatalf("node --bootstrap-only exit %d:\n%s\n%s", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(ws, "hosted", ".git")); err != nil {
		t.Errorf("repo not cloned into workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "hosted", "commandem.toml")); err != nil {
		t.Errorf("manifest not scaffolded: %v", err)
	}
	// It registered: projects lists it.
	if plist, _, code := c.run("projects"); code != 0 || !strings.Contains(plist, "hosted") {
		t.Errorf("cloned repo not registered; projects exit %d:\n%s", code, plist)
	}

	// No repos + bootstrap-only -> usage error (exit 2).
	if _, _, code := c.run("node", "--bootstrap-only", "--workspace", ws); code != 2 {
		t.Errorf("node --bootstrap-only with no repos exit = %d, want 2", code)
	}
	// Serve mode with no token -> refuses fast (exit 2), never reaches serve.
	if _, stderr, code := c.run("node", "--repos", "a/b"); code != 2 ||
		!strings.Contains(stderr, "strong web token") {
		t.Errorf("node serve without token exit = %d, want 2; stderr:\n%s", code, stderr)
	}
	// An empty or host-less --listen is refused before anything else (exit 2),
	// so it can never mean every interface. The stderr check keeps this from
	// passing on the missing token alone.
	for _, listen := range []string{"", ":7375", "127.0.0.1"} {
		if _, stderr, code := c.run("node", "--repos", "a/b", "--listen", listen); code != 2 ||
			!strings.Contains(stderr, "--listen") {
			t.Errorf("node --listen %q exit = %d, want 2 naming --listen; stderr:\n%s", listen, code, stderr)
		}
	}
}

// TestNodeTransportFlagsRefuse drives the real binary through the node HTTPS
// flags (KI-040): each unsafe combination exits 2 naming the flag, so a node
// can never be started that sends its bearer token in the clear on a wide bind.
func TestNodeTransportFlagsRefuse(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	tok := filepath.Join(c.home, "node.tok")
	if err := os.WriteFile(tok, []byte(strings.Repeat("n", 40)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"trusted-proxies alone", []string{"--trusted-proxies", "172.16.0.0/12"}, "--trusted-proxies needs --behind-proxy"},
		{"wide bind, plain HTTP", []string{"--listen", "0.0.0.0:7375", "--no-tls"}, "refusing plain HTTP"},
		{"cert without key", []string{"--tls-cert", "/nonexistent.pem"}, "--tls-cert"},
	} {
		args := append([]string{"node", "--token-file", tok, "--workspace", filepath.Join(c.home, "ws")}, tc.args...)
		if _, stderr, code := c.run(args...); code != 2 || !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: exit %d, want 2 with %q; stderr:\n%s", tc.name, code, tc.want, stderr)
		}
	}
}

// TestFleetLifecycle exercises Outpost phase 3 end to end against a REAL fake
// node (an httptest server the subprocess actually pulls from): register the
// node, list it as reachable, confirm its run folds into `commandem queue`
// namespaced, kill it through the node's dispatch API, then unregister.
func TestFleetLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	const tok = "fleet-node-token-abcdefgh"
	var killed, enqProject, enqTask string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/queue":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"runs": []map[string]any{{
					"run_id": "1700000000-aaa", "project": "remoteproj",
					"task": "fix the retry race", "phase": "executing", "kind": "autopilot",
				}},
				"receipts": []map[string]any{{
					"project": "remoteproj", "task": "add a health endpoint", "kind": "autopilot",
					"reason": "done", "finished_at": time.Now().UTC().Format(time.RFC3339Nano),
				}},
			})
		case "/api/dispatch":
			var body struct {
				Action  string            `json:"action"`
				Project string            `json:"project"`
				Flags   map[string]string `json:"flags"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch body.Action {
			case "enqueue":
				enqProject, enqTask = body.Project, body.Flags["task"]
			default:
				killed = body.Flags["run"]
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// add -> registered + reachable.
	out, stderr, code := c.run("fleet", "add", "box", srv.URL, "--token", tok)
	if code != 0 || !strings.Contains(out, "registered fleet node") {
		t.Fatalf("fleet add exit %d:\n%s\n%s", code, out, stderr)
	}

	// ls -> shows the node with its run count.
	out, _, code = c.run("fleet")
	if code != 0 || !strings.Contains(out, "box") {
		t.Fatalf("fleet ls exit %d:\n%s", code, out)
	}

	// ls --json -> reachable=true, runs=1.
	out, _, code = c.run("fleet", "--json")
	if code != 0 {
		t.Fatalf("fleet --json exit %d:\n%s", code, out)
	}
	var lj struct {
		Nodes []struct {
			Name      string `json:"name"`
			Reachable bool   `json:"reachable"`
			Runs      int    `json:"runs"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(out), &lj); err != nil || len(lj.Nodes) != 1 {
		t.Fatalf("fleet --json parse: %v\n%s", err, out)
	}
	if !lj.Nodes[0].Reachable || lj.Nodes[0].Runs != 1 {
		t.Errorf("node not reachable/1 run: %+v", lj.Nodes[0])
	}

	// queue folds the remote run in, namespaced <node>:<id>.
	out, _, code = c.run("queue")
	if code != 0 || !strings.Contains(out, "box:1700000000-aaa") || !strings.Contains(out, "remoteproj") {
		t.Fatalf("queue missing folded remote run (exit %d):\n%s", code, out)
	}

	// activity folds the node's FINISHED-run receipt in, namespaced <node>:<proj>.
	out, _, code = c.run("activity", "--json")
	if code != 0 || !strings.Contains(out, "box:remoteproj") || !strings.Contains(out, "add a health endpoint") {
		t.Fatalf("activity missing folded remote receipt (exit %d):\n%s", code, out)
	}

	// kill-through: kill --run <node>:<id> hits the node's dispatch, not local.
	out, stderr, code = c.run("kill", "--run", "box:1700000000-aaa")
	if code != 0 || !strings.Contains(out, "sent kill") {
		t.Fatalf("kill-through exit %d:\n%s\n%s", code, out, stderr)
	}
	if killed != "1700000000-aaa" {
		t.Errorf("node received kill for %q, want the un-namespaced 1700000000-aaa", killed)
	}

	// enqueue-through: `enqueue <node>:<project> <task>` STAGES on the node's
	// dispatch (safest push rung), not locally.
	out, stderr, code = c.run("enqueue", "box:remoteproj", "add a health check")
	if code != 0 || !strings.Contains(out, "staged a task") {
		t.Fatalf("enqueue-through exit %d:\n%s\n%s", code, out, stderr)
	}
	if enqProject != "remoteproj" || enqTask != "add a health check" {
		t.Errorf("node received enqueue (project=%q task=%q), want (remoteproj, add a health check)", enqProject, enqTask)
	}

	// rm -> unregistered.
	if out, _, code := c.run("fleet", "rm", "box"); code != 0 || !strings.Contains(out, "removed fleet node") {
		t.Fatalf("fleet rm exit %d:\n%s", code, out)
	}
	if out, _, _ := c.run("fleet"); !strings.Contains(out, "no fleet nodes") {
		t.Errorf("node still listed after rm:\n%s", out)
	}

	// Kill a namespaced id whose node is NOT registered -> a real error + exit 1,
	// NOT a silent "killed 0" false success (the review's finding #1). box was
	// just removed, so its namespaced id has no node.
	_, stderr, code = c.run("kill", "--run", "box:1700000000-aaa")
	if code != 1 || !strings.Contains(stderr, "no fleet node") {
		t.Errorf("kill of unregistered-node run: exit %d (want 1), stderr:\n%s", code, stderr)
	}
}

// TestRoadmapLegacyMarkerNoDuplication is the end-to-end guard for the
// rename-migration corruption: a project whose manifest still carries the legacy
// "# >>> polaris roadmap" managed block must NOT have its roadmap duplicated on
// `roadmap --add` (the real bug grew 36 phases to 258). Exercises the full verb
// path (resolve -> LoadManifest -> WriteMissions) against the shipped binary.
func TestRoadmapLegacyMarkerNoDuplication(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := filepath.Join(c.home, "Code", "legacy")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyStart := "# >>> polaris roadmap (managed: edit phases in the Polaris app or `polaris roadmap`) >>>"
	manifest := "name = \"legacy\"\nworking_dir = \".\"\n\n" + legacyStart + "\n" +
		"[[phase]]\ntitle = \"Old A\"\nstatus = \"done\"\n\n" +
		"[[phase]]\ntitle = \"Old B\"\nstatus = \"now\"\n# <<< polaris roadmap <<<\n"
	writeF(t, filepath.Join(dir, "commandem.toml"), manifest)
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exit %d: %s", code, stderr)
	}
	phaseCount := func() int {
		out, _, _ := c.run("roadmap", "legacy", "--json")
		var d struct {
			Missions []struct{} `json:"missions"`
		}
		_ = json.Unmarshal([]byte(out), &d)
		return len(d.Missions)
	}
	if n := phaseCount(); n != 2 {
		t.Fatalf("initial phases = %d, want 2", n)
	}
	// Two adds must land at 3 then 4 -- NOT the doubling the bug produced.
	c.run("roadmap", "legacy", "--add", "P3", "--status", "next")
	if n := phaseCount(); n != 3 {
		t.Fatalf("after add #1 = %d phases, want 3 (legacy-marker duplication bug)", n)
	}
	c.run("roadmap", "legacy", "--add", "P4", "--status", "later")
	if n := phaseCount(); n != 4 {
		t.Fatalf("after add #2 = %d phases, want 4 (legacy-marker duplication bug)", n)
	}
	// The manifest migrated from the legacy marker to the commandem one.
	raw, _ := os.ReadFile(filepath.Join(dir, "commandem.toml"))
	if strings.Contains(string(raw), "polaris roadmap") {
		t.Error("legacy '>>> polaris roadmap' marker not migrated")
	}
	if !strings.Contains(string(raw), "commandem roadmap") {
		t.Error("commandem marker missing after migration")
	}
}

// --- core / pre-existing verb coverage ---

func TestStateLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if out, _, code := c.run("ack", "alpha"); code != 0 || !strings.Contains(out, "acked") {
		t.Errorf("ack exit %d: %s", code, out)
	}
	// status still runs with state applied.
	if _, _, code := c.run("status"); code != 0 {
		t.Errorf("status after ack exit %d", code)
	}
	if out, _, code := c.run("snooze", "alpha", "--for", "1h"); code != 0 || !strings.Contains(out, "snoozed") {
		t.Errorf("snooze exit %d: %s", code, out)
	}
	// Clearing both is idempotent and exits clean.
	if _, _, code := c.run("ack", "alpha", "--clear"); code != 0 {
		t.Errorf("ack --clear exit %d", code)
	}
	if _, _, code := c.run("snooze", "alpha", "--clear"); code != 0 {
		t.Errorf("snooze --clear exit %d", code)
	}
}

func TestTagsLifecycle(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if _, stderr, code := c.run("tag", "add", "alpha", "mytag"); code != 0 {
		t.Fatalf("tag add exit %d: %s", code, stderr)
	}
	out, _, code := c.run("tags")
	if code != 0 || !strings.Contains(out, "mytag") {
		t.Errorf("tags exit %d, missing mytag:\n%s", code, out)
	}
	if _, _, code := c.run("tag", "rm", "alpha", "mytag"); code != 0 {
		t.Errorf("tag rm exit %d", code)
	}
}

// TestPrefsSettingsFile drives the TOML settings file end-to-end: --json on a
// fresh HOME, a set that writes TOML, --json reflecting it, and --edit seeding
// a documented template via a no-op $EDITOR.
func TestPrefsSettingsFile(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	settingsPath := supportPath(c.home, "settings.toml")

	// --json on a fresh HOME: valid object with a path + empty settings.
	out, _, code := c.run("prefs", "--json")
	if code != 0 {
		t.Fatalf("prefs --json exit %d", code)
	}
	if !strings.Contains(out, `"settings"`) || !strings.Contains(out, "settings.toml") {
		t.Errorf("prefs --json shape unexpected:\n%s", out)
	}

	// Set a key -> the on-disk file is TOML, and --json reflects it.
	if _, stderr, code := c.run("prefs", "default_mode", "plan"); code != 0 {
		t.Fatalf("prefs set exit %d: %s", code, stderr)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings.toml: %v", err)
	}
	if !strings.Contains(string(raw), `default_mode = "plan"`) {
		t.Errorf("settings.toml is not TOML-shaped:\n%s", raw)
	}
	if out, _, _ := c.run("prefs", "--json"); !strings.Contains(out, `"default_mode": "plan"`) {
		t.Errorf("prefs --json missing the set value:\n%s", out)
	}

	// --edit with a no-op editor ($EDITOR=true) must succeed and leave the file.
	out, stderr, code := c.runEnv([]string{"EDITOR=true"}, "prefs", "--edit")
	if code != 0 {
		t.Fatalf("prefs --edit exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "saved") {
		t.Errorf("prefs --edit did not confirm a save:\n%s", out)
	}

	// --edit on a FRESH HOME seeds the documented template.
	c2 := newCLI(t)
	if _, stderr, code := c2.runEnv([]string{"EDITOR=true"}, "prefs", "--edit"); code != 0 {
		t.Fatalf("prefs --edit (fresh) exit %d: %s", code, stderr)
	}
	seeded, err := os.ReadFile(supportPath(c2.home, "settings.toml"))
	if err != nil {
		t.Fatalf("read seeded settings.toml: %v", err)
	}
	if !strings.Contains(string(seeded), "# commandem settings") ||
		!strings.Contains(string(seeded), "default_mode") {
		t.Errorf("seeded template missing docs:\n%s", seeded)
	}
}

// TestRegistryCLIContract covers the recipe-registry CLI wiring without a live
// server (the full submit->moderate->install loop is covered deterministically
// by the recipehub httptest handler test; a serve loop would add port/timing
// flakiness against the e2e no-network doctrine).
func TestRegistryCLIContract(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// With no registry configured the client verbs use the official
	// marketplace (unit-tested in cmd/commandem); e2e stays offline, so point
	// them at a closed port and require a clean, non-zero refusal.
	if out, stderr, code := c.run("recipe", "search", "anything", "--registry", "http://127.0.0.1:1"); code == 0 ||
		out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Errorf("recipe search, unreachable registry: code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if _, _, code := c.run("recipe", "install", "foo", "--registry", "http://127.0.0.1:1"); code == 0 {
		t.Errorf("recipe install, unreachable registry exit = 0, want non-zero")
	}

	// registry needs a subcommand; moderation needs a token file.
	if _, _, code := c.run("registry"); code != 2 {
		t.Errorf("bare registry exit = %d, want 2", code)
	}
	if _, stderr, code := c.run("registry", "queue", "--registry", "http://127.0.0.1:1"); code != 2 ||
		!strings.Contains(stderr, "token-file") {
		t.Errorf("registry queue w/o token: code=%d stderr=%q", code, stderr)
	}
}

// TestPluginMarketplaceLoop drives the FULL plugin loop against a live
// registry serve on loopback: init -> publish (token minted) -> hidden until
// moderated -> approve (--plugin --yes) -> search -> install (--yes) -> the
// installed plugin actually RUNS via dispatch -> verify passes -> a tampered
// script refuses to run. Slow-ish but this is the security-critical surface.
func TestPluginMarketplaceLoop(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("network=false marketplace execution requires the macOS sandbox-exec backend")
	}
	t.Parallel()
	c := newCLI(t)

	// Admin token for moderation.
	tokFile := filepath.Join(c.home, "admin.tok")
	writeF(t, tokFile, "e2e-admin-token-0123456789abcdef")

	// Start the registry on a loopback port; wait for readiness.
	const addr = "127.0.0.1:7391"
	srv := exec.Command(binPath, "registry", "serve", "--listen", addr,
		"--dir", filepath.Join(c.home, "reg"), "--token-file", tokFile)
	srv.Env = baseEnv(c.home)
	if err := srv.Start(); err != nil {
		t.Fatalf("start registry: %v", err)
	}
	defer func() { _ = srv.Process.Kill(); _, _ = srv.Process.Wait() }()
	ready := false
	for i := 0; i < 50; i++ {
		if conn, err := net.Dial("tcp", addr); err == nil {
			_ = conn.Close()
			ready = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		t.Fatal("registry never became ready")
	}
	reg := "http://" + addr

	// init scaffolds a valid artifact; tighten it into a runnable hello.
	pluginFile := filepath.Join(c.home, "hello.plugin")
	writeF(t, pluginFile, `+++
schema = 1
name = "hello"
version = "1.0.0"
description = "prints hello"
interpreter = "/bin/bash"
platforms = ["darwin"]

[capabilities]
network = false
+++
#!/bin/bash
echo "hello from plugin"
`)

	// Publish: pending + a publish token minted and stored client-side.
	out, stderr, code := c.run("plugins", "publish", pluginFile, "--registry", reg, "--submitter", "alice")
	if code != 0 {
		t.Fatalf("publish exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "pending") || !strings.Contains(out, "PUBLISH TOKEN") {
		t.Fatalf("publish output missing pending/token:\n%s", out)
	}

	// Hidden from search until moderated.
	// The featured official entry (watermark-remover) is always listed; the
	// unmoderated registry plugin must not be.
	if out, _, _ := c.run("plugins", "search", "--registry", reg); strings.Contains(out, "hello") || !strings.Contains(out, "watermark-remover") {
		t.Errorf("search must show the official entry and hide the unmoderated plugin:\n%s", out)
	}
	// The registry itself lists the official entry (additive official flag),
	// and `plugins official --json` emits the same catalog the website reads.
	var served struct {
		Plugins []struct {
			Slug     string `json:"slug"`
			Official bool   `json:"official"`
		} `json:"plugins"`
	}
	if raw, _, _ := c.run("plugins", "search", "--json", "--registry", reg); json.Unmarshal([]byte(raw), &served) != nil || len(served.Plugins) == 0 {
		t.Errorf("search --json not parseable: %s", raw)
	}
	var official struct {
		Official []struct {
			Slug, Commit string
			ArchiveSHA   string `json:"archive_sha256"`
		} `json:"official"`
		Count int `json:"count"`
	}
	if raw, stderr, code := c.run("plugins", "official", "--json"); code != 0 || json.Unmarshal([]byte(raw), &official) != nil ||
		official.Count != 1 || official.Official[0].Slug != "watermark-remover" || len(official.Official[0].ArchiveSHA) != 64 || len(official.Official[0].Commit) != 40 {
		t.Errorf("plugins official --json wrong (exit %d): %s %s", code, raw, stderr)
	}
	// Install of an unapproved plugin fails.
	if _, _, code := c.run("plugins", "install", "hello", "--yes", "--registry", reg); code == 0 {
		t.Error("install before approval must fail")
	}

	// Moderate: queue shows it; approve with confirmation bypassed.
	out, _, code = c.run("registry", "queue", "--registry", reg, "--token-file", tokFile)
	if code != 0 || !strings.Contains(out, "hello") || !strings.Contains(out, "EXECUTABLES") {
		t.Fatalf("queue exit %d:\n%s", code, out)
	}
	if out, stderr, code := c.run("registry", "approve", "hello", "--plugin", "--yes",
		"--registry", reg, "--token-file", tokFile); code != 0 {
		t.Fatalf("approve exit %d: %s%s", code, out, stderr)
	}

	// Now searchable + installable.
	if out, _, _ := c.run("plugins", "search", "--registry", reg); !strings.Contains(out, "hello") {
		t.Errorf("approved plugin missing from search:\n%s", out)
	}
	out, stderr, code = c.run("plugins", "install", "hello", "--yes", "--registry", reg)
	if code != 0 {
		t.Fatalf("install exit %d: %s%s", code, out, stderr)
	}

	// The installed plugin DISPATCHES and runs (network=false -> sandboxed).
	out, stderr, code = c.run("hello")
	if code != 0 || !strings.Contains(out, "hello from plugin") {
		t.Fatalf("dispatch exit %d: out=%q stderr=%q", code, out, stderr)
	}

	// verify passes; then tamper the script -> exec refuses + verify fails.
	if out, _, code := c.run("plugins", "verify"); code != 0 || !strings.Contains(out, "ok") {
		t.Fatalf("verify exit %d:\n%s", code, out)
	}
	scriptPath := filepath.Join(c.home, ".config", "commandem", "plugins", "commandem-hello")
	writeF(t, scriptPath, "#!/bin/bash\necho tampered\n")
	if _, stderr, code := c.run("hello"); code == 0 || !strings.Contains(stderr, "differ") {
		t.Errorf("tampered plugin must refuse to run: exit %d stderr=%q", code, stderr)
	}
	if _, _, code := c.run("plugins", "verify"); code == 0 {
		t.Error("verify must fail after tamper")
	}

	// Version pin: installing hello with a wrong --version is refused (the
	// review->install TOCTOU guard).
	if _, stderr, code := c.run("plugins", "install", "hello", "--yes", "--version", "9.9.9", "--registry", reg); code == 0 ||
		!strings.Contains(stderr, "pinned") {
		t.Errorf("version-pin mismatch must be refused: exit %d stderr=%q", code, stderr)
	}

	// Verb-shadow: publishing a plugin named after a builtin verb is refused
	// client-side before it ever reaches the registry.
	writeF(t, filepath.Join(c.home, "status.plugin"), strings.NewReplacer(
		`name = "hello"`, `name = "status"`).Replace(mustRead(t, pluginFile)))
	if _, stderr, code := c.run("plugins", "publish", filepath.Join(c.home, "status.plugin"), "--registry", reg); code == 0 ||
		!strings.Contains(stderr, "built-in") {
		t.Errorf("publishing a verb-named plugin must be refused: exit %d stderr=%q", code, stderr)
	}

	// Rekey: admin mints a fresh token; the old stored token then fails.
	if out, stderr, code := c.run("registry", "rekey", "hello", "--registry", reg, "--token-file", tokFile); code != 0 ||
		!strings.Contains(out, "token") {
		t.Fatalf("rekey exit %d: %s%s", code, out, stderr)
	}
	writeF(t, filepath.Join(c.home, "hello3.plugin"), strings.Replace(
		mustRead(t, pluginFile), `version = "1.0.0"`, `version = "2.0.0"`, 1))
	if _, stderr, code := c.run("plugins", "publish", filepath.Join(c.home, "hello3.plugin"), "--registry", reg); code == 0 ||
		!strings.Contains(stderr, "token") {
		t.Errorf("stale token after rekey must be refused: exit %d stderr=%q", code, stderr)
	}

	// Update rug-pull rail: a tokenless second publish (fresh HOME = no stored
	// token) is refused by the server.
	c2 := newCLI(t)
	writeF(t, filepath.Join(c2.home, "hello2.plugin"), strings.Replace(
		mustRead(t, pluginFile), `version = "1.0.0"`, `version = "1.1.0"`, 1))
	if _, stderr, code := c2.run("plugins", "publish", filepath.Join(c2.home, "hello2.plugin"),
		"--registry", reg); code == 0 || !strings.Contains(stderr, "token") {
		t.Errorf("tokenless update must be refused: exit %d stderr=%q", code, stderr)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestMCPInstallDesktop covers the Claude Desktop wiring surface: --print-config
// emits the block, and --install-desktop writes it under the isolated HOME.
func TestMCPInstallDesktop(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	out, _, code := c.run("mcp", "--print-config")
	if code != 0 {
		t.Fatalf("mcp --print-config exit %d", code)
	}
	for _, want := range []string{"mcpServers", "commandem", `"mcp"`} {
		if !strings.Contains(out, want) {
			t.Errorf("print-config missing %q:\n%s", want, out)
		}
	}

	if _, stderr, code := c.run("mcp", "--install-desktop"); code != 0 {
		t.Fatalf("mcp --install-desktop exit %d: %s", code, stderr)
	}
	cfg := filepath.Join(c.home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("read desktop config: %v", err)
	}
	if !strings.Contains(string(b), `"commandem"`) {
		t.Errorf("desktop config missing commandem entry:\n%s", b)
	}
}

// TestAgentQueueNoExecution proves the agent queue works WITHOUT running claude:
// enqueue stages a plan-only run, queue lists it, kill --clear is clean. No
// tokens, no spawned agent.
func TestAgentQueueNoExecution(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	out, stderr, code := c.run("enqueue", "alpha", "investigate the flaky test", "--force")
	if code != 0 || !strings.Contains(out, "queued") {
		t.Fatalf("enqueue exit %d out=%q err=%q", code, out, stderr)
	}
	out, _, code = c.run("queue")
	if code != 0 || !strings.Contains(out, "alpha") {
		t.Errorf("queue did not list the staged run:\n%s", out)
	}
	if _, _, code := c.run("kill", "--clear"); code != 0 {
		t.Errorf("kill --clear exit %d", code)
	}
}

// handoff stages an unattended run on the TARGET with the origin's context
// attached, posts a board handoff note origin->target, and refuses a
// self-handoff. Pull-based (nothing runs).
func TestHandoff(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")

	out, stderr, code := c.run("handoff", "beta", "add a retry to the fetch loop", "--from", "alpha", "--note", "flaky under load")
	if code != 0 || !strings.Contains(out, "beta") {
		t.Fatalf("handoff exit %d out=%q err=%q", code, out, stderr)
	}
	// The run is staged on the TARGET (beta) with the origin's context attached.
	out, _, code = c.run("queue", "--json")
	if code != 0 || !strings.Contains(out, "beta") || !strings.Contains(out, "Handed off from alpha") {
		t.Errorf("queue did not show a context-attached handoff run on beta:\n%s", out)
	}
	// The board records the origin->target handoff.
	if out, _, code = c.run("board"); code != 0 || !strings.Contains(out, "beta") {
		t.Errorf("board did not record the handoff:\n%s", out)
	}
	// Self-handoff is refused (exit 2).
	if _, _, code := c.run("handoff", "alpha", "x", "--from", "alpha"); code != 2 {
		t.Errorf("self-handoff should exit 2, got %d", code)
	}
	c.run("kill", "--clear")
}

// A purpose-scoped workspace narrows the VIEW (status) to its members while the
// management verb (projects) still sees all; --all-workspaces bypasses.
func TestWorkspaceScoping(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")

	if out, _, code := c.run("workspace", "new", "client", "alpha"); code != 0 || !strings.Contains(out, "client") {
		t.Fatalf("workspace new exit %d: %s", code, out)
	}
	if _, _, code := c.run("workspace", "use", "client"); code != 0 {
		t.Fatalf("workspace use exit %d", code)
	}
	// status is scoped: alpha visible, beta hidden.
	out, _, code := c.run("status")
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, out)
	}
	if !strings.Contains(out, "alpha") || strings.Contains(out, "beta") {
		t.Errorf("active workspace should scope status to alpha only:\n%s", out)
	}
	// --all-workspaces bypasses the scoping.
	out, _, code = c.run("status", "--all-workspaces")
	if code != 0 || !strings.Contains(out, "beta") {
		t.Errorf("--all-workspaces should reveal beta again:\n%s", out)
	}
	// The management verb (projects) is NEVER scoped -- both still registered.
	out, _, _ = c.run("projects")
	if !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") {
		t.Errorf("projects (management) must show all regardless of active workspace:\n%s", out)
	}
	// Broadcast verbs default to the active workspace: exec --all targets alpha only.
	out, _, code = c.run("exec", "--all", "echo ok", "--yes")
	if code != 0 || !strings.Contains(out, "alpha") || strings.Contains(out, "beta") {
		t.Errorf("exec --all should target only the active workspace (alpha):\n%s", out)
	}
	// --all-workspaces breaks the broadcast out to both.
	out, _, code = c.run("exec", "--all", "echo ok", "--yes", "--all-workspaces")
	if code != 0 || !strings.Contains(out, "alpha") || !strings.Contains(out, "beta") {
		t.Errorf("exec --all --all-workspaces should target both:\n%s", out)
	}
}

// A renamed project must stay in its workspace and group (owner report
// 2026-11-19: it vanished from the active workspace after a rename).
func TestRenameKeepsWorkspaceAndGroupMembership(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	c.gitRepo("beta")
	if _, _, code := c.run("workspace", "new", "demo", "alpha"); code != 0 {
		t.Fatalf("workspace new exit %d", code)
	}
	if _, _, code := c.run("workspace", "use", "demo"); code != 0 {
		t.Fatalf("workspace use exit %d", code)
	}
	_ = os.MkdirAll(supportPath(c.home, "groups"), 0o755)
	writeF(t, supportPath(c.home, "groups", "grp.toml"), "name = \"grp\"\nmembers = [\"alpha\"]\n")
	if out, errOut, code := c.run("rename", "alpha", "alpha2"); code != 0 {
		t.Fatalf("rename exit %d: %s %s", code, out, errOut)
	}
	out, _, _ := c.run("status")
	if !strings.Contains(out, "alpha2") || strings.Contains(out, "beta") {
		t.Errorf("active workspace must still show the renamed project:\n%s", out)
	}
	ws, _ := os.ReadFile(supportPath(c.home, "workspaces.json"))
	if !strings.Contains(string(ws), "alpha2") || strings.Contains(string(ws), "\"alpha\"") {
		t.Errorf("workspaces.json not migrated: %s", ws)
	}
	g, _ := os.ReadFile(supportPath(c.home, "groups", "grp.toml"))
	if !strings.Contains(string(g), "alpha2") {
		t.Errorf("group not migrated: %s", g)
	}
}

func TestMemoryRoundTrip(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if out, _, code := c.run("remember", "alpha", "always lock the mutex before the stdin queue"); code != 0 || !strings.Contains(out, "remembered") {
		t.Fatalf("remember exit %d: %s", code, out)
	}
	out, _, code := c.run("recall", "mutex")
	if code != 0 || !strings.Contains(out, "alpha") {
		t.Errorf("recall did not surface the remembered lesson:\n%s", out)
	}
}

// TestMeasure covers the context-effectiveness harness's FREE surfaces: the
// dry-run plan (no provider calls -- hermetic), the empty history state, and
// the usage contract. --execute is deliberately not driven here (it spends
// provider tokens; the A/B loop is unit-tested with a fake provider).
func TestMeasure(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// Dry-run: the battery plan, free, exit 0.
	out, _, code := c.run("measure")
	if code != 0 || !strings.Contains(out, "Dry-run (free)") {
		t.Fatalf("measure dry-run exit %d:\n%s", code, out)
	}
	for _, want := range []string{"directive-secrets", "recipe-find-bugs", "seed-nonderivable"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run plan missing task %s:\n%s", want, out)
		}
	}

	// --json: object envelope with the battery + dry_run marker.
	out, _, code = c.run("measure", "--json")
	if code != 0 {
		t.Fatalf("measure --json exit %d:\n%s", code, out)
	}
	var plan struct {
		DryRun  bool `json:"dry_run"`
		Calls   int  `json:"calls"`
		Battery []struct {
			Task          string `json:"task"`
			ContextTokens int    `json:"context_tokens"`
			Turns         int    `json:"turns"`
		} `json:"battery"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("measure --json invalid: %v\n%s", err, out)
	}
	// The battery grows as new context artifacts are added (e.g. the Exp C 2x2
	// families); count every follow-up Query, not only scored arm outcomes.
	wantCalls := 0
	for _, task := range plan.Battery {
		wantCalls += 2 * task.Turns
	}
	if !plan.DryRun || len(plan.Battery) < 5 || plan.Calls != wantCalls {
		t.Errorf("plan = dry_run=%v battery=%d calls=%d, want dry_run + battery>=5 + calls=%d", plan.DryRun, len(plan.Battery), plan.Calls, wantCalls)
	}
	for _, b := range plan.Battery {
		if b.ContextTokens <= 0 {
			t.Errorf("task %s reports no context tokens", b.Task)
		}
	}

	// A kind filter NARROWS the battery (fewer tasks than the full set) while
	// keeping the 2-calls-per-task ratio.
	out, _, code = c.run("measure", "seeds", "--json")
	var seeds struct {
		Calls   int `json:"calls"`
		Battery []struct {
			Task string `json:"task"`
		} `json:"battery"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &seeds) != nil {
		t.Fatalf("measure seeds --json exit %d, invalid:\n%s", code, out)
	}
	if n := len(seeds.Battery); n == 0 || n >= len(plan.Battery) || seeds.Calls != 2*n {
		t.Errorf("measure seeds narrowed=%d (of %d) calls=%d, want 0<n<full and calls==2*n", n, len(plan.Battery), seeds.Calls)
	}

	// Empty history is a clean zero state, not an error.
	out, _, code = c.run("measure", "--history")
	if code != 0 || !strings.Contains(out, "no measurements yet") {
		t.Errorf("measure --history (empty) exit %d:\n%s", code, out)
	}

	// --md on an empty record emits a regeneration hint comment, exit 0 (the
	// README-table emitter must degrade cleanly on a fresh machine).
	out, _, code = c.run("measure", "--history", "--md")
	if code != 0 || !strings.Contains(out, "<!-- no measurements yet") {
		t.Errorf("measure --history --md (empty) exit %d:\n%s", code, out)
	}

	// --costs: the free context-cost inventory (no provider calls). The managed
	// block + builtin recipes must be present with positive token estimates.
	out, _, code = c.run("measure", "--costs")
	if code != 0 || !strings.Contains(out, "FULL managed block (all sections)") ||
		!strings.Contains(out, "managed block (plain repo)") ||
		!strings.Contains(out, "recipe: find-bugs") {
		t.Fatalf("measure --costs exit %d:\n%s", code, out)
	}
	out, _, code = c.run("measure", "--costs", "--json")
	if code != 0 {
		t.Fatalf("measure --costs --json exit %d:\n%s", code, out)
	}
	var costs struct {
		ManagedBlockTokens int `json:"managed_block_tokens"`
		Costs              []struct {
			Artifact string `json:"artifact"`
			Tokens   int    `json:"tokens"`
			When     string `json:"when"`
		} `json:"costs"`
	}
	if err := json.Unmarshal([]byte(out), &costs); err != nil {
		t.Fatalf("measure --costs --json invalid: %v\n%s", err, out)
	}
	if costs.ManagedBlockTokens <= 0 || len(costs.Costs) < 10 {
		t.Errorf("costs = block %d tokens, %d rows; want positive block + modules+recipes rows",
			costs.ManagedBlockTokens, len(costs.Costs))
	}

	// Unknown subject -> usage, exit 2.
	if _, _, code = c.run("measure", "bogus-kind"); code != 2 {
		t.Errorf("measure bogus-kind exit = %d, want 2", code)
	}
}

func TestObservationVerbs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// diff: a clean repo reports clean.
	if out, _, code := c.run("diff", "alpha"); code != 0 || !strings.Contains(strings.ToLower(out), "clean") {
		t.Errorf("diff exit %d: %s", code, out)
	}
	// search: finds the source content across the registry.
	if out, _, code := c.run("search", "main"); code != 0 || !strings.Contains(out, "alpha") {
		t.Errorf("search exit %d, missing alpha:\n%s", code, out)
	}
	// doctor: audits the registry without error.
	if out, _, code := c.run("doctor"); code != 0 || !strings.Contains(out, "project(s)") {
		t.Errorf("doctor exit %d:\n%s", code, out)
	}
}

func TestHealthAudit(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	// A bare fixture fails some hygiene checks, so health exits non-zero -- but
	// it must RUN and emit valid JSON (exit 1 is findings, not a crash/usage err).
	out, _, code := c.run("health", "alpha", "--json")
	if code != 0 && code != 1 {
		t.Fatalf("health --json exit = %d, want 0 or 1 (ran), got a usage/crash code:\n%s", code, out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Errorf("health --json not valid JSON: %v\n%s", err, out)
	}
}

func TestDeployReadinessGate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "shippable"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A manifest with a passing check_command (tests) + a deploy_command.
	writeF(t, filepath.Join(dir, "commandem.toml"),
		fmt.Sprintf("name = %q\ncheck_command = \"true\"\ndeploy_command = \"echo shipped\"\n", name))
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	// Clean tree + passing tests on a trunk branch -> ready, exit 0, never deploys.
	stdout, _, code := c.run("deploy", name, "--check")
	if code != 0 {
		t.Fatalf("deploy --check on a clean+passing project exited %d, want 0:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "Ready to deploy") {
		t.Errorf("expected 'Ready to deploy', got:\n%s", stdout)
	}

	// JSON gate is well-formed and reports ready.
	jout, _, _ := c.run("deploy", name, "--check", "--json")
	var gate map[string]any
	if err := json.Unmarshal([]byte(jout), &gate); err != nil {
		t.Fatalf("deploy --json not valid JSON: %v\n%s", err, jout)
	}
	if gate["ready"] != true {
		t.Errorf("expected ready=true on a clean+passing project, got %v", gate["ready"])
	}

	// The gate surfaces the version being shipped (advisory, from git describe).
	if !strings.Contains(stdout, "version") {
		t.Errorf("expected a 'version' gate item, got:\n%s", stdout)
	}

	// --history on a never-deployed project is the friendly empty state, exit 0.
	hout, _, hcode := c.run("deploy", name, "--history")
	if hcode != 0 || !strings.Contains(hout, "No deploys recorded") {
		t.Errorf("deploy --history empty state: exit %d, out %q", hcode, hout)
	}
	// --history --json is well-formed.
	hj, _, _ := c.run("deploy", name, "--history", "--json")
	var hist map[string]any
	if err := json.Unmarshal([]byte(hj), &hist); err != nil {
		t.Errorf("deploy --history --json not valid JSON: %v\n%s", err, hj)
	}

	// A dirty working tree blocks: not ready, exit 1.
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() { _ = 1 }\n")
	if _, _, code := c.run("deploy", name, "--check", "--skip-tests"); code != 1 {
		t.Errorf("deploy --check on a dirty tree exited %d, want 1 (git-clean blocks)", code)
	}
}

// TestDeployEnvironments pins the OWNER DECISION (2026-10-28) back-compat +
// multi-environment contract end to end through the real binary: a project
// declaring [[environment]] blocks REQUIRES --env (bare deploy refuses and
// lists the declared names), --env <name> ships that environment's own
// deploy_command, and the receipt records which environment shipped.
func TestDeployEnvironments(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "multienv"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "staging"
deploy_command = "echo shipped-staging"

[[environment]]
name = "production"
deploy_command = "echo shipped-production"
`, name))
	writeF(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	// Bare deploy refuses once any [[environment]] is declared, and lists
	// the declared names.
	_, stderr, code := c.run("deploy", name, "--check", "--skip-tests")
	if code != 2 {
		t.Errorf("bare deploy on a multi-env project exited %d, want 2 (refuse)", code)
	}
	if !strings.Contains(stderr, "staging") || !strings.Contains(stderr, "production") {
		t.Errorf("bare-deploy refusal should list declared environments, got:\n%s", stderr)
	}

	// --env staging deploys staging's OWN deploy_command, never production's.
	stdout, _, code := c.run("deploy", name, "--env", "staging", "--skip-tests", "--yes")
	if code != 0 {
		t.Fatalf("deploy --env staging exited %d:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "shipped-staging") {
		t.Errorf("expected staging's own deploy_command to run, got:\n%s", stdout)
	}

	// The receipt records which environment shipped; --history --env filters.
	hj, _, _ := c.run("deploy", name, "--history", "--json")
	var hist map[string]any
	if err := json.Unmarshal([]byte(hj), &hist); err != nil {
		t.Fatalf("deploy --history --json: %v\n%s", err, hj)
	}
	deploys, _ := hist["deploys"].([]any)
	if len(deploys) != 1 {
		t.Fatalf("deploys = %#v, want exactly 1", deploys)
	}
	first, _ := deploys[0].(map[string]any)
	if first["environment"] != "staging" {
		t.Errorf("receipt environment = %v, want staging", first["environment"])
	}
	if sha, _ := first["commit_sha"].(string); sha == "" {
		t.Error("receipt commit_sha is empty, want the deployed HEAD")
	}

	prodOut, _, prodCode := c.run("deploy", name, "--history", "--env", "production", "--json")
	if prodCode != 0 {
		t.Fatalf("deploy --history --env production exited %d:\n%s", prodCode, prodOut)
	}
	var prodHist map[string]any
	if err := json.Unmarshal([]byte(prodOut), &prodHist); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, prodOut)
	}
	if prodDeploys, _ := prodHist["deploys"].([]any); len(prodDeploys) != 0 {
		t.Errorf("--history --env production should find nothing (only staging shipped), got %#v", prodDeploys)
	}

	// An unknown --env name is refused, naming the declared environments.
	if _, stderr, code := c.run("deploy", name, "--env", "qa", "--check"); code != 2 || !strings.Contains(stderr, "staging") {
		t.Errorf("deploy --env qa (unknown) exited %d, stderr:\n%s", code, stderr)
	}
}

// commitChange commits content to relFile in dir with msg, returning the
// new HEAD SHA. Used by TestDeployRollback to build a short deploy history
// across several real commits.
func commitChange(t *testing.T, dir, relFile, content, msg string) string {
	t.Helper()
	writeF(t, filepath.Join(dir, relFile), content)
	for _, a := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", msg}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// TestDeployRollback pins the owner-decision rollback contract end to end:
// re-deploying the previous successful receipt's commit via a throwaway
// worktree when HEAD has moved on (never touching the primary checkout's
// own HEAD), the unconditional honesty caveat, and the rollback_command
// short-circuit.
func TestDeployRollback(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "rollbackme"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(c.home, "deploy.log") // OUTSIDE the repo, so the
	// deploy_command's own write never dirties the git tree it's gated on.
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "production"
deploy_command = "git rev-parse HEAD >> %s"
`, name, logFile))
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commit1 := commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	if out, _, code := c.run("deploy", name, "--env", "production", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy 1 exited %d:\n%s", code, out)
	}

	commit2 := commitChange(t, dir, "main.go", "package main\nfunc main() { println(2) }\n", "two")
	if out, _, code := c.run("deploy", name, "--env", "production", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy 2 exited %d:\n%s", code, out)
	}

	commit3 := commitChange(t, dir, "main.go", "package main\nfunc main() { println(3) }\n", "three")
	if out, _, code := c.run("deploy", name, "--env", "production", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy 3 exited %d:\n%s", code, out)
	}

	// Sanity: three deploys logged, in order.
	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{commit1, commit2, commit3} {
		if !strings.Contains(string(logged), sha) {
			t.Fatalf("deploy.log missing commit %s before rollback:\n%s", sha, logged)
		}
	}

	headBefore := commitChangeHead(t, dir)
	if headBefore != commit3 {
		t.Fatalf("HEAD = %s, want commit3 %s", headBefore, commit3)
	}

	// Roll back: HEAD (commit3) != previous successful receipt's commit
	// (commit2, since current=commit3) -> a throwaway worktree at commit2.
	stdout, stderr, code := c.run("deploy", name, "--env", "production", "--rollback", "--yes")
	if code != 0 {
		t.Fatalf("rollback exited %d:\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "does NOT undo") {
		t.Errorf("rollback must print the irreversible-migration caveat, got stderr:\n%s", stderr)
	}

	// The primary checkout's HEAD is UNTOUCHED.
	if got := commitChangeHead(t, dir); got != commit3 {
		t.Errorf("primary checkout HEAD moved from %s to %s -- rollback must never touch it", commit3, got)
	}

	// The rollback re-ran deploy_command against commit2 (the previous
	// successful commit), appending it to the log a SECOND time.
	logged2, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(logged2), commit2) != 2 {
		t.Errorf("expected commit2 (%s) logged twice (once on deploy, once on rollback), got:\n%s", commit2, logged2)
	}

	// The new receipt records the rollback.
	hj, _, _ := c.run("deploy", name, "--history", "--json")
	var hist map[string]any
	if err := json.Unmarshal([]byte(hj), &hist); err != nil {
		t.Fatalf("deploy --history --json: %v\n%s", err, hj)
	}
	deploys, _ := hist["deploys"].([]any)
	if len(deploys) != 4 {
		t.Fatalf("deploys = %d, want 4 (3 deploys + 1 rollback)", len(deploys))
	}
	last, _ := deploys[len(deploys)-1].(map[string]any)
	if last["commit_sha"] != commit2 {
		t.Errorf("rollback receipt commit_sha = %v, want commit2 %s", last["commit_sha"], commit2)
	}
	if last["rolled_back_from"] == "" || last["rolled_back_from"] == nil {
		t.Error("rollback receipt should record rolled_back_from")
	}

	// Nothing left to roll back to a second time in a row without a new
	// deploy -- latestTwoSuccessful now sees the rollback's own OK receipt
	// as "current" and commit3's deploy as "previous", so it's allowed
	// again; that's expected (a rollback is itself a successful deploy).
}

// commitChangeHead returns the current HEAD SHA of dir.
func commitChangeHead(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// TestDeployRollbackNothingToRollBackTo pins the "fewer than two
// successful deploys" refusal.
func TestDeployRollbackNothingToRollBackTo(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "onlyonedeploy"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "production"
deploy_command = "true"
`, name))
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	if out, _, code := c.run("deploy", name, "--env", "production", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy exited %d:\n%s", code, out)
	}
	if _, stderr, code := c.run("deploy", name, "--env", "production", "--rollback", "--yes"); code != 1 || !strings.Contains(stderr, "nothing to roll back") {
		t.Errorf("rollback with only one successful deploy: exit %d, stderr:\n%s", code, stderr)
	}
}

// TestDeployRollbackCommand pins the rollback_command short-circuit: when
// declared, it runs INSTEAD of re-deploying -- no worktree, no HEAD check.
func TestDeployRollbackCommand(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "rollbackcmd"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(c.home, "rollback-ran")
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "production"
deploy_command = "true"
rollback_command = "touch %s"
`, name, marker))
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	// Two successful deploys so rollback has a "previous" to roll back from.
	c.run("deploy", name, "--env", "production", "--skip-tests", "--yes")
	commitChange(t, dir, "main.go", "package main\nfunc main() { println(2) }\n", "two")
	if out, _, code := c.run("deploy", name, "--env", "production", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy 2 exited %d:\n%s", code, out)
	}

	if out, stderr, code := c.run("deploy", name, "--env", "production", "--rollback", "--yes"); code != 0 {
		t.Fatalf("rollback exited %d:\nstdout:\n%s\nstderr:\n%s", code, out, stderr)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("rollback_command never ran (marker file missing): %v", err)
	}
}

// TestMonitorEnvironments pins the environment-aware monitor contract end
// to end: a project with declared [[environment]] blocks gets checked PER
// ENVIRONMENT (namespaced monitor.json keys), `monitor --env` scopes to
// one, and a project with NO declared environments is byte-identical.
func TestMonitorEnvironments(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	t.Cleanup(up.Close)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	t.Cleanup(down.Close)

	name := "monitormulti"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "staging"
health_url = %q

[[environment]]
name = "production"
health_url = %q
`, name, down.URL, up.URL))
	for _, a := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}

	// Bare `monitor <name>` checks BOTH environments.
	out, _, code := c.run("monitor", name, "--json")
	if code != 0 {
		t.Fatalf("monitor exited %d:\n%s", code, out)
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("monitor --json: %v\n%s", err, out)
	}
	results, _ := res["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("monitor results = %d, want 2 (staging + production)", len(results))
	}
	gotProjects := map[string]string{}
	for _, r := range results {
		row, _ := r.(map[string]any)
		gotProjects[row["project"].(string)] = row["status"].(string)
	}
	if gotProjects[name+":staging"] != "down" {
		t.Errorf("monitor results = %v, want %s:staging down", gotProjects, name)
	}
	if gotProjects[name+":production"] != "up" {
		t.Errorf("monitor results = %v, want %s:production up", gotProjects, name)
	}

	// `monitor <name> --env staging` scopes to one.
	soloOut, _, soloCode := c.run("monitor", name, "--env", "staging", "--json")
	if soloCode != 0 {
		t.Fatalf("monitor --env staging exited %d:\n%s", soloCode, soloOut)
	}
	var soloRes map[string]any
	if err := json.Unmarshal([]byte(soloOut), &soloRes); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, soloOut)
	}
	soloResults, _ := soloRes["results"].([]any)
	if len(soloResults) != 1 {
		t.Fatalf("monitor --env staging results = %d, want 1", len(soloResults))
	}
	soloRow, _ := soloResults[0].(map[string]any)
	if soloRow["project"] != name+":staging" {
		t.Errorf("monitor --env staging project = %v, want %s:staging", soloRow["project"], name)
	}

	// `status --json` surfaces the down environment's NAME on the
	// project's monitor info (the attention-bucket threshold itself is
	// 3+ consecutive down checks, unrelated to this change -- only two
	// checks have run above, so this asserts naming, not bucketing).
	statusOut, _, statusCode := c.run("status", "--json")
	if statusCode != 0 {
		t.Fatalf("status exited %d:\n%s", statusCode, statusOut)
	}
	var statusJSON map[string]any
	if err := json.Unmarshal([]byte(statusOut), &statusJSON); err != nil {
		t.Fatalf("status --json: %v\n%s", err, statusOut)
	}
	sources, _ := statusJSON["sources"].(map[string]any)
	polarisProjects, _ := sources["polaris"].([]any)
	var sawEnvironment string
	for _, p := range polarisProjects {
		row, _ := p.(map[string]any)
		if row["name"] != name {
			continue
		}
		mon, _ := row["monitor"].(map[string]any)
		sawEnvironment, _ = mon["environment"].(string)
	}
	if sawEnvironment != "staging" {
		t.Errorf("status --json monitor.environment = %q, want %q", sawEnvironment, "staging")
	}
}

// newPromoteFixture scaffolds a project with staging + production
// environments, each writing the deploying commit to its own log file
// (outside the repo, so the write never dirties the git-clean gate), and
// staging's health_url pointed at an httptest server whose response the
// caller controls via upStatus. Returns the repo dir and the two log paths.
func newPromoteFixture(t *testing.T, c *cli, name string, upStatus int) (dir, stagingLog, prodLog string, server *httptest.Server) {
	t.Helper()
	dir = filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stagingLog = filepath.Join(c.home, name+"-staging.log")
	prodLog = filepath.Join(c.home, name+"-production.log")
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(upStatus) }))
	t.Cleanup(server.Close)
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "staging"
deploy_command = "git rev-parse HEAD >> %s"
health_url = %q

[[environment]]
name = "production"
deploy_command = "git rev-parse HEAD >> %s"
`, name, stagingLog, server.URL, prodLog))
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	return dir, stagingLog, prodLog, server
}

// TestDeployPromoteHappyPath pins the full owner-decision promotion gate
// (HEAD-match, window, staging-checks-passing) end to end against the real
// binary: staging is deployed and its health check passes, then
// `--promote staging->production` ships the EXACT validated commit.
func TestDeployPromoteHappyPath(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "promotehappy"
	dir, _, prodLog, _ := newPromoteFixture(t, c, name, 200)

	if out, _, code := c.run("deploy", name, "--env", "staging", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy staging exited %d:\n%s", code, out)
	}
	if out, _, code := c.run("monitor", name, "--env", "staging"); code != 0 {
		t.Fatalf("monitor --env staging exited %d:\n%s", code, out)
	}

	out, stderr, code := c.run("deploy", name, "--promote", "staging->production", "--yes")
	if code != 0 {
		t.Fatalf("promote exited %d:\nstdout:\n%s\nstderr:\n%s", code, out, stderr)
	}
	if _, err := os.Stat(prodLog); err != nil {
		t.Errorf("production deploy_command never ran: %v", err)
	}
	head := commitChangeHead(t, dir)
	logged, err := os.ReadFile(prodLog)
	if err != nil || !strings.Contains(string(logged), head) {
		t.Errorf("production log should contain HEAD %s, got:\n%s (err=%v)", head, logged, err)
	}

	hj, _, _ := c.run("deploy", name, "--history", "--env", "production", "--json")
	var hist map[string]any
	if err := json.Unmarshal([]byte(hj), &hist); err != nil {
		t.Fatalf("deploy --history --json: %v\n%s", err, hj)
	}
	deploys, _ := hist["deploys"].([]any)
	if len(deploys) != 1 {
		t.Fatalf("production deploys = %d, want 1", len(deploys))
	}
	row, _ := deploys[0].(map[string]any)
	if row["promoted_from"] != "staging" {
		t.Errorf("receipt promoted_from = %v, want staging", row["promoted_from"])
	}
	if row["commit_sha"] != head {
		t.Errorf("receipt commit_sha = %v, want %s (the exact validated commit)", row["commit_sha"], head)
	}
}

// TestDeployPromoteHeadMismatch pins the non-force-overridable HEAD-match
// refusal: a new commit after staging's last validated deploy must block
// promotion, naming the exact SHA to check out.
func TestDeployPromoteHeadMismatch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "promotedrift"
	dir, _, _, _ := newPromoteFixture(t, c, name, 200)

	if out, _, code := c.run("deploy", name, "--env", "staging", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy staging exited %d:\n%s", code, out)
	}
	c.run("monitor", name, "--env", "staging")

	// HEAD drifts past the validated commit.
	commitChange(t, dir, "main.go", "package main\nfunc main() { println(2) }\n", "drift")

	_, stderr, code := c.run("deploy", name, "--promote", "staging->production", "--yes")
	if code != 1 {
		t.Fatalf("promote after drift exited %d, want 1 (refuse):\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "HEAD is") {
		t.Errorf("expected a named-SHA HEAD-mismatch refusal, got:\n%s", stderr)
	}
	// --force must NOT override a HEAD mismatch -- it's a correctness
	// invariant, not a risk the operator can choose to accept.
	if _, stderr, code := c.run("deploy", name, "--promote", "staging->production", "--yes", "--force"); code != 1 || !strings.Contains(stderr, "HEAD is") {
		t.Errorf("--force must not override a HEAD mismatch: exit %d, stderr:\n%s", code, stderr)
	}
}

// TestDeployPromoteNoStagingChecks pins the non-force-overridable "checks
// requirement can NOT be disabled" refusal: a staging environment with NO
// health_url/[[environment.check]] declared at all is refused outright,
// never treated as "no checks = passing" -- even with --force.
func TestDeployPromoteNoStagingChecks(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "promotenochecks"
	dir := filepath.Join(c.home, "Code", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), fmt.Sprintf(`name = %q

[[environment]]
name = "staging"
deploy_command = "true"

[[environment]]
name = "production"
deploy_command = "true"
`, name))
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	commitChange(t, dir, "main.go", "package main\nfunc main() {}\n", "init")
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("add exited %d: %s", code, stderr)
	}
	if out, _, code := c.run("deploy", name, "--env", "staging", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy staging exited %d:\n%s", code, out)
	}

	for _, extraArgs := range [][]string{{}, {"--force"}} {
		args := append([]string{"deploy", name, "--promote", "staging->production", "--yes"}, extraArgs...)
		_, stderr, code := c.run(args...)
		if code != 1 {
			t.Errorf("promote with no staging checks (%v) exited %d, want 1", extraArgs, code)
		}
		if !strings.Contains(stderr, "cannot be bypassed with --force") {
			t.Errorf("promote with no staging checks (%v): expected the non-overridable disclosure, got:\n%s", extraArgs, stderr)
		}
	}
}

// TestDeployPromoteFailingChecksForced pins the FORCE-overridable
// staging-checks-failing refusal: --force ships anyway, disclosed and
// recorded on the receipt.
func TestDeployPromoteFailingChecksForced(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "promoteforced"
	_, _, prodLog, _ := newPromoteFixture(t, c, name, 503) // staging health check will be DOWN

	if out, _, code := c.run("deploy", name, "--env", "staging", "--skip-tests", "--yes"); code != 0 {
		t.Fatalf("deploy staging exited %d:\n%s", code, out)
	}
	c.run("monitor", name, "--env", "staging") // records staging as down

	// Without --force: refused.
	if _, stderr, code := c.run("deploy", name, "--promote", "staging->production", "--yes"); code != 1 || !strings.Contains(stderr, "not passing") {
		t.Errorf("promote with failing staging checks (no --force): exit %d, stderr:\n%s", code, stderr)
	}
	if _, err := os.Stat(prodLog); err == nil {
		t.Error("production must not have been deployed before --force")
	}

	// With --force: ships anyway, disclosed.
	out, stderr, code := c.run("deploy", name, "--promote", "staging->production", "--yes", "--force")
	if code != 0 {
		t.Fatalf("promote --force exited %d:\nstdout:\n%s\nstderr:\n%s", code, out, stderr)
	}
	if !strings.Contains(stderr, "OVERRIDDEN by --force") {
		t.Errorf("expected the override to be disclosed, got stderr:\n%s", stderr)
	}
	if _, err := os.Stat(prodLog); err != nil {
		t.Errorf("production should have been deployed under --force: %v", err)
	}

	hj, _, _ := c.run("deploy", name, "--history", "--env", "production", "--json")
	var hist map[string]any
	_ = json.Unmarshal([]byte(hj), &hist)
	deploys, _ := hist["deploys"].([]any)
	if len(deploys) != 1 {
		t.Fatalf("production deploys = %d, want 1", len(deploys))
	}
	row, _ := deploys[0].(map[string]any)
	if forced, _ := row["forced"].(bool); !forced {
		t.Errorf("forced promotion receipt should record forced=true, got %#v", row)
	}
}

func TestCommitNoStaged(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	name := "committer"
	c.gitRepo(name) // clean tree -> nothing staged
	// commit with nothing staged returns before any LLM call -- token-free path.
	out, stderr, code := c.run("commit", name)
	if code != 1 {
		t.Fatalf("commit with nothing staged: exit %d, want 1\nstdout=%q stderr=%q", code, out, stderr)
	}
	if !strings.Contains(stderr, "nothing staged") {
		t.Errorf("expected 'nothing staged' guidance, got: %q", stderr)
	}
}

func TestSessionsAndStats(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	c.seedClaudeSession(repo, "sess-alpha")

	if out, _, code := c.run("sessions", "alpha"); code != 0 || !strings.Contains(out, "session") {
		t.Errorf("sessions exit %d:\n%s", code, out)
	}
	if _, _, code := c.run("sessions", "alpha", "--graph"); code != 0 {
		t.Errorf("sessions --graph exit %d", code)
	}
	queueOut, queueErr, queueCode := c.run("sessions", "--graph", "--all", "--label-queue", "--json")
	if queueCode != 0 {
		t.Fatalf("sessions --label-queue exit %d: %s", queueCode, queueErr)
	}
	var queue struct {
		Corpus struct {
			MinimumLabels int `json:"minimum_labels"`
		} `json:"corpus"`
		Candidates []json.RawMessage `json:"candidates"`
		ReviewPack struct {
			ID              string `json:"id"`
			FeatureRevision string `json:"feature_revision"`
			CandidateCount  int    `json:"candidate_count"`
		} `json:"review_pack"`
	}
	if err := json.Unmarshal([]byte(queueOut), &queue); err != nil {
		t.Fatalf("sessions --label-queue returned invalid JSON: %v\n%s", err, queueOut)
	}
	if queue.Corpus.MinimumLabels != sessiongraph.MinimumTrainingLabels || queue.Candidates == nil ||
		queue.ReviewPack.ID == "" || queue.ReviewPack.FeatureRevision != sessiongraph.CurrentLinkFeatureRevision ||
		queue.ReviewPack.CandidateCount != len(queue.Candidates) {
		t.Fatalf("sessions --label-queue contract missing corpus/candidates/review pack: %s", queueOut)
	}
	if out, _, code := c.run("stats", "alpha"); code != 0 || !strings.Contains(out, "alpha") {
		t.Errorf("stats exit %d:\n%s", code, out)
	}
}

// TestChatsearch drives the fleet-wide conversation search over a real seeded
// transcript: a hit, the empty-query usage error, the --role filter, and the
// --json object shape.
func TestChatsearch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("alpha")
	c.seedClaudeSession(repo, "sess-alpha") // user turn: "please run the tests"
	c.seedCodexSession(repo, "sess-codex")  // codex turns about "codex retry logic"

	// A phrase from the seeded USER turn is found, naming the project + session.
	out, _, code := c.run("chatsearch", "run the tests")
	if code != 0 {
		t.Fatalf("chatsearch exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "alpha") || !strings.Contains(out, "sess-alpha") {
		t.Errorf("chatsearch missing project/session:\n%s", out)
	}

	// Cross-engine: a codex-only phrase finds the codex session, tagged.
	cxOut, _, code := c.run("chatsearch", "codex retry logic")
	if code != 0 {
		t.Fatalf("chatsearch codex exit %d:\n%s", code, cxOut)
	}
	if !strings.Contains(cxOut, "sess-codex") || !strings.Contains(cxOut, "[codex@default]") {
		t.Errorf("chatsearch should find the codex session tagged [codex@default]:\n%s", cxOut)
	}

	// No query is a usage error (exit 2), like `search`.
	if _, _, code := c.run("chatsearch"); code != 2 {
		t.Errorf("chatsearch w/o query exit = %d, want 2", code)
	}

	// --role assistant excludes the user-only phrase (0 hits, clean exit).
	if out, _, code := c.run("chatsearch", "--role", "assistant", "please run"); code != 0 ||
		!strings.Contains(out, "No conversation matches") {
		t.Errorf("chatsearch --role assistant should miss the user phrase: exit %d\n%s", code, out)
	}

	// --json is a top-level object with the documented keys.
	jout, _, code := c.run("chatsearch", "--json", "run the tests")
	if code != 0 {
		t.Fatalf("chatsearch --json exit %d:\n%s", code, jout)
	}
	var payload struct {
		Query     string `json:"query"`
		TotalHits int    `json:"total_hits"`
		Results   []struct {
			Project  string `json:"project"`
			Sessions []struct {
				SessionID string `json:"session_id"`
			} `json:"sessions"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(jout), &payload); err != nil {
		t.Fatalf("chatsearch --json not valid JSON: %v\n%s", err, jout)
	}
	if payload.TotalHits < 1 || len(payload.Results) < 1 ||
		payload.Results[0].Project != "alpha" ||
		len(payload.Results[0].Sessions) < 1 ||
		payload.Results[0].Sessions[0].SessionID != "sess-alpha" {
		t.Errorf("chatsearch --json shape/content wrong: %+v", payload)
	}

	// --project scopes to one registered project by name (the chat find
	// bar's "This project" scope, 2026-10-10) -- a second project shares no
	// text with "alpha"'s seeded phrase, so --project beta must find nothing
	// despite the fleet-wide query matching, and --project alpha must still
	// find it. A query with the shared word "the" would pass by coincidence
	// even with scoping broken, so beta's fixture reuses "please run" verbatim
	// to make a scoping failure fail LOUD, not quietly.
	betaRepo := c.gitRepo("beta")
	c.seedClaudeSession(betaRepo, "sess-beta-decoy")

	scopedOut, _, code := c.run("chatsearch", "--project", "beta", "please run")
	if code != 0 {
		t.Fatalf("chatsearch --project beta exit %d:\n%s", code, scopedOut)
	}
	if strings.Contains(scopedOut, "alpha") || strings.Contains(scopedOut, "sess-alpha") {
		t.Errorf("chatsearch --project beta leaked alpha's session:\n%s", scopedOut)
	}

	alphaOnlyOut, _, code := c.run("chatsearch", "--project", "alpha", "please run")
	if code != 0 {
		t.Fatalf("chatsearch --project alpha exit %d:\n%s", code, alphaOnlyOut)
	}
	if !strings.Contains(alphaOnlyOut, "sess-alpha") || strings.Contains(alphaOnlyOut, "beta") {
		t.Errorf("chatsearch --project alpha should find only alpha's session:\n%s", alphaOnlyOut)
	}
}

// TestInbox drives the unified review inbox: the clear-state message, the
// --json object shape, --kind validation, and the behavior that a merely
// QUEUED run (not yet needing review) does not pollute the inbox.
func TestInbox(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// Fresh HOME: nothing needs review. --no-prs keeps it off the network.
	if out, _, code := c.run("inbox", "--no-prs"); code != 0 ||
		!strings.Contains(out, "clear") {
		t.Errorf("empty inbox: exit %d, out=%q", code, out)
	}

	// --json is a top-level object with the documented keys.
	jout, _, code := c.run("inbox", "--no-prs", "--json")
	if code != 0 {
		t.Fatalf("inbox --json exit %d:\n%s", code, jout)
	}
	var payload struct {
		Total  int            `json:"total"`
		ByKind map[string]int `json:"by_kind"`
		Items  []struct {
			Kind    string `json:"kind"`
			Urgency int    `json:"urgency"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(jout), &payload); err != nil {
		t.Fatalf("inbox --json not valid JSON: %v\n%s", err, jout)
	}
	if payload.Total != 0 || len(payload.Items) != 0 {
		t.Errorf("fresh inbox should be empty, got total=%d", payload.Total)
	}

	// A queued task is NOT review-needing, so it stays out of the inbox.
	if _, _, code := c.run("enqueue", "alpha", "do a thing"); code != 0 {
		t.Fatalf("enqueue exit %d", code)
	}
	jout2, _, _ := c.run("inbox", "--no-prs", "--json")
	_ = json.Unmarshal([]byte(jout2), &payload)
	if payload.Total != 0 {
		t.Errorf("a queued run must not appear in the review inbox, got total=%d\n%s", payload.Total, jout2)
	}

	// --kind validation is a usage error (exit 2).
	if _, _, code := c.run("inbox", "--kind", "nonsense"); code != 2 {
		t.Errorf("inbox --kind nonsense exit = %d, want 2", code)
	}
}

func TestExitCodeContracts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// Resolving a non-existent project is exit 1 (a clean error, not a crash).
	if _, _, code := c.run("open", "no-such-project"); code != 1 {
		t.Errorf("open <bogus> exit = %d, want 1", code)
	}
	// A token-spending verb invoked with no task is a usage error (exit 2),
	// NOT a spawned agent -- proves arg validation gates before any claude call.
	if _, _, code := c.run("ask", "alpha"); code != 2 {
		t.Errorf("ask with no task exit = %d, want 2", code)
	}
}

// TestOpenCloudTeleportMutualExclusion pins that --cloud/--teleport (the
// remote cloud-session dispatch added 2026-09-23) refuse to combine with
// each other or with any local --open target, and that the check runs
// BEFORE resolving a project or spawning claude -- exit 2 with no claude
// call, proven hermetically (no claude binary needed on PATH for this test).
func TestOpenCloudTeleportMutualExclusion(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	if _, _, code := c.run("open", "alpha", "--cloud", "do a thing", "--teleport"); code != 2 {
		t.Errorf("open --cloud --teleport exit = %d, want 2", code)
	}
	if _, _, code := c.run("open", "alpha", "--cloud", "do a thing", "--code"); code != 2 {
		t.Errorf("open --cloud --code exit = %d, want 2", code)
	}
	if _, _, code := c.run("open", "alpha", "--teleport", "--terminal"); code != 2 {
		t.Errorf("open --teleport --terminal exit = %d, want 2", code)
	}
	if _, _, code := c.run("open", "alpha", "--cloud", "do a thing", "--agent", "codex"); code != 2 {
		t.Errorf("open --cloud --agent exit = %d, want 2", code)
	}
}

// TestOrchestrateJSONConfirmRule pins the contract conduct set and orchestrate
// inherited: --execute --json without --yes is a usage error with CLEAN
// stdout (the old behavior printed the interactive confirm INTO the JSON
// stream). Bails before any store/provider work, so hermetic + zero spend.
func TestOrchestrateJSONConfirmRule(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("orchestrate", "--goal", "g", "--all", "--execute", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr: %s)", code, stderr)
	}
	if out != "" {
		t.Errorf("stdout must be empty in JSON mode, got %q", out)
	}
	if !strings.Contains(stderr, "needs --yes") {
		t.Errorf("stderr should explain the --yes requirement: %s", stderr)
	}
}

// TestOrchestrateSingleProjectJSON pins the SINGLE-project orchestrate path's
// --json contract (the across path's sibling): --execute --json without --yes
// is a usage error with clean stdout, and a dry-run --json emits the
// {"project","subtasks","dry_run"} plan shape. Hermetic: guards + dry-run
// only, no agent ever spawns, zero LLM spend.
func TestOrchestrateSingleProjectJSON(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")

	// --execute --json without --yes: exit 2, pinned stderr, EMPTY stdout.
	out, stderr, code := c.run("orchestrate", "alpha",
		"--task", "task one", "--task", "task two", "--execute", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr: %s)", code, stderr)
	}
	if out != "" {
		t.Errorf("stdout must be empty in JSON mode, got %q", out)
	}
	if !strings.Contains(stderr, "needs --yes") {
		t.Errorf("stderr should explain the --yes requirement: %s", stderr)
	}

	// Dry-run --json: the plan as a machine-readable object, nothing else on
	// stdout.
	out, _, code = c.run("orchestrate", "alpha",
		"--task", "task one", "--task", "task two", "--json")
	if code != 0 {
		t.Fatalf("dry-run --json exit %d:\n%s", code, out)
	}
	var v struct {
		Project  string `json:"project"`
		DryRun   bool   `json:"dry_run"`
		Subtasks []struct {
			ID   int    `json:"id"`
			Task string `json:"task"`
		} `json:"subtasks"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("dry-run --json not valid JSON: %v\n%s", err, out)
	}
	if v.Project != "alpha" || !v.DryRun {
		t.Errorf("project=%q dry_run=%v, want alpha/true", v.Project, v.DryRun)
	}
	if len(v.Subtasks) != 2 || v.Subtasks[0].ID != 1 || v.Subtasks[0].Task != "task one" ||
		v.Subtasks[1].ID != 2 || v.Subtasks[1].Task != "task two" {
		t.Errorf("subtasks shape unexpected: %+v", v.Subtasks)
	}
}

// TestDesignIntake drives the design->code intake end to end (hermetic, zero
// LLM): a local mockup is copied into design/, a plan-only run is staged and
// visible in the queue, and the guards hold (no args -> 2; junk ref -> 2).
func TestDesignIntake(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	if _, _, code := c.run("design"); code != 2 {
		t.Errorf("no args exit = %d, want 2", code)
	}
	if _, stderr, code := c.run("design", "alpha", "notes.txt"); code != 2 {
		t.Errorf("junk ref exit = %d, want 2 (%s)", code, stderr)
	}

	mock := filepath.Join(c.home, "mock.html")
	writeF(t, mock, "<html><body><h1>Pricing page</h1></body></html>")
	out, stderr, code := c.run("design", "alpha", mock, "--goal", "responsive")
	if code != 0 {
		t.Fatalf("design exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "staged the design task") {
		t.Errorf("output missing staging confirmation:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "design", "mock.html")); err != nil {
		t.Errorf("mockup not copied into design/: %v", err)
	}
	qout, _, _ := c.run("queue")
	if !strings.Contains(qout, "alpha") || !strings.Contains(strings.ToLower(qout), "design") {
		t.Errorf("queue should show the staged design run:\n%s", qout)
	}
}

// TestModelPicker covers the local-model picker's contracts WITHOUT touching a
// live server (a real ollama on this dev box must not make the suite
// non-hermetic): an unreachable --url fails cleanly rather than silently
// "succeeding", and --clear is a safe no-op that persists.
func TestModelPicker(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// A dead server is a clean, actionable error -- never a false success.
	out, errOut, code := c.run("model", "--url", "http://127.0.0.1:1/v1")
	if code == 0 {
		t.Errorf("model against a dead server should exit non-zero, got 0:\n%s", out)
	}
	if !strings.Contains(errOut+out, "can't reach") {
		t.Errorf("want an actionable unreachable-server message, got:\n%s\n%s", out, errOut)
	}

	// --clear is safe with nothing configured, and reports the fallback.
	out, _, code = c.run("model", "--clear")
	if code != 0 {
		t.Fatalf("model --clear exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "cleared") {
		t.Errorf("model --clear should confirm; got:\n%s", out)
	}

	// Setting a model with no server and no --force must not silently write.
	if _, _, code = c.run("model", "some-model"); code == 0 {
		t.Error("setting a model with no reachable server should fail, got exit 0")
	}
}

// TestPolicyVerb covers the fleet-policy surface end to end in a hermetic
// HOME: the shipped floor denies, unsafe-allow lifts WITH the disclosure
// warning, ask folds to deny for unattended, and rm restores the floor.
func TestPolicyVerb(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	out, _, code := c.run("policy", "test", "git push origin dev")
	if code != 1 || !strings.Contains(out, "DENY") {
		t.Fatalf("floor should deny git push: exit=%d\n%s", code, out)
	}

	out, _, code = c.run("policy", "add", "unsafe-allow", "git push")
	if code != 0 || !strings.Contains(out, "LIFTS") {
		t.Fatalf("unsafe-allow add must warn about the lift:\n%s", out)
	}
	out, _, _ = c.run("policy", "test", "git push origin dev")
	if !strings.Contains(out, "ALLOW") {
		t.Fatalf("lifted git push should be allowed:\n%s", out)
	}
	// The lift is visible in ls.
	out, _, _ = c.run("policy")
	if !strings.Contains(out, "LIFTED") {
		t.Fatalf("policy ls must surface the lift:\n%s", out)
	}

	// Ask tier + the unattended fold note.
	c.run("policy", "add", "ask", "docker push")
	out, _, _ = c.run("policy", "test", "docker push x")
	if !strings.Contains(out, "ASK") || !strings.Contains(out, "UNATTENDED") {
		t.Fatalf("ask verdict must note the unattended deny:\n%s", out)
	}

	// rm restores the floor.
	c.run("policy", "rm", "unsafe-allow", "git push")
	out, _, _ = c.run("policy", "test", "git push origin dev")
	if !strings.Contains(out, "DENY") {
		t.Fatalf("rm must restore the floor deny:\n%s", out)
	}

	// JSON contract: object with verdicts.
	out, _, code = c.run("policy", "test", "gh pr merge", "--json")
	if code != 1 || !strings.Contains(out, "\"unattended_verdict\"") {
		t.Fatalf("policy test --json shape: exit=%d\n%s", code, out)
	}
}

// TestPolicyProjectWrites: `policy add <tier> "<pat>" <project>` writes the
// repo manifest's [policy] table section-scoped -- the manifest's own keys
// survive, the rule is honored per-project, and rm cleans up the section.
func TestPolicyProjectWrites(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("polproj")
	if out, _, code := c.run("add", dir); code != 0 {
		t.Fatalf("add failed:\n%s", out)
	}
	manifest := dir + "/commandem.toml"

	out, _, code := c.run("policy", "add", "ask", "docker push", "polproj")
	if code != 0 {
		t.Fatalf("project add failed (%d):\n%s", code, out)
	}
	// The rule is scoped: project test says ASK, global test says ALLOW.
	out, _, _ = c.run("policy", "test", "docker push x", "polproj")
	if !strings.Contains(out, "ASK") {
		t.Fatalf("project-scoped ask not honored:\n%s", out)
	}
	out, _, _ = c.run("policy", "test", "docker push x")
	if !strings.Contains(out, "ALLOW") {
		t.Fatalf("global scope must be unaffected:\n%s", out)
	}
	// The manifest's original content survived the section write.
	b, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "[policy]") || !strings.Contains(string(b), `ask = ["docker push"]`) {
		t.Fatalf("manifest [policy] table missing:\n%s", b)
	}
	if !strings.Contains(string(b), "name =") {
		t.Fatalf("manifest's own keys were damaged:\n%s", b)
	}
	// rm drops the rule and the now-empty section.
	c.run("policy", "rm", "ask", "docker push", "polproj")
	b, _ = os.ReadFile(manifest)
	if strings.Contains(string(b), "[policy]") {
		t.Fatalf("empty [policy] section should be removed:\n%s", b)
	}
}

// `commandem skills` enumerates .claude/skills packages (dir + SKILL.md
// frontmatter) per project; a repo without any lists as empty, not an error.
func TestSkillsListsSkillPackages(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("skillproj")
	if _, errOut, code := c.run("add", dir); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	sd := filepath.Join(dir, ".claude", "skills", "deploy-checklist")
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(sd, "SKILL.md"),
		"---\nname: deploy-checklist\ndescription: Steps before shipping\n---\nBody\n")
	// A bundled resource beside SKILL.md should count.
	writeF(t, filepath.Join(sd, "checklist.sh"), "#!/bin/sh\n")
	out, errOut, code := c.run("skills", "skillproj")
	if code != 0 {
		t.Fatalf("skills exited %d: %s", code, errOut)
	}
	for _, want := range []string{"deploy-checklist", "Steps before shipping", "+1 bundled"} {
		if !strings.Contains(out, want) {
			t.Errorf("skills output missing %q:\n%s", want, out)
		}
	}
	out, _, code = c.run("skills", "--json", "skillproj")
	if code != 0 || !strings.Contains(out, `"resources": 1`) {
		t.Errorf("skills --json wrong (code %d):\n%s", code, out)
	}
}

// `skills install <proj:name> <target>` copies the package; re-running is
// in-sync; a diverged copy shows DRIFT in the listing.
func TestSkillsInstallAndDrift(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	src := c.gitRepo("skillsrc")
	dst := c.gitRepo("skilldst")
	sd := filepath.Join(src, ".claude", "skills", "lint-ritual")
	if err := os.MkdirAll(sd, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(sd, "SKILL.md"), "---\nname: lint-ritual\ndescription: Lint before commit\n---\nBody\n")
	out, errOut, code := c.run("skills", "install", "skillsrc:lint-ritual", "skilldst", "--yes")
	if code != 0 {
		t.Fatalf("install exited %d: %s%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dst, ".claude", "skills", "lint-ritual", "SKILL.md")); err != nil {
		t.Fatalf("skill not copied: %v", err)
	}
	// Idempotent: second run reports in-sync, writes nothing.
	out, _, code = c.run("skills", "install", "skillsrc:lint-ritual", "skilldst", "--yes")
	if code != 0 || !strings.Contains(out, "in-sync") {
		t.Errorf("re-install not in-sync (code %d):\n%s", code, out)
	}
	// Diverge the copy -> the fleet listing marks DRIFT.
	writeF(t, filepath.Join(dst, ".claude", "skills", "lint-ritual", "SKILL.md"), "---\nname: lint-ritual\ndescription: Lint before commit\n---\nEdited\n")
	out, _, code = c.run("skills")
	if code != 0 || !strings.Contains(out, "DRIFT") {
		t.Errorf("drift not marked (code %d):\n%s", code, out)
	}
}

// `skills install <dir>` (user level) previews, refuses without a TTY or
// --yes, and backs up a differing install instead of silently replacing it.
func TestSkillsInstallUserLevelConfirmAndBackup(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	src := filepath.Join(t.TempDir(), "guarded")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(src, "SKILL.md"), "---\nname: guarded\ndescription: x\n---\nv1\n")
	dest := filepath.Join(c.home, ".claude", "skills", "guarded")
	out, errOut, code := c.run("skills", "install", src)
	if code == 0 || !strings.HasPrefix(errOut, "commandem: ") || !strings.Contains(errOut, "--yes") {
		t.Fatalf("no-TTY install not refused (code %d): %s%s", code, out, errOut)
	}
	if !strings.Contains(out, "SKILL.md") || !strings.Contains(out, dest) {
		t.Errorf("preview missing files/target:\n%s", out)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("skill written without confirmation")
	}
	if _, errOut, code = c.run("skills", "install", src, "--yes"); code != 0 {
		t.Fatalf("--yes install failed: %s", errOut)
	}
	writeF(t, filepath.Join(src, "SKILL.md"), "---\nname: guarded\ndescription: x\n---\nv2\n")
	out, errOut, code = c.run("skills", "install", src, "--yes")
	if code != 0 || !strings.Contains(out, "REPLACED") || !strings.Contains(out, "Backed up") {
		t.Fatalf("overwrite not disclosed (code %d): %s%s", code, out, errOut)
	}
	baks, _ := filepath.Glob(supportPath(c.home, "skill-backups", "guarded.bak-*"))
	if len(baks) != 1 || !strings.Contains(out, baks[0]) {
		t.Fatalf("want one printed backup outside the skills dir, got %v\n%s", baks, out)
	}
	if stray, _ := filepath.Glob(dest + ".bak-*"); len(stray) != 0 {
		t.Fatalf("backup left beside the skill: %v", stray)
	}
	if b, _ := os.ReadFile(filepath.Join(baks[0], "SKILL.md")); !strings.Contains(string(b), "v1") {
		t.Errorf("backup lacks old content: %q", b)
	}
}

// TestSkillsNewScaffoldsSkillPackage drives the AUTHOR rung of the skills
// pillar end to end through the real binary: dry-run previews without
// writing, --apply writes a SKILL.md + eval.toml that `commandem skills`
// immediately lists (the roadmap's own acceptance criterion) and that
// `commandem measure --skill` can load and plan without spending (proving
// the scaffold is measure-ready from creation, not just publish-ready), a
// second --apply refuses to overwrite, and an invalid name is rejected
// before anything is written.
func TestSkillsNewScaffoldsSkillPackage(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("skillauthor")

	// Dry run: prints the plan, writes nothing.
	out, errOut, code := c.run("skills", "new", "release-checklist", "skillauthor")
	if code != 0 {
		t.Fatalf("dry run exited %d: %s%s", code, out, errOut)
	}
	if !strings.Contains(out, "DRY RUN") || !strings.Contains(out, "release-checklist") {
		t.Errorf("dry-run output missing expected markers:\n%s", out)
	}
	skillDir := filepath.Join(dir, ".claude", "skills", "release-checklist")
	if _, err := os.Stat(skillDir); !os.IsNotExist(err) {
		t.Fatalf("dry run must not write files, stat err = %v", err)
	}

	// Invalid name: refused before anything is written.
	if _, _, code := c.run("skills", "new", "Not Valid!", "skillauthor"); code == 0 {
		t.Fatal("an invalid (non-kebab-case) name should be refused")
	}

	// Apply: writes SKILL.md + eval.toml.
	out, errOut, code = c.run("skills", "new", "release-checklist", "skillauthor", "--apply")
	if code != 0 {
		t.Fatalf("apply exited %d: %s%s", code, out, errOut)
	}
	skillMD := filepath.Join(skillDir, "SKILL.md")
	if _, err := os.Stat(skillMD); err != nil {
		t.Fatalf("SKILL.md not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(skillDir, "eval.toml")); err != nil {
		t.Fatalf("eval.toml not written: %v", err)
	}

	// Acceptance: `commandem skills` immediately lists the new skill, with
	// its REAL description (not the literal ">-" block-scalar indicator --
	// the frontmatter-parser regression this task fixed).
	out, errOut, code = c.run("skills", "skillauthor")
	if code != 0 {
		t.Fatalf("skills exited %d: %s%s", code, out, errOut)
	}
	if !strings.Contains(out, "release-checklist") {
		t.Errorf("new skill not listed:\n%s", out)
	}
	if !strings.Contains(out, "TODO: describe exactly when Claude should use") {
		t.Errorf("listing did not show the scaffolded description text (it may have rendered as the "+
			"literal \">-\" block-scalar indicator instead -- the frontmatter-parser regression this task fixed):\n%s", out)
	}

	// Measure-ready from creation: `measure --skill` loads + plans the
	// scaffolded eval.toml without spending (no --execute).
	out, errOut, code = c.run("measure", "--skill", skillDir)
	if code != 0 {
		t.Fatalf("measure --skill exited %d: %s%s", code, out, errOut)
	}
	if !strings.Contains(out, "skill:release-checklist") || !strings.Contains(out, "Dry-run (free)") {
		t.Errorf("measure --skill plan missing expected markers:\n%s", out)
	}

	// Refuses to overwrite an existing package.
	out, errOut, code = c.run("skills", "new", "release-checklist", "skillauthor", "--apply")
	if code == 0 {
		t.Fatalf("second apply should refuse to overwrite; got exit 0: %s", out)
	}
	if !strings.Contains(errOut, "already exists") {
		t.Errorf("refusal reason missing from stderr:\n%s", errOut)
	}
}

// TestBriefConditionalAndLessons drives the survey C5+C1 surface end to end:
// conditional directive sections render only where the repo's facts say they
// apply, a project's own memory lessons render as a per-project section, the
// managed-block idempotence contract holds (re-apply = in-sync), and an
// applicability CHANGE (a repo gains a Dockerfile) is picked up on the next
// apply.
func TestBriefConditionalAndLessons(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	alpha := c.gitRepo("alpha") // plain repo: no iCloud, no containers
	beta := c.gitRepo("beta")   // container repo
	writeF(t, filepath.Join(beta, "Dockerfile"), "FROM scratch\n")

	// Seed the global directives with two conditional sections + one
	// unconditional one (the support dir under the isolated HOME).
	sup := supportPath(c.home)
	if err := os.MkdirAll(sup, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(sup, "directives.md"),
		"<!-- guidance: not propagated -->\n\n"+
			"## iCloud hygiene\n\nUse the .nosync trick.\n\n"+
			"## Container runtime: OrbStack\n\nUse OrbStack over Docker Desktop.\n\n"+
			"## Always applies\n\nKeep commits small.\n")

	// One lesson recorded for alpha only.
	if out, _, code := c.run("remember", "alpha", "the flag --frobnicate exists only in this repo"); code != 0 {
		t.Fatalf("remember exit %d: %s", code, out)
	}

	if out, _, code := c.run("brief", "--apply"); code != 0 {
		t.Fatalf("brief --apply exit %d:\n%s", code, out)
	}

	alphaMD := mustRead(t, filepath.Join(alpha, "CLAUDE.md"))
	for _, want := range []string{"## Always applies", "Keep commits small.",
		"## Lessons from your own history", "--frobnicate"} {
		if !strings.Contains(alphaMD, want) {
			t.Errorf("alpha CLAUDE.md missing %q:\n%s", want, alphaMD)
		}
	}
	for _, gone := range []string{"OrbStack", "iCloud hygiene", "not propagated"} {
		if strings.Contains(alphaMD, gone) {
			t.Errorf("alpha CLAUDE.md should not contain %q", gone)
		}
	}

	betaMD := mustRead(t, filepath.Join(beta, "CLAUDE.md"))
	if !strings.Contains(betaMD, "Use OrbStack over Docker Desktop.") {
		t.Errorf("beta (has Dockerfile) missing the container section:\n%s", betaMD)
	}
	for _, gone := range []string{"iCloud hygiene", "Lessons from your own history"} {
		if strings.Contains(betaMD, gone) {
			t.Errorf("beta CLAUDE.md should not contain %q", gone)
		}
	}

	// Idempotence: an immediate re-apply changes nothing.
	out, _, code := c.run("brief", "--apply")
	if code != 0 || !strings.Contains(out, "in-sync") || !strings.Contains(out, "applied to 0 file(s)") {
		t.Errorf("re-apply should be in-sync/0 changes:\n%s", out)
	}

	// Applicability change: alpha gains a compose file -> next apply
	// renders the container section there.
	writeF(t, filepath.Join(alpha, "compose.yaml"), "services: {}\n")
	if out, _, code := c.run("brief", "--apply"); code != 0 || !strings.Contains(out, "update") {
		t.Fatalf("post-change apply should update alpha (exit %d):\n%s", code, out)
	}
	if got := mustRead(t, filepath.Join(alpha, "CLAUDE.md")); !strings.Contains(got, "OrbStack") {
		t.Errorf("alpha did not pick up the container section after gaining compose.yaml:\n%s", got)
	}
}

// The no-remote doctor check exists because of a real incident: the
// Polaris->Commandem rename silently dropped origin from the flagship repo
// itself, and a month of work sat on a single disk with nothing surfacing
// it. Three contracts pinned here: a remoteless git repo is flagged, adding
// a remote clears it, and forge = "none" is the disclosed local-only opt-out.
func TestDoctorNoRemote(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	out, _, code := c.run("doctor")
	if code != 0 {
		t.Fatalf("doctor exit %d (findings must stay report-only):\n%s", code, out)
	}
	if !strings.Contains(out, "NO remote") || !strings.Contains(out, "alpha") {
		t.Errorf("remoteless repo not flagged:\n%s", out)
	}

	// A remote clears it. Adding one is offline (no fetch happens).
	if o, err := exec.Command("git", "-C", dir, "remote", "add", "origin",
		"https://example.invalid/alpha.git").CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v\n%s", err, o)
	}
	if out, _, _ = c.run("doctor"); strings.Contains(out, "NO remote") {
		t.Errorf("flag persists after a remote was added:\n%s", out)
	}

	// forge = "none" opts a deliberately local-only repo out.
	bdir := c.gitRepo("beta")
	f, err := os.OpenFile(filepath.Join(bdir, "commandem.toml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("forge = \"none\"\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if out, _, _ = c.run("doctor"); strings.Contains(out, "NO remote") {
		t.Errorf("forge = \"none\" repo still flagged:\n%s", out)
	}
}

func TestSessionsProviderListingAndSelectedView(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	repo := c.gitRepo("history-provider")
	c.seedClaudeSession(repo, "claude-thread")
	c.seedCodexSession(repo, "codex-thread")
	other := c.gitRepo("history-other")
	c.seedCodexSession(other, "foreign-thread")
	for _, agent := range []string{"claude", "codex"} {
		out, stderr, code := c.run("sessions", "--json", "--agent", agent, "history-provider")
		if code != 0 {
			t.Fatalf("%s list: %d %s", agent, code, stderr)
		}
		var result struct {
			Provider string
			Sessions []struct{ ID string }
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		if result.Provider != agent || len(result.Sessions) != 1 || result.Sessions[0].ID != agent+"-thread" {
			t.Fatalf("provider leak: %s", out)
		}
	}
	out, stderr, code := c.run("sessions", "--json", "--view", "--agent", "codex", "--session", "codex-thread", "history-provider")
	if code != 0 || !strings.Contains(out, "codex retry logic") {
		t.Fatalf("Codex view: %d %s %s", code, out, stderr)
	}
	if _, _, code := c.run("sessions", "--view", "--agent", "codex", "--session", "foreign-thread", "history-provider"); code == 0 {
		t.Fatal("resumed foreign project")
	}
	if _, _, code := c.run("sessions", "--json", "--agent", "unsupported", "history-provider"); code != 2 {
		t.Fatalf("unsupported provider exit %d", code)
	}
}

// A flag-first invocation of the recovery inbox must take the exact same
// no-side-effect dispatch as the canonical ordering -- cobra accepts flags
// before positionals for every verb, and this exact ordering used to fall
// through to normal startup, which migrates a legacy ~/Library/Application
// Support/polaris dir to commandem (2026-10-09 audit + fix).
func TestRecoveryInboxFlagFirstOrderingSkipsLegacyMigration(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("the legacy polaris->commandem migration is darwin-only")
	}
	c := newCLI(t)
	legacy := filepath.Join(c.home, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "state.json"), []byte(`{"schema_version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("sync", "--json", "collaboration", "--inspect-recovery-inbox")
	if code != 0 || stderr != "" || !strings.Contains(out, `"recovery_inbox"`) {
		t.Fatalf("flag-first recovery inbox: code=%d stderr=%q out=%q", code, stderr, out)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("legacy polaris dir must survive a flag-first recovery-inbox call: %v", err)
	}
	if _, err := os.Stat(supportPath(c.home)); err == nil {
		t.Fatal("recovery-inbox dispatch must never trigger the legacy migration")
	}
}

// healthPolicyResult returns the policy_readable result for one project from
// `health --json`, plus the exit code.
func healthPolicyResult(t *testing.T, c *cli, project string) (map[string]any, int) {
	t.Helper()
	// --check scopes the display, so the exit code reflects this check alone
	// (a bare fixture fails other hygiene checks and always exits 1).
	out, _, code := c.run("health", project, "--check", "policy_readable", "--json")
	var v struct {
		Health []struct {
			Checks []map[string]any `json:"checks"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("health --json not valid JSON: %v\n%s", err, out)
	}
	for _, hp := range v.Health {
		for _, ch := range hp.Checks {
			if ch["name"] == "policy_readable" {
				return ch, code
			}
		}
	}
	t.Fatalf("no policy_readable check in health output:\n%s", out)
	return nil, code
}

func healthFleetPolicyResult(t *testing.T, c *cli) map[string]any {
	t.Helper()
	out, _, _ := c.run("health", "alpha", "--check", "policy_readable", "--json")
	var v struct {
		Fleet []map[string]any `json:"fleet"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("health --json not valid JSON: %v\n%s", err, out)
	}
	if len(v.Fleet) != 1 {
		t.Fatalf("want exactly one fleet item, got %d:\n%s", len(v.Fleet), out)
	}
	return v.Fleet[0]
}

func TestHealthPolicyReadable(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")
	if ch, code := healthPolicyResult(t, c, "alpha"); ch["status"] != "pass" || code != 0 {
		t.Fatalf("readable policy must pass with exit 0: exit %d, %v", code, ch)
	}
	// An owner policy file that exists but does not parse is ONE fleet item
	// (naming the file and the repair), not a failure of every project; health
	// exits non-zero because dispatch is refused until it is repaired.
	writeF(t, supportPath(c.home, "policy.toml"), "not = = toml\n")
	ch, code := healthPolicyResult(t, c, "alpha")
	if ch["status"] != "pass" {
		t.Fatalf("a bad owner policy must not fail the project check: %v", ch)
	}
	fleet := healthFleetPolicyResult(t, c)
	if fleet["status"] != "fail" || code != 1 || !strings.Contains(fmt.Sprint(fleet["message"]), "policy.toml") {
		t.Fatalf("malformed owner policy: exit %d, fleet %v", code, fleet)
	}
	// Moving it aside restores the shipped default and a pass.
	if err := os.Remove(supportPath(c.home, "policy.toml")); err != nil {
		t.Fatal(err)
	}
	if ch, _ := healthPolicyResult(t, c, "alpha"); ch["status"] != "pass" {
		t.Fatalf("missing owner policy is the default and must pass: %v", ch)
	}
	// A malformed project manifest is flagged too.
	writeF(t, filepath.Join(dir, "commandem.toml"), "name = \n[[")
	if ch, _ := healthPolicyResult(t, c, "alpha"); ch["status"] != "fail" || !strings.Contains(fmt.Sprint(ch["message"]), "commandem.toml") {
		t.Fatalf("malformed project manifest: %v", ch)
	}
}

func (c *cli) runEnvStdin(stdin string, env []string, args ...string) (string, string, int) {
	c.t.Helper()
	cmd := exec.Command(binPath, args...)
	cmd.Env = append(baseEnv(c.home), env...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			c.t.Fatalf("run %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errb.String(), code
}

func TestPrivateCLIHomeKeepsSharedGoCaches(t *testing.T) {
	home := t.TempDir()
	env := baseEnv(home)
	if !slices.Contains(env, "HOME="+home) {
		t.Fatal("CLI subprocess did not receive its private HOME")
	}
	for _, key := range []string{"GOCACHE", "GOMODCACHE"} {
		want := goEnvOf(t, key)
		if !slices.Contains(env, key+"="+want) {
			t.Errorf("CLI subprocess did not inherit the shared %s", key)
		}
	}
}
