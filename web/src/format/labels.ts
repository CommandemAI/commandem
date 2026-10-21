// Plain-language labels for every raw wire value this client renders.
// This module exists because of a measured, named bug class (docs/design-
// web-client.md section 5.2 / the Mission note's evidence capture): the
// prior page rendered literal CLI strings ("`commandem nudge Project3` to
// continue it", "<agent: killed>") and unlabeled emoji buttons. Every
// function here takes a raw server value and returns a label a non-CLI
// user can read -- NONE of them ever pass a raw action string, shell
// fragment, or backtick-quoted command through verbatim. Tested by
// labels.test.ts, which asserts (among other things) that no formatter's
// output contains a backtick or starts with "commandem ".

import type { InboxItem, ProjectRow, Receipt, RunRow } from "../api/types";

// Mirrors registry.MissionStatuses (internal/registry/registry.go), the
// closed status enum written by `commandem roadmap --set`. Matches the
// board columns' display order (RoadmapScreen.tsx's STATUS_COLUMNS).
const MISSION_STATUS_LABELS: Record<string, string> = {
  now: "Now",
  next: "Next",
  later: "Later",
  done: "Done",
};

/** Plain-language Mission status, e.g. "now" -> "Now". An unrecognized
 * (future) status falls back to "Later" rather than echoing the raw enum --
 * the board groups anything outside the known four into that column too. */
export function formatMissionStatus(status: string): string {
  return MISSION_STATUS_LABELS[status] ?? "Later";
}

// Mirrors internal/rules.Reason (attnbench.go) -- see that file for the
// authoritative enum. Kept in sync by inspection, not codegen, in P1;
// the contract-ts swap (api/types.ts's TODO) should fold this into a
// generated vocab the way CLAUDE.md's contract_test.go already keeps the
// Swift menubar's WireVocab in lockstep with contract/vocab.json.
const ATTENTION_REASON_LABELS: Record<string, string> = {
  approvals: "Waiting on your approval",
  stalled: "No reply in a while",
  "monitor-down": "A monitored URL is down",
  "vuln-critical": "A critical vulnerability was found",
  "codescan-high-severity": "A high-severity code issue was found",
  links: "A link check is failing",
  "budget-warn": "Nearing its spend budget",
  "agent-plan": "A plan is ready for your review",
  killed: "A run was stopped",
  review: "A pull request needs review",
  error: "Hit an error",
  "failing-checks": "Checks are failing",
  "finished-run": "A run finished",
  workbench: "A workbench needs attention",
  custom: "Needs your attention",
};

/** Plain-language reason a project is in the "Needs You" bucket. Falls back
 * to a generic, still-human label for an unrecognized (future) reason
 * rather than echoing the raw enum string. */
export function formatAttentionReason(reason?: string): string {
  if (!reason) return "";
  return ATTENTION_REASON_LABELS[reason] ?? "Needs your attention";
}

// Mirrors agents.Phase (contract/vocab.json's agent_phases array).
const RUN_PHASE_LABELS: Record<string, string> = {
  queued: "Queued",
  planning: "Planning",
  planned: "Planned",
  "awaiting-approval": "Awaiting your approval",
  awaiting_context_review: "Awaiting context review",
  executing: "Running",
  waiting_quota: "Waiting on quota",
  executed: "Finished a turn",
  running: "Running",
  done: "Finished",
  failed: "Failed",
  killed: "Stopped",
};

/** Plain-language run phase, e.g. "executing" -> "Running". */
export function formatRunPhase(phase?: string): string {
  if (!phase) return "Unknown";
  return RUN_PHASE_LABELS[phase] ?? phase;
}

// Mirrors inboxItem.Kind's values (cmd/commandem/inbox.go).
const INBOX_KIND_LABELS: Record<string, string> = {
  approval: "Approval needed",
  plan: "Plan ready for review",
  killed: "Run stopped",
  review: "Pull request to review",
  run: "Run finished",
};

/** Plain-language kind label for an inbox row's badge. */
export function formatInboxKind(kind: string): string {
  return INBOX_KIND_LABELS[kind] ?? "Needs you";
}

/** The accessible label for an inbox row's primary action button, derived
 * from `kind` -- never from the raw `action` field (a literal CLI argv
 * string like "approve --run <id>", not meant for display). Returns null
 * when the item has no actionable decision in this client (review/killed/
 * run items are read-only here; open the project or the PR instead).
 *
 * "plan" and "approval" are both decidable, but through TWO DIFFERENT
 * endpoints server-side (POST /api/inbox/decision only accepts kind=plan;
 * a tool approval must go through POST /api/approvals/decision instead,
 * with "allow"/"deny" rather than "approve"/"deny") -- see InboxScreen's
 * handleDecision, which dispatches on `item.kind` the same way this
 * function does. */
export function formatInboxPrimaryAction(item: InboxItem): string | null {
  if (item.kind === "plan") return "Approve";
  if (item.kind === "approval") return "Allow";
  return null;
}

export function formatInboxSecondaryAction(item: InboxItem): string | null {
  if (item.kind === "plan" || item.kind === "approval") return "Deny";
  return null;
}

/** A short, human one-liner for a project row's own suggested next step.
 * `suggest` already ships as plain prose from rules.Suggest server-side; this
 * just guards against an empty value rendering as a blank line. */
export function formatSuggestion(project: ProjectRow): string {
  return project.suggest?.trim() || "";
}

/** Dispatch action button labels -- replaces the old page's unlabeled emoji
 * icons (muted-speaker/clock/arrow) with real text, kept short enough for a
 * 44px touch target. Every caller must also set an aria-label with the full
 * word (see components/ActionButton.tsx) so a screen reader never hears
 * "button" alone. */
export const DISPATCH_ACTION_LABELS: Record<string, string> = {
  ack: "Mute",
  snooze: "Snooze",
  open: "Open",
};

export function formatDispatchActionLabel(action: string): string {
  return DISPATCH_ACTION_LABELS[action] ?? action;
}

/** Human git-state summary for a project row, e.g. "main, dirty, 2 ahead". */
export function formatGitState(project: ProjectRow): string {
  if (!project.git_branch) return "";
  const bits = [project.git_branch];
  if (project.git_dirty) bits.push("uncommitted changes");
  if (project.git_ahead) bits.push(`${project.git_ahead} ahead`);
  if (project.git_behind) bits.push(`${project.git_behind} behind`);
  return bits.join(", ");
}

/** Plain-language receipt summary line, e.g. "12 turns, $0.42, 3m" -- never
 * the raw `reason` enum alone without context. */
export function formatReceiptStats(r: Receipt): string {
  const bits: string[] = [];
  if (r.turns) bits.push(`${r.turns} turn${r.turns === 1 ? "" : "s"}`);
  if (typeof r.cost_usd === "number" && r.cost_usd > 0) {
    bits.push(`$${r.cost_usd.toFixed(2)}`);
  }
  if (r.duration_s) bits.push(formatDurationSeconds(r.duration_s));
  return bits.join(" · ");
}

export function formatDurationSeconds(seconds: number): string {
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m`;
  const hours = Math.floor(minutes / 60);
  const remMinutes = minutes % 60;
  return remMinutes ? `${hours}h ${remMinutes}m` : `${hours}h`;
}

/** A task string as it should render in the Queue screen: trimmed, never
 * empty (falls back to a plain-language placeholder instead of a blank
 * row, which otherwise reads as a rendering bug). The server already
 * truncates Task to 80 chars (webRunJSON); this does not re-truncate. */
export function formatRunTask(run: RunRow): string {
  const t = run.task?.trim();
  return t || "(no task description)";
}

/** A Mission due-date label, plus whether it should be flagged overdue/due
 * soon. Mirrors the day-bucket wording cmd/commandem/roadmap.go's
 * `dueSuffix` uses for the CLI ("overdue" / "today" / "tomorrow" / "in Nd")
 * and the menubar's `RoadmapPulse.compute` risk rule: a DONE Mission's due
 * date is informational only and is never flagged overdue/due-soon, so a
 * shipped Mission with a past due date doesn't read as still at risk.
 * Returns null for an absent or unparseable date (e.g. not "YYYY-MM-DD")
 * so a caller never renders a false "today". `today` is injected for
 * testability, the same reason RoadmapPulse.compute takes one. */
export function formatMissionDue(
  due: string | undefined,
  status: string | undefined,
  today: Date = new Date(),
): { label: string; overdue: boolean; dueSoon: boolean } | null {
  if (!due) return null;
  const days = daysUntil(due, today);
  if (days === null) return null;
  const done = status === "done";
  const shortDate = formatShortDate(due);
  if (days < 0) {
    return done ? { label: `Due ${shortDate}`, overdue: false, dueSoon: false } : { label: `Overdue, was due ${shortDate}`, overdue: true, dueSoon: false };
  }
  if (days === 0) return { label: "Due today", overdue: false, dueSoon: !done };
  if (days === 1) return { label: "Due tomorrow", overdue: false, dueSoon: !done };
  if (days <= 7) return { label: `Due in ${days} days`, overdue: false, dueSoon: !done };
  return { label: `Due ${shortDate}`, overdue: false, dueSoon: false };
}

/** Days from `today` (local calendar day, not a 24h bucket) to a
 * "YYYY-MM-DD" Mission due date. Returns null for anything else, including
 * an empty string or a malformed date -- never a silently-wrong number. */
function daysUntil(due: string, today: Date): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(due.trim());
  if (!m) return null;
  const target = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  if (Number.isNaN(target.getTime())) return null;
  const start = new Date(today.getFullYear(), today.getMonth(), today.getDate());
  const msPerDay = 24 * 60 * 60 * 1000;
  return Math.round((target.getTime() - start.getTime()) / msPerDay);
}

function formatShortDate(due: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(due.trim());
  if (!m) return due;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  if (Number.isNaN(d.getTime())) return due;
  return d.toLocaleDateString("en-US", { month: "short", day: "numeric" });
}

// Mirrors contract.ProjectDiffFile.Status's values (cmd/commandem/
// web_project_diff.go's buildDiffFile). The glyph is a NON-COLOR marker --
// CLAUDE.md's "status/due never color alone" rule, ported to the diff
// screen: a file's added/removed/renamed state must still read correctly
// for a color-blind user or a screen reader with CSS disabled.
const DIFF_STATUS_LABELS: Record<string, { label: string; glyph: string }> = {
  added: { label: "Added", glyph: "+" },
  modified: { label: "Modified", glyph: "M" },
  deleted: { label: "Deleted", glyph: "−" }, // minus sign, distinct from a hyphen in monospace
  renamed: { label: "Renamed", glyph: "R" },
};

/** Plain-language file status plus a non-color glyph, e.g. {label:"Added",
 * glyph:"+"}. An unrecognized (future) status still renders something
 * sensible rather than echoing the raw enum. */
export function formatDiffFileStatus(status: string): { label: string; glyph: string } {
  return DIFF_STATUS_LABELS[status] ?? { label: "Changed", glyph: "~" };
}

/** A file's +N/-M stat summary, e.g. "+12 -3". Never empty -- a file with
 * no counted lines (a pure rename, or a binary file) says so in words
 * rather than rendering a blank stat. */
export function formatDiffStat(file: { additions: number; deletions: number; binary?: boolean }): string {
  if (file.binary) return "binary";
  const bits: string[] = [];
  if (file.additions) bits.push(`+${file.additions}`);
  if (file.deletions) bits.push(`-${file.deletions}`);
  return bits.join(" ") || "no line changes";
}

/** Relative age for display. Prefers the server-computed `age` string
 * (already short and human, e.g. gh's PR age) when present; otherwise
 * derives one from an ISO timestamp. Never returns a raw ISO string. */
export function formatAge(ageOrTimestamp?: string): string {
  if (!ageOrTimestamp) return "";
  // A server-provided `age` field is already short/human (no "T"/"Z"
  // ISO markers); pass it through as-is.
  if (!/\d{4}-\d{2}-\d{2}T/.test(ageOrTimestamp)) return ageOrTimestamp;
  const then = Date.parse(ageOrTimestamp);
  if (Number.isNaN(then)) return ageOrTimestamp;
  const seconds = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (seconds < 60) return "just now";
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`;
  return `${Math.floor(seconds / 86400)}d ago`;
}
