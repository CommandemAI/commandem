// Thin fetch() client over commandem web's bearer-token-authenticated
// /api/* surface. No cookies (see docs/design-web-client.md section 4.6):
// the token is sent as an Authorization header on every call, which is
// also why streaming endpoints (not used in P1) must use fetch() +
// ReadableStream rather than EventSource (EventSource cannot set headers).
import type {
  ApprovalsResponse,
  BridgeResponse,
  DispatchResponse,
  HealthResponse,
  InboxResponse,
  PairDevicesResponse,
  PairResponse,
  ProjectDetail,
  ProjectDiffResponse,
  QueueResponse,
  RoadmapResponse,
  SessionMessagesResponse,
  SessionsResponse,
  StatusResponse,
  SwarmDetailResponse,
  BotsResponse,
  SwarmsResponse,
  ThemesResponse,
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

/** Exchanges a one-time pairing code for a revocable per-device token
 * (POST /api/pair) -- the web-native pairing flow (docs/design-web-client.md
 * section 4.2). A standalone function, not an ApiClient method, because
 * this is the ONE call a browser makes before it has any token at all: the
 * code itself is the credential (single-use, 5-minute TTL, 3-strike voided,
 * server-rate-limited -- see cmd/commandem/devices.go), so no Authorization
 * header is sent. Used by both the magic-link auto-exchange
 * (screens/PairScreen.tsx, reached via `commandem pair --web`'s QR) and the
 * manual code-entry fallback on AuthScreen (no camera available). */
export async function pairExchange(code: string, name?: string): Promise<PairResponse> {
  const resp = await fetch("/api/pair", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code, name }),
  });
  if (!resp.ok) {
    let detail = "";
    try {
      const body = await resp.json();
      detail = typeof body?.error === "string" ? body.error : "";
    } catch {
      // non-JSON error body; fall through with the bare status
    }
    throw new ApiError(resp.status, detail || `${resp.status} ${resp.statusText}`);
  }
  return (await resp.json()) as PairResponse;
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

  /** One project's live UNCOMMITTED changes (GET /api/project/diff),
   * read-only -- no stage/unstage/discard call exists on this client, by
   * design (this slice's scope; see the Diff screen's doc comment). */
  getProjectDiff(name: string): Promise<ProjectDiffResponse> {
    return this.request<ProjectDiffResponse>(`/api/project/diff?name=${encodeURIComponent(name)}`);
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

  /** Approve/deny a staged plan via POST /api/inbox/decision. Plan items
   * only -- a tool approval (kind "approval") must go through
   * approvalDecision() instead; the server rejects any other kind here
   * with a 400 ("only plan items support inbox decisions"). */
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

  /** The Bridge: four tile counts and capped project cards, computed in Go. */
  getBridge(): Promise<BridgeResponse> {
    return this.request<BridgeResponse>("/api/bridge");
  }

  /** The palette catalog and the Mac app's active theme id. */
  getThemes(): Promise<ThemesResponse> {
    return this.request<ThemesResponse>("/api/themes");
  }

  getHealth(): Promise<HealthResponse> {
    return this.request<HealthResponse>("/api/health");
  }

  getRoadmap(): Promise<RoadmapResponse> {
    return this.request<RoadmapResponse>("/api/roadmap");
  }

  /** The read-only Bots list: squadron templates and Loadout names
   * (GET /api/bots). No write route exists. */
  getBots(): Promise<BotsResponse> {
    return this.request<BotsResponse>("/api/bots");
  }

  /** The bounded, newest-first swarm list (GET /api/swarms, S11). Read-only
   * -- there is no action parameter on this route; the only mutation is the
   * swarm-wide stop brake, which rides dispatch("kill", "", {swarm: ref})
   * below. */
  getSwarms(limit?: number): Promise<SwarmsResponse> {
    const q = limit ? `?limit=${encodeURIComponent(String(limit))}` : "";
    return this.request<SwarmsResponse>(`/api/swarms${q}`);
  }

  /** One swarm's bounded, redacted report (GET /api/swarm?id=<ref>, S11).
   * `ref` is an exact id, a unique id prefix, or a unique name -- the same
   * resolution `swarm show`/`swarm report` accept server-side. */
  getSwarm(ref: string): Promise<SwarmDetailResponse> {
    return this.request<SwarmDetailResponse>(`/api/swarm?id=${encodeURIComponent(ref)}`);
  }

  getPairDevices(): Promise<PairDevicesResponse> {
    return this.request<PairDevicesResponse>("/api/pair/devices");
  }

  /** The VAPID public key for Web Push subscription (Settings' notification
   * toggle). Not a named contract payload (it's a single opaque string, not
   * worth a schema) -- `{key: string}` is the handler's real, stable shape. */
  getPushKey(): Promise<{ key: string }> {
    return this.request<{ key: string }>("/api/push/key");
  }

  /** `sub` is a browser `PushSubscription.toJSON()` object (endpoint +
   * keys.p256dh/auth) -- passed through verbatim to the server, which
   * decodes it as webpush-go's own Subscription shape. */
  pushSubscribe(sub: unknown): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>("/api/push/subscribe", {
      method: "POST",
      body: JSON.stringify(sub),
    });
  }

  pushUnsubscribe(endpoint: string): Promise<{ ok: boolean }> {
    return this.request<{ ok: boolean }>("/api/push/unsubscribe", {
      method: "POST",
      body: JSON.stringify({ endpoint }),
    });
  }

  /** Self-revoke THIS device's paired token (exempt from the dispatch-scope
   * gate server-side -- revoking only ever reduces privilege). */
  unpairCurrent(): Promise<void> {
    return this.request<void>("/api/pair/current", { method: "DELETE" });
  }

  getSessions(project: string, provider?: string): Promise<SessionsResponse> {
    const q = new URLSearchParams({ project });
    if (provider) q.set("provider", provider);
    return this.request<SessionsResponse>(`/api/sessions?${q}`);
  }

  getSessionMessages(
    project: string,
    id: string,
    opts?: { provider?: string; before?: number; limit?: number },
  ): Promise<SessionMessagesResponse> {
    const q = new URLSearchParams({ project, id });
    if (opts?.provider) q.set("provider", opts.provider);
    if (opts?.before !== undefined) q.set("before", String(opts.before));
    if (opts?.limit !== undefined) q.set("limit", String(opts.limit));
    return this.request<SessionMessagesResponse>(`/api/session?${q}`);
  }

  getApprovals(): Promise<ApprovalsResponse> {
    return this.request<ApprovalsResponse>("/api/approvals");
  }

  /** Answer a pending tool-approval gate via POST /api/approvals/decision
   * ("allow" | "deny" -- NOT "approve"/"deny" like inboxDecision, matching
   * the server's own vocabulary for this endpoint). */
  approvalDecision(
    id: string,
    decision: "allow" | "deny",
    opts?: { reason?: string; scope?: "session" | "project" | "global" },
  ): Promise<DispatchResponse> {
    return this.request<DispatchResponse>("/api/approvals/decision", {
      method: "POST",
      body: JSON.stringify({ id, decision, reason: opts?.reason, scope: opts?.scope }),
    });
  }

  /** Resumes (or starts, when `resume` is "") a chat session and streams
   * ONE turn's NDJSON events via fetch()+ReadableStream -- deliberately NOT
   * EventSource, which cannot set an Authorization header (design doc
   * section 2.5). `onEvent` fires once per decoded line, in order; the
   * returned promise resolves when the stream ends (a `result` event, a
   * server-closed connection, or `signal` aborting it) and rejects on a
   * non-2xx response or a network failure. Line-splitting tolerates a
   * chunk boundary landing mid-line (buffers the remainder for the next
   * chunk) -- a chunked HTTP body makes no promise that one `read()` is
   * one line. */
  async streamChat(
    body: {
      project: string;
      agent?: string;
      resume?: string;
      message: string;
      idempotency_key: string;
      model?: string;
      effort?: string;
      mode?: string;
    },
    onEvent: (event: Record<string, unknown>) => void,
    signal?: AbortSignal,
  ): Promise<void> {
    const headers = new Headers({
      Authorization: `Bearer ${this.token}`,
      "Content-Type": "application/json",
    });
    const resp = await fetch("/api/chat", {
      method: "POST",
      headers,
      body: JSON.stringify(body),
      signal,
    });
    if (!resp.ok || !resp.body) {
      let detail = "";
      try {
        const parsed = await resp.json();
        detail = typeof parsed?.error === "string" ? parsed.error : "";
      } catch {
        // non-JSON error body; fall through with the bare status
      }
      throw new ApiError(resp.status, detail || `${resp.status} ${resp.statusText}`);
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let newlineIndex: number;
      while ((newlineIndex = buffer.indexOf("\n")) >= 0) {
        const line = buffer.slice(0, newlineIndex).trim();
        buffer = buffer.slice(newlineIndex + 1);
        if (!line) continue;
        try {
          onEvent(JSON.parse(line));
        } catch {
          // a torn/malformed line is skipped, never thrown -- matching the
          // Swift decoders' "degrade, don't blank" doctrine for this
          // external, line-oriented wire contract
        }
      }
    }
    const trailing = buffer.trim();
    if (trailing) {
      try {
        onEvent(JSON.parse(trailing));
      } catch {
        // final partial line with no trailing newline; same tolerance as above
      }
    }
  }

  /** Submit an Allow/Deny decision for a mid-turn `confirm` event on an
   * APPROVED turn (POST /api/chat/decision). Only meaningful for a turn
   * started with `approve: true` (not used by this client's basic
   * read/converse flow yet -- see the final report's documented scope
   * cut); kept here so a future steering UI has a ready call site. */
  chatDecision(
    key: string,
    confirmId: string,
    decision: "allow" | "deny",
    opts?: { reason?: string; scope?: string; pattern?: string },
  ): Promise<DispatchResponse> {
    return this.request<DispatchResponse>("/api/chat/decision", {
      method: "POST",
      body: JSON.stringify({
        key,
        confirm_id: confirmId,
        decision,
        reason: opts?.reason,
        scope: opts?.scope,
        pattern: opts?.pattern,
        source: "mobile",
      }),
    });
  }
}
