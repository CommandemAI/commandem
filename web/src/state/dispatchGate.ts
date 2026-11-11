// Why a mutating control (send a chat turn, stop a run, answer an approval)
// is or is not available, in one place so Chat and Fleet say the same thing.
// Two independent gates exist server-side: the server-wide --allow-dispatch
// ceiling and this device's paired scope (read|dispatch). The client reads
// both from GET /api/health, and also classifies a 403 that still arrives
// (a stale health read, or a scope changed after pairing).

export type DispatchGate = "ok" | "server_off" | "read_only";

export function dispatchGate(allowDispatch: boolean, deviceScope: string): DispatchGate {
  if (!allowDispatch) return "server_off";
  return deviceScope === "dispatch" ? "ok" : "read_only";
}

export const DISPATCH_GATE_MESSAGES: Record<Exclude<DispatchGate, "ok">, string> = {
  server_off:
    "Dispatch is turned off on this server, so it is view-only. Restart `commandem web` with --allow-dispatch to send messages or stop runs.",
  read_only:
    "This device is read-only (scope=read). Re-pair it with `commandem pair --scope dispatch` to send messages or stop runs.",
};

export type ChatFailureKind =
  | "server_off"
  | "read_only"
  | "duplicate"
  | "unauthorized"
  | "not_found"
  | "network"
  | "other";

/** Classifies a failed POST /api/chat (or /api/chat/decision) by HTTP status
 * plus, for a 403, the server's own wording (the two 403 sources differ only
 * by message: "...start the server with --allow-dispatch" vs
 * "...this paired device is read-only"). A missing status means the request
 * never produced a response (a dropped connection). */
export function classifyChatFailure(status: number | undefined, message: string): ChatFailureKind {
  if (status === undefined) return "network";
  if (status === 409) return "duplicate";
  if (status === 401) return "unauthorized";
  if (status === 404) return "not_found";
  if (status === 403) return /allow-dispatch|disabled/i.test(message) ? "server_off" : "read_only";
  return "other";
}

export function describeChatFailure(kind: ChatFailureKind, serverMessage: string): string {
  switch (kind) {
    case "server_off":
      return DISPATCH_GATE_MESSAGES.server_off;
    case "read_only":
      return DISPATCH_GATE_MESSAGES.read_only;
    case "duplicate":
      return "The server already has this message (same attempt), so it was not sent twice.";
    case "unauthorized":
      return "This device is no longer signed in. Open Settings to pair it again.";
    case "not_found":
      return serverMessage || "That project or turn no longer exists.";
    case "network":
      return "Lost the connection mid-turn. Retry is safe: the same attempt is never run twice.";
    default:
      return serverMessage || "The server could not complete that request.";
  }
}
