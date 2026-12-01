import type { ChatSession, ProjectRow } from "../api/types";

/** The session a one-tap open lands on: the most recently active, or the
 * server's earlier entry on a tie or missing time. Null when the project has
 * none (the caller starts a new chat). Presentation of data the server already
 * holds, not new policy (iOS MobileChatEntry.route). */
export function newestSession(sessions: ChatSession[]): ChatSession | null {
  let best: ChatSession | null = null;
  let bestTime = -Infinity;
  for (const s of sessions) {
    const t = s.last_activity ? Date.parse(s.last_activity) : -Infinity;
    const time = Number.isNaN(t) ? -Infinity : t;
    if (best === null || time > bestTime) {
      best = s;
      bestTime = time;
    }
  }
  return best;
}

/** Projects offered as one-tap conversations: the server-ranked attention
 * then active buckets, capped so the section stays a short list. */
export function continueProjects(projects: ProjectRow[], limit = 6): ProjectRow[] {
  const pick = (bucket: string) => projects.filter((p) => p.bucket === bucket);
  return [...pick("attention"), ...pick("active")].slice(0, Math.max(limit, 0));
}
