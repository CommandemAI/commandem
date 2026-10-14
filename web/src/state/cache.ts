// Cached last-good state (design doc section 3.5): a small, bounded
// localStorage snapshot of status + inbox (never the full queue) written
// on every successful poll and read synchronously at boot, so a reload
// shows the last-known state instantly instead of a blank loading screen.
import type { InboxResponse, StatusResponse } from "../api/types";

const CACHE_KEY = "commandem_cache_v1";

interface CachedSnapshot {
  status?: StatusResponse;
  inbox?: InboxResponse;
  cachedAt: string;
}

export function loadCachedSnapshot(): CachedSnapshot | null {
  try {
    const raw = window.localStorage.getItem(CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as CachedSnapshot;
    if (!parsed || typeof parsed !== "object") return null;
    return parsed;
  } catch {
    return null; // corrupt/unavailable storage degrades to "no cache", never throws
  }
}

export function saveCachedStatus(status: StatusResponse): void {
  writeCache({ status });
}

export function saveCachedInbox(inbox: InboxResponse): void {
  writeCache({ inbox });
}

function writeCache(partial: Partial<Pick<CachedSnapshot, "status" | "inbox">>): void {
  try {
    const existing = loadCachedSnapshot() ?? { cachedAt: "" };
    const next: CachedSnapshot = {
      ...existing,
      ...partial,
      cachedAt: new Date().toISOString(),
    };
    window.localStorage.setItem(CACHE_KEY, JSON.stringify(next));
  } catch {
    // best-effort; a write failure (quota, private mode) just means the
    // next reload falls back to a live fetch instead of a cached first paint
  }
}
