import { ResourceError } from "../components/ErrorRetry";
import React from "react";
import type { ApiClient } from "../api/client";
import type { SwarmsResponse } from "../api/types";
import { StalenessLabel } from "../components/StalenessLabel";
import { formatAge, formatSwarmStatus, formatSwarmSubtitle, formatSwarmVerdict } from "../format/labels";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { Signal } from "../state/signal";

// The bounded, newest-first swarm list (GET /api/swarms, S11) --
// read-only, like the Fleet (Queue) screen's run list it sits alongside.
// Reached from the Fleet screen's own "Swarms" link (QueueScreen.tsx),
// mirroring the design the macOS app settled on for the same data
// (docs/design-swarms-workspace.md section 9: "Swarms is a peer tab
// inside the Fleet area") without touching NavTabs' own measured-fragile
// 6-tab-on-a-390px-phone layout (styles/index.css's own comment on that).
//
// The ONLY mutation anywhere in this slice -- the swarm-wide stop brake --
// lives on the detail screen (SquadronDetailScreen.tsx), never here: this
// list has no per-row action, matching web_swarms.go's own "no action
// parameter on either route" contract.
const SWARMS_INTERVAL_MS = 10000;
const LOAD_MORE_STEP = 20;

export function createSwarmsResource(api: ApiClient, limitSignal: Signal<number>): PolledResource<SwarmsResponse> {
  return new PolledResource<SwarmsResponse>(() => api.getSwarms(limitSignal.get()), { intervalMs: SWARMS_INTERVAL_MS });
}

/** Starting limit matches the server's own default page (mcpSwarmsDefaultLimit
 * = 20) and the Fleet screen's "20 per page" precedent -- the first paint of
 * this screen never requests more than it renders. */
export function createSwarmsLimitSignal(): Signal<number> {
  return new Signal<number>(20);
}

export function SquadronsScreen(props: {
  resource: PolledResource<SwarmsResponse>;
  limitSignal: Signal<number>;
}): React.ReactElement {
  const { resource, limitSignal } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading squadrons">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="The squadron list" reason={state.error} resource={resource} />;
  }

  const data = state.data;
  const swarms = data?.swarms ?? [];
  const total = data?.total ?? swarms.length;

  return (
    <div className="screen screen-swarms">
      <div className="screen-header">
        <button
          type="button"
          className="back-btn"
          aria-label="Back to Review"
          onClick={() => navigate({ screen: "queue" })}
        >
          &larr; Review
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>Squadrons</h1>

      {swarms.length === 0 ? (
        <div className="empty-state">No squadrons yet.</div>
      ) : (
        swarms.map((s) => (
          <div className="card" key={s.id}>
            <div className="card-top">
              <div className="card-info">
                <button
                  type="button"
                  className="card-name-btn"
                  onClick={() => navigate({ screen: "squadron", id: s.id })}
                  aria-label={`Open ${s.name || s.id} details`}
                >
                  {s.name || s.id}
                </button>
                <div className="card-summary">
                  {formatSwarmStatus(s.status)} · {formatSwarmVerdict(s.verdict)}
                </div>
                <div className="card-git">{formatSwarmSubtitle(s)}</div>
                <div className="muted">{formatAge(s.created_at)}</div>
              </div>
            </div>
          </div>
        ))
      )}

      {swarms.length < total && (
        <button
          type="button"
          className="btn btn-secondary load-more"
          aria-label="Load more squadrons"
          onClick={() => {
            limitSignal.set(limitSignal.get() + LOAD_MORE_STEP);
            resource.refreshNow();
          }}
        >
          Load more ({total - swarms.length} remaining)
        </button>
      )}
    </div>
  );
}
