import { readFailureReason } from "../api/readFailure";
import { ResourceError } from "../components/ErrorRetry";
import React, { useState } from "react";
import { ApiClient, ApiError } from "../api/client";
import type { SwarmDetailResponse, SwarmWorkerRow } from "../api/types";
import { StalenessLabel } from "../components/StalenessLabel";
import {
  formatAge,
  formatSwarmStatus,
  formatSwarmVerdict,
  formatSwarmWorkerCounts,
  formatSwarmWorkerRoute,
  formatSwarmWorkerStats,
  formatSwarmWorkerStatus,
} from "../format/labels";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { showToast } from "../state/toast";

// One swarm's bounded, redacted report (GET /api/swarm?id=<ref>, S11):
// workers, totals, and (owner request) notes -- read-only except for the
// ONE action on this whole slice, the swarm-wide stop brake, which rides
// the existing POST /api/dispatch {"action":"kill","flags":{"swarm":...}}
// path (see CLAUDE.md's "Fleet integration" section 8 / web.go's
// killBySwarm carve-out). Mirrors the shape of the macOS app's planned
// live/report page (docs/design-swarms-workspace.md section 9's
// affordance ledger) without its control bar -- this slice is read +
// one brake, not steer/budget/add-worker, which stay desktop/CLI-only.
const DETAIL_INTERVAL_MS = 8000;

export function createSwarmDetailResource(api: ApiClient, id: string): PolledResource<SwarmDetailResponse> {
  return new PolledResource<SwarmDetailResponse>(() => api.getSwarm(id), { intervalMs: DETAIL_INTERVAL_MS });
}

function SwarmWorkerCard(props: { worker: SwarmWorkerRow }): React.ReactElement {
  const { worker } = props;
  const route = formatSwarmWorkerRoute(worker);
  const stats = formatSwarmWorkerStats(worker);
  return (
    <div className="qrun">
      <span className="qphase">{formatSwarmWorkerStatus(worker)}</span>
      <span className="qproject">{worker.project}</span>
      {route && <span className="qbranch">{route}</span>}
      <span className="qtask">{worker.task}</span>
      {stats && <span className="qstats">{stats}</span>}
      {worker.graded && <span className="qreason">grade: {worker.graded}</span>}
      {worker.err && <div className="qerr">{worker.err}</div>}
    </div>
  );
}

export function SquadronDetailScreen(props: {
  api: ApiClient;
  id: string;
  resource: PolledResource<SwarmDetailResponse>;
  allowDispatch: boolean;
  deviceScope: string;
}): React.ReactElement {
  const { api, id, resource, allowDispatch, deviceScope } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [stopping, setStopping] = useState(false);
  const [dispatchBlockedReason, setDispatchBlockedReason] = useState<string | null>(null);

  async function handleStop(name: string) {
    const ok = window.confirm(
      `Stop the squadron "${name}"? This stops every one of its running workers. This cannot be undone.`,
    );
    if (!ok) return;
    setStopping(true);
    try {
      const resp = await api.dispatch("kill", "", { swarm: id });
      if (resp.ok) {
        showToast(`Stopped ${name}`);
        resource.refreshNow();
      } else {
        showToast(resp.error || "Could not stop that squadron");
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 403) {
        // Surfaced as plain text, not swallowed -- the server's own
        // message already names the fix (e.g. "re-pair with dispatch
        // scope", or "start commandem web with --allow-dispatch").
        setDispatchBlockedReason(err.message);
      } else {
        showToast(readFailureReason(err));
      }
    } finally {
      setStopping(false);
    }
  }

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading squadron">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="This squadron" reason={state.error} resource={resource} />;
  }

  const report = state.data?.swarm.report;
  if (!report) return <div className="empty-state">Not found.</div>;

  const name = report.name || report.id;
  // "Stop squadron" is shown ONLY when the server allows dispatch at all AND
  // this device is dispatch-scoped -- not attempt-then-fail like the
  // Fleet screen's per-run Stop, matching this screen's higher-stakes
  // "stop every worker at once" action.
  const canStop = allowDispatch && deviceScope === "dispatch";
  const canStillStop = report.status !== "finished" && report.status !== "stopped" && report.status !== "abandoned";
  const workers = report.workers ?? [];
  const items = report.items ?? [];
  const notes = report.notes ?? [];
  const workersTotal = state.data?.swarm.workers_total ?? workers.length;

  return (
    <div className="screen screen-swarm-detail">
      <div className="screen-header">
        <button
          type="button"
          className="back-btn"
          aria-label="Back to Squadrons"
          onClick={() => navigate({ screen: "squadrons" })}
        >
          &larr; Squadrons
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>{name}</h1>
      <p className="card-summary">
        {formatSwarmStatus(report.status)} · {formatSwarmVerdict(report.verdict)}
      </p>
      <p className="card-git">{formatSwarmWorkerCounts(report.totals)}</p>
      <p className="muted">Started {formatAge(report.created_at)}</p>

      {dispatchBlockedReason && <div className="banner banner-info">{dispatchBlockedReason}</div>}

      {canStop && canStillStop && (
        <div className="card-actions detail-actions">
          <button
            type="button"
            className="btn btn-danger"
            aria-label={`Stop the squadron ${name}`}
            disabled={stopping}
            onClick={() => void handleStop(name)}
          >
            {stopping ? "Stopping..." : "Stop squadron"}
          </button>
        </div>
      )}

      {notes.length > 0 && (
        <section className="section">
          <h2 className="subsection-header">Notes</h2>
          {notes.map((note, i) => (
            <p key={i} className="card-git">
              {note}
            </p>
          ))}
        </section>
      )}

      {items.length > 0 && (
        <section className="section">
          <h2 className="subsection-header">Needs owner ({items.length})</h2>
          {items.map((item, i) => (
            <p key={i} className="card-reason">
              {item}
            </p>
          ))}
        </section>
      )}

      <section className="section">
        <h2 className="subsection-header">
          Workers ({workers.length}
          {workersTotal > workers.length ? ` of ${workersTotal}` : ""})
        </h2>
        {workers.length === 0 ? (
          <div className="empty-state">No workers yet.</div>
        ) : (
          workers.map((w, i) => <SwarmWorkerCard key={w.id || i} worker={w} />)
        )}
      </section>

      {report.synthesis && (
        <section className="section">
          <h2 className="subsection-header">Synthesis</h2>
          <p className="card-git">{report.synthesis}</p>
        </section>
      )}
    </div>
  );
}
