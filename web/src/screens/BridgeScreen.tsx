import React, { useState } from "react";
import type { ApiClient } from "../api/client";
import type { BridgeResponse, StatusResponse } from "../api/types";
import { BridgeProjectCard } from "../components/BridgeProjectCard";
import { BridgeTiles } from "../components/BridgeTiles";
import { ProjectSections } from "../components/ProjectSections";
import { StalenessLabel } from "../components/StalenessLabel";
import { bridgeNotes, bridgeTileViews, type BridgeReadPhase } from "../format/bridge";
import type { DispatchGate } from "../state/dispatchGate";
import { PolledResource, useResource, useResourceLifecycle, type ResourceState } from "../state/resource";
import { navigate } from "../state/router";

// The same cadence as the Inbox poll: both walk the same waiting list in Go.
export const BRIDGE_INTERVAL_MS = 8000;

export function createBridgeResource(api: ApiClient): PolledResource<BridgeResponse> {
  return new PolledResource<BridgeResponse>(() => api.getBridge(), { intervalMs: BRIDGE_INTERVAL_MS });
}

export function bridgeReadPhase(state: ResourceState<BridgeResponse>): BridgeReadPhase {
  if (state.data) return state.error ? "stale" : "ok";
  return state.error ? "failed" : "loading";
}

/** Where a tile leads: the screen that lists what it counts. */
function openTile(id: string): void {
  navigate(id === "waiting" ? { screen: "inbox" } : { screen: "queue" });
}

/** The default screen (owner rule 2026-11-19: every default screen is a
 * dashboard). Top to bottom: the command bar, the four count tiles, one
 * capped card per active project, then every project by attention bucket.
 * Counts and cards come from GET /api/bridge, computed in Go from the same
 * sources as the Mac Bridge; this screen recounts nothing.
 *
 * Three states are never confused: not read yet ("..."), read and empty
 * ("0", drawn quiet, with one line saying so), and could not be read
 * ("Unknown", with the reason and a Try again). */
export function BridgeScreen(props: {
  api: ApiClient;
  gate: DispatchGate;
  bridge: PolledResource<BridgeResponse>;
  status: PolledResource<StatusResponse>;
}): React.ReactElement {
  const { api, gate, bridge, status } = props;
  useResourceLifecycle(bridge);
  const state = useResource(bridge);
  const [filter, setFilter] = useState("");

  const phase = bridgeReadPhase(state);
  const data = state.data;
  const tiles = bridgeTileViews(data, phase, state.error);
  const notes = bridgeNotes(data);
  const q = filter.trim().toLowerCase();
  const cards = (data?.cards ?? []).filter((c) => !q || c.project.toLowerCase().includes(q));
  const shown = data?.cards?.length ?? 0;
  const total = data?.cards_total ?? shown;

  return (
    <div className="screen screen-bridge">
      <div className="screen-header">
        <h1>Bridge</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale || !!data?.stale} />
      </div>

      <form className="command-bar" role="search" onSubmit={(e) => e.preventDefault()}>
        <input
          type="search"
          className="command-input"
          placeholder="Find a project"
          aria-label="Command bar: find a project"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <button type="button" className="btn btn-primary" onClick={() => navigate({ screen: "chat" })}>
          New chat
        </button>
      </form>

      <BridgeTiles tiles={tiles} onOpen={openTile} />

      {phase === "failed" && (
        <div className="dash-error" role="alert">
          <div>The Bridge could not be read: {state.error}. The counts above are unknown, not zero.</div>
          <button type="button" className="btn" onClick={() => bridge.refreshNow()}>
            Try again
          </button>
          <div className="muted">
            Check that <code>commandem web</code> is still running on your Mac.
          </div>
        </div>
      )}
      {phase === "stale" && (
        <div className="banner banner-info" role="status">
          The last read failed ({state.error}). Showing the last counts that were read.
        </div>
      )}
      {notes.map((note) => (
        <div key={note} className="banner banner-warn" role="status">
          {note}
        </div>
      ))}

      {data && (
        <section className="section" aria-label="Active projects">
          <h2 className="subsection-header">Active projects</h2>
          {total === 0 ? (
            <div className="dash-empty">
              <span>{notes.length > 0 ? "No active project was found in what could be read." : "Nothing is running or waiting."}</span>
              <button type="button" className="btn" onClick={() => navigate({ screen: "chat" })}>
                Start work
              </button>
            </div>
          ) : cards.length === 0 ? (
            <div className="dash-empty">
              <span>No active project matches "{filter}".</span>
            </div>
          ) : (
            cards.map((card) => (
              <BridgeProjectCard
                key={card.project}
                card={card}
                onOpenProject={(name) => navigate({ screen: "project", name })}
                onChat={(name) => navigate({ screen: "chat", project: name })}
                onInbox={() => navigate({ screen: "inbox" })}
                onReview={() => navigate({ screen: "queue" })}
              />
            ))
          )}
          {total > shown && (
            <div className="dash-more">
              Showing {shown} of {total} active projects. Every run is listed in{" "}
              <button type="button" className="back-btn" onClick={() => navigate({ screen: "queue" })}>
                Review
              </button>
              .
            </div>
          )}
        </section>
      )}

      <h2 className="subsection-header">All projects</h2>
      <ProjectSections api={api} gate={gate} resource={status} filter={filter} />
    </div>
  );
}
