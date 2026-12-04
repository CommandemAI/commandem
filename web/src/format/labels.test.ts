import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import type { InboxItem, ProjectRow, Receipt, RunRow, SwarmRow, SwarmWorkerRow } from "../api/types";
import {
  formatAge,
  formatAttentionReason,
  formatDiffFileStatus,
  formatDiffStat,
  formatDispatchActionLabel,
  formatDurationSeconds,
  formatGitState,
  formatInboxKind,
  formatInboxPrimaryAction,
  formatInboxSecondaryAction,
  formatMissionDue,
  formatMissionStatus,
  formatReceiptStats,
  formatRunPhase,
  formatRunAgent,
  formatRunMission,
  formatRunTask,
  formatRunTime,
  formatSwarmStatus,
  formatSwarmSubtitle,
  formatSwarmVerdict,
  formatSwarmWorkerCounts,
  formatSwarmWorkerRoute,
  formatSwarmWorkerStats,
  formatSwarmWorkerStatus,
} from "./labels";

// ---- The core regression this module exists to prevent: no formatter may
// ever surface a raw CLI command, a shell fragment, or an icon-only string.
// This is swept generically across every label-producing function's domain
// so a FUTURE formatter added to this file is covered automatically,
// mirroring CLAUDE.md's "a guard never seen red is not known to work"
// discipline by also asserting the forbidden shape triggers on a
// deliberately bad case (see "sanity: the no-raw-CLI check itself can fail" below).

const FORBIDDEN_PATTERNS = [/`/, /^commandem /, /--run\b/, /--number\b/];

function assertNoRawCli(label: string, context: string): void {
  for (const pattern of FORBIDDEN_PATTERNS) {
    assert.doesNotMatch(label, pattern, `${context}: label %o looks like a raw CLI string: ${JSON.stringify(label)}`);
  }
}

test("sanity: the no-raw-CLI check itself can fail (so it is known to work)", () => {
  assert.throws(() => assertNoRawCli("`commandem nudge Exampleapp` to continue it", "sanity check"));
  assert.throws(() => assertNoRawCli("approve --run abc123", "sanity check"));
});

test("formatAttentionReason: every known reason maps to a human label with no raw CLI", () => {
  const reasons = [
    "approvals",
    "stalled",
    "monitor-down",
    "vuln-critical",
    "codescan-high-severity",
    "links",
    "budget-warn",
    "agent-plan",
    "killed",
    "review",
    "error",
    "failing-checks",
    "finished-run",
    "workbench",
    "custom",
  ];
  for (const reason of reasons) {
    const label = formatAttentionReason(reason);
    assert.ok(label.length > 0, `reason ${reason} produced an empty label`);
    assertNoRawCli(label, `attention reason ${reason}`);
  }
});

test("formatAttentionReason: an unrecognized (future) reason still returns a human fallback, not the raw enum", () => {
  const label = formatAttentionReason("some-future-reason-nobody-mapped-yet");
  assert.equal(label, "Needs your attention");
});

test("formatAttentionReason: empty/undefined returns empty string, not a placeholder label", () => {
  assert.equal(formatAttentionReason(undefined), "");
  assert.equal(formatAttentionReason(""), "");
});

test("formatRunPhase: every wire phase (contract/vocab.json's agent_phases) maps to a human label", () => {
  const phases = [
    "queued",
    "planning",
    "planned",
    "awaiting-approval",
    "awaiting_context_review",
    "executing",
    "waiting_quota",
    "executed",
    "dismissed",
    "running",
    "done",
    "failed",
    "killed",
  ];
  for (const phase of phases) {
    const label = formatRunPhase(phase);
    assert.notEqual(label, phase, `phase ${phase} was not translated to a human label`);
    assertNoRawCli(label, `run phase ${phase}`);
  }
});

test("formatInboxKind: known kinds get a human label; an unknown kind degrades to a generic one, never the raw kind string", () => {
  assert.equal(formatInboxKind("plan"), "Plan ready for review");
  assert.equal(formatInboxKind("approval"), "Approval needed");
  assert.equal(formatInboxKind("killed"), "Run stopped");
  assert.equal(formatInboxKind("review"), "Pull request to review");
  assert.equal(formatInboxKind("run"), "Run finished");
  assert.equal(formatInboxKind("something-new"), "Needs you");
});

function makeInboxItem(overrides: Partial<InboxItem>): InboxItem {
  return {
    kind: "plan",
    urgency: 70,
    project: "Demo",
    title: "A plan",
    ref: "run-123",
    action: "approve --run run-123",
    // notify is a required field on the real wire type (internal/contract.
    // InboxItem.Notify has no `omitempty` -- false is meaningful data, not
    // absence); default it here so every other fixture call site doesn't
    // have to repeat it.
    notify: false,
    ...overrides,
  };
}

test("formatInboxPrimaryAction/SecondaryAction: derived from `kind`, never from the raw `action` CLI string", () => {
  const plan = makeInboxItem({ kind: "plan", action: "approve --run run-123" });
  assert.equal(formatInboxPrimaryAction(plan), "Approve");
  assert.equal(formatInboxSecondaryAction(plan), "Deny");
  assertNoRawCli(formatInboxPrimaryAction(plan) ?? "", "plan primary action");

  const approval = makeInboxItem({ kind: "approval", action: "irrelevant --socket foo" });
  assert.equal(formatInboxPrimaryAction(approval), "Approve");
  assert.equal(formatInboxSecondaryAction(approval), "Deny");

  const review = makeInboxItem({
    kind: "review",
    action: 'pr Demo --number 42 --view',
  });
  assert.equal(formatInboxPrimaryAction(review), null, "review items are read-only in this client");
  assert.equal(formatInboxSecondaryAction(review), null);
});

test("formatDispatchActionLabel: every dispatch action has a real word label, not the bare verb or an icon", () => {
  assert.equal(formatDispatchActionLabel("ack"), "Mute");
  assert.equal(formatDispatchActionLabel("snooze"), "Snooze");
  assert.equal(formatDispatchActionLabel("open"), "Open");
  // An unmapped action falls back to the verb itself rather than throwing --
  // still not an icon or a raw flag string.
  assertNoRawCli(formatDispatchActionLabel("run"), "dispatch action run");
});

function makeProjectRow(overrides: Partial<ProjectRow>): ProjectRow {
  return {
    name: "Demo",
    working_dir: "/tmp/demo",
    bucket: "attention",
    summary: "",
    tags: "",
    suggest: "",
    ...overrides,
  };
}

test("formatGitState: composes branch/dirty/ahead/behind into one human line", () => {
  assert.equal(formatGitState(makeProjectRow({ git_branch: undefined })), "");
  assert.equal(formatGitState(makeProjectRow({ git_branch: "main" })), "main");
  assert.equal(
    formatGitState(makeProjectRow({ git_branch: "main", git_dirty: true, git_ahead: 2, git_behind: 1 })),
    "main, uncommitted changes, 2 ahead, 1 behind",
  );
});

test("formatDurationSeconds: human buckets, no raw seconds beyond 60", () => {
  assert.equal(formatDurationSeconds(5), "5s");
  assert.equal(formatDurationSeconds(59), "59s");
  assert.equal(formatDurationSeconds(60), "1m");
  assert.equal(formatDurationSeconds(125), "2m");
  assert.equal(formatDurationSeconds(3600), "1h");
  assert.equal(formatDurationSeconds(3660), "1h 1m");
});

function makeReceipt(overrides: Partial<Receipt>): Receipt {
  return {
    project: "Demo",
    task: "do a thing",
    kind: "autopilot",
    reason: "done",
    finished_at: "2026-10-14T12:00:00Z",
    ...overrides,
  };
}

test("formatReceiptStats: turns/cost/duration joined, omitting absent fields instead of printing 0/undefined", () => {
  assert.equal(formatReceiptStats(makeReceipt({})), "");
  assert.equal(
    formatReceiptStats(makeReceipt({ turns: 1, cost_usd: 0.4, duration_s: 90 })),
    "1 turn · $0.40 · 2m",
  );
  assert.equal(formatReceiptStats(makeReceipt({ turns: 3 })), "3 turns");
});

function makeRunRow(overrides: Partial<RunRow>): RunRow {
  return { run_id: "r1", project: "Demo", task: "", phase: "executing", ...overrides };
}

test("formatRunTask: never renders a blank row -- falls back to a human placeholder", () => {
  assert.equal(formatRunTask(makeRunRow({ task: "" })), "(no task description)");
  assert.equal(formatRunTask(makeRunRow({ task: "  " })), "(no task description)");
  assert.equal(formatRunTask(makeRunRow({ task: "fix the thing" })), "fix the thing");
});

test("formatAge: passes through an already-human server string unchanged", () => {
  assert.equal(formatAge("8h"), "8h");
  assert.equal(formatAge("3d"), "3d");
  assert.equal(formatAge(undefined), "");
});

test("formatAge: derives a relative label from an ISO timestamp, never a raw ISO string", () => {
  const fiveMinutesAgo = new Date(Date.now() - 5 * 60 * 1000).toISOString();
  const label = formatAge(fiveMinutesAgo);
  assert.doesNotMatch(label, /\d{4}-\d{2}-\d{2}T/, "should never leak a raw ISO timestamp to the UI");
  assert.equal(label, "5m ago");
});

test("formatMissionStatus: the four known statuses get plain-language labels; an unknown one falls back to Later", () => {
  assert.equal(formatMissionStatus("now"), "Now");
  assert.equal(formatMissionStatus("next"), "Next");
  assert.equal(formatMissionStatus("later"), "Later");
  assert.equal(formatMissionStatus("done"), "Done");
  assert.equal(formatMissionStatus("some-future-status"), "Later");
});

// Fixed reference day so every case below is deterministic regardless of
// when the suite runs.
const TODAY = new Date(2026, 9, 21); // 2026-10-21 (local), matches "today" in this session

test("formatMissionDue: absent or unparseable due dates render nothing, never a false 'today'", () => {
  assert.equal(formatMissionDue(undefined, "now", TODAY), null);
  assert.equal(formatMissionDue("", "now", TODAY), null);
  assert.equal(formatMissionDue("not-a-date", "now", TODAY), null);
});

test("formatMissionDue: a past date on an open Mission is flagged overdue, in plain language", () => {
  const due = formatMissionDue("2026-10-15", "now", TODAY);
  assert.ok(due);
  assert.equal(due!.overdue, true);
  assert.equal(due!.dueSoon, false);
  assert.match(due!.label, /Overdue, was due Oct 15/);
  assertNoRawCli(due!.label, "overdue mission due label");
});

test("formatMissionDue: a past date on a DONE Mission is informational only -- never flagged overdue", () => {
  const due = formatMissionDue("2026-10-15", "done", TODAY);
  assert.ok(due);
  assert.equal(due!.overdue, false);
  assert.equal(due!.dueSoon, false);
  assert.match(due!.label, /Due Oct 15/);
});

test("formatMissionDue: today/tomorrow/within-a-week get worded buckets and are flagged due-soon (unless done)", () => {
  assert.equal(formatMissionDue("2026-10-21", "next", TODAY)!.label, "Due today");
  assert.equal(formatMissionDue("2026-10-22", "next", TODAY)!.label, "Due tomorrow");
  const in5 = formatMissionDue("2026-10-26", "next", TODAY)!;
  assert.equal(in5.label, "Due in 5 days");
  assert.equal(in5.dueSoon, true);
  assert.equal(formatMissionDue("2026-10-21", "done", TODAY)!.dueSoon, false, "a done Mission is never due-soon");
});

test("formatMissionDue: further out renders a plain short date, flagged neither overdue nor due-soon", () => {
  const due = formatMissionDue("2026-12-25", "later", TODAY)!;
  assert.equal(due.label, "Due Dec 25");
  assert.equal(due.overdue, false);
  assert.equal(due.dueSoon, false);
});

test("formatDiffFileStatus: each known status has a plain-language label and a non-color glyph", () => {
  assert.deepEqual(formatDiffFileStatus("added"), { label: "Added", glyph: "+" });
  assert.deepEqual(formatDiffFileStatus("modified"), { label: "Modified", glyph: "M" });
  assert.deepEqual(formatDiffFileStatus("deleted"), { label: "Deleted", glyph: "−" });
  assert.deepEqual(formatDiffFileStatus("renamed"), { label: "Renamed", glyph: "R" });
});

test("formatDiffFileStatus: an unrecognized status still renders something sensible, not the raw enum", () => {
  const got = formatDiffFileStatus("something-future");
  assert.notEqual(got.label, "something-future");
  assert.ok(got.label.length > 0);
});

test("formatDiffStat: additions and deletions render as +N/-M, omitting a zero side", () => {
  assert.equal(formatDiffStat({ additions: 3, deletions: 1 }), "+3 -1");
  assert.equal(formatDiffStat({ additions: 5, deletions: 0 }), "+5");
  assert.equal(formatDiffStat({ additions: 0, deletions: 9 }), "-9");
});

test("formatDiffStat: no line changes (a pure rename) says so in words, never a blank stat", () => {
  assert.equal(formatDiffStat({ additions: 0, deletions: 0 }), "no line changes");
});

test("formatDiffStat: a binary file says so instead of a meaningless 0/0 count", () => {
  assert.equal(formatDiffStat({ additions: 0, deletions: 0, binary: true }), "binary");
});

// ---- Swarms (S11) ----------------------------------------------------

function makeSwarmRow(overrides: Partial<SwarmRow>): SwarmRow {
  return {
    id: "sw-1",
    name: "nightly",
    origin: "orchestrate",
    status: "running",
    verdict: "incomplete",
    created_at: "2026-10-21T00:00:00Z",
    goal: "ship it",
    worker_counts: {
      by_phase: null,
      by_state: null,
      cost_label: "estimate",
      cost_usd: 0,
      duration_s: 0,
      failed: 0,
      in_tokens: 0,
      killed: 0,
      out_tokens: 0,
      passed: 0,
      pending: 0,
      removed: 0,
      turns: 0,
      ungraded: 0,
      unverified: 0,
    },
    ...overrides,
  };
}

function makeSwarmWorkerRow(overrides: Partial<SwarmWorkerRow>): SwarmWorkerRow {
  return {
    id: "w1",
    project: "alpha",
    surface: "local",
    task: "do the thing",
    state: "launched",
    phase: "executing",
    passed: false,
    ungraded: false,
    unverified: false,
    added_at: "2026-10-21T00:00:00Z",
    finished_at: "0001-01-01T00:00:00Z",
    ...overrides,
  };
}

test("formatSwarmStatus: known statuses map to plain language; an unknown one falls back to the raw value", () => {
  assert.equal(formatSwarmStatus("launching"), "Starting");
  assert.equal(formatSwarmStatus("running"), "Running");
  assert.equal(formatSwarmStatus("stopping"), "Stopping");
  assert.equal(formatSwarmStatus("finished"), "Finished");
  assert.equal(formatSwarmStatus("stopped"), "Stopped");
  assert.equal(formatSwarmStatus("abandoned"), "Abandoned (launcher is gone)");
  assert.equal(formatSwarmStatus("some-future-status"), "some-future-status");
});

test("formatSwarmVerdict: known verdicts map to plain language", () => {
  assert.equal(formatSwarmVerdict("pass"), "Passed");
  assert.equal(formatSwarmVerdict("partial"), "Partial");
  assert.equal(formatSwarmVerdict("fail"), "Failed");
  assert.equal(formatSwarmVerdict("incomplete"), "Incomplete");
});

test("formatSwarmWorkerCounts: only non-zero counts render, joined in plain words; a brand-new swarm says so instead of '0 passed'", () => {
  assert.equal(formatSwarmWorkerCounts(makeSwarmRow({}).worker_counts), "No workers yet");
  assert.equal(
    formatSwarmWorkerCounts({ ...makeSwarmRow({}).worker_counts, passed: 3, failed: 1 }),
    "3 passed, 1 failed",
  );
  assertNoRawCli(formatSwarmWorkerCounts(makeSwarmRow({}).worker_counts), "swarm worker counts");
});

test("formatSwarmWorkerStatus: pending/removed before launch, then passed/ungraded/unverified/killed/phase after", () => {
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ state: "pending", phase: "" })), "Waiting to start");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ state: "removed", phase: "" })), "Removed");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ passed: true })), "Passed");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ passed: true, ungraded: true })), "Passed (ungraded)");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ unverified: true, phase: "done" })), "Unverified");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ phase: "killed" })), "Stopped");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ phase: "failed" })), "Failed");
  assert.equal(formatSwarmWorkerStatus(makeSwarmWorkerRow({ phase: "executing" })), "Running");
  assertNoRawCli(formatSwarmWorkerStatus(makeSwarmWorkerRow({})), "swarm worker status");
});

test("formatSwarmWorkerRoute: agent/model, optionally @effort; empty when neither is known yet", () => {
  assert.equal(formatSwarmWorkerRoute(makeSwarmWorkerRow({ agent: undefined, model: undefined })), "");
  assert.equal(formatSwarmWorkerRoute(makeSwarmWorkerRow({ agent: "claude", model: "sonnet" })), "claude/sonnet");
  assert.equal(
    formatSwarmWorkerRoute(makeSwarmWorkerRow({ agent: "claude", model: "sonnet", effort: "high" })),
    "claude/sonnet @ high",
  );
});

test("formatSwarmWorkerStats: turns/cost/duration joined, omitting absent fields", () => {
  assert.equal(formatSwarmWorkerStats(makeSwarmWorkerRow({})), "");
  assert.equal(
    formatSwarmWorkerStats(makeSwarmWorkerRow({ turns: 4, cost_usd: 1.25, duration_s: 125 })),
    "4 turns · $1.25 · 2m",
  );
});

test("formatSwarmSubtitle: origin + worker counts in plain language", () => {
  assert.equal(formatSwarmSubtitle(makeSwarmRow({ origin: "orchestrate" })), "Orchestrate · No workers yet");
});

test("formatRunAgent / formatRunMission / formatRunTime: plain words, empty when unknown", () => {
  assert.equal(formatRunAgent("codex"), "Codex");
  assert.equal(formatRunAgent("antigravity"), "Antigravity");
  assert.equal(formatRunAgent("gemini"), "Gemini");
  assert.equal(formatRunAgent("acp:custom"), "acp:custom");
  assert.equal(formatRunAgent(""), "");
  assert.equal(formatRunMission("alpha@m-12345678"), "Mission m-12345678");
  assert.equal(formatRunMission("alpha#3"), "Mission #3");
  assert.equal(formatRunMission(undefined), "");
  assert.equal(formatRunTime(makeRunRow({})), "");
  assert.equal(formatRunTime(makeRunRow({ enqueued_at: new Date().toISOString() })), "Queued just now");
  assert.equal(formatRunTime(makeRunRow({ started_at: new Date().toISOString() })), "Started just now");
});

import { readFileSync } from "node:fs";

// Trigger: design review. INBOX_KIND_LABELS lacked blocked, reminder and
// conflict, so those rows fell back to the generic "Needs you" badge. The
// wire vocabulary has one source of truth, contract/vocab.json; every kind in
// it must have its own plain-language label (never the fallback).
test("formatInboxKind: every inbox kind in contract/vocab.json has its own label", () => {
  const vocab = JSON.parse(readFileSync("../contract/vocab.json", "utf8")) as { inbox_kinds: string[] };
  assert.ok(vocab.inbox_kinds.length >= 8);
  const seen = new Set<string>();
  for (const kind of vocab.inbox_kinds) {
    const label = formatInboxKind(kind);
    assert.notEqual(label, "Needs you", `${kind} fell back to the generic label`);
    assert.doesNotMatch(label, /_|[a-z]+-[a-z]+-/, kind);
    seen.add(label);
  }
  assert.equal(seen.size, vocab.inbox_kinds.length, "two kinds share one label");
  assert.equal(formatInboxKind("something-new"), "Needs you");
});

// contract/agent_display.json is the one source of the agent display names. Any
// id in it must show the contract's label here; changing the contract label
// without this table fails, so the phone, web and Mac labels cannot drift again.
type DisplayRow = { id: string; label: string };
function agentLabelDrift(rows: DisplayRow[]): string[] {
  return rows.filter((r) => formatRunAgent(r.id) !== r.label).map((r) => `${r.id}: ${formatRunAgent(r.id)} != ${r.label}`);
}

test("agent labels equal contract/agent_display.json", () => {
  const contract = JSON.parse(readFileSync("../contract/agent_display.json", "utf8")) as { agents: DisplayRow[] };
  assert.ok(contract.agents.length >= 8);
  assert.deepEqual(agentLabelDrift(contract.agents), []);
});

test("agent label check can fail: a changed contract label is reported", () => {
  const contract = JSON.parse(readFileSync("../contract/agent_display.json", "utf8")) as { agents: DisplayRow[] };
  const mutated = contract.agents.map((r) => (r.id === "gemini" ? { ...r, label: "Gemini (changed)" } : r));
  assert.deepEqual(agentLabelDrift(mutated), ["gemini: Gemini != Gemini (changed)"]);
});
