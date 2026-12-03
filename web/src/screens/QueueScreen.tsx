import { readFailureReason } from "../api/readFailure";
import { ResourceError } from "../components/ErrorRetry";
import React, { useState } from "react";
import { ApiClient, ApiError } from "../api/client";
import type { QueueResponse } from "../api/types";
import { ReceiptRow, RunQueueRow } from "../components/QueueRow";
import { StalenessLabel } from "../components/StalenessLabel";
import { dispatchGate, DISPATCH_GATE_MESSAGES } from "../state/dispatchGate";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { Signal } from "../state/signal";
import { showToast } from "../state/toast";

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
  deviceScope: string;
  allowDispatch?: boolean;
}): React.ReactElement {
  const { api, resource, limitSignal, deviceScope, allowDispatch = true } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [dispatchBlockedReason, setDispatchBlockedReason] = useState<string | null>(null);
  const [killing, setKilling] = useState<string | null>(null);
  const gate = dispatchGate(allowDispatch, deviceScope);
  const canDispatch = gate === "ok";

  async function handleKill(runId: string) {
    setKilling(runId);
    try {
      const resp = await api.dispatch("kill", "", { run: runId });
      if (resp.ok) {
        showToast("Run stopped");
        resource.refreshNow();
      } else {
        showToast(resp.error || "Could not stop that run");
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        setDispatchBlockedReason(err.message);
      } else {
        showToast(readFailureReason(err));
      }
    } finally {
      setKilling(null);
    }
  }

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading runs to review">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="The queue" reason={state.error} resource={resource} />;
  }

  const data = state.data;
  const runs = data?.runs ?? [];
  const inFlight = runs.filter((r) => !["done", "failed", "killed"].includes(r.phase));
  const finished = runs.filter((r) => ["done", "failed", "killed"].includes(r.phase));
  const total = data?.total ?? runs.length;
  const shownTerminal = finished.length;
  const totalTerminal = Math.max(total - inFlight.length, shownTerminal);
  const killDisabledReason = !canDispatch
    ? gate === "server_off" ? "Dispatch is off." : "Read-only device."
    : (dispatchBlockedReason ?? undefined);

  return (
    <div className="screen screen-queue">
      <div className="screen-header">
        <h1>Review</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <button
        type="button"
        className="back-btn fleet-swarms-link"
        aria-label="View squadrons"
        onClick={() => navigate({ screen: "squadrons" })}
      >
        Squadrons &rarr;
      </button>
      {gate !== "ok" && <div className="banner banner-info">{DISPATCH_GATE_MESSAGES[gate]}</div>}
      {dispatchBlockedReason && <div className="banner banner-info">{dispatchBlockedReason}</div>}

      <section className="section">
        <h2 className="subsection-header">In flight ({inFlight.length})</h2>
        {inFlight.length === 0 ? (
          <div className="empty-state">No runs in progress.</div>
        ) : (
          inFlight.map((run) => (
            <RunQueueRow
              key={run.run_id}
              run={run}
              onKill={() => void handleKill(run.run_id)}
              killDisabled={!canDispatch || !!dispatchBlockedReason || killing === run.run_id}
              killDisabledReason={killDisabledReason}
            />
          ))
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
