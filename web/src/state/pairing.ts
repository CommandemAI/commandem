// Pure helpers for the web-native pairing flow (docs/design-web-client.md
// section 4.2): a browser can't scan its own QR, so `commandem pair --web`
// encodes a plain https:// URL (`<server>/pair?c=<code>`) instead of the
// iOS app's `commandem://pair?u=&c=` deep link -- any phone camera opens it
// directly. The server serves this SAME SPA shell at "/pair" (unauthenticated,
// like "/" -- see cmd/commandem/web.go's webPublicAsset); the app itself
// reads `?c=` from the query string and performs the usual POST /api/pair
// exchange (client.ts's `pairExchange`).
//
// Kept pure and DOM-mutation-free except for `clearPairingLocation`'s one
// isolated `history.replaceState` call, so the parsing/formatting logic has
// unit coverage without a browser harness (matching poller.ts/options.ts's
// existing pattern of a pure module behind a thin component).

/** Extracts the one-time pairing code from a magic-link load, or null if
 * this isn't one at all -- the overwhelmingly common case (every other page
 * load). Only matches the exact "/pair" path; an empty or whitespace-only
 * `c` param is treated as absent rather than as an empty-string code. */
export function parsePairingCode(pathname: string, search: string): string | null {
  if (pathname !== "/pair") return null;
  const raw = new URLSearchParams(search).get("c");
  const trimmed = raw?.trim() ?? "";
  return trimmed || null;
}

/** Removes the one-time code from the visible URL once it's been consumed
 * -- on SUCCESS *and* on failure, a dead code must never survive a
 * reload-retry either. The design doc is explicit that "the token never
 * lives in the URL after this one redirect". Replaces history rather than
 * pushing, so the pairing link never becomes a back-button stop. */
export function clearPairingLocation(): void {
  if (typeof window === "undefined") return;
  window.history.replaceState(null, "", "/");
}

/** Plain-language summary of a successful pairing for the one-time toast,
 * e.g. "Paired as iPhone (read-only)." Mirrors SettingsScreen's existing
 * two-sentence scope phrasing so it isn't invented a second time with
 * different wording. */
export function pairedSummary(name: string, scope: string): string {
  const power = scope === "dispatch" ? "can dispatch" : "read-only";
  return `Paired as ${name} (${power}).`;
}

/** Rewrites a known terse server error into a clear, sentence-case message
 * with a concrete next step. The server's wire message ("pairing failed")
 * is intentionally terse -- it's an internal error-body string, not UI
 * copy -- so the CLIENT is the right place to translate it, rather than
 * changing a string other call sites may depend on. An unrecognized
 * message passes through unchanged (never fabricates detail the server
 * didn't give). */
export function friendlyPairingError(message: string): string {
  const known: Record<string, string> = {
    "pairing failed": "Pairing failed. Check the code and try again.",
  };
  return known[message] ?? message;
}
