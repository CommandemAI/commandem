package main

import (
	"encoding/json"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/privacygate"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/debrief"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/launch"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/probes"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/runreview"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/stream"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// contract/vocab.json is the single source of truth for the enum-like
// wire strings that cross the Go<->Swift (and Go<->MCP) build boundary.
// This test asserts the GO consts exactly match it; a matching Swift
// test (WireVocabTests) asserts the menubar's WireVocab does too. A
// rename on either side fails its test, which is the whole point: these
// strings are compared as literals across independently-built binaries,
// so silent drift mis-buckets projects, hides Approve buttons, etc.
type wireVocab struct {
	SourceAvailabilitySources []string `json:"source_availability_sources"`
	SourceAvailabilityStates  []string `json:"source_availability_states"`
	SourceAvailabilityReasons []string `json:"source_availability_reasons"`
	RunFailureKinds           []string `json:"run_failure_kinds"`
	ReceiptBranchStates       []string `json:"receipt_branch_states"`
	BridgeFixStates           []string `json:"bridge_fix_states"`
	Buckets                   []string `json:"buckets"`
	BucketLabels              map[string]struct {
		Short string `json:"short"`
		Long  string `json:"long"`
		Icon  string `json:"icon"`
	} `json:"bucket_labels"`
	AgentPhases           []string `json:"agent_phases"`
	CheckStatuses         []string `json:"check_statuses"`
	HealthStatusReasons   []string `json:"health_status_reasons"`
	DirectiveDriftStates  []string `json:"directive_drift_states"`
	MonitorStatuses       []string `json:"monitor_statuses"`
	StreamEvents          []string `json:"stream_events"`
	ChatLaneStates        []string `json:"chat_lane_states"`
	ChatPrivacyPhases     []string `json:"chat_privacy_phases"`
	ChatPrivacyAuthorship []string `json:"chat_privacy_authorship"`
	PrivacyTriggerKinds   []string `json:"privacy_trigger_kinds"`
	PrivacyOwnerRules     []string `json:"privacy_owner_messages_rules"`
	PrivacyRuleSources    []string `json:"privacy_rule_sources"`
	PrivacyRuleIDs        []string `json:"privacy_rule_ids"`
	PrivacyCauses         []string `json:"privacy_decision_causes"`
	RunPrivacy            []string `json:"run_privacy"`
	LaunchEnforcedBy      []string `json:"launch_enforced_by"`
	LaunchDoneStates      []string `json:"launch_done_states"`
	LaunchHistory         []string `json:"launch_history_states"`
	OutcomeCheck          []string `json:"agentdef_outcome_check_states"`
	UsageLaneCoverage     []string `json:"usage_lane_coverage_states"`
	ActivityKinds         []string `json:"activity_kinds"`
	InstructionWriters    []string `json:"instruction_change_writers"`
	ProbeKinds            []string `json:"probe_kinds"`
	ProbeNoun             struct {
		Feature  string `json:"feature"`
		Singular string `json:"singular"`
		Plural   string `json:"plural"`
	} `json:"probe_noun"`
	DefaultRegistryURL string   `json:"default_registry_url"`
	EventTopics        []string `json:"event_topics"`
}

func loadVocab(t *testing.T) wireVocab {
	t.Helper()
	// Tests run with CWD = package dir (cmd/commandem); the fixture is at
	// the repo root.
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatalf("read contract/vocab.json: %v", err)
	}
	var v wireVocab
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("parse contract/vocab.json: %v", err)
	}
	return v
}

func assertSetEqual(t *testing.T, name string, got, want []string) {
	t.Helper()
	g := append([]string(nil), got...)
	w := append([]string(nil), want...)
	sort.Strings(g)
	sort.Strings(w)
	if len(g) != len(w) {
		t.Errorf("%s: %d Go consts vs %d fixture values\n  go:    %v\n  fixture: %v",
			name, len(g), len(w), g, w)
		return
	}
	for i := range g {
		if g[i] != w[i] {
			t.Errorf("%s: drift between Go consts and contract/vocab.json\n  go:      %v\n  fixture: %v",
				name, g, w)
			return
		}
	}
}

func TestGoVocabMatchesContract(t *testing.T) {
	v := loadVocab(t)
	assertSetEqual(t, "source_availability_sources", []string{string(contract.SourceAvailabilityPolaris)}, v.SourceAvailabilitySources)
	assertSetEqual(t, "source_availability_states", []string{string(contract.SourceAvailabilityIncomplete)}, v.SourceAvailabilityStates)
	assertSetEqual(t, "source_availability_reasons", []string{string(contract.SourceAvailabilityFanoutDeadline), string(contract.SourceAvailabilityFanoutCancelled)}, v.SourceAvailabilityReasons)
	assertSetEqual(t, "run_failure_kinds", runreview.FailureKinds(), v.RunFailureKinds)
	assertSetEqual(t, "receipt_branch_states", agents.ReceiptBranchStates(), v.ReceiptBranchStates)
	assertSetEqual(t, "bridge_fix_states", observeFixStates(), v.BridgeFixStates)

	assertSetEqual(t, "activity_kinds", activity.ValidKinds, v.ActivityKinds)
	assertSetEqual(t, "probe_kinds", probes.Kinds(), v.ProbeKinds)
	if v.ProbeNoun.Feature != probes.Feature || v.ProbeNoun.Singular != probes.Singular || v.ProbeNoun.Plural != probes.Plural {
		t.Errorf("probe_noun drift: fixture %+v vs Go %q/%q/%q", v.ProbeNoun, probes.Feature, probes.Singular, probes.Plural)
	}
	if probes.Count(1) != "1 "+v.ProbeNoun.Singular || probes.Count(2) != "2 "+v.ProbeNoun.Plural {
		t.Errorf("Count does not use the fixture forms: %q %q", probes.Count(1), probes.Count(2))
	}
	assertSetEqual(t, "instruction_change_writers", []string{
		string(instructions.WriterOwnerCommit), string(instructions.WriterThirdPartyCommit), string(instructions.WriterAgentRun),
		string(instructions.WriterDependencyInstall), string(instructions.WriterChat), string(instructions.WriterOwnerPresumed),
		string(instructions.WriterUnknown)}, v.InstructionWriters)

	assertSetEqual(t, "buckets",
		[]string{rules.BucketAttention, rules.BucketActive, rules.BucketQuiet},
		v.Buckets)

	if len(v.BucketLabels) != len(rules.BucketLabels) {
		t.Errorf("bucket_labels: contract has %d entries, rules.BucketLabels %d", len(v.BucketLabels), len(rules.BucketLabels))
	}
	for k, want := range rules.BucketLabels {
		got, ok := v.BucketLabels[k]
		if !ok || got.Short != want.Short || got.Long != want.Long || got.Icon != want.Icon {
			t.Errorf("bucket_labels[%q]: contract %+v, rules %+v", k, got, want)
		}
	}

	assertSetEqual(t, "agent_phases", []string{
		string(agents.Queued), string(agents.Planning), string(agents.Planned),
		string(agents.AwaitingApproval), string(agents.AwaitingContextReview), string(agents.Executing), string(agents.Executed),
		string(agents.Running), string(agents.WaitingQuota), string(agents.Done), string(agents.Failed), string(agents.Killed), string(agents.Dismissed),
	}, v.AgentPhases)

	assertSetEqual(t, "check_statuses",
		[]string{string(health.StatusPass), string(health.StatusFail), string(health.StatusSkip)},
		v.CheckStatuses)

	assertSetEqual(t, "health_status_reasons",
		[]string{string(health.ReasonNotConfigured), string(health.ReasonStale)},
		v.HealthStatusReasons)

	assertSetEqual(t, "directive_drift_states",
		[]string{string(brief.DriftCurrent), string(brief.DriftStale), string(brief.DriftDeferred), string(brief.DriftMissing)},
		v.DirectiveDriftStates)

	assertSetEqual(t, "monitor_statuses",
		[]string{string(monitor.StatusUp), string(monitor.StatusDown), string(monitor.StatusUnknown)},
		v.MonitorStatuses)

	assertSetEqual(t, "chat_lane_states", []string{
		chatlanes.StateBusy, chatlanes.StateIdle, chatlanes.StateAwaitingApproval,
	}, v.ChatLaneStates)

	assertSetEqual(t, "usage_lane_coverage_states", []string{
		fleetLaneCoverageAvailable, fleetLaneCoverageMissing, fleetLaneCoverageInvalid,
		fleetLaneCoveragePartial, fleetLaneCoverageStale,
	}, v.UsageLaneCoverage)

	assertSetEqual(t, "agentdef_outcome_check_states", []string{
		outcomeCheckNone, outcomeCheckReady, outcomeCheckNotSetUp, outcomeCheckInvalid,
	}, v.OutcomeCheck)

	assertSetEqual(t, "chat_privacy_phases", []string{
		string(agents.ChatPrivacyPhaseStartup), string(agents.ChatPrivacyPhaseTurn),
		string(agents.ChatPrivacyPhaseSteer), string(agents.ChatPrivacyPhaseContinuation),
	}, v.ChatPrivacyPhases)

	authorship := make([]string, 0, len(privacygate.AuthorshipValues))
	for _, a := range privacygate.AuthorshipValues {
		authorship = append(authorship, string(a))
	}
	assertSetEqual(t, "chat_privacy_authorship", authorship, v.ChatPrivacyAuthorship)
	assertSetEqual(t, "privacy_trigger_kinds", privacygate.TriggerKinds, v.PrivacyTriggerKinds)
	assertSetEqual(t, "privacy_owner_messages_rules", []string{privacygate.RuleLabel, privacygate.RuleAsk, privacygate.RuleBlock}, v.PrivacyOwnerRules)
	assertSetEqual(t, "privacy_rule_sources", []string{privacygate.SourceDefault, privacygate.SourceGlobal, privacygate.SourceProject, privacygate.SourceClassification}, v.PrivacyRuleSources)
	assertSetEqual(t, "privacy_rule_ids", []string{privacygate.RowOwnerLabel, privacygate.RowOwnerAsk, privacygate.RowOwnerBlock, privacygate.RowCoveredValue, privacygate.RowLogOnly, privacygate.RowOtherAsk, privacygate.RowOtherBlock, privacygate.RowPostureLabel}, v.PrivacyRuleIDs)
	assertSetEqual(t, "privacy_decision_causes", []string{
		string(privacydata.CauseSatisfied), string(privacydata.CauseCredential), string(privacydata.CauseMinimumPosture),
		string(privacydata.CauseClassificationPosture), string(privacydata.CauseRestrictedContext),
		string(privacydata.CauseProviderPosture), string(privacydata.CauseSensitiveCategories),
		string(privacydata.CauseSensitiveFindings), string(privacydata.CauseStrictMode),
	}, v.PrivacyCauses)
	assertSetEqual(t, "run_privacy", []string{
		agents.PrivacyStandard, agents.PrivacyIncognito, agents.PrivacyStrict, agents.PrivacyUnknown,
	}, v.RunPrivacy)

	assertSetEqual(t, "launch_enforced_by", []string{
		launch.KernelSandbox, launch.AgentSandbox, launch.DenyList, launch.RunCap, launch.None, launch.Unknown,
	}, v.LaunchEnforcedBy)
	assertSetEqual(t, "launch_done_states", []string{launch.DoneGate, launch.DoneNoGate}, v.LaunchDoneStates)
	assertSetEqual(t, "launch_history_states", []string{launch.HistoryKnown, launch.HistoryNone, launch.HistoryUnknown}, v.LaunchHistory)

	assertSetEqual(t, "stream_events", []string{
		stream.EventHello, stream.EventSnapshot, stream.EventAttentionEnter,
		stream.EventAttentionLeave, stream.EventApprovals, stream.EventMonitorSnapshot,
		stream.EventMonitorDelta, stream.EventDeployFailed, stream.EventError,
		stream.EventYOLO,
	}, v.StreamEvents)
}

// TestContinuityReasonsMatchContract pins internal/agents.ContinuityReason's
// wire values against contract/vocab.json's continuity_reasons array; the
// Swift side asserts the same fixture in WireVocabTests. Mission m-b78d462e
// task 2 stamps these into ChatEvent's hello/message events, a Go<->Swift
// wire boundary like every other enum here, so it gets the same lockstep
// guard rather than a hand-typed Swift mirror that can silently drift.
func TestContinuityReasonsMatchContract(t *testing.T) {
	var v struct {
		ContinuityReasons []string `json:"continuity_reasons"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(agents.AllContinuityReasons()))
	for _, r := range agents.AllContinuityReasons() {
		got = append(got, string(r))
	}
	assertSetEqual(t, "continuity_reasons", got, v.ContinuityReasons)
}

// TestPersonaEnforcementMatchesContract pins the chat hello's
// persona_enforcement values (internal/agents/personadelivery.go) against
// contract/vocab.json; WireVocabTests asserts the same fixture Swift-side.
func TestPersonaEnforcementMatchesContract(t *testing.T) {
	var v struct {
		PersonaEnforcement []string `json:"persona_enforcement"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "persona_enforcement", agents.PersonaEnforcements(), v.PersonaEnforcement)
}

// TestFailureKindsMatchContract pins agents.AllFailureKinds() (the
// tool_result FailureKind classification -- see internal/agents/
// toolfailure.go) against contract/vocab.json's tool_failure_kinds array;
// the Swift side asserts the same fixture in WireVocabTests.
func TestFailureKindsMatchContract(t *testing.T) {
	var v struct {
		ToolFailureKinds []string `json:"tool_failure_kinds"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "tool_failure_kinds", agents.AllFailureKinds(), v.ToolFailureKinds)
}

// TestApprovalJournalVocabMatchesContract pins the approval journal's cause
// and resolution lists (internal/agents/approvaljournal.go) against
// contract/vocab.json; the Swift side asserts the same file in WireVocabTests.
func TestApprovalJournalVocabMatchesContract(t *testing.T) {
	var v struct {
		Causes      []string `json:"approval_causes"`
		Resolutions []string `json:"approval_resolutions"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "approval_causes", agents.AllApprovalCauses(), v.Causes)
	assertSetEqual(t, "approval_resolutions", agents.AllApprovalResolutions(), v.Resolutions)
}

// TestProtectedEntryVocabMatchesContract pins the named default-floor entries,
// the approval list and its card labels (internal/agentpolicy/protected_vocab.go)
// against contract/vocab.json (package FA-2). The Swift side asserts the same
// keys in WireVocabTests.
func TestProtectedEntryVocabMatchesContract(t *testing.T) {
	var v struct {
		FloorRules []string          `json:"default_floor_rules"`
		List       []string          `json:"approval_list"`
		Labels     map[string]string `json:"approval_list_labels"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "default_floor_rules", agentpolicy.DefaultFloorRules(), v.FloorRules)
	assertSetEqual(t, "approval_list", agentpolicy.ApprovalListEntries(), v.List)
	want := agentpolicy.ApprovalListLabels()
	if len(v.Labels) != len(want) {
		t.Errorf("approval_list_labels: %d fixture labels vs %d Go labels", len(v.Labels), len(want))
	}
	for k, w := range want {
		if v.Labels[k] != w {
			t.Errorf("approval_list_labels[%q] = %q, want %q", k, v.Labels[k], w)
		}
		if strings.Contains(w, "\u2014") || strings.Contains(w, "\u2013") {
			t.Errorf("approval_list_labels[%q] has a dash character", k)
		}
	}
}

// TestSuggestionActionKindsMatchContract pins internal/rules'
// AllSuggestActionKinds() (the closed vocabulary StatusProject/StreamProject's
// additive `action.kind` field draws from -- see docs/design-api-contract.md's
// "Structured suggestion actions" addendum) against contract/vocab.json's
// suggestion_action_kinds array; the Swift side asserts the same fixture in
// WireVocabTests.
func TestSuggestionActionKindsMatchContract(t *testing.T) {
	var v struct {
		SuggestionActionKinds []string `json:"suggestion_action_kinds"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "suggestion_action_kinds", rules.AllSuggestActionKinds(), v.SuggestionActionKinds)
}

// Audit H7: three enum-like sets crossed the Go/Swift boundary with NO
// lockstep guard -- chat modes, autonomy tiers, and the floor/policy
// vocabularies (PolicySettingsPane.swift hand-mirrors all 27 DefaultFloor
// entries with a "keep in sync" comment, which is precisely the drift class
// that already bit once with "auto"). Pin the Go side here; the Swift side
// asserts the same fixture in WireVocabTests.
func TestVocabCoversModesTiersAndFloorModes(t *testing.T) {
	var v struct {
		ChatModes     []string `json:"chat_modes"`
		AutonomyTiers []string `json:"autonomy_tiers"`
		FloorModes    []string `json:"floor_modes"`
		PolicyTiers   []string `json:"policy_tiers"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	// Chat modes must equal agents.ModeNames exactly (order-insensitive).
	want := map[string]bool{}
	for _, m := range agents.ModeNames {
		want[m] = true
	}
	if len(v.ChatModes) != len(want) {
		t.Errorf("vocab chat_modes (%d) != agents.ModeNames (%d)", len(v.ChatModes), len(want))
	}
	for _, m := range v.ChatModes {
		if !want[m] {
			t.Errorf("vocab chat_modes has %q, not in agents.ModeNames", m)
		}
	}
	// AUTONOMY TIERS: round-trip through the real parser, not a count.
	//
	// A count check passes a RENAME, which is precisely the drift this
	// contract exists to stop -- an "awaiting_approval"/"awaiting-approval"
	// mismatch already shipped once and left a branch silently dead. Parsing
	// is the strong direction (an unknown token silently degrades to
	// Standard, so a typo in the vocab would otherwise look fine), and
	// String() closes the other: every tier the code can produce must be
	// named here.
	for _, name := range v.AutonomyTiers {
		if got := agents.ParseAutonomyTier(name).String(); got != name {
			t.Errorf("vocab autonomy_tier %q parses to %q -- unknown tokens degrade to standard, so this is a typo or a rename", name, got)
		}
	}
	seen := map[string]bool{}
	for _, name := range v.AutonomyTiers {
		seen[name] = true
	}
	for _, tier := range []agents.AutonomyTier{
		agents.AutonomyStandard, agents.AutonomyGuarded,
		agents.AutonomyGuardedWeb, agents.AutonomyFull,
	} {
		if !seen[tier.String()] {
			t.Errorf("agents tier %q is missing from vocab autonomy_tiers", tier.String())
		}
	}

	// FLOOR MODES + POLICY TIERS: exact values. These are TOML tokens a user
	// types into policy.toml / a manifest, so a rename is a silent behaviour
	// change on every existing config file -- worse than a compile error and
	// invisible to a count.
	assertSet(t, "floor_modes", v.FloorModes, []string{"hard", "disclosed"})
	assertSet(t, "policy_tiers", v.PolicyTiers,
		[]string{"deny", "ask", "allow", "unsafe_allow"})
}

func assertSet(t *testing.T, name string, got, want []string) {
	t.Helper()
	g := map[string]bool{}
	for _, s := range got {
		g[s] = true
	}
	for _, s := range want {
		if !g[s] {
			t.Errorf("vocab %s is missing %q (have %v)", name, s, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("vocab %s = %v, want exactly %v", name, got, want)
	}
}

// THE FLOOR CATALOG (release gate H7). The hard floor is the one denylist
// subset nothing lifts, and its entries are USER-FACING: a refused run names
// the entry that refused it, and `commandem policy ls/test` prints them. Two
// Go sources already had to stay in lockstep (policy.HardFloor and
// agents.denylistProtectedFloor); pinning the catalog in the wire vocab makes that
// lockstep explicit and survives the build/install boundary the rest of this
// file exists for.
func TestVocabPinsTheHardFloorCatalog(t *testing.T) {
	var v struct {
		HardFloor []string `json:"hard_floor"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	floor := policy.ProtectedFloor()
	if len(v.HardFloor) != len(floor) {
		t.Fatalf("vocab hard_floor has %d entries, policy.ProtectedFloor() has %d -- the floor changed without the contract",
			len(v.HardFloor), len(floor))
	}
	inVocab := map[string]bool{}
	for _, e := range v.HardFloor {
		inVocab[e] = true
	}
	for _, e := range floor {
		if !inVocab[e] {
			t.Errorf("policy.ProtectedFloor() entry %q is missing from vocab hard_floor", e)
		}
	}
	// The floor is a SECURITY claim, so its shape is asserted too: a floor
	// that quietly lost its egress or history-rewrite classes would still
	// pass a pure set comparison after someone edited both sides together.
	for _, must := range []string{"Bash(ssh:*)", "Bash(git reset:*)", "Bash(aws:*)"} {
		if !inVocab[must] {
			t.Errorf("hard_floor lost %q -- the floor's stated categories (egress, history rewrite, cloud CLIs) are part of the claim", must)
		}
	}
}

// TestSwarmVocabMatchesContract pins the Swarms workspace wire vocabulary
// (status lifecycle, verdict, roster states, origins, control events) to
// internal/swarm's consts. The app renders and compares these as literals
// across a build boundary, so a rename must fail here and in WireVocabTests.
func TestSwarmVocabMatchesContract(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatalf("read contract/vocab.json: %v", err)
	}
	var v struct {
		Statuses     []string `json:"swarm_statuses"`
		Verdicts     []string `json:"swarm_verdicts"`
		WorkerStates []string `json:"swarm_worker_states"`
		Origins      []string `json:"swarm_origins"`
		Events       []string `json:"swarm_events"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("parse contract/vocab.json: %v", err)
	}
	var statuses, verdicts, states, origins, events []string
	for _, s := range swarm.Statuses() {
		statuses = append(statuses, string(s))
	}
	for _, s := range swarm.Verdicts() {
		verdicts = append(verdicts, string(s))
	}
	for _, s := range swarm.WorkerStates() {
		states = append(states, string(s))
	}
	for _, s := range swarm.Origins() {
		origins = append(origins, string(s))
	}
	for _, s := range swarm.EventKinds() {
		events = append(events, string(s))
	}
	assertSetEqual(t, "swarm_statuses", statuses, v.Statuses)
	assertSetEqual(t, "swarm_verdicts", verdicts, v.Verdicts)
	assertSetEqual(t, "swarm_worker_states", states, v.WorkerStates)
	assertSetEqual(t, "swarm_origins", origins, v.Origins)
	assertSetEqual(t, "swarm_events", events, v.Events)
}

// TestInboxKindsMatchContract pins AllInboxKinds() -- the closed set of
// InboxItem.Kind values gatherInbox's --kind filter and the commandem_inbox
// MCP tool's enum both validate against -- against contract/vocab.json's
// inbox_kinds, the same lockstep pattern every other wire vocabulary in
// this file uses. "reminder" (D6 agent-owned reminders) is the newest
// addition; see inboxOwnedReminders' doc comment in inbox.go.
func TestInboxKindsMatchContract(t *testing.T) {
	var v struct {
		InboxKinds []string `json:"inbox_kinds"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "inbox_kinds", AllInboxKinds(), v.InboxKinds)
}

// TestMissionStepVocabMatchesContract pins internal/missionstep's
// Step/Trust/Source closed vocabularies (Mission m-fed79cd3 Slice 1/3: the
// derived Mission step track) against contract/vocab.json's mission_steps/
// mission_trust/mission_verify_sources arrays, the same lockstep pattern
// every other wire vocabulary in this file uses. No Swift mirror exists
// yet (the Mission's owner-approved launch scope is Roadmap + Receipts
// Go/JSON only, chat chip/Swarms/web/iOS deferred -- see docs/
// design-mission-phase-trust.md's "Owner decisions, resolved") and
// WireVocabTests' fixture struct does not decode these keys, so adding
// them here does not require (or break) a Swift-side addition; add one
// only if a future Swift consumer needs it and WireVocabTests would
// otherwise fail.
func TestMissionStepVocabMatchesContract(t *testing.T) {
	var v struct {
		MissionSteps         []string `json:"mission_steps"`
		MissionTrust         []string `json:"mission_trust"`
		MissionVerifySources []string `json:"mission_verify_sources"`
		MissionTrustStates   []string `json:"mission_trust_states"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "mission_steps", missionstep.Steps(), v.MissionSteps)
	assertSetEqual(t, "mission_trust", missionstep.Trusts(), v.MissionTrust)
	assertSetEqual(t, "mission_verify_sources", missionstep.Sources(), v.MissionVerifySources)
	// The named state behind the card's trust word (missiongrade.Trust, the
	// one rule). Additive block: mission_trust itself is unchanged.
	assertSetEqual(t, "mission_trust_states", missiongrade.AllTrustStates(), v.MissionTrustStates)
}

// TestSquadronVocabMatchesContract pins internal/squadron's closed vocabularies
// (member statuses, staleness overlay, event kinds) against contract/vocab.json.
// The Swift mirror is asserted by WireVocabTests.testSquadronVocab.
func TestSquadronVocabMatchesContract(t *testing.T) {
	var v struct {
		Statuses        []string `json:"squadron_member_statuses"`
		Staleness       []string `json:"squadron_staleness"`
		MessageKinds    []string `json:"squadron_message_kinds"`
		Events          []string `json:"squadron_events"`
		TaskStates      []string `json:"squadron_task_states"`
		BoardTaskStates []string `json:"squadron_board_task_states"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var statuses, stale []string
	for _, s := range squadron.Statuses {
		statuses = append(statuses, string(s))
	}
	for _, s := range squadron.Stalenesses {
		stale = append(stale, string(s))
	}
	assertSetEqual(t, "squadron_member_statuses", statuses, v.Statuses)
	assertSetEqual(t, "squadron_staleness", stale, v.Staleness)
	assertSetEqual(t, "squadron_message_kinds", squadron.MessageKinds, v.MessageKinds)
	assertSetEqual(t, "squadron_events", squadron.EventKinds, v.Events)
	assertSetEqual(t, "squadron_task_states", squadron.TaskStates, v.TaskStates)
	assertSetEqual(t, "squadron_board_task_states", squadron.BoardTaskStates, v.BoardTaskStates)
}

// TestDebriefVocabMatchesContract pins internal/debrief's closed vocabularies
// (the enums Swift/web/iOS compare) against contract/vocab.json.
func TestDebriefVocabMatchesContract(t *testing.T) {
	var v map[string][]string
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	v = map[string][]string{}
	for k, m := range raw {
		var arr []string
		if json.Unmarshal(m, &arr) == nil {
			v[k] = arr
		}
	}
	assertSetEqual(t, "debrief_gate_states", debrief.GateStates, v["debrief_gate_states"])
	assertSetEqual(t, "debrief_gate_sources", debrief.GateSources, v["debrief_gate_sources"])
	assertSetEqual(t, "debrief_change_states", debrief.ChangeStates, v["debrief_change_states"])
	assertSetEqual(t, "debrief_evidence_states", debrief.EvidenceStates, v["debrief_evidence_states"])
	assertSetEqual(t, "debrief_stopped_by", debrief.StoppedByValues, v["debrief_stopped_by"])
	assertSetEqual(t, "debrief_tristate", debrief.TriState, v["debrief_tristate"])
	assertSetEqual(t, "debrief_left_dirty", debrief.LeftDirtyStates, v["debrief_left_dirty"])
	assertSetEqual(t, "debrief_next_ids", debrief.NextIDs, v["debrief_next_ids"])
}

// TestStageVocabularyMatchesFixture pins internal/missiongrade's closed
// vocabularies (Mission stage, reasons, drifts, done basis, confirmation,
// overrides, check states, primary actions, verification outcomes) against
// contract/vocab.json. The Swift WireVocab mirror is a separate slice.
func TestStageVocabularyMatchesFixture(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	raw := map[string][]string{}
	for k, m := range all {
		var arr []string
		if json.Unmarshal(m, &arr) == nil {
			raw[k] = arr
		}
	}
	var stages []string
	for _, s := range missiongrade.AllStages() {
		stages = append(stages, string(s))
	}
	for key, want := range map[string][]string{
		"mission_stages":        stages,
		"stage_reasons":         missiongrade.AllReasons(),
		"stage_drifts":          missiongrade.AllDrifts(),
		"done_bases":            missiongrade.AllBases(),
		"done_confirmations":    missiongrade.AllConfirmations(),
		"done_overrides":        missiongrade.AllOverrides(),
		"check_states":          missiongrade.AllCheckStates(),
		"plan_primary_actions":  missiongrade.AllPrimaryActions(),
		"verification_outcomes": missiongrade.AllVerificationOutcomes(),
	} {
		got, ok := raw[key]
		if !ok {
			t.Errorf("contract/vocab.json has no %q block", key)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: drift\n  go:      %v\n  fixture: %v", key, want, got)
		}
	}
}

// TestAccountBillingVocabMatchesContract pins the billing_kind values that
// `model --check-account` and `account status` emit against
// contract/vocab.json. The Swift mirror is asserted by
// WireVocabTests.testAccountBillingVocab.
func TestAccountBillingVocabMatchesContract(t *testing.T) {
	var v struct {
		Kinds []string `json:"account_billing_kinds"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "account_billing_kinds", agentaccount.BillingKinds, v.Kinds)
	for _, kind := range []string{
		agentaccount.ClaudeBillingKind("max", "none"),
		agentaccount.ClaudeBillingKind("", "/login managed key"),
		agentaccount.ClaudeBillingKind("", ""),
	} {
		if !slices.Contains(v.Kinds, kind) {
			t.Errorf("ClaudeBillingKind emitted %q, not in account_billing_kinds", kind)
		}
	}
}

// TestNeedsYouCategoriesMatchContract pins the Needs you category tokens (today
// only "your_steps", the owner-steps group) against contract/vocab.json's
// needs_you_categories; the Swift side asserts the same array (WireVocabTests).
func TestNeedsYouCategoriesMatchContract(t *testing.T) {
	var v struct {
		Categories []string `json:"needs_you_categories"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "needs_you_categories", []string{rules.CategoryYourSteps}, v.Categories)
}

// TestOwnerStepKindsMatchContract pins the owner-step kind tokens against
// contract/vocab.json's owner_step_kinds; WireVocabTests asserts the Swift side.
func TestOwnerStepKindsMatchContract(t *testing.T) {
	var v struct {
		Kinds []string `json:"owner_step_kinds"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "owner_step_kinds", []string{rules.StepKindDecision, rules.StepKindTask}, v.Kinds)
}

// TestOwnerStepLabelsMatchContract pins the two words every client shows for the
// owner-step list and the Admiral entry (Mission m-5ff993a5). Swift
// (WireVocabTests) and Android (OwnerStepLabelsTest) assert the same values.
func TestOwnerStepLabelsMatchContract(t *testing.T) {
	var v struct {
		Labels map[string]string `json:"owner_step_labels"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"your_steps": "Your steps", "admiral": "Admiral"}
	if !reflect.DeepEqual(v.Labels, want) {
		t.Errorf("owner_step_labels = %v, want %v", v.Labels, want)
	}
}

func TestChatErrorClassesMatchContract(t *testing.T) {
	var vocab struct {
		ChatErrorClasses []string `json:"chat_error_classes"`
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "chat_error_classes", agents.AllChatErrorClasses(), vocab.ChatErrorClasses)
}

func TestLaneNamesMatchContract(t *testing.T) {
	var vocab struct {
		LaneNames struct {
			Infix  string `json:"workbench_infix"`
			Format string `json:"workbench_format"`
		} `json:"lane_names"`
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &vocab); err != nil {
		t.Fatal(err)
	}
	if vocab.LaneNames.Infix != announce.WorkbenchInfix || vocab.LaneNames.Format != announce.WorkbenchNameFormat {
		t.Fatalf("lane_names drift: vocab=%+v go=%q %q", vocab.LaneNames, announce.WorkbenchInfix, announce.WorkbenchNameFormat)
	}
}
