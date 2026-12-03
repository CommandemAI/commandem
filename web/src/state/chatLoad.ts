import type { ApiClient } from "../api/client";
import type { SessionMessagesResponse } from "../api/types";
import { readFailureReason } from "../api/readFailure";

type Messages = NonNullable<SessionMessagesResponse["messages"]>;
type Reader = Pick<ApiClient, "getSessionMessages">;

/** Shown when the post-error resync fails too, so the owner knows the list may be stale. */
export const RESYNC_WARNING = "Could not refresh the chat history after the error. What you see may be out of date.";

export type TranscriptLoad = { messages: Messages } | { error: string };

/** One transcript read for the chat screen (web audit item 5): the result or the failure in the shared plain
 * words, so the screen can offer Try again instead of a dead error line. */
export async function loadTranscript(api: Reader, project: string, session: string): Promise<TranscriptLoad> {
  try {
    const resp = await api.getSessionMessages(project, session);
    return { messages: resp.messages ?? [] };
  } catch (err) {
    return { error: readFailureReason(err) };
  }
}

export type Resync = { messages?: Messages; warning?: string };

/** Re-reads the transcript after a failed send (web audit item 6). A failed resync is reported, not swallowed. */
export async function resyncMessages(api: Reader, project: string, session: string): Promise<Resync> {
  try {
    const resp = await api.getSessionMessages(project, session);
    return { messages: resp.messages ?? [] };
  } catch {
    return { warning: RESYNC_WARNING };
  }
}
