// Thin fetch() client over commandem web's bearer-token-authenticated
// /api/* surface. No cookies (see docs/design-web-client.md section 4.6):
// the token is sent as an Authorization header on every call, which is
// also why streaming endpoints (not used in P1) must use fetch() +
// ReadableStream rather than EventSource (EventSource cannot set headers).
import type {
  DispatchResponse,
  InboxResponse,
  ProjectDetail,
  QueueResponse,
  StatusResponse,
} from "./types";

const TOKEN_KEY = "commandem_token";
const LEGACY_TOKEN_KEY = "polaris_token";

export function loadStoredToken(): string {
  try {
    const stored = window.localStorage.getItem(TOKEN_KEY);
    if (stored) return stored;
    const legacy = window.localStorage.getItem(LEGACY_TOKEN_KEY);
    if (legacy) {
      window.localStorage.setItem(TOKEN_KEY, legacy);
      window.localStorage.removeItem(LEGACY_TOKEN_KEY);
      return legacy;
    }
  } catch {
    // localStorage unavailable (private mode, etc.) -- fall through to
    // an empty token, which routes the user back to the auth screen.
  }
  return "";
}

export function storeToken(token: string): void {
  try {
    window.localStorage.setItem(TOKEN_KEY, token);
  } catch {
    // best-effort; the in-memory token still works for this session
  }
}

export function clearStoredToken(): void {
  try {
    window.localStorage.removeItem(TOKEN_KEY);
  } catch {
    // best-effort
  }
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
    this.name = "ApiError";
  }
}

/** A thin, typed wrapper around fetch() carrying the bearer token. Each
 * method maps 1:1 to one `/api/*` route; no route is invented client-side
 * (CLAUDE.md's "route, never rebuild" + "no free-form shell" invariants). */
export class ApiClient {
  private token: string;

  constructor(token: string) {
    this.token = token;
  }

  setToken(token: string): void {
    this.token = token;
  }

  private async request<T>(path: string, init?: RequestInit): Promise<T> {
    const headers = new Headers(init?.headers);
    headers.set("Authorization", `Bearer ${this.token}`);
    if (init?.body) headers.set("Content-Type", "application/json");
    const resp = await fetch(path, { ...init, headers });
    if (!resp.ok) {
      let detail = "";
      try {
        const body = await resp.json();
        detail = typeof body?.error === "string" ? body.error : "";
      } catch {
        // non-JSON error body; fall through with the bare status
      }
      throw new ApiError(
        resp.status,
        detail || `${resp.status} ${resp.statusText}`,
      );
    }
    if (resp.status === 204) return undefined as T;
    return (await resp.json()) as T;
  }

  getStatus(): Promise<StatusResponse> {
    return this.request<StatusResponse>("/api/status");
  }

  getProject(name: string): Promise<ProjectDetail> {
    return this.request<ProjectDetail>(
      `/api/project?name=${encodeURIComponent(name)}`,
    );
  }

  getQueue(limit?: number): Promise<QueueResponse> {
    const q = limit ? `?limit=${encodeURIComponent(String(limit))}` : "";
    return this.request<QueueResponse>(`/api/queue${q}`);
  }

  getInbox(): Promise<InboxResponse> {
    return this.request<InboxResponse>("/api/inbox");
  }

  /** Dispatches one of the existing named, argv-validated actions
   * (ack/snooze/open/run/stop/kill/enqueue) -- never a free-form command.
   * Rejected with ApiError(403) when the server (or this device's paired
   * scope) doesn't allow dispatch; the UI surfaces that, it never bypasses
   * it (CLAUDE.md: "same --allow-dispatch gate, no silent escalation"). */
  dispatch(
    action: string,
    project: string,
    flags?: Record<string, string>,
  ): Promise<DispatchResponse> {
    return this.request<DispatchResponse>("/api/dispatch", {
      method: "POST",
      body: JSON.stringify({ action, project, flags }),
    });
  }

  /** Approve/deny a staged plan via POST /api/inbox/decision (plan items
   * only; tool approvals and reviews are read-only from this client in P1). */
  inboxDecision(
    kind: string,
    ref: string,
    decision: "approve" | "deny",
  ): Promise<DispatchResponse> {
    return this.request<DispatchResponse>("/api/inbox/decision", {
      method: "POST",
      body: JSON.stringify({ kind, ref, decision }),
    });
  }
}
