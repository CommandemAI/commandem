// Client-side memory for the chat Access picker: the mode chosen per chat,
// the agent a listed session belongs to, and the opt-in "Confirm before
// switching to Full access" setting. All best-effort localStorage; a browser
// without storage simply starts every chat in Ask with the setting off.
const MODES_KEY = "commandem_chat_modes_v1";
const AGENTS_KEY = "commandem_chat_agents_v1";
const CONFIRM_FULL_KEY = "commandem_confirm_full_access_v1";
const MAX_ENTRIES = 200;

type Store = Pick<Storage, "getItem" | "setItem">;

function storage(): Store | null {
  try {
    return typeof window !== "undefined" ? window.localStorage : null;
  } catch {
    return null;
  }
}

function readMap(store: Store | null, key: string): Record<string, string> {
  try {
    const parsed = JSON.parse(store?.getItem(key) ?? "{}");
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, string>) : {};
  } catch {
    return {};
  }
}

function writeEntry(store: Store | null, key: string, id: string, value: string): void {
  try {
    const map = readMap(store, key);
    delete map[id];
    map[id] = value; // re-insert so the newest chat is last
    const ids = Object.keys(map);
    for (const old of ids.slice(0, Math.max(0, ids.length - MAX_ENTRIES))) delete map[old];
    store?.setItem(key, JSON.stringify(map));
  } catch {
    // best-effort
  }
}

export function chatKey(project: string, session: string): string {
  return `${project}\u0001${session}`;
}

export function loadChatMode(project: string, session: string, store: Store | null = storage()): string | null {
  return readMap(store, MODES_KEY)[chatKey(project, session)] ?? null;
}

export function saveChatMode(project: string, session: string, mode: string, store: Store | null = storage()): void {
  writeEntry(store, MODES_KEY, chatKey(project, session), mode);
}

export function loadSessionAgent(project: string, session: string, store: Store | null = storage()): string | null {
  return readMap(store, AGENTS_KEY)[chatKey(project, session)] ?? null;
}

export function saveSessionAgent(project: string, session: string, agent: string, store: Store | null = storage()): void {
  if (agent) writeEntry(store, AGENTS_KEY, chatKey(project, session), agent);
}

/** Off unless the owner turned it on: only the exact stored (owner request) is on. */
export function loadConfirmFull(store: Store | null = storage()): boolean {
  try {
    return store?.getItem(CONFIRM_FULL_KEY) === "1";
  } catch {
    return false;
  }
}

export function saveConfirmFull(on: boolean, store: Store | null = storage()): void {
  try {
    store?.setItem(CONFIRM_FULL_KEY, on ? "1" : "0");
  } catch {
    // best-effort
  }
}
