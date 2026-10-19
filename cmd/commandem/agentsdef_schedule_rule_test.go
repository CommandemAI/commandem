package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/triggers"
)

const scheduleRule778Project = "Schedule Draft 778"

var scheduleRule778Limits = []string{
	"Stdout-only draft; no files saved, triggers installed, schedule armed, or task enqueued by this handler.",
	"The project field uses the existing case-insensitive name-substring trigger matcher; it is not an exact-project execution guarantee.",
	"The task/profile fields do not bind execution to this agent definition or prove model availability or policy readiness.",
	"Existing trigger state, adoption, arming and hosted scheduling were not checked.",
	"Saving a trigger can activate existing schedule processing; this draft is not approval to adopt it.",
	"Ordinary CLI startup still applies; no whole-process no-write guarantee.",
}

const scheduleRule778NextStep = "Review the proposal and separately decide whether and how to adopt it; this export is not approval, installation or arming."

func scheduleRule778Fixture() agentdef.Definition {
	def := agentdef.New("Schedule Fixture")
	def.Description = "Frozen description fallback."
	def.System = "SCHEDULE_SYSTEM_CANARY_778: never needed in output."
	def.Routing.Engine = "local"
	def.Routing.Role = "worker"
	def.Routing.Account = "fixture-profile"
	def.Permissions.Mode = "plan"
	def.Properties.Schedule = &agentdef.Schedule{Cron: "@weekly", Mode: "stage"}
	def.Properties.Outcome = &agentdef.Outcome{Goal: "Frozen weekly report for schedule export."}
	return def
}

func scheduleRule778JSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("INVALID helper fixture JSON", err)
	}
	return raw
}

// Test-local wire fields keep the schema assertion independent of the
// production envelope's field names and do not introduce a Rule JSON schema.
type scheduleRule778Wire struct {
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

func scheduleRule778Consume(t *testing.T, draft agentScheduleRuleDraft) scheduleRule778Wire {
	t.Helper()
	// These are actual prospective helper/envelope bytes, not a hand-built
	// expected payload; later Cobra/binary authors must consume real stdout.
	raw := scheduleRule778JSON(t, agentScheduleRuleDraftEnvelope{Draft: draft})
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || len(envelope) != 1 || envelope["schedule_rule_draft"] == nil {
		t.Fatal("not the sole named schedule_rule_draft envelope")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(envelope["schedule_rule_draft"], &fields) != nil || len(fields) != 11 {
		t.Fatal("draft is not an exact eleven-field object")
	}
	for _, name := range []string{"schema_version", "slug", "project", "schedule_mode", "toml", "status", "installed", "armed", "readiness", "limits", "next_step"} {
		if fields[name] == nil || bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
			t.Fatal("missing or null draft field", name)
		}
	}
	var wire scheduleRule778Wire
	if err := json.Unmarshal(envelope["schedule_rule_draft"], &wire); err != nil {
		t.Fatal("draft scalar types differ", err)
	}
	if wire.SchemaVersion != 1 || wire.Slug != "schedule-fixture" || wire.Project != scheduleRule778Project || wire.ScheduleMode != "stage" {
		t.Fatal("wrong independent fixture identity or schema")
	}
	if wire.Status != "unreviewed_draft_not_written" || wire.Installed != "NOT_CHECKED" || wire.Armed != "NOT_CHECKED" || wire.Readiness != "NOT_CHECKED" {
		t.Fatal("DRAFT_TRUST_PROMOTION_778: draft omitted or certified adoption/arming/readiness")
	}
	if wire.Limits == nil || !reflect.DeepEqual(wire.Limits, scheduleRule778Limits) || wire.NextStep != scheduleRule778NextStep {
		t.Fatal("missing exact local-only, matcher, agent-binding or hosted limitations")
	}
	if wire.TOML == "" || !strings.HasSuffix(wire.TOML, "\n") || strings.Contains(string(raw), "SCHEDULE_SYSTEM_CANARY_778") {
		t.Fatal("missing rule bytes or unrelated source prompt exported")
	}
	return wire
}

func scheduleRule778AssertRule(t *testing.T, cfg triggers.Config, task, cron, profile string) {
	t.Helper()
	if len(cfg.Rules) != 1 {
		t.Fatal("expected exactly one independently specified rule")
	}
	rule := cfg.Rules[0]
	if rule.Name != "agent-schedule-fixture" || rule.Project != scheduleRule778Project || rule.Schedule != cron || rule.Do != "enqueue" || rule.Task != task || rule.Profile != profile {
		t.Fatal("consumed rule differs from frozen name/project/action/task/cron/profile")
	}
	if rule.Contains != "" || rule.Owner != "" || len(rule.DependsOn) != 0 || rule.Fallback != "" || rule.Disabled || rule.Event != "" || rule.For != "" || rule.Count != 0 || rule.IncludeOwnerKilled {
		t.Fatal("unexpected matcher, owner, dependency, disabled or event fields")
	}
	// Project is only a label in this rule. This assertion does not promise
	// exact runtime project matching or invocation of the definition's slug.
}

func scheduleRule778Decode(t *testing.T, raw string) triggers.Config {
	t.Helper()
	var cfg triggers.Config
	if _, err := toml.Decode(raw, &cfg); err != nil {
		t.Fatal("actual helper TOML cannot be consumed by real triggers.Config", err)
	}
	return cfg
}

func TestAgentScheduleRuleDraftHelperSchemaAndIndependentConsumedRule(t *testing.T) {
	def := scheduleRule778Fixture()
	if err := agentdef.Validate(def); err != nil {
		t.Fatal("INVALID healthy current Definition", err)
	}
	before := scheduleRule778JSON(t, def)
	draft, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
	if err != nil {
		t.Fatal("healthy new helper refused", err)
	}
	wire := scheduleRule778Consume(t, draft)
	scheduleRule778AssertRule(t, scheduleRule778Decode(t, wire.TOML), "Frozen weekly report for schedule export.", "@weekly", "fixture-profile")
	// Supplemental byte-transport invariant; the independent rule assertions
	// above, not this equality alone, decide whether the draft says the truth.
	rendered, _, err := agentdef.RenderSchedule(def, scheduleRule778Project)
	if err != nil || wire.TOML != string(rendered) {
		t.Fatal("new helper changed accepted renderer bytes", err)
	}
	if !bytes.Equal(before, scheduleRule778JSON(t, def)) {
		t.Fatal("helper mutated loaded Definition")
	}
}

type scheduleRule778Witness struct {
	Mode     os.FileMode
	Modified int64
	Bytes    string
	Symlink  string
}

func scheduleRule778Inventory(t *testing.T, root string) map[string]scheduleRule778Witness {
	t.Helper()
	out := map[string]scheduleRule778Witness{}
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
		witness := scheduleRule778Witness{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			witness.Bytes = string(raw)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			witness.Symlink = target
		}
		out[relative] = witness
		return nil
	})
	if err != nil {
		t.Fatal("INVALID owned fixture inventory", err)
	}
	return out
}

func scheduleRule778OwnedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAgentScheduleRuleDraftHelperSecondOwnedLoadConsumesActualTOML(t *testing.T) {
	root := scheduleRule778OwnedRoot(t)
	home, supportRoot := filepath.Join(root, "home"), filepath.Join(root, "support")
	for _, dir := range []string{home, supportRoot} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	// An existing invalid trigger file cannot turn a pure draft transform into
	// a trigger loader or writer. Successful rendering is not a no-read proof.
	if err := os.WriteFile(filepath.Join(supportRoot, "triggers.toml"), []byte("TRIGGER_STATE_CANARY_778 = ["), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", supportRoot)
	t.Setenv("POLARIS_HOME", "")
	before := scheduleRule778Inventory(t, root)
	draft, err := renderAgentScheduleRuleDraft(scheduleRule778Fixture(), scheduleRule778Project)
	if err != nil {
		t.Fatal("pure draft depended on unrelated installed trigger state", err)
	}
	wire := scheduleRule778Consume(t, draft)
	if strings.Contains(wire.TOML, "TRIGGER_STATE_CANARY_778") || !reflect.DeepEqual(before, scheduleRule778Inventory(t, root)) {
		t.Fatal("helper imported or changed synthetic trigger/support state")
	}

	// This explicit test-owned write is the parser-consumption instrument,
	// not an operation performed or authorized by the helper being tested.
	parserRoot := scheduleRule778OwnedRoot(t)
	t.Setenv("COMMANDEM_HOME", parserRoot)
	target := filepath.Join(parserRoot, "triggers.toml")
	if err := os.WriteFile(target, []byte(wire.TOML), 0600); err != nil {
		t.Fatal(err)
	}
	parserBefore := scheduleRule778Inventory(t, parserRoot)
	cfg, err := triggers.Load()
	if err != nil {
		t.Fatal("real Load refused consumed helper TOML", err)
	}
	scheduleRule778AssertRule(t, cfg, "Frozen weekly report for schedule export.", "@weekly", "fixture-profile")
	if !reflect.DeepEqual(parserBefore, scheduleRule778Inventory(t, parserRoot)) || !reflect.DeepEqual(before, scheduleRule778Inventory(t, root)) {
		t.Fatal("owned parser read or helper changed a fixture tree")
	}
	// No trigger matcher, watch loop, queue, agent, provider or native command
	// is invoked here. Parser acceptance does not mean adoption or arming.
}

func TestAgentScheduleRuleDraftHelperCustomCronFallbackAndTransport(t *testing.T) {
	for _, test := range []struct {
		name    string
		edit    func(*agentdef.Definition)
		task    string
		cron    string
		profile string
	}{
		{"custom-cron", func(def *agentdef.Definition) { def.Properties.Schedule.Cron = "  15 6 * * 1  " }, "Frozen weekly report for schedule export.", "15 6 * * 1", "fixture-profile"},
		{"description", func(def *agentdef.Definition) { def.Properties.Outcome = nil }, "Frozen description fallback.", "@weekly", "fixture-profile"},
		{"name", func(def *agentdef.Definition) { def.Properties.Outcome = nil; def.Description = "" }, "Schedule Fixture", "@weekly", "fixture-profile"},
		{"quoted-task-profile", func(def *agentdef.Definition) {
			def.Properties.Outcome.Goal = "Report \"quoted\" weekly.\n[[rule]] is data."
			def.Routing.Account = "fixture\"profile\nsecond line"
		}, "Report \"quoted\" weekly.\n[[rule]] is data.", "@weekly", "fixture\"profile\nsecond line"},
	} {
		t.Run(test.name, func(t *testing.T) {
			def := scheduleRule778Fixture()
			test.edit(&def)
			if err := agentdef.Validate(def); err != nil {
				t.Fatal("INVALID bounded transport fixture", err)
			}
			before := scheduleRule778JSON(t, def)
			draft, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
			if err != nil {
				t.Fatal("new helper lost supported declared schedule", err)
			}
			wire := scheduleRule778Consume(t, draft)
			scheduleRule778AssertRule(t, scheduleRule778Decode(t, wire.TOML), test.task, test.cron, test.profile)
			if !bytes.Equal(before, scheduleRule778JSON(t, def)) {
				t.Fatal("helper changed transport input")
			}
		})
	}
}

func TestAgentScheduleRuleDraftHelperOwnsProjectionAndIsDeterministic(t *testing.T) {
	def := scheduleRule778Fixture()
	before := scheduleRule778JSON(t, def)
	first, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
	if err != nil {
		t.Fatal(err)
	}
	encoded := scheduleRule778JSON(t, first)
	first.Limits[0], first.TOML, first.Status = "caller-mutated", "caller-mutated", "caller-mutated"
	again, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
	if err != nil || !bytes.Equal(encoded, scheduleRule778JSON(t, again)) || !bytes.Equal(before, scheduleRule778JSON(t, def)) {
		t.Fatal("new helper aliases earlier caller state, mutates Definition or is nondeterministic", err)
	}
}

func TestAgentScheduleRuleDraftHelperTypedInvalidAndAbsentScheduleRefuse(t *testing.T) {
	for _, test := range []struct {
		name  string
		edit  func(*agentdef.Definition)
		cause string
	}{
		{"nil-schedule", func(def *agentdef.Definition) { def.Properties.Schedule = nil }, "schedule-rule export requires a valid stage-only schedule"},
		{"nonstage", func(def *agentdef.Definition) { def.Properties.Schedule.Mode = "execute" }, "schedule-rule export definition is invalid"},
		{"invalid-cron", func(def *agentdef.Definition) { def.Properties.Schedule.Cron = "not a cron" }, "schedule-rule export requires a valid stage-only schedule"},
		{"empty-cron", func(def *agentdef.Definition) { def.Properties.Schedule.Cron = " " }, "schedule-rule export requires a valid stage-only schedule"},
		{"schema", func(def *agentdef.Definition) { def.Schema = "SCHEDULE_SYSTEM_CANARY_778" }, "schedule-rule export definition is invalid"},
		{"zero-version", func(def *agentdef.Definition) { def.Version = 0 }, "schedule-rule export definition is invalid"},
		{"invalid-slug", func(def *agentdef.Definition) { def.Slug = "../SCHEDULE_SYSTEM_CANARY_778" }, "schedule-rule export definition is invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			def := scheduleRule778Fixture()
			test.edit(&def)
			if test.name == "invalid-cron" && agentdef.Validate(def) != nil {
				t.Fatal("INVALID prerequisite: current Definition validation unexpectedly owns cron parsing")
			}
			before := scheduleRule778JSON(t, def)
			got, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
			if err == nil || err.Error() != test.cause || !reflect.DeepEqual(got, agentScheduleRuleDraft{}) {
				t.Fatal("missing fixed refusal or partial draft", err)
			}
			if !bytes.Equal(before, scheduleRule778JSON(t, def)) {
				t.Fatal("refusal mutated invalid/absent declaration")
			}
		})
	}
}

func TestAgentScheduleRuleDraftHelperFutureVersionRefusesBeforeSchedulePolicy(t *testing.T) {
	def := scheduleRule778Fixture()
	def.Version = agentdef.CurrentVersion + 1
	def.Properties.Schedule = nil
	if err := agentdef.Validate(def); err != nil {
		t.Fatal("INVALID prerequisite: existing tolerant reader validation rejected positive future version", err)
	}
	got, err := renderAgentScheduleRuleDraft(def, scheduleRule778Project)
	if err == nil || err.Error() != "schedule-rule export refuses an unsupported definition version" || !reflect.DeepEqual(got, agentScheduleRuleDraft{}) {
		t.Fatal("future policy was interpreted or partial schedule draft returned", err)
	}
}

func TestAgentScheduleRuleDraftHelperProjectRefusalAndRendererTrim(t *testing.T) {
	for _, project := range []string{"", " \t\n", string([]byte{0xff})} {
		got, err := renderAgentScheduleRuleDraft(scheduleRule778Fixture(), project)
		if err == nil || err.Error() != "schedule-rule export requires a project label" || !reflect.DeepEqual(got, agentScheduleRuleDraft{}) {
			t.Fatal("invalid typed project accepted or partial draft", err)
		}
	}
	got, err := renderAgentScheduleRuleDraft(scheduleRule778Fixture(), "  "+scheduleRule778Project+"  ")
	if err != nil {
		t.Fatal("existing renderer's project trimming was lost", err)
	}
	wire := scheduleRule778Consume(t, got)
	scheduleRule778AssertRule(t, scheduleRule778Decode(t, wire.TOML), "Frozen weekly report for schedule export.", "@weekly", "fixture-profile")
}
