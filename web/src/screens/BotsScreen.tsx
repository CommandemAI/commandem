import { ResourceError } from "../components/ErrorRetry";
import React from "react";
import type { ApiClient } from "../api/client";
import type { BotsResponse } from "../api/types";
import { StalenessLabel } from "../components/StalenessLabel";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { conceptLabel } from "../format/concepts";
import { navigate } from "../state/router";

// The read-only Bots list: squadron templates (name, version, built-in or
// yours, description) and Loadout names (GET /api/bots). Templates and
// Loadouts are authored on the Mac; nothing here writes. Reached from the
// Fleet screen, like Squadrons. The title is the vocab.json
// web_screen_labels.bots label (asserted by BotsScreen.test.tsx).
const BOTS_INTERVAL_MS = 30000;

export function createBotsResource(api: ApiClient): PolledResource<BotsResponse> {
  return new PolledResource<BotsResponse>(() => api.getBots(), { intervalMs: BOTS_INTERVAL_MS });
}

export function BotsScreen(props: { resource: PolledResource<BotsResponse> }): React.ReactElement {
  const { resource } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading bots">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="The Bots list" reason={state.error} resource={resource} />;
  }

  const templates = state.data?.templates ?? [];
  const loadouts = state.data?.loadouts ?? [];
  const loadoutsError = state.data?.loadouts_error;

  return (
    <div className="screen screen-bots">
      <div className="screen-header">
        <button type="button" className="back-btn" aria-label="Back to Fleet" onClick={() => navigate({ screen: "fleet" })}>
          &larr; Fleet
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>Bots</h1>

      <h2>{conceptLabel("squadron_template", true)}</h2>
      {templates.length === 0 ? (
        <div className="empty-state">No {conceptLabel("squadron_template", true).toLowerCase()} yet.</div>
      ) : (
        templates.map((t) => (
          <div className="card" key={t.name}>
            <div className="card-info">
              <div className="card-name">{t.name}</div>
              <div className="card-summary">
                Version {t.version} · {t.builtin ? "Built-in" : "Yours"}
                {t.shadows_builtin ? " (replaces the built-in)" : ""}
              </div>
              {t.description ? <div className="card-git">{t.description}</div> : null}
            </div>
          </div>
        ))
      )}

      <h2>{conceptLabel("loadout", true)}</h2>
      {loadoutsError ? (
        <div className="empty-state">{conceptLabel("loadout", true)} could not be read: {loadoutsError}</div>
      ) : loadouts.length === 0 ? (
        <div className="empty-state">No {conceptLabel("loadout", true)} yet.</div>
      ) : (
        loadouts.map((l) => (
          <div className="card" key={l.id || l.name}>
            <div className="card-info">
              <div className="card-name">{l.name}</div>
              {l.built_in ? <div className="card-summary">Built-in</div> : null}
            </div>
          </div>
        ))
      )}
    </div>
  );
}
