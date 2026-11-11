import { NEW_CHAT_SESSION } from "./router";

/** Whether the chat thread should fetch session history for the route's
 * session id. A brand-new chat has none, and a session this very view just
 * created (its `session` event rewrites the URL) is already on screen, live:
 * refetching it races the transcript flush (404) and would overwrite the
 * streaming messages. */
export function shouldLoadHistory(routeSession: string, ownSession: string): boolean {
  if (routeSession === NEW_CHAT_SESSION) return false;
  return routeSession !== ownSession;
}
