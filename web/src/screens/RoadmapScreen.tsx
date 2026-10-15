import React, { useMemo, useState } from "react";
import type { ApiClient } from "../api/client";
import type { RoadmapMission } from "../api/types";
import { StalenessLabel } from "../components/StalenessLabel";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import type { RoadmapResponse } from "../api/types";

const ROADMAP_INTERVAL_MS = 30000;

// Board columns, in display order -- matches the Mac/iOS roadmap board's
// later/next/now/done convention (docs/design-web-client.md section 2.9:
// "largely porting the existing rmboard logic, just re-skinned").
const STATUS_COLUMNS: Array<{ key: string; label: string }> = [
  { key: "now", label: "Now" },
  { key: "next", label: "Next" },
  { key: "later", label: "Later" },
  { key: "done", label: "Done" },
];

export function createRoadmapResource(api: ApiClient): PolledResource<RoadmapResponse> {
  return new PolledResource<RoadmapResponse>(() => api.getRoadmap(), { intervalMs: ROADMAP_INTERVAL_MS });
}

export function RoadmapScreen(props: { resource: PolledResource<RoadmapResponse> }): React.ReactElement {
  const { resource } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [view, setView] = useState<"board" | "list">("list");

  const missionsByStatus = useMemo(() => {
    const byStatus = new Map<string, RoadmapMission[]>();
    for (const m of state.data?.missions ?? []) {
      const list = byStatus.get(m.status) ?? [];
      list.push(m);
      byStatus.set(m.status, list);
    }
    return byStatus;
  }, [state.data]);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading the roadmap">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <div className="empty-state">Could not reach the server: {state.error}</div>;
  }

  const data = state.data;
  const projects = data?.projects ?? [];
  const missions = data?.missions ?? [];

  return (
    <div className="screen screen-roadmap">
      <div className="screen-header">
        <h1>Roadmap</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <p className="muted roadmap-summary">
        {data?.missions_done ?? 0} of {data?.missions_total ?? 0} Missions done across {data?.active ?? 0} active
        project{(data?.active ?? 0) === 1 ? "" : "s"}
      </p>
      <div className="view-toggle" role="group" aria-label="Roadmap view">
        <button
          type="button"
          className={`btn ${view === "list" ? "btn-primary" : "btn-secondary"}`}
          aria-pressed={view === "list"}
          onClick={() => setView("list")}
        >
          List
        </button>
        <button
          type="button"
          className={`btn ${view === "board" ? "btn-primary" : "btn-secondary"}`}
          aria-pressed={view === "board"}
          onClick={() => setView("board")}
        >
          Board
        </button>
      </div>

      {view === "list" ? (
        projects.length === 0 ? (
          <div className="empty-state">No roadmap data yet.</div>
        ) : (
          <div className="roadmap-project-list">
            {projects.map((p) => (
              <div key={p.project} className="roadmap-project-row">
                <span className="roadmap-project-name">{p.project}</span>
                <span className="muted">
                  {p.missions_done}/{p.missions_total} done
                </span>
                {p.now && <span className="roadmap-now">{p.now}</span>}
              </div>
            ))}
          </div>
        )
      ) : missions.length === 0 ? (
        <div className="empty-state">No Missions yet.</div>
      ) : (
        <div className="roadmap-board">
          {STATUS_COLUMNS.map((col) => {
            const cards = missionsByStatus.get(col.key) ?? [];
            return (
              <section key={col.key} className="roadmap-column">
                <h2 className="subsection-header">
                  {col.label} ({cards.length})
                </h2>
                {cards.length === 0 ? (
                  <div className="empty-state">Nothing here.</div>
                ) : (
                  cards.map((m) => (
                    <div key={`${m.project}-${m.index}`} className="roadmap-card">
                      <div className="roadmap-card-project">{m.project}</div>
                      <div className="roadmap-card-title">{m.title}</div>
                      {m.tasks_total ? (
                        <div className="muted">
                          {m.tasks_done ?? 0}/{m.tasks_total} tasks
                        </div>
                      ) : null}
                      {m.due && <div className="roadmap-card-due">Due {m.due}</div>}
                    </div>
                  ))
                )}
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}
