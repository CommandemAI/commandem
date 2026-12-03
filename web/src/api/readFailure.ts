import { ApiError } from "./client";

/** Plain words for a failed read, shared by web, iOS and Android. The kinds,
 * words and labels mirror contract/vocab.json read_failure_*; the test
 * readFailure.test.ts fails if either side drifts. */
export type ReadFailureKind = "offline" | "refused" | "timeout" | "unauthorized" | "server" | "unknown";

export const READ_FAILURE_WORDS: Record<ReadFailureKind, string> = {
  offline: "Cannot reach Commandem. Check your network connection.",
  refused: "Commandem refused the connection. Check that it is running.",
  timeout: "Commandem took too long to answer.",
  unauthorized: "This device is not signed in. Pair it again.",
  server: "Commandem hit an error while answering.",
  unknown: "Something went wrong.",
};

export const READ_FAILURE_LABELS = { title: "Could not load this", retry: "Try again" };

/** Maps a thrown value to a kind. A browser reports every network failure
 * (offline, DNS, refused) as one TypeError, so those read as "offline". */
export function classifyReadFailure(err: unknown): ReadFailureKind {
  if (err instanceof ApiError) {
    if (err.status === 401) return "unauthorized";
    if (err.status === 408 || err.status === 504) return "timeout";
    if (err.status >= 500) return "server";
    return "unknown";
  }
  if (err instanceof Error && (err.name === "TimeoutError" || err.name === "AbortError")) return "timeout";
  if (err instanceof TypeError) return "offline";
  return "unknown";
}

/** The reason shown to the owner. A server's own message on a 4xx (for
 * example "no such project") is kept because it is specific; every other
 * failure uses the shared plain words. */
export function readFailureReason(err: unknown): string {
  const kind = classifyReadFailure(err);
  if (err instanceof ApiError && err.status >= 400 && err.status < 500 && kind === "unknown" && err.message.trim()) {
    return err.message;
  }
  return READ_FAILURE_WORDS[kind];
}
