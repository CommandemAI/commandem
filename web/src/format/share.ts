// Pure helper for the Web Share Target flow (Mission m-0dc26132): Android's
// native share sheet (and desktop Chrome's "Share" affordance) hands
// commandem a title/text/url triple when another app shares INTO the
// installed PWA. This composes that triple into one plain-text draft the
// user can edit before staging it as a queued task -- the natural Android
// analog of the existing chat.pendingDraft mechanism (see
// ~/.claude/.../memory/reference_chat_pending_draft.md), except nothing is
// sent anywhere until the user explicitly stages it via the existing
// token-gated POST /api/dispatch {action: "enqueue"}.

/** Joins the non-empty share fields into one task draft, in a stable,
 * readable order (title, then text, then a bare url line so it stays a
 * clickable-looking token in a plain-text task body). Never fabricates a
 * value for a missing field, and never adds a separator for a field that
 * wasn't shared. */
export function composeShareDraft(title: string, text: string, url: string): string {
  const parts = [title, text, url].map((p) => p.trim()).filter((p) => p.length > 0);
  return parts.join("\n\n");
}

/** Whether a share carried any content at all -- used to distinguish "the
 * user shared something" from "someone opened #/share directly with no
 * query string", which should read as empty, not as a failed share. */
export function hasSharedContent(title: string, text: string, url: string): boolean {
  return title.trim() !== "" || text.trim() !== "" || url.trim() !== "";
}
