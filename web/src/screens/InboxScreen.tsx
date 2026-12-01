import React, { useState } from "react";
import { ApiError, type ApiClient } from "../api/client";
import type { InboxItem, InboxResponse } from "../api/types";
import { InboxRow } from "../components/InboxRow";
import { StalenessLabel } from "../components/StalenessLabel";
import { DISPATCH_GATE_MESSAGES, type DispatchGate } from "../state/dispatchGate";
import { PolledResource, useResource } from "../state/resource";
import { showToast } from "../state/toast";

/** The urgency-ranked "Inbox" surface (renamed 2026-10-29 from its prior
 * two-word label to match the Mac menubar app's NeedsYouView, which took
 * the "Inbox" name for its outer combined destination the same day): GET /api/inbox already merges
 * plans/approvals/killed/review/run items in server-computed urgency order
 * (internal/rules' reason chain) -- this screen renders that order as-is,
 * adding no client-side re-ranking (CLAUDE.md's "route, never rebuild").
 *
 * Dispatch (approve/deny) is attempted optimistically and the server's own
 * answer is trusted: this client never pre-guesses --allow-dispatch or a
 * paired device's scope (it has no reliable way to know either in advance),
 * so a 403 here means exactly what the server said. The first 403 pins a
 * banner for the rest of the session so the user isn't left re-discovering
 * the same refusal on every row (same "--allow-dispatch gate semantics,
 * never bypassed" contract commandem's other clients already hold). */
export function InboxScreen(props: {
  api: ApiClient;
  resource: PolledResource<InboxResponse>;
  /** The one dispatch gate every screen shares (from GET /api/health). A
   * device already known to be read-only sees disabled buttons and the
   * reason up front, not live buttons that fail on the first tap. */
  gate?: DispatchGate;
}): React.ReactElement {
  const { api, resource, gate = "ok" } = props;
  // Polling is owned by App (the Inbox tab badge needs it on every screen).
  const state = useResource(resource);
  const [dispatchBlockedReason, setDispatchBlockedReason] = useState<string | null>(null);

  async function handleDecision(item: InboxItem, decision: "approve" | "deny") {
    try {
      // Two different server endpoints, same UI gesture: a "plan" item
      // goes through /api/inbox/decision (approve/deny vocabulary); a
      // tool "approval" item goes through /api/approvals/decision
      // (allow/deny vocabulary) -- see formatInboxPrimaryAction's doc
      // comment for why these can't share one call.
      const resp =
        item.kind === "approval"
          ? await api.approvalDecision(item.ref, decision === "approve" ? "allow" : "deny")
          : await api.inboxDecision(item.kind, item.ref, decision);
      if (resp.ok) {
        showToast(decision === "approve" ? "Approved" : "Denied");
        resource.refreshNow();
      } else {
        showToast(resp.error || "That action failed");
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        setDispatchBlockedReason(err.message);
      } else {
        showToast(err instanceof ApiError ? err.message : "Network error");
      }
    }
  }

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading your inbox">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <div className="empty-state">Could not reach the server: {state.error}</div>;
  }

  const items = state.data?.items ?? [];
  const blockedReason = gate !== "ok" ? DISPATCH_GATE_MESSAGES[gate] : dispatchBlockedReason;
  return (
    <div className="screen screen-inbox">
      <div className="screen-header">
        <h1>Needs you</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      {blockedReason && <div className="banner banner-info">{blockedReason}</div>}
      {items.length === 0 ? (
        <div className="empty-state">Nothing needs you right now.</div>
      ) : (
        items.map((item) => (
          <InboxRow
            key={`${item.kind}:${item.ref}`}
            item={item}
            onDecision={handleDecision}
            dispatchDisabledReason={blockedReason ?? undefined}
          />
        ))
      )}
    </div>
  );
}
