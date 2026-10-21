// Pairing/connection diagnostics (Mission m-c85bb551): Commandem's documented
// remote-access story leans on Tailscale, whose Android client has real,
// currently-open reliability bugs (github.com/tailscale/tailscale/issues/
// 18847, /14031, both fetched 2026-10-14) that present to a user as "pairing
// just doesn't work" with zero attributable cause. This module gives the
// pairing/auth screens a step-by-step checklist instead of one generic
// error.
//
// HONEST PLATFORM LIMIT, read this before changing the classification
// buckets below: a browser's fetch() cannot distinguish DNS resolution
// failure, TCP connection refused, and a TLS/certificate error. All three
// throw the identical generic `TypeError` (Chrome: "Failed to fetch";
// Firefox: "NetworkError when attempting to fetch resource"; Safari: "Load
// failed") with no exposed error code -- this is a deliberate Fetch
// Standard privacy boundary (so an arbitrary website cannot use network-
// error timing/shape to port-scan a visitor's LAN), not a Commandem gap or
// an oversight here. So this module classifies into buckets that ARE
// genuinely observable from script: offline (`navigator.onLine`), timeout
// (a caller-controlled AbortController budget), unauthorized (a real HTTP
// status once a response is received), and one collapsed "unreachable"
// bucket covering DNS/TCP-refused/TLS-handshake failures together. See
// docs/known-limitations.md's matching entry for the full citation.

export type DiagStatus = "pass" | "fail" | "warn" | "skip";

export interface DiagResult {
  id: string;
  label: string;
  status: DiagStatus;
  detail: string;
  fix?: string;
}

/** The Android/Tailscale-specific remediation text, shared by every
 * classification that reduces to "could not reach the configured host" --
 * timeout and the collapsed DNS/TCP/TLS "unreachable" bucket both route a
 * user to the same actionable steps, since the sub-cause isn't knowable
 * from script (see the module doc comment above). */
const UNREACHABLE_FIX =
  "Check that Tailscale is connected on this phone -- Android only allows one VPN app to hold the connection slot at a time, so another VPN or privacy app can silently disconnect Tailscale. Also confirm the host/address you're pairing to is correct and that the Mac or server is powered on and reachable.";

/** Result of attempting to reach the configured host, gathered by the
 * (impure, DOM-dependent) caller and classified here. */
export interface HostProbeInput {
  online: boolean;
  timedOut: boolean;
  threw: boolean;
  httpStatus: number | null;
  /** Whether the body returned actually looks like Commandem's own
   * manifest (name/short_name === "Commandem"), vs some other server
   * (a captive portal, a different device at that address) answering on
   * the same host/port. null when no body was parsed at all. */
  looksLikeCommandem: boolean | null;
}

export function classifyHostProbe(input: HostProbeInput): DiagResult {
  const id = "host";
  const label = "Server reachable";
  if (!input.online) {
    return {
      id,
      label,
      status: "fail",
      detail: "Your phone reports no network connection at all.",
      fix: "Turn on Wi-Fi or mobile data, then try again.",
    };
  }
  if (input.timedOut) {
    return {
      id,
      label,
      status: "fail",
      detail: "The request to the server timed out -- it never answered.",
      fix: UNREACHABLE_FIX,
    };
  }
  if (input.threw) {
    return {
      id,
      label,
      status: "fail",
      detail:
        "Could not reach the server. Your browser doesn't expose whether this was a wrong address, a refused connection, or a certificate problem -- all three look identical from here.",
      fix: UNREACHABLE_FIX,
    };
  }
  if (input.httpStatus !== null && input.httpStatus >= 200 && input.httpStatus < 300) {
    if (input.looksLikeCommandem === false) {
      return {
        id,
        label,
        status: "warn",
        detail: "Reached a server at this address, but its response doesn't look like Commandem.",
        fix: "Double-check the host or address you're pairing to -- something else may be answering on it.",
      };
    }
    return { id, label, status: "pass", detail: "Reached the Commandem server." };
  }
  return {
    id,
    label,
    status: "warn",
    detail: `Reached a server, but it responded with an unexpected status (${input.httpStatus ?? "none"}).`,
  };
}

/** Classifies the stored-token check (GET /api/health with the current
 * bearer token). `hostReachable` short-circuits to "skip" when the host
 * check above already failed -- there is no point reporting a second,
 * redundant failure for the same root cause. */
export function classifyTokenProbe(input: {
  hasToken: boolean;
  hostReachable: boolean;
  httpStatus: number | null;
}): DiagResult {
  const id = "token";
  const label = "Token valid";
  if (!input.hasToken) {
    return { id, label, status: "skip", detail: "This device isn't paired yet, so there's no token to check." };
  }
  if (!input.hostReachable) {
    return { id, label, status: "skip", detail: "Skipped -- the server wasn't reachable (see the check above)." };
  }
  if (input.httpStatus !== null && input.httpStatus >= 200 && input.httpStatus < 300) {
    return { id, label, status: "pass", detail: "The server accepted this device's token." };
  }
  if (input.httpStatus === 401) {
    return {
      id,
      label,
      status: "fail",
      detail: "The server rejected this device's token -- it may have been revoked or never was valid.",
      fix: "Unpair this device in Settings, then pair again with `commandem pair`.",
    };
  }
  return {
    id,
    label,
    status: "warn",
    detail: `The server responded with an unexpected status (${input.httpStatus ?? "none"}) when checking the token.`,
  };
}

/** Classifies this device's dispatch scope -- informational, not a pass/
 * fail in itself (read-only is a valid, often deliberate, posture), unless
 * the server is reachable but the scope couldn't be determined at all. */
export function classifyScope(input: { hostReachable: boolean; deviceScope: string | null }): DiagResult {
  const id = "scope";
  const label = "This device's scope";
  if (!input.hostReachable || input.deviceScope === null) {
    return { id, label, status: "skip", detail: "Not available yet -- pair and reach the server first." };
  }
  if (input.deviceScope === "dispatch") {
    return { id, label, status: "pass", detail: "This device can dispatch: approve, send chat messages, and stop runs." };
  }
  return {
    id,
    label,
    status: "pass",
    detail: "This device is read-only: it can view status but cannot dispatch actions.",
    fix: "To allow dispatch, re-pair with `commandem pair --scope dispatch`.",
  };
}

/** Classifies whether this browser/origin can receive Web Push at all --
 * folds in the secure-context requirement (Mission m-63494286/
 * m-c85bb551 overlap: Commandem's LAN/Tailscale default is often plain
 * HTTP, and the Push API is unavailable outside a secure context except
 * on localhost, so a user fronting commandem web with plain HTTP can never
 * receive push no matter what they do in-app -- this surfaces that plainly
 * instead of leaving "turn on notifications" silently do nothing). */
export function classifyPushSupport(input: {
  isSecureContext: boolean;
  hasServiceWorker: boolean;
  hasPushManager: boolean;
  permission: "granted" | "denied" | "default" | "unsupported";
}): DiagResult {
  const id = "push";
  const label = "Push notifications";
  if (!input.isSecureContext) {
    return {
      id,
      label,
      status: "fail",
      detail: "Push notifications require a secure (HTTPS) connection, and this page was loaded over plain HTTP.",
      fix: "Front commandem web with TLS -- e.g. `tailscale cert` on your tailnet, or a reverse proxy -- to enable push. Chrome disables the Push API outside a secure context (localhost is the only exception).",
    };
  }
  if (!input.hasServiceWorker || !input.hasPushManager || input.permission === "unsupported") {
    return {
      id,
      label,
      status: "fail",
      detail: "This browser doesn't support Web Push.",
      fix: "Try a recent version of Chrome on Android.",
    };
  }
  if (input.permission === "denied") {
    return {
      id,
      label,
      status: "fail",
      detail: "Notifications are blocked for this site.",
      fix: "Enable notifications for this site in your browser's site settings, then reload and try again.",
    };
  }
  if (input.permission === "default") {
    return {
      id,
      label,
      status: "warn",
      detail: "Notifications haven't been turned on yet.",
      fix: "Turn them on from Settings > Notifications.",
    };
  }
  return { id, label, status: "pass", detail: "This browser can receive push notifications." };
}

// ---- Orchestration (impure: real fetch()/DOM calls) -----------------------
//
// Everything below GATHERS inputs from the browser and hands them to the
// pure classifiers above -- the classification logic itself (what matters
// for correctness) is unit-tested via connectivity.test.ts; this glue is
// not, matching the project's existing pattern for browser-API-dependent
// code with no DOM test harness (e.g. SettingsScreen.tsx's push subscribe/
// unsubscribe is tested the same way: thin glue, tested logic underneath).

const HOST_PROBE_TIMEOUT_MS = 6000;

/** "/manifest.json" is reused deliberately rather than a new endpoint: it's
 * already a PUBLIC asset (no token required, see web.go's webPublicAsset),
 * small, and its `name`/`short_name` fields double as a "is this actually
 * Commandem" signal -- satisfying "no new unauthenticated endpoint beyond
 * what pairing already exposes". */
async function probeHost(): Promise<HostProbeInput> {
  const online = typeof navigator === "undefined" ? true : navigator.onLine;
  if (!online) {
    return { online: false, timedOut: false, threw: false, httpStatus: null, looksLikeCommandem: null };
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), HOST_PROBE_TIMEOUT_MS);
  try {
    const resp = await fetch("/manifest.json", { signal: controller.signal, cache: "no-store" });
    let looksLikeCommandem: boolean | null = null;
    try {
      const body = (await resp.json()) as { name?: unknown; short_name?: unknown };
      looksLikeCommandem = body?.name === "Commandem" || body?.short_name === "Commandem";
    } catch {
      looksLikeCommandem = false; // got a response, but it wasn't JSON at all
    }
    return { online: true, timedOut: false, threw: false, httpStatus: resp.status, looksLikeCommandem };
  } catch (err) {
    const timedOut = err instanceof DOMException && err.name === "AbortError";
    return { online: true, timedOut, threw: !timedOut, httpStatus: null, looksLikeCommandem: null };
  } finally {
    clearTimeout(timer);
  }
}

/** Checks the stored token against GET /api/health (no new endpoint: this
 * is the same call SettingsScreen/App.tsx already make) and reads
 * `device_scope` off a successful response for the scope check below. */
async function probeTokenAndScope(
  token: string,
  hostReachable: boolean,
): Promise<{ httpStatus: number | null; deviceScope: string | null }> {
  if (!token || !hostReachable) return { httpStatus: null, deviceScope: null };
  try {
    const resp = await fetch("/api/health", {
      headers: { Authorization: `Bearer ${token}` },
      cache: "no-store",
    });
    let deviceScope: string | null = null;
    if (resp.ok) {
      try {
        const body = (await resp.json()) as { device_scope?: unknown };
        deviceScope = typeof body?.device_scope === "string" ? body.device_scope : null;
      } catch {
        // leave deviceScope null; classifyScope reports "skip" for it
      }
    }
    return { httpStatus: resp.status, deviceScope };
  } catch {
    return { httpStatus: null, deviceScope: null };
  }
}

function probePushSupport(): DiagResult {
  const isSecureContext = typeof window !== "undefined" ? window.isSecureContext : false;
  const hasServiceWorker = typeof navigator !== "undefined" && "serviceWorker" in navigator;
  const hasPushManager = typeof window !== "undefined" && "PushManager" in window;
  let permission: "granted" | "denied" | "default" | "unsupported" = "unsupported";
  if (typeof Notification !== "undefined") permission = Notification.permission;
  return classifyPushSupport({ isSecureContext, hasServiceWorker, hasPushManager, permission });
}

/** Runs all four checks in a fixed, stable order (server reachable, token
 * valid, scope, push) and returns one DiagResult per check -- what the
 * diagnostics screen renders as a plain-language checklist. `token` is the
 * CALLER's current stored token (possibly empty, pre-pairing); never read
 * from or written to localStorage by this module itself. */
export async function runConnectivityChecks(token: string): Promise<DiagResult[]> {
  const hostInput = await probeHost();
  const host = classifyHostProbe(hostInput);
  // "warn" still means something answered (just not recognizably
  // Commandem) -- worth attempting the token check against, unlike a hard
  // "fail" where nothing was reached at all.
  const hostReachable = host.status === "pass" || host.status === "warn";
  const { httpStatus, deviceScope } = await probeTokenAndScope(token, hostReachable);
  const tokenResult = classifyTokenProbe({ hasToken: token !== "", hostReachable, httpStatus });
  const scope = classifyScope({ hostReachable, deviceScope });
  const push = probePushSupport();
  return [host, tokenResult, scope, push];
}
