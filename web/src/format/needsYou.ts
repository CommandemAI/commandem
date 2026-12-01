import type { InboxItem, ProjectRow, RunRow } from "../api/types";

/** The inline actions a Needs you row can carry. Same set and order as the
 * iOS NeedsYouAction (Mission m-c47aba14 stage 2): the phone apps and the web
 * decide in place, with Approve one tap. */
export type NeedsYouAction = "approve" | "deny" | "stop" | "open" | "ack" | "snooze";

export type NeedsYouRow = {
  id: string;
  source: "project" | "inbox";
  project: string;
  /** The one-line why: the project's own suggestion or summary, or the
   * inbox item's title. */
  why: string;
  urgency: number;
  /** The project's attention reason (project rows only). */
  reason?: string;
  actions: NeedsYouAction[];
  item?: InboxItem;
  /** The in-flight run a Stop on this row would kill. */
  stopRunId?: string;
};

export const NEEDS_YOU_ACTION_LABELS: Record<NeedsYouAction, string> = {
  approve: "Approve",
  deny: "Deny",
  stop: "Stop",
  open: "Open",
  ack: "Ack",
  snooze: "Snooze",
};

const LIVE_PHASES = new Set(["queued", "planning", "executing"]);

function inboxActions(item: InboxItem): NeedsYouAction[] {
  if (item.kind === "approval") return ["approve", "deny"];
  if (item.kind === "plan" && !item.node) return ["approve", "deny"];
  return ["open"];
}

/** Merge attention projects and the unified inbox into one urgency-ranked
 * list with inline actions. Ranking comes from the server (urgency); this
 * only orders ties by project name and picks the actions, never re-derives
 * what needs the owner. A project whose reason is "approvals" is shown by its
 * richer approval row instead of twice. */
export function buildNeedsYouRows(attention: ProjectRow[], inbox: InboxItem[], runs: RunRow[]): NeedsYouRow[] {
  const rows: NeedsYouRow[] = [];
  for (const p of attention) {
    if (p.attention_reason === "approvals") continue;
    const live = runs.find((r) => r.project === p.name && LIVE_PHASES.has(r.phase));
    const base: NeedsYouAction[] = ["open", "ack", "snooze"];
    rows.push({
      id: `project:${p.name}`,
      source: "project",
      project: p.name,
      why: p.suggest?.trim() || p.summary || "",
      urgency: p.urgency ?? 0,
      reason: p.attention_reason,
      actions: live ? ["stop", ...base] : base,
      stopRunId: live?.run_id,
    });
  }
  for (const item of inbox) {
    rows.push({
      id: `inbox:${item.kind}:${item.ref}`,
      source: "inbox",
      project: item.project,
      why: item.title,
      urgency: item.urgency,
      actions: inboxActions(item),
      item,
    });
  }
  return rows.sort((a, b) => b.urgency - a.urgency || a.project.localeCompare(b.project));
}
