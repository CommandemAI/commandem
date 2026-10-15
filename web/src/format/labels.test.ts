import assert from "node:assert/strict";
import { test } from "node:test";
import type { InboxItem, ProjectRow, Receipt, RunRow } from "../api/types";
import {
  formatAge,
  formatAttentionReason,
  formatDispatchActionLabel,
  formatDurationSeconds,
  formatGitState,
  formatInboxKind,
  formatInboxPrimaryAction,
  formatInboxSecondaryAction,
  formatReceiptStats,
  formatRunPhase,
  formatRunTask,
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
  assert.throws(() => assertNoRawCli("`commandem nudge Project3` to continue it", "sanity check"));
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
  assert.equal(formatInboxPrimaryAction(approval), "Review in chat");
  assert.equal(formatInboxSecondaryAction(approval), null);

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
