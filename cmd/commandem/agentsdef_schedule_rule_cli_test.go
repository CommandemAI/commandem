package main

// Self-contained fixtures; no private baseline overlay dependency.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/triggers"
	"github.com/spf13/pflag"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const scheduleRuleCLIProject778 = "Schedule Draft 778"
const scheduleRuleCLIGoal778 = "Frozen weekly report for schedule export."
const scheduleRuleCLIExpectedTOML778 = `[[rule]]
  name = "agent-schedule-fixture"
  project = "Schedule Draft 778"
  contains = ""
  do = "enqueue"
  task = "Frozen weekly report for schedule export."
  schedule = "@weekly"
  owner = ""
  profile = "fixture-profile"
  fallback = ""
  disabled = false
  event = ""
  for = ""
  count = 0
  include_owner_killed = false
`

type scheduleRuleCLIWitness778 struct {
	Mode     fs.FileMode
	Modified int64
	Bytes    string
	Link     string
}

func scheduleRuleCLITree778(t *testing.T, root string) map[string]scheduleRuleCLIWitness778 {
	t.Helper()
	result := map[string]scheduleRuleCLIWitness778{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		item := scheduleRuleCLIWitness778{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.Bytes = string(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			item.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		result[relative] = item
		return nil
	})
	if err != nil {
		t.Fatal("INVALID_WITNESS_778: cannot inventory owned tree", err)
	}
	return result
}
func scheduleRuleCLIWrite778(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
}
func scheduleRuleCLIHash778(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
func scheduleRuleCLIExpectedRule778() triggers.Rule {
	return triggers.Rule{Name: "agent-schedule-fixture", Project: scheduleRuleCLIProject778, Do: "enqueue", Task: scheduleRuleCLIGoal778, Schedule: "@weekly", Profile: "fixture-profile"}
}
func scheduleRuleCLIAssertRule778(t *testing.T, cfg triggers.Config, expected triggers.Rule) {
	t.Helper()
	if len(cfg.Rules) != 1 {
		t.Fatal("SCHEDULE_RULE_TOML_778: actual output did not contain exactly one rule")
	}
	got := cfg.Rules[0]
	if len(got.DependsOn) != 0 {
		t.Fatal("SCHEDULE_RULE_TOML_778: unexpected dependency")
	}
	got.DependsOn = nil
	expected.DependsOn = nil
	if !reflect.DeepEqual(got, expected) {
		t.Fatal("SCHEDULE_RULE_TOML_778: actual rule differs from independent frozen fields")
	}
}

type scheduleRuleCLIFixture778 struct {
	root, support, project, source string
	definition                     agentdef.Definition
	sourceBytes                    []byte
}
type scheduleRuleCLIInvoke778 func(...string) (int, string, string)
type scheduleRuleCLIHarness778 struct {
	fixture scheduleRuleCLIFixture778
	invoke  scheduleRuleCLIInvoke778
}

func scheduleRuleCLIFixtureBuild778(t *testing.T, root, support string) scheduleRuleCLIFixture778 {
	t.Helper()
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	project := filepath.Join(root, "schedule-project")
	for _, path := range []string{project, support, filepath.Join(support, "projects")} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal("INVALID_SETUP_778", err)
		}
	}
	var declaration bytes.Buffer
	record := struct {
		Name       string `toml:"name"`
		WorkingDir string `toml:"working_dir"`
	}{scheduleRuleCLIProject778, project}
	if err := toml.NewEncoder(&declaration).Encode(record); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	scheduleRuleCLIWrite778(t, filepath.Join(support, "projects", "schedule-draft-778.toml"), declaration.Bytes())
	def := agentdef.New("Schedule Fixture")
	if def.Schema != "commandem.agent" || def.Version != 1 || def.Name != "Schedule Fixture" || def.Slug != "schedule-fixture" {
		t.Fatal("INVALID_SETUP_778: factory differs from independent frozen definition identity")
	}
	def.Description = "Frozen description fallback."
	def.System = "SCHEDULE_SYSTEM_CANARY_778: never needed in output."
	def.Routing.Engine, def.Routing.Role, def.Routing.Account = "local", "worker", "fixture-profile"
	def.Permissions.Mode, def.Permissions.Policy = agentdef.PermissionPlan, "fleet"
	def.Properties.Schedule = &agentdef.Schedule{Cron: "@weekly", Mode: "stage"}
	def.Properties.Outcome = &agentdef.Outcome{Goal: scheduleRuleCLIGoal778}
	if err := agentdef.Validate(def); err != nil {
		t.Fatal("INVALID_SETUP_778: healthy typed definition rejected", err)
	}
	raw, err := agentdef.Encode(def, agentdef.FormatTOML)
	if err != nil {
		t.Fatal("INVALID_SETUP_778: healthy Encode refused", err)
	}
	store := agentdef.OpenProject(project)
	if err := store.SaveProject(def.Slug, raw); err != nil {
		t.Fatal("INVALID_SETUP_778: healthy SaveProject refused", err)
	}
	doc, err := store.LoadProject(def.Slug)
	if err != nil || !reflect.DeepEqual(doc.Definition, def) || !bytes.Equal(doc.Data, raw) {
		t.Fatal("INVALID_SETUP_778: persisted healthy definition differs", err)
	}
	actual, err := os.ReadFile(doc.Path)
	if err != nil || !bytes.Equal(actual, raw) {
		t.Fatal("INVALID_SETUP_778: exact persisted bytes differ", err)
	}
	info, err := os.Stat(doc.Path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("INVALID_SETUP_778: source mode differs", err)
	}
	// Existing trigger state is a sentinel, never the parser-copy destination.
	scheduleRuleCLIWrite778(t, filepath.Join(support, "triggers.toml"), []byte("[[rule]]\nname = \"unrelated-sentinel-778\"\ndo = \"notify\"\ndisabled = true\n"))
	scheduleRuleCLIWrite778(t, filepath.Join(root, "unrelated-owned.txt"), []byte("unrelated owned bytes\n"))
	if err := os.Symlink("unrelated-owned.txt", filepath.Join(root, "unrelated-owned-link")); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	t.Logf("FIXTURE_DELIVERED_778 source_sha256=%s source_bytes=%d slug=%s current_version=%d", scheduleRuleCLIHash778(actual), len(actual), def.Slug, def.Version)
	return scheduleRuleCLIFixture778{root: root, support: support, project: project, source: doc.Path, definition: def, sourceBytes: append([]byte(nil), raw...)}
}

// Frozen public flag inventory. Automatic Cobra --help is parser-owned and
// excluded from mode ownership, just as a normal --help invocation bypasses RunE.
func scheduleRuleCLIExpectedFlags778() map[string]string {
	return map[string]string{
		"json": "bool", "shared": "bool", "with-shared": "bool", "rename": "string", "to": "string", "show": "string", "source": "string", "set": "string",
		"create": "string", "edit": "string", "delete": "string", "description": "string",
		"model": "string", "tools": "string", "instructions": "string", "templates": "bool",
		"template": "string", "check-findings": "string", "check-name": "string", "template-gate": "string", "evidence-path": "string",
		"validate": "string", "compile": "string", "engine": "string", "apply": "bool", "force": "bool",
		"check": "bool", "import": "string", "export": "string", "yaml": "bool", "output": "string",
		"deploy": "bool", "execute": "bool", "yes": "bool", "convert": "string", "encoding": "string", "name": "string",
	}
}

const scheduleRuleCLIUsage778 = "commandem: usage: commandem agents <project> --export <name> --to schedule-rule [--json] (one project and a nonempty export name required; nothing installed or armed)\n"
const scheduleRuleCLILoadFailure778 = "commandem: schedule-rule export cannot load the agent definition\n"
const scheduleRuleCLIStageFailure778 = "commandem: schedule-rule export requires a valid stage-only schedule\n"
const scheduleRuleCLINext778 = "Review the proposal and separately decide whether and how to adopt it; this export is not approval, installation or arming."

func scheduleRuleCLILimits778() []string {
	return []string{
		"Stdout-only draft; no files saved, triggers installed, schedule armed, or task enqueued by this handler.",
		"The project field uses the existing case-insensitive name-substring trigger matcher; it is not an exact-project execution guarantee.",
		"The task/profile fields do not bind execution to this agent definition or prove model availability or policy readiness.",
		"Existing trigger state, adoption, arming and hosted scheduling were not checked.",
		"Saving a trigger can activate existing schedule processing; this draft is not approval to adopt it.",
		"Ordinary CLI startup still applies; no whole-process no-write guarantee.",
	}
}
func scheduleRuleCLIArgs778() []string {
	return []string{"agents", scheduleRuleCLIProject778, "--export", "schedule-fixture", "--to", "schedule-rule", "--json"}
}
func scheduleRuleCLIRefusal778(t *testing.T, h scheduleRuleCLIHarness778, args []string, code int, diagnostic string) {
	t.Helper()
	actual, stdout, stderr := h.invoke(args...)
	if actual != code || stdout != "" || stderr != diagnostic {
		t.Fatalf("SCHEDULE_RULE_REFUSAL_778: code=%d want=%d stdout_empty=%t stderr=%q want=%q", actual, code, stdout == "", stderr, diagnostic)
	}
}

// This struct belongs to the consumer. It does not reuse the production draft,
// Rule's non-JSON schema, the helper's limits slice or baseline overlay symbols.
type scheduleRuleCLIWire778 struct {
	SchemaVersion int      `json:"schema_version"`
	Slug          string   `json:"slug"`
	Project       string   `json:"project"`
	ScheduleMode  string   `json:"schedule_mode"`
	TOML          string   `json:"toml"`
	Status        string   `json:"status"`
	Installed     string   `json:"installed"`
	Armed         string   `json:"armed"`
	Readiness     string   `json:"readiness"`
	Limits        []string `json:"limits"`
	NextStep      string   `json:"next_step"`
}

func scheduleRuleCLIConsumeTOML778(t *testing.T, actual string, expected triggers.Rule) {
	t.Helper()
	var decoded triggers.Config
	metadata, err := toml.Decode(actual, &decoded)
	if err != nil || len(metadata.Undecoded()) != 0 {
		t.Fatal("SCHEDULE_RULE_TOML_778: actual stdout TOML has invalid or unknown fields", err)
	}
	scheduleRuleCLIAssertRule778(t, decoded, expected)
	// An explicit TEST SETUP copy of consumed output, AFTER the command's full
	// owned-tree witness. This expendable root is never adopted or watched.
	parserRoot := t.TempDir()
	if err := os.Chmod(parserRoot, 0o700); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	scheduleRuleCLIWrite778(t, filepath.Join(parserRoot, "triggers.toml"), []byte(actual))
	before := scheduleRuleCLITree778(t, parserRoot)
	prior := os.Getenv("COMMANDEM_HOME")
	t.Setenv("COMMANDEM_HOME", parserRoot)
	loaded, loadErr := triggers.Load()
	t.Setenv("COMMANDEM_HOME", prior)
	if loadErr != nil {
		t.Fatal("SCHEDULE_RULE_PARSER_778: real triggers.Load refused consumed output", loadErr)
	}
	scheduleRuleCLIAssertRule778(t, loaded, expected)
	if !reflect.DeepEqual(before, scheduleRuleCLITree778(t, parserRoot)) {
		t.Fatal("SCHEDULE_RULE_PARSER_778: loader changed test-owned parser copy")
	}
}
func scheduleRuleCLIConsumeJSON778(t *testing.T, actual string, expected triggers.Rule, exactTOML string) scheduleRuleCLIWire778 {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(actual))
	var envelope map[string]json.RawMessage
	if err := decoder.Decode(&envelope); err != nil {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: actual stdout not JSON", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: trailing output")
	}
	raw, ok := envelope["schedule_rule_draft"]
	if len(envelope) != 1 || !ok {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: expected exactly schedule_rule_draft")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: invalid draft", err)
	}
	// Establish healthy consumed TOML BEFORE the trust projection assertions.
	// C6 must fail on a trust omission/promotion with the rule still healthy.
	var actualTOML string
	if value, present := fields["toml"]; !present || string(value) == "null" || json.Unmarshal(value, &actualTOML) != nil {
		t.Fatal("SCHEDULE_RULE_TOML_778: absent or malformed actual TOML")
	}
	scheduleRuleCLIConsumeTOML778(t, actualTOML, expected)
	if exactTOML != "" && actualTOML != exactTOML {
		t.Fatal("SCHEDULE_RULE_TOML_778: renderer bytes changed")
	}
	for key, want := range map[string]string{"status": "unreviewed_draft_not_written", "installed": "NOT_CHECKED", "armed": "NOT_CHECKED", "readiness": "NOT_CHECKED", "next_step": scheduleRuleCLINext778} {
		var got string
		value, present := fields[key]
		if !present || string(value) == "null" || json.Unmarshal(value, &got) != nil || got != want {
			t.Fatalf("SCHEDULE_RULE_TRUST_PROMOTION_778: missing or promoted %s with healthy actual TOML", key)
		}
	}
	var actualLimits []string
	if value, present := fields["limits"]; !present || string(value) == "null" || json.Unmarshal(value, &actualLimits) != nil || actualLimits == nil || !reflect.DeepEqual(actualLimits, scheduleRuleCLILimits778()) {
		t.Fatal("SCHEDULE_RULE_TRUST_PROMOTION_778: missing or changed limits with healthy actual TOML")
	}
	var draft scheduleRuleCLIWire778
	if err := json.Unmarshal(raw, &draft); err != nil {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: invalid draft types", err)
	}
	keys := []string{"schema_version", "slug", "project", "schedule_mode", "toml", "status", "installed", "armed", "readiness", "limits", "next_step"}
	if len(fields) != len(keys) {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: draft must have exactly eleven fields")
	}
	for _, key := range keys {
		if value, ok := fields[key]; !ok || string(value) == "null" {
			t.Fatal("SCHEDULE_RULE_ENVELOPE_778: absent/null field", key)
		}
	}
	if draft.SchemaVersion != 1 || draft.Slug != "schedule-fixture" || draft.Project != scheduleRuleCLIProject778 || draft.ScheduleMode != "stage" {
		t.Fatal("SCHEDULE_RULE_ENVELOPE_778: identity/schema/mode differs")
	}
	if strings.Contains(actual, "SCHEDULE_SYSTEM_CANARY_778") {
		t.Fatal("SCHEDULE_RULE_PRIVACY_778: unused system prompt exposed")
	}
	return draft
}
func scheduleRuleCLICompilePayload778(t *testing.T, stdout string) {
	t.Helper()
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(stdout), &envelope) != nil || len(envelope) != 1 || envelope["compile"] == nil {
		t.Fatal("INVALID_COMPILE_CONTROL_778: actual named compile payload absent")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(envelope["compile"], &fields) != nil || string(fields["applied"]) != "false" {
		t.Fatal("INVALID_COMPILE_CONTROL_778: actual explicit applied=false field absent")
	}
	var preview struct {
		Slug    string `json:"slug"`
		Applied bool   `json:"applied"`
		Targets []struct {
			Target string            `json:"target"`
			Files  []json.RawMessage `json:"files"`
		} `json:"targets"`
	}
	if json.Unmarshal(envelope["compile"], &preview) != nil || preview.Slug != "schedule-fixture" || preview.Applied || len(preview.Targets) != 1 || preview.Targets[0].Target != "local" || len(preview.Targets[0].Files) != 0 {
		t.Fatal("INVALID_COMPILE_CONTROL_778: expected applied=false, one local target and zero Files")
	}
	if strings.Contains(stdout, "SCHEDULE_SYSTEM_CANARY_778") {
		t.Fatal("INVALID_COMPILE_CONTROL_778: unexpected system output")
	}
}
func scheduleRuleCLIStoreVariant778(t *testing.T, h scheduleRuleCLIHarness778, def agentdef.Definition, rawOnly bool) {
	t.Helper()
	if rawOnly {
		raw, err := json.Marshal(def)
		if err != nil {
			t.Fatal("INVALID_SETUP_778", err)
		}
		if err := os.Remove(h.fixture.source); err != nil {
			t.Fatal("INVALID_SETUP_778", err)
		}
		scheduleRuleCLIWrite778(t, filepath.Join(filepath.Dir(h.fixture.source), "schedule-fixture.json"), raw)
		return
	}
	raw, err := agentdef.Encode(def, agentdef.FormatTOML)
	if err != nil {
		t.Fatal("INVALID_SETUP_778: supported fixture writer refused", err)
	}
	if err := agentdef.OpenProject(h.fixture.project).SaveProject(def.Slug, raw); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	doc, err := agentdef.OpenProject(h.fixture.project).LoadProject(def.Slug)
	if err != nil || !reflect.DeepEqual(doc.Definition, def) || !bytes.Equal(doc.Data, raw) {
		t.Fatal("INVALID_SETUP_778: persisted variant not delivered", err)
	}
}
func scheduleRuleCLICaptureCobra778(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outR.Close()
		_ = outW.Close()
		t.Fatal("INVALID_SETUP_778", err)
	}
	os.Stdout, os.Stderr = outW, errW
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	read := func(reader *os.File) <-chan string {
		done := make(chan string, 1)
		go func() { raw, _ := io.ReadAll(reader); _ = reader.Close(); done <- string(raw) }()
		return done
	}
	outDone, errDone := read(outR), read(errR)
	root := newRootCmd()
	root.SetOut(outW)
	root.SetErr(errW)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)
	returned := root.Execute()
	_ = outW.Close()
	_ = errW.Close()
	out, diagnostic := <-outDone, <-errDone
	var exit *exitErr
	if returned == nil {
		return 0, out, diagnostic
	}
	if !errors.As(returned, &exit) {
		t.Fatalf("INVALID_PARSER_778: actual Cobra returned error=%q actual_stderr=%q", returned.Error(), diagnostic)
	}
	return exit.code, out, diagnostic
}
func scheduleRuleCLINewCobra778(t *testing.T) scheduleRuleCLIHarness778 {
	t.Helper()
	root := t.TempDir()
	support := filepath.Join(root, "support")
	tools := filepath.Join(root, "tools")
	if err := os.MkdirAll(tools, 0o700); err != nil {
		t.Fatal("INVALID_SETUP_778", err)
	}
	for _, name := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "git", "open", "osascript"} {
		scheduleRuleCLIWrite778(t, filepath.Join(tools, name), []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"))
		if err := os.Chmod(filepath.Join(tools, name), 0o700); err != nil {
			t.Fatal("INVALID_SETUP_778", err)
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("PATH", tools)
	t.Setenv("COMMANDEM_CLAUDE_BIN", filepath.Join(tools, "claude"))
	for _, name := range []string{"claude", "codex", "gemini", "gh", "curl", "wget", "ollama", "git", "open", "osascript"} {
		actual, err := exec.LookPath(name)
		if err != nil || actual != filepath.Join(tools, name) {
			t.Fatal("INVALID_SETUP_778: sentinel tool unavailable")
		}
	}
	h := scheduleRuleCLIHarness778{fixture: scheduleRuleCLIFixtureBuild778(t, root, support)}
	h.invoke = func(args ...string) (int, string, string) {
		before := scheduleRuleCLITree778(t, root)
		code, out, diagnostic := scheduleRuleCLICaptureCobra778(t, args...)
		if !reflect.DeepEqual(before, scheduleRuleCLITree778(t, root)) {
			t.Fatal("INVALID_EFFECT_778: actual Cobra changed whole owned tree")
		}
		if _, err := os.Lstat(filepath.Join(root, "provider-called")); !os.IsNotExist(err) {
			t.Fatal("INVALID_PROVIDER_778: sentinel invoked")
		}
		t.Logf("COMMAND_778 surface=cobra argv=%q stdin_bytes=0 exit=%d stdout_sha256=%s stderr_sha256=%s", args, code, scheduleRuleCLIHash778([]byte(out)), scheduleRuleCLIHash778([]byte(diagnostic)))
		return code, out, diagnostic
	}
	return h
}
func scheduleRuleCLIFlags778(t *testing.T, _ scheduleRuleCLIHarness778) map[string]string {
	t.Helper()
	command, rest, err := newRootCmd().Find([]string{"agents"})
	if err != nil || len(rest) != 0 {
		t.Fatal("INVALID_FLAG_INVENTORY_778: cannot find real agents command", err)
	}
	flags := map[string]string{}
	command.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name != "help" {
			flags[flag.Name] = flag.Value.Type()
		}
	})
	return flags
}

func TestScheduleRuleExportCobraActualJSONAndText(t *testing.T) {
	h := scheduleRuleCLINewCobra778(t)
	code, stdout, stderr := h.invoke(scheduleRuleCLIArgs778()...)
	if code != 0 || stderr != "" {
		t.Fatalf("SCHEDULE_RULE_EXPORT_778: actual public export exit=%d stderr=%q", code, stderr)
	}
	draft := scheduleRuleCLIConsumeJSON778(t, stdout, scheduleRuleCLIExpectedRule778(), scheduleRuleCLIExpectedTOML778)
	draft.Limits[0] = "caller-owned mutation"
	draft.TOML = "caller-owned mutation"
	code, again, stderr := h.invoke(scheduleRuleCLIArgs778()...)
	if code != 0 || stderr != "" || again != stdout {
		t.Fatal("SCHEDULE_RULE_EXPORT_778: actual repeated output changed")
	}
	scheduleRuleCLIConsumeJSON778(t, again, scheduleRuleCLIExpectedRule778(), scheduleRuleCLIExpectedTOML778)
	textArgs := scheduleRuleCLIArgs778()
	textArgs = textArgs[:len(textArgs)-1]
	code, text, stderr := h.invoke(textArgs...)
	if code != 0 || stderr != "" || !strings.HasSuffix(text, scheduleRuleCLIExpectedTOML778) {
		t.Fatal("SCHEDULE_RULE_TEXT_778: actual text lost renderer bytes")
	}
	for _, part := range append(scheduleRuleCLILimits778(), scheduleRuleCLINext778, "\"schedule-fixture\"", "\"Schedule Draft 778\"", "status: unreviewed_draft_not_written", "schedule mode: \"stage\"", "installed: NOT_CHECKED", "armed: NOT_CHECKED", "readiness: NOT_CHECKED") {
		if !strings.Contains(text, part) {
			t.Fatal("SCHEDULE_RULE_TRUST_PROMOTION_778: text lost required disclosure", part)
		}
	}
	if strings.Contains(text, "SCHEDULE_SYSTEM_CANARY_778") {
		t.Fatal("SCHEDULE_RULE_PRIVACY_778: text exposed unused system")
	}
	scheduleRuleCLIConsumeTOML778(t, text[strings.Index(text, "[[rule]]"):], scheduleRuleCLIExpectedRule778())
}
func TestScheduleRuleExportCobraVariantsAndExistingProjectSemantics(t *testing.T) {
	for _, name := range []string{"custom-cron", "description-fallback", "name-fallback", "quoted-task-profile"} {
		t.Run(name, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			def := h.fixture.definition
			expected := scheduleRuleCLIExpectedRule778()
			switch name {
			case "custom-cron":
				def.Properties.Schedule = &agentdef.Schedule{Cron: "  15 7 * * 1  ", Mode: "stage"}
				expected.Schedule = "15 7 * * 1"
			case "description-fallback":
				def.Properties.Outcome = nil
				expected.Task = "Frozen description fallback."
			case "name-fallback":
				def.Properties.Outcome = nil
				def.Description = ""
				expected.Task = "Schedule Fixture"
			case "quoted-task-profile":
				expected.Task = "Bounded \"quoted\" task\n[[rule]]\nname = \"not-a-second-rule\""
				expected.Profile = "profile-\"quoted\"\n[not-a-table]"
				def.Properties.Outcome = &agentdef.Outcome{Goal: expected.Task}
				def.Routing.Account = expected.Profile
			}
			scheduleRuleCLIStoreVariant778(t, h, def, false)
			// Independent Rule fields above constrain semantics. Comparing these
			// transported bytes also requires using the unchanged renderer.
			rendered, _, err := agentdef.RenderSchedule(def, scheduleRuleCLIProject778)
			if err != nil {
				t.Fatal("INVALID_SETUP_778: existing renderer rejected supported variant", err)
			}
			code, stdout, stderr := h.invoke(scheduleRuleCLIArgs778()...)
			if code != 0 || stderr != "" {
				t.Fatalf("SCHEDULE_RULE_VARIANT_778: exit=%d stderr=%q", code, stderr)
			}
			scheduleRuleCLIConsumeJSON778(t, stdout, expected, string(rendered))
		})
	}
	for _, pattern := range []string{"Schedule Draft", "schedule draft 778", "Draft 778"} {
		t.Run(pattern, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			args := scheduleRuleCLIArgs778()
			args[1] = pattern
			code, stdout, stderr := h.invoke(args...)
			if code != 0 || stderr != "" {
				t.Fatal("SCHEDULE_RULE_PROJECT_778: inherited unique project pattern failed", code, stderr)
			}
			scheduleRuleCLIConsumeJSON778(t, stdout, scheduleRuleCLIExpectedRule778(), scheduleRuleCLIExpectedTOML778)
		})
	}
}
func TestScheduleRuleExportCobraCleanRefusalsAndDeliveredSource(t *testing.T) {
	for _, name := range []string{"missing-schedule", "invalid-cron", "nonstage", "future-version", "missing-source", "corrupt-source", "ambiguous-source"} {
		t.Run(name, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			def := h.fixture.definition
			want := scheduleRuleCLILoadFailure778
			switch name {
			case "missing-schedule":
				def.Properties.Schedule = nil
				def.Properties.Outcome = nil
				scheduleRuleCLIStoreVariant778(t, h, def, false)
				want = scheduleRuleCLIStageFailure778
			case "invalid-cron":
				def.Properties.Schedule = &agentdef.Schedule{Cron: "not a cron", Mode: "stage"}
				scheduleRuleCLIStoreVariant778(t, h, def, false)
				want = scheduleRuleCLIStageFailure778
			case "nonstage":
				def.Properties.Schedule = &agentdef.Schedule{Cron: "@weekly", Mode: "execute"}
				if agentdef.Validate(def) == nil {
					t.Fatal("INVALID_SETUP_778: nonstage fixture not an opposite control")
				}
				scheduleRuleCLIStoreVariant778(t, h, def, true)
				if _, err := agentdef.OpenProject(h.fixture.project).LoadProject(def.Slug); err == nil || !strings.Contains(err.Error(), "schedules must use mode=stage") {
					t.Fatal("INVALID_SETUP_778: raw nonstage not refused by existing loader", err)
				}
			case "future-version":
				def.Version = agentdef.CurrentVersion + 1
				scheduleRuleCLIStoreVariant778(t, h, def, true)
				doc, err := agentdef.OpenProject(h.fixture.project).LoadProject(def.Slug)
				if err != nil || doc.Definition.Version != def.Version {
					t.Fatal("INVALID_SETUP_778: future definition not delivered through tolerant existing reader", err)
				}
				want = "commandem: schedule-rule export refuses an unsupported definition version\n"
			case "missing-source":
				if err := os.Remove(h.fixture.source); err != nil {
					t.Fatal("INVALID_SETUP_778", err)
				}
			case "corrupt-source":
				scheduleRuleCLIWrite778(t, h.fixture.source, []byte("not valid = [ TOML"))
			case "ambiguous-source":
				raw, err := json.Marshal(def)
				if err != nil {
					t.Fatal("INVALID_SETUP_778", err)
				}
				scheduleRuleCLIWrite778(t, filepath.Join(filepath.Dir(h.fixture.source), "schedule-fixture.json"), raw)
			}
			scheduleRuleCLIRefusal778(t, h, scheduleRuleCLIArgs778(), 1, want)
			// Presence/Changed ownership must still win before any source read.
			args := append(scheduleRuleCLIArgs778(), "--apply=false")
			scheduleRuleCLIRefusal778(t, h, args, 2, "commandem: schedule-rule export does not support --apply; stdout-only unreviewed draft.\n")
		})
	}
	for _, name := range []string{"blank-export", "punctuation-export", "blank-project", "missing-project", "extra-project"} {
		t.Run(name, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			args := scheduleRuleCLIArgs778()
			switch name {
			case "blank-export":
				args[3] = ""
			case "punctuation-export":
				args[3] = "!!!"
			case "blank-project":
				args[1] = " "
			case "missing-project":
				args = append(args[:1], args[2:]...)
			case "extra-project":
				args = append(args, "extra-owned-operand")
			}
			scheduleRuleCLIRefusal778(t, h, args, 2, scheduleRuleCLIUsage778)
		})
	}
}
func TestScheduleRuleExportCobraBadrouteOwnership(t *testing.T) {
	h := scheduleRuleCLINewCobra778(t)
	code, stdout, stderr := h.invoke("agents", scheduleRuleCLIProject778, "--compile", "schedule-fixture", "--engine", "local", "--apply=false", "--json")
	if code != 0 || stderr != "" {
		t.Fatal("INVALID_COMPILE_CONTROL_778: actual ordinary local preview failed", code, stderr)
	}
	scheduleRuleCLICompilePayload778(t, stdout)
	args := []string{"agents", scheduleRuleCLIProject778, "--export", "schedule-fixture", "--to", "schedule-rule", "--compile", "schedule-fixture", "--engine", "local", "--apply=false", "--json"}
	code, stdout, stderr = h.invoke(args...)
	if code == 0 && stderr == "" {
		// A root-controlled selector omission must reach this precise existing
		// successful compile, not an invented output or generic nonzero path.
		scheduleRuleCLICompilePayload778(t, stdout)
		t.Fatal("SCHEDULE_RULE_MISROUTED_TO_COMPILE_778: actual compile applied=false target=local Files=0; full owned tree preserved")
	}
	if code != 2 || stdout != "" || stderr != "commandem: schedule-rule export does not support --apply; stdout-only unreviewed draft.\n" {
		t.Fatal("SCHEDULE_RULE_OWNERSHIP_778: mixed local preview did not receive exact new-mode refusal", code, stderr)
	}
}
func TestScheduleRuleExportCobraTrustProjection(t *testing.T) {
	h := scheduleRuleCLINewCobra778(t)
	code, stdout, stderr := h.invoke(scheduleRuleCLIArgs778()...)
	if code != 0 || stderr != "" {
		t.Fatal("SCHEDULE_RULE_EXPORT_778: no successful output to qualify trust projection", code, stderr)
	}
	scheduleRuleCLIConsumeJSON778(t, stdout, scheduleRuleCLIExpectedRule778(), scheduleRuleCLIExpectedTOML778)
}
func TestScheduleRuleExportCobraEveryChangedFlagAndEarlierSelectors(t *testing.T) {
	h := scheduleRuleCLINewCobra778(t)
	inventory := scheduleRuleCLIFlags778(t, h)
	if !reflect.DeepEqual(inventory, scheduleRuleCLIExpectedFlags778()) {
		t.Fatal("INVALID_FLAG_INVENTORY_778: actual declared flags differ from reviewed inventory", inventory)
	}
	for name, kind := range inventory {
		switch name {
		case "export", "to", "json":
			continue
		}
		t.Run(name, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			flag := "--" + name + "="
			if kind == "bool" {
				flag += "false"
			} else if kind != "string" {
				t.Fatal("INVALID_FLAG_INVENTORY_778: unsupported flag type", kind)
			}
			args := append(scheduleRuleCLIArgs778(), flag)
			diagnostic := "commandem: schedule-rule export does not support --" + name + "; stdout-only unreviewed draft.\n"
			switch name {
			case "check-findings":
				diagnostic = "commandem: findings check does not support --export; stdin-only location check, no writes.\n"
			case "template-gate", "evidence-path":
				diagnostic = "commandem: template gate does not support --export; stdout-only authored bundle, no handler effects.\n"
			}
			scheduleRuleCLIRefusal778(t, h, args, 2, diagnostic)
		})
	}
}
func TestScheduleRuleExportCobraValuedOperandsAndExactTarget(t *testing.T) {
	h := scheduleRuleCLINewCobra778(t)
	code, stdout, stderr := h.invoke("agents", scheduleRuleCLIProject778, "--export=schedule-fixture", "--to=schedule-rule", "--json=false")
	if code != 0 || stderr != "" || !strings.HasSuffix(stdout, scheduleRuleCLIExpectedTOML778) {
		t.Fatal("SCHEDULE_RULE_OPERAND_778: inline operands/explicit false failed", code, stderr)
	}
	scheduleRuleCLIRefusal778(t, h, []string{"agents", scheduleRuleCLIProject778, "--export", "--", "--to", "schedule-rule", "--json"}, 2, scheduleRuleCLIUsage778)
	scheduleRuleCLIRefusal778(t, h, []string{"agents", scheduleRuleCLIProject778, "--export", "--compile", "--to", "schedule-rule", "--json"}, 1, scheduleRuleCLILoadFailure778)
	scheduleRuleCLIRefusal778(t, h, []string{"agents", scheduleRuleCLIProject778, "--export", "schedule-fixture", "--to", "schedule-rule", "--", "--json"}, 2, scheduleRuleCLIUsage778)
	for _, target := range []string{"Schedule-rule", "schedule-rule ", "--"} {
		args := scheduleRuleCLIArgs778()
		args[5] = target
		scheduleRuleCLIRefusal778(t, h, args, 2, "commandem: --export requires --to managed-agents (got "+strconv.Quote(target)+").\n")
	}
}
func TestScheduleRuleExportCobraInheritedProjectFailures(t *testing.T) {
	for _, name := range []string{"missing", "ambiguous"} {
		t.Run(name, func(t *testing.T) {
			h := scheduleRuleCLINewCobra778(t)
			args := scheduleRuleCLIArgs778()
			switch name {
			case "missing":
				args[1] = "No Such Schedule Project 778"
			case "ambiguous":
				args[1] = "Schedule Draft"
				other := struct {
					Name       string `toml:"name"`
					WorkingDir string `toml:"working_dir"`
				}{"Schedule Draft 778 Second", filepath.Join(h.fixture.root, "second-project")}
				if err := os.MkdirAll(other.WorkingDir, 0o700); err != nil {
					t.Fatal("INVALID_SETUP_778", err)
				}
				var raw bytes.Buffer
				if err := toml.NewEncoder(&raw).Encode(other); err != nil {
					t.Fatal("INVALID_SETUP_778", err)
				}
				scheduleRuleCLIWrite778(t, filepath.Join(h.fixture.support, "projects", "second-schedule.toml"), raw.Bytes())
			}
			code, stdout, stderr := h.invoke(args...)
			if code != 1 || stdout != "" {
				t.Fatal("SCHEDULE_RULE_PROJECT_778: inherited resolver did not refuse", code)
			}
			if name == "missing" && !strings.Contains(stderr, "commandem: no project matches 'No Such Schedule Project 778'.") {
				t.Fatal("SCHEDULE_RULE_PROJECT_778: missing inherited diagnostic")
			}
			if name == "ambiguous" && (!strings.Contains(stderr, "matches multiple") || !strings.Contains(stderr, "Schedule Draft 778 Second")) {
				t.Fatal("SCHEDULE_RULE_PROJECT_778: ambiguous inherited diagnostic")
			}
		})
	}
}
