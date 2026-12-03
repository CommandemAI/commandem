import type { ApiClient } from "../api/client";
import type { SessionMessagesResponse } from "../api/types";
import { readFailureReason } from "../api/readFailure";

type Messages = NonNullable<SessionMessagesResponse["messages"]>;
type Reader = Pick<ApiClient, "getSessionMessages">;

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
