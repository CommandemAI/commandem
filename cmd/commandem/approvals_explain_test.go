package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/incognito"
	"github.com/CommandemAI/commandem/internal/interactionevents"
)

// These exercise the actual command tree, not a future projection helper.
// Until --explain exists, its unsupported flag is expected feature RED.
// Compilation, fixture setup and child timeout failures are never feature RED.
// Expected current startup mutation is a separate preregistered mechanism RED;
// all state remains synthetic and private.
func explainFixtureEvent(id, stage, outcome, source string) interactionevents.Event {
	return interactionevents.Event{
		SchemaVersion: 1, ID: id, ApprovalID: id, Family: "approval",
		Stage: stage, Outcome: outcome, Source: source,
		Provider: "claude", ActionClass: "command", Producer: "go_proxy",
		ObservedAt: time.Now().UTC(), Redaction: "content-free",
	}
}

func explainFixtureJournal(t *testing.T, state string, events ...interactionevents.Event) {
	t.Helper()
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal("fixture: cannot create private state")
	}
	var data []byte
	for _, event := range events {
		if err := event.Validate(); err != nil {
			t.Fatal("fixture: invalid synthetic event")
		}
		line, err := json.Marshal(event)
		if err != nil {
			t.Fatal("fixture: cannot encode synthetic event")
		}
		data = append(append(data, line...), '\n')
	}
	if err := os.WriteFile(filepath.Join(state, "interaction_go.jsonl"), data, 0o600); err != nil {
		t.Fatal("fixture: cannot write private journal")
	}
}

func explainFixtureHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, "private-state")
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "local-app-data"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg"))
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("POLARIS_HOME", "")
	t.Chdir(home) // never inspect a repository/owner .env during bootstrap controls
	return state
}

// Include directories and modes so a rename/migration or lock-file creation
// fails the no-mutation control even if a journal's bytes happen to survive.
func explainTreeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[rel] = info.Mode().String()
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(data)
			out[rel] += string(digest[:])
		}
		return nil
	})
	if err != nil {
		t.Fatal("fixture: cannot snapshot private tree")
	}
	return out
}

func requireExplainText(t *testing.T, code int, output string, expected ...string) {
	t.Helper()
	if code != 0 {
		t.Errorf("feature: explanation exit=%d, want 0", code)
	}
	for _, text := range expected {
		if !strings.Contains(output, text) {
			t.Errorf("feature: required fixed explanation missing: %q", text)
		}
	}
}

func TestApprovalsExplainRecordedOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, stage, outcome, source, provider, want string
	}{
		{"timeout_denial", "expired", "timeout", "timeout", "claude", "Recorded Commandem approval timed out and was denied."},
		{"expiry_allowance", "expired", "allow", "timeout", "claude", "Recorded Commandem approval expired with an allow outcome."},
		{"human_denial", "resolved", "deny", "desktop_chat", "claude", "Recorded Commandem approval was denied."},
		{"provider_unknown", "resolved", "unknown", "provider", "other", "Recorded provider resolution has an unknown decision."},
		{"source_unknown", "resolved", "unknown", "other", "claude", "Recorded approval resolution has an unknown decision."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := explainFixtureHome(t)
			const id = "synthetic-recorded-outcome"
			terminal := explainFixtureEvent(id, tc.stage, tc.outcome, tc.source)
			terminal.Provider = tc.provider
			requested := explainFixtureEvent(id, "requested", "", "provider")
			requested.Provider = tc.provider
			presented := explainFixtureEvent(id, "presented", "", "provider")
			presented.Provider = tc.provider
			explainFixtureJournal(t, state, requested, presented, terminal)
			before := explainTreeSnapshot(t, state)
			code, output := execVerb(t, "approvals", "--explain="+id)
			requireExplainText(t, code, output, tc.want)
			if tc.outcome == "allow" && strings.Contains(strings.ToLower(output), "denied") {
				t.Error("discrimination: expiry allowance was described as denial")
			}
			if tc.provider == "other" {
				requireExplainText(t, code, output, "Provider: unknown.")
			}
			if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
				t.Error("mutation: explanation changed private evidence")
			}
		})
	}
}

func TestApprovalsExplainExactIDAndUnobserved(t *testing.T) {
	state := explainFixtureHome(t)
	// Colon and slash collide under approval-registry filename sanitization.
	// The explanation must compare exact journal IDs without that normalization.
	explainFixtureJournal(t, state,
		explainFixtureEvent("synthetic:id", "expired", "timeout", "timeout"),
		explainFixtureEvent("synthetic/id", "expired", "allow", "timeout"),
		explainFixtureEvent("Synthetic:id", "resolved", "unknown", "provider"))
	for _, tc := range []struct{ id, want string }{
		{"synthetic:id", "Recorded Commandem approval timed out and was denied."},
		{"synthetic/id", "Recorded Commandem approval expired with an allow outcome."},
		{"Synthetic:id", "Recorded provider resolution has an unknown decision."},
		{"synthetic", "No matching approval was observed in retained evidence."},
	} {
		code, output := execVerb(t, "approvals", "--explain="+tc.id)
		requireExplainText(t, code, output, tc.want)
		if tc.id == "synthetic" {
			requireExplainText(t, code, output, "ownership remain unknown.", "incognito", "retention", "asynchronous")
		}
	}
}

func TestApprovalsExplainForbidsPayloadBytes(t *testing.T) {
	state := explainFixtureHome(t)
	canaries := []string{
		"CANARY_QUERY_ID", "CANARY_ACCOUNT", "CANARY_SESSION", "CANARY_PROJECT",
		"CANARY_PROVIDER", "CANARY_SOURCE", "CANARY_REASON", "CANARY_SOCKET",
		"CANARY_NONCE", "CANARY_PREVIEW", "CANARY_TOOL", "CANARY_DIFF",
		"https://canary.invalid/private-token",
	}
	event := explainFixtureEvent(canaries[0], "resolved", "unknown", canaries[5])
	event.AccountID, event.SessionID, event.ProjectID = canaries[1], canaries[2], canaries[3]
	event.Provider, event.Reason = canaries[4], canaries[6]
	explainFixtureJournal(t, state, event)
	// Existing fields pass generic token validation, so wholesale Event output
	// would leak these canaries. Separate registry payload catches list fallback.
	registry := filepath.Join(state, "approvals")
	if err := os.Mkdir(registry, 0o700); err != nil {
		t.Fatal("fixture: cannot create synthetic registry")
	}
	entry := map[string]any{
		"id": canaries[0], "project": canaries[3], "owner_pid": os.Getpid(),
		"socket": canaries[7], "nonce": canaries[8], "preview": canaries[9],
		"tool": canaries[10], "diff": canaries[11], "url": canaries[12],
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		t.Fatal("fixture: cannot encode synthetic registry")
	}
	if err := os.WriteFile(filepath.Join(registry, "synthetic.json"), raw, 0o600); err != nil {
		t.Fatal("fixture: cannot write synthetic registry")
	}
	before := explainTreeSnapshot(t, state)
	// execVerb captures both process output streams through the real parser.
	code, output := execVerb(t, "approvals", "--explain="+canaries[0])
	requireExplainText(t, code, output, "Recorded approval resolution has an unknown decision.", "Provider: unknown.")
	if strings.Contains(output, "Recorded provider resolution") {
		t.Error("attribution: arbitrary source acquired provider ownership")
	}
	for i, canary := range canaries {
		if strings.Contains(output, canary) {
			t.Errorf("privacy: forbidden synthetic marker %d reached command output", i)
		}
	}
	if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
		t.Error("mutation: explanation changed private journal or registry")
	}
}

func TestApprovalsExplainLegacyHomeDoesNotMigrate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only")
	}
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("CFFIXED_USER_HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	current := filepath.Join(base, "commandem")
	explainFixtureJournal(t, legacy,
		explainFixtureEvent("synthetic-legacy", "expired", "timeout", "timeout"))
	if err := os.WriteFile(filepath.Join(legacy, "synthetic-sentinel"), []byte("unchanged synthetic legacy state"), 0o600); err != nil {
		t.Fatal("fixture: cannot write legacy sentinel")
	}
	before := explainTreeSnapshot(t, home)
	code, output := explainExecute(t, "approvals", "--explain=synthetic-legacy")
	requireExplainText(t, code, output, "Recorded Commandem approval timed out and was denied.")
	if !reflect.DeepEqual(before, explainTreeSnapshot(t, home)) {
		t.Error("mutation: explanation changed private legacy home")
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Error("mutation: explanation created or migrated current support directory")
	}
}

// Unlike execVerb, this reaches the real execute() bootstrap boundary. Capture
// both streams without printing arbitrary argv, journal fields, or raw errors.
func explainExecute(t *testing.T, args ...string) (int, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal("fixture: cannot capture command output")
	}
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(reader)
		_ = reader.Close()
		done <- string(data)
	}()
	os.Stdout, os.Stderr = writer, writer
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := execute(args)
	_ = writer.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	return code, <-done
}

func TestApprovalsExplainOrdinaryListHealthyControl(t *testing.T) {
	state := explainFixtureHome(t)
	explainFixtureJournal(t, state,
		explainFixtureEvent("healthy-unrelated-journal", "resolved", "allow", "desktop_chat"))
	before := explainTreeSnapshot(t, state)
	code, output := execVerb(t, "approvals", "--json")
	if code != 0 || strings.TrimSpace(output) != "[]" {
		t.Error("control: existing empty pending-list command did not succeed")
	}
	if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
		t.Error("control: empty pending-list unexpectedly changed private fixture")
	}
}

func TestApprovalsExplainKnownAndUnknownSourcesDiscriminate(t *testing.T) {
	state := explainFixtureHome(t)
	known := explainFixtureEvent("provider-source", "resolved", "unknown", "provider")
	unknown := explainFixtureEvent("unknown-source", "resolved", "unknown", "unrecognized-source")
	explainFixtureJournal(t, state, known, unknown)
	code, provider := execVerb(t, "approvals", "--explain=provider-source")
	requireExplainText(t, code, provider, "Recorded provider resolution has an unknown decision.", "Provider: claude.")
	code, other := execVerb(t, "approvals", "--explain=unknown-source")
	requireExplainText(t, code, other, "Recorded approval resolution has an unknown decision.")
	if strings.Contains(other, "Recorded provider resolution") || strings.Contains(other, "unrecognized-source") {
		t.Error("attribution: unknown source was echoed or attributed to provider")
	}
}

func TestApprovalsExplainMissingUnreadableMalformedAndExpiredAreNotOwnership(t *testing.T) {
	for _, mode := range []string{"missing", "unavailable", "malformed", "expired"} {
		t.Run(mode, func(t *testing.T) {
			state := explainFixtureHome(t)
			if err := os.MkdirAll(state, 0o700); err != nil {
				t.Fatal("fixture: cannot create state")
			}
			journal := filepath.Join(state, "interaction_go.jsonl")
			switch mode {
			case "unavailable":
				if err := os.Mkdir(journal, 0o700); err != nil {
					t.Fatal("fixture: cannot create unreadable journal directory")
				}
			case "malformed":
				if err := os.WriteFile(journal, []byte("{MALFORMED_PAYLOAD_CANARY\n"), 0o600); err != nil {
					t.Fatal("fixture: cannot write malformed record")
				}
			case "expired":
				event := explainFixtureEvent("unobserved-query", "expired", "timeout", "timeout")
				event.ObservedAt = time.Now().Add(-31 * 24 * time.Hour)
				explainFixtureJournal(t, state, event)
			}
			before := explainTreeSnapshot(t, state)
			code, output := execVerb(t, "approvals", "--explain=unobserved-query")
			requireExplainText(t, code, output, "No matching approval was observed in retained evidence.", "ownership remain unknown.")
			for _, forbidden := range []string{"unobserved-query", "MALFORMED_PAYLOAD_CANARY", state} {
				if strings.Contains(output, forbidden) {
					t.Error("privacy: diagnostic echoed a query, path or malformed payload")
				}
			}
			if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
				t.Error("mutation: unavailable evidence inspection changed private state")
			}
		})
	}
}

func TestApprovalsExplainConflictingTerminalsDoNotInventAnOutcome(t *testing.T) {
	state := explainFixtureHome(t)
	explainFixtureJournal(t, state,
		explainFixtureEvent("conflicting-terminal", "expired", "allow", "timeout"),
		explainFixtureEvent("conflicting-terminal", "resolved", "deny", "desktop_chat"))
	code, output := execVerb(t, "approvals", "--explain=conflicting-terminal")
	requireExplainText(t, code, output, "Recorded approval evidence is inconsistent; ownership and outcome remain unknown.")
	if strings.Contains(output, "timed out and was denied") {
		t.Error("attribution: conflicting outcomes became a timeout denial")
	}
}

func TestApprovalsExplainJSONUsesOnlyTheSafeProjection(t *testing.T) {
	state := explainFixtureHome(t)
	event := explainFixtureEvent("JSON_QUERY_CANARY", "expired", "allow", "timeout")
	event.ProjectID = "JSON_PROJECT_CANARY"
	explainFixtureJournal(t, state, event)
	code, output := execVerb(t, "approvals", "--json", "--explain=JSON_QUERY_CANARY")
	if code != 0 {
		t.Errorf("feature: JSON explanation exit=%d, want 0", code)
	}
	var projection map[string]any
	if json.Unmarshal([]byte(output), &projection) != nil {
		t.Error("feature: explanation did not emit JSON")
	}
	if projection["kind"] != "commandem.approval-explanation" || projection["state"] != "expired_allow" {
		t.Error("feature: JSON explanation omitted its fixed kind or discriminating state")
	}
	for _, forbidden := range []string{"JSON_QUERY_CANARY", "JSON_PROJECT_CANARY", "approval_id", "event_id", "project_id", "nonce", "preview", "socket"} {
		if strings.Contains(output, forbidden) {
			t.Error("privacy: JSON copied an unsafe event or registry field")
		}
	}
}

func TestApprovalsExplainExecuteBypassesDotenvAndSettings(t *testing.T) {
	state := explainFixtureHome(t)
	t.Chdir(t.TempDir())
	const key = "COMMANDEM_EXPLAIN_DOTENV_CANARY"
	t.Setenv(key, "")
	_ = os.Unsetenv(key)
	t.Setenv("COMMANDEM_NO_DOTENV", "")
	explainFixtureJournal(t, state,
		explainFixtureEvent("execute-query", "expired", "timeout", "timeout"))
	if err := os.WriteFile(filepath.Join(state, ".env"), []byte(key+"=SYNTHETIC_ENV_VALUE\n"), 0o600); err != nil {
		t.Fatal("fixture: cannot write private dotenv")
	}
	before := explainTreeSnapshot(t, state)
	code, output := explainExecute(t, "approvals", "--explain=execute-query")
	requireExplainText(t, code, output, "Recorded Commandem approval timed out and was denied.")
	if _, loaded := os.LookupEnv(key); loaded {
		t.Error("startup: diagnostic loaded private dotenv instead of bypassing startup")
	}
	if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
		t.Error("startup: diagnostic initialized settings/logs/other private state")
	}
	if strings.Contains(output, "SYNTHETIC_ENV_VALUE") {
		t.Error("privacy: dotenv canary reached diagnostic output")
	}
}

func TestApprovalsExplainMalformedExecuteIsReadOnly(t *testing.T) {
	for _, args := range [][]string{
		{"approvals", "--explain="},
		{"approvals", "--explain"},
		{"approvals", "--explain=INVALID_QUERY_CANARY", "--unrecognized-secret=INVALID_VALUE_CANARY"},
		{"approvals", "--explain=INVALID_QUERY_CANARY", "extra"},
		{"approvals", "--explain=INVALID_QUERY_CANARY", "--explain=SECOND_QUERY_CANARY"},
		{"approvals", "--explain=INVALID_QUERY_CANARY\nINJECTED_CANARY"},
	} {
		state := explainFixtureHome(t)
		explainFixtureJournal(t, state,
			explainFixtureEvent("unrelated-query", "resolved", "deny", "desktop_chat"))
		before := explainTreeSnapshot(t, state)
		code, output := explainExecute(t, args...)
		if code != 2 {
			t.Errorf("feature: malformed explanation exit=%d, want 2", code)
		}
		require := "commandem: invalid approval explanation invocation."
		if !strings.Contains(output, require) {
			t.Error("feature: malformed explanation omitted fixed refusal")
		}
		for _, canary := range []string{"INVALID_QUERY_CANARY", "INVALID_VALUE_CANARY", "SECOND_QUERY_CANARY", "INJECTED_CANARY", state} {
			if strings.Contains(output, canary) {
				t.Error("privacy: malformed invocation echoed a supplied value or private path")
			}
		}
		if !reflect.DeepEqual(before, explainTreeSnapshot(t, state)) {
			t.Error("startup: malformed inspection changed private state")
		}
	}
}

// Re-exec the current test executable but call production main() in the child:
// this exercises abandoned-session recovery before execute(), not merely the
// Cobra handler. Explicit fixture markers restore HOME after TestMain isolates
// its own process. No installed-binary or provider claim follows from this.
func TestApprovalsExplainMainStartupIsReadOnly(t *testing.T) {
	if os.Getenv("COMMANDEM_EXPLAIN_MAIN_CHILD") == "1" {
		// TestMain creates this otherwise-empty child-owned temporary HOME;
		// main exits directly, so remove it before replacing HOME to avoid a
		// test-harness leak masquerading as product state mutation.
		temporaryHome := os.Getenv("HOME")
		if !strings.HasPrefix(filepath.Base(temporaryHome), "commandem-cmd-test-home-") {
			os.Exit(91)
		}
		if err := os.Remove(temporaryHome); err != nil {
			os.Exit(91)
		}
		home, state := os.Getenv("COMMANDEM_EXPLAIN_TEST_HOME"), os.Getenv("COMMANDEM_EXPLAIN_TEST_STATE")
		if home == "" {
			os.Exit(91)
		}
		for key, value := range map[string]string{"HOME": home, "CFFIXED_USER_HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": state, "POLARIS_HOME": ""} {
			if err := os.Setenv(key, value); err != nil {
				os.Exit(91)
			}
		}
		os.Args = []string{"commandem", "approvals", "--explain=main-query"}
		main()
		return
	}
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "override", true: "legacy"}[legacy], func(t *testing.T) {
			if legacy && runtime.GOOS != "darwin" {
				t.Skip("legacy support migration is macOS-only")
			}
			home := t.TempDir()
			state := filepath.Join(home, "private-state")
			override := state
			if legacy {
				state = filepath.Join(home, "Library", "Application Support", "polaris")
				override = ""
			}
			explainFixtureJournal(t, state,
				explainFixtureEvent("main-query", "expired", "timeout", "timeout"))
			abandoned := filepath.Join(state, "incognito", "abandoned-fixture")
			if err := os.MkdirAll(abandoned, 0o700); err != nil {
				t.Fatal("fixture: cannot create abandoned state")
			}
			tombstone := []byte(`{"schema_version":1,"id":"abandoned-fixture","pid":2147483647,"state":"active"}`)
			if err := os.WriteFile(filepath.Join(abandoned, "tombstone.json"), tombstone, 0o600); err != nil {
				t.Fatal("fixture: cannot create synthetic tombstone")
			}
			before := explainTreeSnapshot(t, home)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestApprovalsExplainMainStartupIsReadOnly$")
			child.Dir = home
			child.WaitDelay = time.Second
			// The inspected fixture is a deliberate HOME override in the child,
			// not its startup owner state. Keep that launch reference separate so
			// the resolver guard need not be disabled for this read-only control.
			launchHome := t.TempDir()
			child.Env = []string{
				"PATH=" + os.Getenv("PATH"), "HOME=" + launchHome, "CFFIXED_USER_HOME=" + launchHome, "USERPROFILE=" + launchHome,
				"COMMANDEM_HOME=", "POLARIS_HOME=", "COMMANDEM_SUPPORT_DIR=", "POLARIS_SUPPORT_DIR=", "LANG=C", "TMPDIR=" + os.TempDir(),
				"COMMANDEM_EXPLAIN_MAIN_CHILD=1", "COMMANDEM_EXPLAIN_TEST_HOME=" + home,
				"COMMANDEM_EXPLAIN_TEST_STATE=" + override,
			}
			output, err := child.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatal("fixture: main-entry child exceeded its fixed bound")
			}
			if child.ProcessState == nil {
				t.Fatal("fixture: main-entry child failed to launch; no process state")
			}
			if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 91 {
				t.Fatal("fixture: child setup failed before main entry")
			}
			if err != nil {
				t.Errorf("feature: production main-entry explanation failed: %v (startup support refused=%t)", err,
					strings.Contains(string(output), "TEST_SUPPORT_RESOLUTION_REFUSED"))
			}
			requireExplainText(t, 0, string(output), "Recorded Commandem approval timed out and was denied.")
			if !reflect.DeepEqual(before, explainTreeSnapshot(t, home)) {
				t.Error("startup: main-entry explanation purged or migrated synthetic private state")
			}
		})
	}
}

func TestApprovalsExplainNetworkClassDoesNotProveBrowserOwnership(t *testing.T) {
	state := explainFixtureHome(t)
	event := explainFixtureEvent("network-query", "resolved", "allow", "desktop_chat")
	event.ActionClass = "network"
	explainFixtureJournal(t, state, event)
	code, output := execVerb(t, "approvals", "--explain=network-query")
	requireExplainText(t, code, output, "Tool identity and browser ownership remain unknown.")
	for _, claim := range []string{"Browser access granted", "browser permission granted", "browser request was approved"} {
		if strings.Contains(output, claim) {
			t.Error("attribution: generic network class became proven browser authority")
		}
	}
}

func TestApprovalsExplainMarkerInAnotherVerbIsNotHijacked(t *testing.T) {
	explainFixtureHome(t)
	code, output := execVerb(t, "version", "--", "--explain=UNRELATED_VERB_CANARY")
	// version takes no arguments, so it refuses the stray word with its own
	// message (item g of the 2026-12-04 surfaces audit); the point of
	// this test is that it is refused AS version, never routed to approvals.
	// (execVerb reports a cobra-level refusal as 1; the real binary exits 2.)
	if code == 0 {
		t.Errorf("control: version with a stray argument exit=%d, want a refusal (takes no arguments)", code)
	}
	if strings.Contains(output, "approval explanation") || strings.Contains(output, "Recorded Commandem approval") {
		t.Error("routing: marker text in another verb selected approval inspection")
	}
}

func TestApprovalsExplainAbandonedFixtureHealthyControl(t *testing.T) {
	state := explainFixtureHome(t)
	root := filepath.Join(state, "incognito", "abandoned-fixture")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal("fixture: cannot create abandoned control")
	}
	raw := []byte(`{"schema_version":1,"id":"abandoned-fixture","pid":2147483647,"state":"active"}`)
	if err := os.WriteFile(filepath.Join(root, "tombstone.json"), raw, 0o600); err != nil {
		t.Fatal("fixture: cannot seed abandoned control")
	}
	purged, err := incognito.RecoverAbandoned()
	if err != nil || purged != 1 {
		t.Fatal("control: ordinary recovery did not recognize and purge exactly one synthetic abandoned root")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Error("control: synthetic abandoned root survived ordinary recovery")
	}
}
