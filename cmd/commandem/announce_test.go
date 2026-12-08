package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/registry"
)

// TestAnnounceStagesAcrossTargets: `announce --all --json` resolves the
// target set (the shared exec/orchestrate selector) and STAGES one record per
// project -- writing to the cross-process store, spending nothing.
func TestAnnounceStagesAcrossTargets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	registerForTest(t, "repoB", t.TempDir())

	code, out := execVerb(t, "announce", "--all", "pausing pushes, hold", "--json")
	if code != 0 {
		t.Fatalf("announce --all --json exit %d\n%s", code, out)
	}

	var res struct {
		Message  string   `json:"message"`
		Projects []string `json:"projects"`
		Draft    bool     `json:"draft"`
		Staged   int      `json:"staged"`
		IDs      []string `json:"ids"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if res.Staged != 2 || len(res.IDs) != 2 {
		t.Fatalf("want 2 staged, got staged=%d ids=%v", res.Staged, res.IDs)
	}
	if res.Message != "pausing pushes, hold" {
		t.Errorf("message = %q", res.Message)
	}
	// The records actually landed in the store, one per project, raw message
	// (the "[operator]" marker is applied by the delivering app).
	recs, err := announce.List()
	if err != nil {
		t.Fatalf("store list: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("want 2 records on disk, got %d", len(recs))
	}
	got := map[string]bool{}
	for _, r := range recs {
		got[r.Project] = true
		if r.Message != "pausing pushes, hold" {
			t.Errorf("record message = %q (marker must not be baked in)", r.Message)
		}
		if strings.HasPrefix(r.Message, "[operator]") {
			t.Errorf("record should carry the RAW message, got %q", r.Message)
		}
	}
	if !got["repoA"] || !got["repoB"] {
		t.Errorf("both projects should have a record: %v", got)
	}
}

// TestAnnouncePatternAndDraft: a positional pattern targets the matching
// project(s) and --draft rides onto the record.
func TestAnnouncePatternAndDraft(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	registerForTest(t, "repoB", t.TempDir())

	code, out := execVerb(t, "announce", "repoA", "note for A", "--draft", "--json")
	if code != 0 {
		t.Fatalf("announce repoA exit %d\n%s", code, out)
	}
	recs, _ := announce.List()
	if len(recs) != 1 || recs[0].Project != "repoA" || !recs[0].Draft {
		t.Fatalf("want one draft record for repoA, got %+v", recs)
	}
}

// TestAnnounceDryRunStagesNothing: --dry-run previews the targets and writes
// no records.
func TestAnnounceDryRunStagesNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())

	code, out := execVerb(t, "announce", "--all", "x", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "\"dry_run\": true") {
		t.Errorf("dry-run json missing dry_run flag:\n%s", out)
	}
	if recs, _ := announce.List(); len(recs) != 0 {
		t.Fatalf("dry-run should stage nothing, got %d records", len(recs))
	}
}

// TestAnnounceConfirmGate: WITHOUT --yes and WITHOUT --json the verb prompts;
// the test's stdin is not a "y", so it aborts (exit 1) and stages nothing.
// This is the load-bearing cost/quota gate.
func TestAnnounceConfirmGate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())

	// A person at a terminal who does not answer "y" aborts (exit 1).
	prev := announceStdinIsTerminal
	announceStdinIsTerminal = func() bool { return true }
	defer func() { announceStdinIsTerminal = prev }()
	code, out := execVerb(t, "announce", "--all", "should abort")
	if code != 1 {
		t.Fatalf("confirm-declined exit = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "spends one turn") {
		t.Errorf("confirm prompt should disclose the per-live-session turn cost:\n%s", out)
	}
	if recs, _ := announce.List(); len(recs) != 0 {
		t.Fatalf("aborted announce must stage nothing, got %d records", len(recs))
	}
}

// TestAnnounceNoTerminalWithoutYesFailsFast: with no TTY and no --yes the verb
// must not block on a prompt; it refuses (exit 2) and says to pass --yes.
func TestAnnounceNoTerminalWithoutYesFailsFast(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	prev := announceStdinIsTerminal
	announceStdinIsTerminal = func() bool { return false }
	defer func() { announceStdinIsTerminal = prev }()
	code, out := execVerb(t, "announce", "--all", "no prompt")
	if code != 2 || !strings.Contains(out, "--yes") {
		t.Fatalf("exit=%d, want 2 naming --yes\n%s", code, out)
	}
	if recs, _ := announce.List(); len(recs) != 0 {
		t.Fatalf("refused announce must stage nothing, got %d records", len(recs))
	}
}

// TestAnnounceEmptyMessageRejected: no message -> usage error, exit 2.
func TestAnnounceEmptyMessageRejected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	if code, _ := execVerb(t, "announce", "--all", "   "); code != 2 {
		t.Fatalf("blank message exit = %d, want 2", code)
	}
}

// TestAnnounceNoMatchingProjects: an unmatched pattern is a clean exit-1
// error, not a panic or a zero-record success.
func TestAnnounceNoMatchingProjects(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	if code, _ := execVerb(t, "announce", "nonesuch", "hi", "--yes", "--json"); code != 1 {
		t.Fatalf("no-match exit = %d, want 1", code)
	}
}

// 2026-09-25: `announce Commandem` reached all thirteen Commandem-* workbench
// projects because the pattern is a substring match. An exact name must mean
// exactly that project; a partial pattern still broadcasts.
func TestAnnounceExactNameTargetsOnlyThatProject(t *testing.T) {
	all := []registry.ProjectConfig{{Name: "Commandem"}, {Name: "Commandem-opus3"}, {Name: "Commandem-codex"}}
	got := announceExactFirst(all, "commandem")
	if len(got) != 1 || got[0].Name != "Commandem" {
		t.Fatalf("exact pattern = %v, want only Commandem", got)
	}
	if got := announceExactFirst(all, "Commandem-"); len(got) != 3 {
		t.Fatalf("partial pattern narrowed to %d, want the full substring match", len(got))
	}
	if got := announceExactFirst(all, ""); len(got) != 3 {
		t.Fatalf("broadcast (no pattern) narrowed to %d", len(got))
	}
}

// Agent-to-agent addressing (2026-09-25): the sender is inferred from
// COMMANDEM_CHAT_AGENT (set by the chat proxy, inherited by the agent's shell
// commands), --to/--options are recorded, and addressing yourself is refused.
func TestAnnounceAgentAddressing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_AGENT", "Claude")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")

	code, out := execVerb(t, "announce", "repoA", "status?", "--to", "codex",
		"--options", " yes | no ||later ", "--json")
	if code != 0 {
		t.Fatalf("announce exit %d\n%s", code, out)
	}
	recs, _ := announce.List()
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	r := recs[0]
	if r.From != "claude" || r.To != "codex" {
		t.Fatalf("from/to = %q/%q, want claude/codex", r.From, r.To)
	}
	if strings.Join(r.Options, ",") != "yes,no,later" {
		t.Fatalf("options = %q", r.Options)
	}

	if code, _ := execVerb(t, "announce", "repoA", "self", "--to", "claude", "--json"); code != 2 {
		t.Fatalf("addressing the sender itself: exit %d, want 2", code)
	}
}

func TestAnnounceHistoryShowsDurableOutcomeWithoutMessage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := announce.Receipt{
		ID: "announce-1", Project: "repoA", Outcome: announce.OutcomeSkipped,
		StagedAt: time.Unix(1000, 0).UTC(), ResolvedAt: time.Unix(1001, 0).UTC(),
		To: "claude", From: "codex", Reason: announce.ReasonNoMatchingLiveLane,
	}
	if err := announce.WriteReceipt(r); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "announce", "--history", "--json")
	if code != 0 {
		t.Fatalf("history exit %d\n%s", code, out)
	}
	var envelope struct {
		SchemaVersion int                `json:"schema_version"`
		Receipts      []announce.Receipt `json:"receipts"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatalf("history json: %v\n%s", err, out)
	}
	if envelope.SchemaVersion != announce.ReceiptSchemaVersion || len(envelope.Receipts) != 1 {
		t.Fatalf("history envelope = %+v", envelope)
	}
	if envelope.Receipts[0].Outcome != announce.OutcomeSkipped || envelope.Receipts[0].To != "claude" {
		t.Fatalf("receipt = %+v", envelope.Receipts[0])
	}
	if strings.Contains(out, "status?") || strings.Contains(out, `"message"`) || strings.Contains(out, `"options"`) {
		t.Fatalf("history leaked message-shaped content: %s", out)
	}
}

func TestAnnounceHistoryTakesNoProjectOrMessage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if code, _ := execVerb(t, "announce", "repoA", "--history"); code != 2 {
		t.Fatalf("history with positional arg exit = %d, want 2", code)
	}
}

func TestAnnounceSameProviderUsesInheritedLaneIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_AGENT", "codex")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "codex@11111111-1111-4111-8111-111111111111")
	t.Setenv("COMMANDEM_CHAT_PROJECT", "sourceRepo")
	code, out := execVerb(t, "announce", "repoA", "coordinate", "--to", "codex", "--json")
	if code != 0 {
		t.Fatalf("same provider exit %d: %s", code, out)
	}
	recs, err := announce.List()
	if err != nil || len(recs) != 1 {
		t.Fatalf("staged = %v, %v", recs, err)
	}
	if recs[0].FromProject != "sourceRepo" {
		t.Fatalf("reply project = %q", recs[0].FromProject)
	}
	if recs[0].From != "codex@11111111-1111-4111-8111-111111111111" {
		t.Fatalf("sender identity = %q", recs[0].From)
	}
	if code, _ := execVerb(t, "announce", "repoA", "self", "--to", recs[0].From, "--json"); code != 2 {
		t.Fatalf("exact self exit = %d", code)
	}
	if code, out := execVerb(t, "announce", "repoA", "other", "--to", "codex@22222222-2222-4222-8222-222222222222", "--json"); code != 0 {
		t.Fatalf("exact peer exit %d: %s", code, out)
	}
	if code, _ := execVerb(t, "announce", "repoA", "wrong fallback", "--to", "codex@22222222-2222-4222-8222-222222222222", "--draft", "--json"); code != 2 {
		t.Fatalf("exact draft exit = %d, want fail closed", code)
	}
}

func TestAnnounceRefusesMalformedOrMismatchedLaneIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_AGENT", "codex")
	for _, address := range []string{"codex@bad", "claude@11111111-1111-4111-8111-111111111111"} {
		t.Setenv("COMMANDEM_CHAT_ADDRESS", address)
		if code, _ := execVerb(t, "announce", "repoA", "hold", "--to", "claude", "--json"); code != 2 {
			t.Fatalf("identity %q accepted", address)
		}
	}
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
	if code, _ := execVerb(t, "announce", "repoA", "hold", "--to", "codex@bad", "--json"); code != 2 {
		t.Fatal("malformed destination accepted")
	}
	recs, err := announce.List()
	if err != nil || len(recs) != 0 {
		t.Fatalf("invalid routing staged notes: %v, %v", recs, err)
	}
}

func TestAnnounceExactBroadcastNeedsUpgradedAppIdentity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "")
	sender := "codex@11111111-1111-4111-8111-111111111111"
	for _, target := range []string{"", "codex"} {
		if code, _ := execVerb(t, "announce", "repoA", "hold", "--from", sender, "--to", target, "--json"); code != 2 {
			t.Fatalf("unproven app broadcast to %q accepted", target)
		}
	}
	if code, out := execVerb(t, "announce", "repoA", "exact peer", "--from", sender, "--to", "codex@22222222-2222-4222-8222-222222222222", "--json"); code != 0 {
		t.Fatalf("exact pair exit %d: %s", code, out)
	}
}

func TestAnnounceInheritsCustomAPIProviderAddress(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	registerForTest(t, "repoA", t.TempDir())
	t.Setenv("COMMANDEM_CHAT_AGENT", "api:custom")
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "api:custom@11111111-1111-4111-8111-111111111111")
	code, out := execVerb(t, "announce", "repoA", "peer", "--to", "api:custom", "--json")
	if code != 0 {
		t.Fatalf("custom API provider exit %d: %s", code, out)
	}
	recs, err := announce.List()
	if err != nil || len(recs) != 1 || recs[0].From != "api:custom@11111111-1111-4111-8111-111111111111" {
		t.Fatalf("API address = %v, %v", recs, err)
	}
}

func TestAnnounceRefusesExactLaneInAnotherProject(t *testing.T) {
	f := namedBaselineFixture(t)
	namedBaselineLedger(t, f, namedBaselineAddressA)
	registerForTest(t, "other-project", t.TempDir())

	result := chatLanesRun(t, false, "announce", "--to", namedBaselineAddressA, "--yes", "--json", "other-project", "synthetic note")
	if result.code != 2 || result.stdout != "" || !strings.Contains(result.stderr, namedBaselineProject) {
		t.Fatalf("wanted a refusal naming the lane project, got %+v", result)
	}
	recs, err := announce.List()
	if err != nil || len(recs) != 0 {
		t.Fatalf("wrong-project send staged notes: %v, %v", recs, err)
	}
	result = chatLanesRun(t, false, "announce", "--to", namedBaselineAddressA, "--yes", "--json", namedBaselineProject, "synthetic note")
	if result.code != 0 {
		t.Fatalf("same-project route was refused: %+v", result)
	}
}

func TestAnnounceMisformattedExactLaneShowsToHint(t *testing.T) {
	namedBaselineFixture(t)
	for _, args := range [][]string{
		{"announce", "--to", "@" + namedBaselineAddressA, "--yes", namedBaselineProject, "note"},
		{"announce", "--yes", "@" + namedBaselineAddressA, "note"},
	} {
		result := chatLanesRun(t, false, args...)
		if result.code != 2 || !strings.Contains(result.stderr, "--to "+namedBaselineAddressA) {
			t.Errorf("wanted exact --to syntax for %v, got %+v", args, result)
		}
	}
}
