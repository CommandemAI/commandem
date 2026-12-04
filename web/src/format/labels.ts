// Plain-language labels for every raw wire value this client renders.
// This module exists because of a measured, named bug class (docs/design-
// web-client.md section 5.2 / the Mission note's evidence capture): the
// prior page rendered literal CLI strings ("`commandem nudge Exampleapp` to
// continue it", "<agent: killed>") and unlabeled emoji buttons. Every
// function here takes a raw server value and returns a label a non-CLI
// user can read -- NONE of them ever pass a raw action string, shell
// fragment, or backtick-quoted command through verbatim. Tested by
// labels.test.ts, which asserts (among other things) that no formatter's
// output contains a backtick or starts with "commandem ".

import type { InboxItem, ProjectRow, Receipt, RunRow, SwarmReportTotals, SwarmRow, SwarmWorkerRow } from "../api/types";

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

/** Plain-language reason a project is in the "Inbox" (attention) bucket. Falls back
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
  dismissed: "Discarded",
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
  owner_step: "Your steps",
  approval: "Approval needed",
  plan: "Plan ready for review",
  blocked: "Blocked",
  reminder: "Reminder",
  conflict: "Sync conflict",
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
  if (item.kind === "approval") return "Approve";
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

export const ORDERED_AGENTS = ["claude", "codex", "antigravity", "gemini", "local", "grok"] as const;

/** Display names. This table mirrors contract/agent_display.json (the Go
 * catalog's words); labels.test.ts fails when any id here drifts from it, so
 * edit the contract first and then this table. */
export const AGENT_LABELS: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  gemini: "Gemini",
  antigravity: "Antigravity",
  goose: "Goose",
  local: "Local",
  grok: "Grok Build (experimental)",
  muse: "Meta Muse (experimental)",
};

/** The engine behind a run, in plain words. Empty = the default engine, so
 * the row says nothing rather than guessing. */
export function formatRunAgent(agent?: string): string {
  if (!agent) return "";
  return AGENT_LABELS[agent] ?? agent;
}

/** "alpha@m-12345678" -> "Mission m-12345678" (the project is already the
 * row's own title). The legacy "<project>#<n>" alias reads "Mission #n".
 * Empty when the run has no Mission link. */
export function formatRunMission(ref?: string): string {
  if (!ref) return "";
  const at = ref.lastIndexOf("@");
  if (at >= 0 && at < ref.length - 1) return `Mission ${ref.slice(at + 1)}`;
  const hash = ref.lastIndexOf("#");
  if (hash >= 0 && hash < ref.length - 1) return `Mission #${ref.slice(hash + 1)}`;
  return "";
}

/** When a run last moved: "Started 5m ago" once running, "Queued 2h ago"
 * while still staged. Empty when the server sent neither timestamp. */
export function formatRunTime(run: RunRow): string {
  if (run.started_at) return `Started ${formatAge(run.started_at)}`;
  if (run.enqueued_at) return `Queued ${formatAge(run.enqueued_at)}`;
  return "";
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

// ---- Swarms (S11) ----------------------------------------------------

// Mirrors swarm.Status (internal/swarm/swarm.go). A swarm's LIFECYCLE,
// distinct from its outcome (Verdict, below).
const SWARM_STATUS_LABELS: Record<string, string> = {
  launching: "Starting",
  running: "Running",
  stopping: "Stopping",
  finished: "Finished",
  stopped: "Stopped",
  abandoned: "Abandoned (launcher is gone)",
};

/** Plain-language swarm lifecycle status, e.g. "launching" -> "Starting". */
export function formatSwarmStatus(status: string): string {
  return SWARM_STATUS_LABELS[status] ?? status;
}

// Mirrors swarm.Verdict. A swarm's OUTCOME: a stopped swarm can still be a
// partial success, which is why this is a separate axis from Status.
const SWARM_VERDICT_LABELS: Record<string, string> = {
  pass: "Passed",
  partial: "Partial",
  fail: "Failed",
  incomplete: "Incomplete",
};

/** Plain-language swarm verdict, e.g. "partial" -> "Partial". */
export function formatSwarmVerdict(verdict: string): string {
  return SWARM_VERDICT_LABELS[verdict] ?? verdict;
}

// Mirrors swarm.Origin -- the surface the owner launched the swarm from.
const SWARM_ORIGIN_LABELS: Record<string, string> = {
  conduct: "Conduct",
  orchestrate: "Orchestrate",
  broadcast: "Broadcast",
  recipe: "Recipe",
  template: "Template",
};

/** Plain-language swarm origin, e.g. "orchestrate" -> "Orchestrate". */
export function formatSwarmOrigin(origin: string): string {
  return SWARM_ORIGIN_LABELS[origin] ?? origin;
}

/** A short worker-count summary for a swarm list row, e.g. "3 passed, 1
 * failed, 2 pending". Only non-zero counts are shown (so a brand-new swarm
 * with everything pending doesn't read as "0 passed, 0 failed, ..."), and
 * at least one bit always renders (falls back to "no workers yet"). */
export function formatSwarmWorkerCounts(totals: SwarmReportTotals): string {
  const bits: string[] = [];
  if (totals.passed) bits.push(`${totals.passed} passed`);
  if (totals.failed) bits.push(`${totals.failed} failed`);
  if (totals.unverified) bits.push(`${totals.unverified} unverified`);
  if (totals.killed) bits.push(`${totals.killed} stopped`);
  if (totals.pending) bits.push(`${totals.pending} waiting to start`);
  if (totals.removed) bits.push(`${totals.removed} removed`);
  return bits.length ? bits.join(", ") : "No workers yet";
}

// Worker lifecycle states a worker row can be in before it ever launches
// (swarm.WorkerState) -- once launched, formatRunPhase (above) covers its
// live phase, since a launched worker's RunID points at an ordinary
// agents.AgentRun using that same phase vocabulary.
const SWARM_WORKER_STATE_LABELS: Record<string, string> = {
  pending: "Waiting to start",
  removed: "Removed",
};

/** One plain-language status for a swarm worker row, folding together its
 * launch state (pending/removed), its passed/ungraded/unverified outcome
 * booleans, and -- once launched -- its live run phase (formatRunPhase)
 * into the SINGLE line a worker row shows, mirroring the same precedence
 * swarm.BuildReport itself uses to classify a worker (report.go): a pass
 * outranks a bare phase, an unverified finish is called out rather than
 * read as a silent pass, and "killed" reads as "Stopped" (not "Failed"). */
export function formatSwarmWorkerStatus(worker: SwarmWorkerRow): string {
  if (worker.state !== "launched") {
    return SWARM_WORKER_STATE_LABELS[worker.state] ?? worker.state;
  }
  if (worker.passed) return worker.ungraded ? "Passed (ungraded)" : "Passed";
  if (worker.unverified) return "Unverified";
  if (worker.phase === "killed") return "Stopped";
  if (worker.phase === "failed") return "Failed";
  return formatRunPhase(worker.phase);
}

/** A worker's route as "<agent>/<model>[@<effort>]", or "" when neither
 * agent nor model is known yet (a worker that hasn't launched). Never a
 * raw CLI flag -- this is prose, not an argv fragment. */
export function formatSwarmWorkerRoute(worker: SwarmWorkerRow): string {
  if (!worker.agent && !worker.model) return "";
  const route = `${worker.agent || "?"}/${worker.model || "?"}`;
  return worker.effort ? `${route} @ ${worker.effort}` : route;
}

/** A short cost/turns summary for a worker row, e.g. "12 turns, $0.42" --
 * reuses formatDurationSeconds for the optional duration bit, matching
 * formatReceiptStats' density for the analogous Queue-screen row. */
export function formatSwarmWorkerStats(worker: SwarmWorkerRow): string {
  const bits: string[] = [];
  if (worker.turns) bits.push(`${worker.turns} turn${worker.turns === 1 ? "" : "s"}`);
  if (typeof worker.cost_usd === "number" && worker.cost_usd > 0) {
    bits.push(`$${worker.cost_usd.toFixed(2)}`);
  }
  if (worker.duration_s) bits.push(formatDurationSeconds(worker.duration_s));
  return bits.join(" · ");
}

/** A swarm list row's subtitle: origin + worker counts, e.g. "Orchestrate ·
 * 3 passed, 1 failed". */
export function formatSwarmSubtitle(row: SwarmRow): string {
  return `${formatSwarmOrigin(row.origin)} · ${formatSwarmWorkerCounts(row.worker_counts)}`;
}
