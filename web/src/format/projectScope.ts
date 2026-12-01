import type { InboxItem, Receipt, RoadmapMission, RunRow } from "../api/types";

export type ProjectSectionId = "plan" | "queue" | "review" | "diff";

/** The sections of a Fleet project page, in the shared order the phone apps
 * use (iOS f93e56b5d, Android 90b499452). Plan and Review take their label
 * from contract/vocab.json's web_extra_section_labels (asserted by
 * projectScope.test.ts); Queue and Diff are the page's own names on every
 * client. */
export const PROJECT_SECTIONS: Array<{ id: ProjectSectionId; label: string }> = [
  { id: "plan", label: "Plan" },
  { id: "queue", label: "Queue" },
  { id: "review", label: "Review" },
  { id: "diff", label: "Diff" },
];

// The page narrows server payloads to one project; it never re-ranks or
// re-derives anything (shells own no business logic).
export function scopeRuns(runs: RunRow[], project: string): RunRow[] {
  return runs.filter((r) => r.project === project);
}
export function scopeReceipts(receipts: Receipt[], project: string): Receipt[] {
  return receipts.filter((r) => r.project === project);
}
export function scopeInbox(items: InboxItem[], project: string): InboxItem[] {
  return items.filter((i) => i.project === project);
}
export function scopeMissions(missions: RoadmapMission[], project: string): RoadmapMission[] {
  return missions.filter((m) => m.project === project);
}
