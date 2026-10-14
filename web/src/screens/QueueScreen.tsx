import React from "react";
import type { ApiClient } from "../api/client";
import type { QueueResponse } from "../api/types";
import { ReceiptRow, RunQueueRow } from "../components/QueueRow";
import { StalenessLabel } from "../components/StalenessLabel";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { Signal } from "../state/signal";

const LOAD_MORE_STEP = 20;

/** The paged run queue. GET /api/queue already caps terminal (done/failed/
 * killed) runs server-side via ?limit=; this screen NEVER requests the
 * unbounded default -- `limitSignal` starts at a small value (see
 * `createQueueLimitSignal`) and only grows via "Load more", so the
 * 227-run dump the prior page shipped structurally cannot recur here
 * (design doc's measured failure, section 3.3/2.7). In-flight runs
 * (queued/planning/executing/...) are never capped server-side and always
 * render in full -- they're the small, actionable set. */
export function QueueScreen(props: {
  api: ApiClient;
  resource: PolledResource<QueueResponse>;
  limitSignal: Signal<number>;
}): React.ReactElement {
  const { resource, limitSignal } = props;
  void props.api; // reserved for a future kill/dispatch action on this screen
  useResourceLifecycle(resource);
  const state = useResource(resource);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading the fleet queue">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <div className="empty-state">Could not reach the server: {state.error}</div>;
  }

  const data = state.data;
  const runs = data?.runs ?? [];
  const inFlight = runs.filter((r) => !["done", "failed", "killed"].includes(r.phase));
  const finished = runs.filter((r) => ["done", "failed", "killed"].includes(r.phase));
  const total = data?.total ?? runs.length;
  const shownTerminal = finished.length;
  const totalTerminal = Math.max(total - inFlight.length, shownTerminal);

  return (
    <div className="screen screen-queue">
      <div className="screen-header">
        <h1>Fleet</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>

      <section className="section">
        <h2 className="subsection-header">In flight ({inFlight.length})</h2>
        {inFlight.length === 0 ? (
          <div className="empty-state">No runs in progress.</div>
        ) : (
          inFlight.map((run) => <RunQueueRow key={run.run_id} run={run} />)
        )}
      </section>

      <section className="section">
        <h2 className="subsection-header">
          Recent ({shownTerminal} of {totalTerminal})
        </h2>
        {finished.length === 0 ? (
          <div className="empty-state">No finished runs yet.</div>
        ) : (
          finished.map((run) => <RunQueueRow key={run.run_id} run={run} />)
        )}
        {shownTerminal < totalTerminal && (
          <button
            type="button"
            className="btn btn-secondary load-more"
            aria-label="Load more finished runs"
            onClick={() => {
              limitSignal.set(limitSignal.get() + LOAD_MORE_STEP);
              resource.refreshNow();
            }}
          >
            Load more ({totalTerminal - shownTerminal} remaining)
          </button>
        )}
      </section>

      {!!data?.receipts?.length && (
        <section className="section">
          <h2 className="subsection-header">Recent receipts</h2>
          {data.receipts.map((r, i) => (
            <ReceiptRow key={`${r.project}:${i}`} receipt={r} />
          ))}
        </section>
      )}
    </div>
  );
}

/** Starting limit matches the design doc's "20 per page" (2.7), well
 * below the server's own 50-run default -- so the FIRST paint of this
 * screen never requests more than it will immediately render. */
export function createQueueLimitSignal(): Signal<number> {
  return new Signal<number>(20);
}
