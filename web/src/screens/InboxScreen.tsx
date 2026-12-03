import { readFailureReason } from "../api/readFailure";
import { ResourceError } from "../components/ErrorRetry";
import React, { useMemo, useState } from "react";
import { ApiError, type ApiClient } from "../api/client";
import type { InboxResponse, ProjectRow, QueueResponse, StatusResponse } from "../api/types";
import { ErrorRetry } from "../components/ErrorRetry";
import { InboxRow } from "../components/InboxRow";
import { StalenessLabel } from "../components/StalenessLabel";
import { DISPATCH_GATE_MESSAGES, type DispatchGate } from "../state/dispatchGate";
import { buildNeedsYouRows, type NeedsYouAction, type NeedsYouRow } from "../format/needsYou";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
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
  /** Attention projects, merged into the list with the inbox (the same
   * sources the iOS Needs you tab merges). Polled by App. */
  status: PolledResource<StatusResponse>;
  /** In-flight runs, so a project with live work offers Stop. */
  queue: PolledResource<QueueResponse>;
  /** The one dispatch gate every screen shares (from GET /api/health). A
   * device already known to be read-only sees disabled buttons and the
   * reason up front, not live buttons that fail on the first tap. */
  gate?: DispatchGate;
}): React.ReactElement {
  const { api, resource, status, queue, gate = "ok" } = props;
  // Polling is owned by App (the Inbox tab badge needs it on every screen).
  const state = useResource(resource);
  const statusState = useResource(status);
  useResourceLifecycle(queue);
  const queueState = useResource(queue);
  const [dispatchBlockedReason, setDispatchBlockedReason] = useState<string | null>(null);

  async function handleDecision(row: NeedsYouRow, decision: "approve" | "deny") {
    const item = row.item;
    if (!item) return;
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
      reportFailure(err);
    }
  }

  function reportFailure(err: unknown) {
    if (err instanceof ApiError && err.status === 403) {
      setDispatchBlockedReason(err.message);
    } else {
      showToast(readFailureReason(err));
    }
  }

  /** Stop, Open, Ack and Snooze all go through the one dispatch endpoint the
   * rest of the app already uses (kill names the run, the others the project). */
  async function handleAction(row: NeedsYouRow, action: NeedsYouAction) {
    if (action === "approve" || action === "deny") return handleDecision(row, action);
    try {
      const resp =
        action === "stop"
          ? await api.dispatch("kill", "", { run: row.stopRunId ?? "" })
          : await api.dispatch(action, row.project);
      if (resp.ok) {
        showToast(
          action === "stop" ? "Run stopped" : `${action === "ack" ? "Muted" : action === "snooze" ? "Snoozed" : "Opened"} ${row.project}`,
        );
        resource.refreshNow();
        status.refreshNow();
        queue.refreshNow();
      } else {
        showToast(resp.error || "That action failed");
      }
    } catch (err) {
      reportFailure(err);
    }
  }

  const attention: ProjectRow[] = statusState.data?.attention ?? [];
  const rows = useMemo(
    () => buildNeedsYouRows(attention, state.data?.items ?? [], queueState.data?.runs ?? []),
    [attention, state.data, queueState.data],
  );

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading your inbox">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="Your inbox" reason={state.error} resource={resource} />;
  }

  // The list merges three reads. A failed one is named, and an empty list is
  // never presented as "nothing needs you" while a source is unknown.
  const failedReads: Array<{ what: string; reason: string; retry: () => void }> = [];
  if (statusState.error && !statusState.data) {
    failedReads.push({ what: "The project attention list", reason: statusState.error, retry: () => status.refreshNow() });
  }
  if (queueState.error && !queueState.data) {
    failedReads.push({ what: "The in-flight runs", reason: queueState.error, retry: () => queue.refreshNow() });
  }

  const blockedReason = gate !== "ok" ? DISPATCH_GATE_MESSAGES[gate] : dispatchBlockedReason;
  return (
    <div className="screen screen-inbox">
      <div className="screen-header">
        <h1>Needs you</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      {blockedReason && <div className="banner banner-info">{blockedReason}</div>}
      {failedReads.map((f) => (
        <ErrorRetry key={f.what} what={f.what} reason={f.reason} onRetry={f.retry} />
      ))}
      {rows.length === 0 ? (
        failedReads.length === 0 && <div className="empty-state">Nothing needs you right now.</div>
      ) : (
        rows.map((row) => (
          <InboxRow key={row.id} row={row} onAction={handleAction} dispatchDisabledReason={blockedReason ?? undefined} />
        ))
      )}
    </div>
  );
}
