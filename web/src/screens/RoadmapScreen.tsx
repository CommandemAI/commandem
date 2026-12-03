import { ResourceError } from "../components/ErrorRetry";
import React, { useMemo, useState } from "react";
import type { ApiClient } from "../api/client";
import type { RoadmapMission, RoadmapProject } from "../api/types";
import { formatMissionDue, formatMissionStatus } from "../format/labels";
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

// Bounded-rendering caps (design doc's own "no 227-run dump" discipline,
// applied here -- a single fleet's commandem.toml alone carries ~900
// Missions, and /api/roadmap returns every registered project's in one
// shot with no server-side paging, so the SCREEN owns not flooding the DOM
// with rows nobody asked to see). "Show more" only grows local reveal
// state -- no extra network call, since the whole payload already arrived.
const PROJECT_PAGE_SIZE = 15;
const MISSIONS_PER_PROJECT_PREVIEW = 5;
const CARDS_PER_COLUMN_PREVIEW = 12;

// Status rank within a project's own Mission list: in-flight and queued
// work surfaces above done Missions, matching the board's own now/next/
// later/done ordering instead of the server's declaration order.
const STATUS_RANK: Record<string, number> = { now: 0, next: 1, later: 2, done: 3 };

export function createRoadmapResource(api: ApiClient): PolledResource<RoadmapResponse> {
  return new PolledResource<RoadmapResponse>(() => api.getRoadmap(), { intervalMs: ROADMAP_INTERVAL_MS });
}

type ProjectAggregate = {
  project: RoadmapProject;
  missions: RoadmapMission[];
  nowCount: number;
  nextCount: number;
};

/** A Mission's status + due badges, rendered as text (never color alone --
 * CLAUDE.md's "overdue carries a glyph too" rule, ported from the Mac
 * client's MissionDueTests to this surface). */
function MissionDue(props: { mission: RoadmapMission }): React.ReactElement | null {
  const due = formatMissionDue(props.mission.due, props.mission.status);
  if (!due) return null;
  const cls = due.overdue ? "roadmap-due-overdue" : due.dueSoon ? "roadmap-due-soon" : "muted";
  return <span className={cls}>{due.label}</span>;
}

function MissionRow(props: { mission: RoadmapMission }): React.ReactElement {
  const m = props.mission;
  // The title gets its own line (plain block text, which wraps for free --
  // no flexbox min-content gotcha to fight), with the status/task/due badges
  // in a second, separately-wrapping row underneath. A single baseline row
  // cramming all four together was measured overflowing the viewport on a
  // real 390px phone capture instead of wrapping (a long title plus a due
  // label has no flex-wrap-friendly single line at that width); this is the
  // standard fix, not a narrower one, since a Mission title length is
  // unbounded and this screen must hold on any registered project's data.
  return (
    <li className="roadmap-mission-row">
      <div className="roadmap-mission-title">{m.title}</div>
      <div className="roadmap-mission-meta">
        <span className={`roadmap-mission-status roadmap-mission-status-${m.status}`}>{formatMissionStatus(m.status)}</span>
        {!!m.tasks_total && (
          <span className="muted">
            {m.tasks_done ?? 0}/{m.tasks_total} tasks
          </span>
        )}
        <MissionDue mission={m} />
      </div>
    </li>
  );
}

export function RoadmapScreen(props: { resource: PolledResource<RoadmapResponse> }): React.ReactElement {
  const { resource } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [view, setView] = useState<"board" | "list">("list");
  const [projectLimit, setProjectLimit] = useState(PROJECT_PAGE_SIZE);
  const [missionReveal, setMissionReveal] = useState<Record<string, number>>({});
  const [columnLimit, setColumnLimit] = useState<Record<string, number>>({});

  const missionsByStatus = useMemo(() => {
    const byStatus = new Map<string, RoadmapMission[]>();
    for (const m of state.data?.missions ?? []) {
      const list = byStatus.get(m.status) ?? [];
      list.push(m);
      byStatus.set(m.status, list);
    }
    return byStatus;
  }, [state.data]);

  // Cross-project rollup, keyed per project: each project's own Missions
  // (sorted now/next/later/done) plus how many are "now" vs "next" --
  // the at-a-glance counts the list view's header badges show before a
  // reader expands into the Mission list itself.
  const projectAggregates = useMemo((): ProjectAggregate[] => {
    const byProject = new Map<string, RoadmapMission[]>();
    for (const m of state.data?.missions ?? []) {
      const list = byProject.get(m.project) ?? [];
      list.push(m);
      byProject.set(m.project, list);
    }
    for (const list of byProject.values()) {
      list.sort((a, b) => (STATUS_RANK[a.status] ?? 2) - (STATUS_RANK[b.status] ?? 2) || a.index - b.index);
    }
    return (state.data?.projects ?? []).map((p) => {
      const missions = byProject.get(p.project) ?? [];
      return {
        project: p,
        missions,
        nowCount: missions.filter((m) => m.status === "now").length,
        nextCount: missions.filter((m) => m.status === "next").length,
      };
    });
  }, [state.data]);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading the roadmap">
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="The roadmap" reason={state.error} resource={resource} />;
  }

  const data = state.data;
  const missions = data?.missions ?? [];

  return (
    <div className="screen screen-roadmap">
      <div className="screen-header">
        <h1>Plan</h1>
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
        projectAggregates.length === 0 ? (
          <div className="empty-state">No roadmap data yet.</div>
        ) : (
          <div className="roadmap-project-list">
            {projectAggregates.slice(0, projectLimit).map((agg) => {
              const p = agg.project;
              const shown = missionReveal[p.project] ?? MISSIONS_PER_PROJECT_PREVIEW;
              const remaining = agg.missions.length - shown;
              return (
                <div key={p.project} className="roadmap-project-row">
                  <div className="roadmap-project-header">
                    <span className="roadmap-project-name">{p.project}</span>
                    <span className="muted">
                      {p.missions_done}/{p.missions_total} done
                    </span>
                  </div>
                  {(agg.nowCount > 0 || agg.nextCount > 0) && (
                    <div className="roadmap-project-counts muted">
                      {agg.nowCount > 0 && <span>{agg.nowCount} now</span>}
                      {agg.nextCount > 0 && <span>{agg.nextCount} next</span>}
                    </div>
                  )}
                  {p.now && <span className="roadmap-now">{p.now}</span>}
                  {agg.missions.length > 0 && (
                    <ul className="roadmap-mission-list" aria-label={`${p.project} Missions`}>
                      {agg.missions.slice(0, shown).map((m) => (
                        <MissionRow key={`${m.project}-${m.index}`} mission={m} />
                      ))}
                    </ul>
                  )}
                  {remaining > 0 && (
                    <button
                      type="button"
                      className="btn btn-secondary load-more"
                      aria-label={`Show ${remaining} more Mission${remaining === 1 ? "" : "s"} for ${p.project}`}
                      onClick={() =>
                        setMissionReveal((r) => ({ ...r, [p.project]: shown + MISSIONS_PER_PROJECT_PREVIEW }))
                      }
                    >
                      Show more ({remaining} remaining)
                    </button>
                  )}
                </div>
              );
            })}
            {projectAggregates.length > projectLimit && (
              <button
                type="button"
                className="btn btn-secondary load-more"
                aria-label={`Show ${projectAggregates.length - projectLimit} more projects`}
                onClick={() => setProjectLimit((n) => n + PROJECT_PAGE_SIZE)}
              >
                Show more projects ({projectAggregates.length - projectLimit} remaining)
              </button>
            )}
          </div>
        )
      ) : missions.length === 0 ? (
        <div className="empty-state">No Missions yet.</div>
      ) : (
        <div className="roadmap-board">
          {STATUS_COLUMNS.map((col) => {
            const cards = missionsByStatus.get(col.key) ?? [];
            const shown = columnLimit[col.key] ?? CARDS_PER_COLUMN_PREVIEW;
            const remaining = cards.length - shown;
            return (
              <section key={col.key} className="roadmap-column">
                <h2 className="subsection-header">
                  {col.label} ({cards.length})
                </h2>
                {cards.length === 0 ? (
                  <div className="empty-state">Nothing here.</div>
                ) : (
                  <>
                    {cards.slice(0, shown).map((m) => {
                      const due = formatMissionDue(m.due, m.status);
                      return (
                        <div key={`${m.project}-${m.index}`} className="roadmap-card">
                          <div className="roadmap-card-project">{m.project}</div>
                          <div className="roadmap-card-title">{m.title}</div>
                          {!!m.tasks_total && (
                            <div className="muted">
                              {m.tasks_done ?? 0}/{m.tasks_total} tasks
                            </div>
                          )}
                          {due && (
                            <div className={due.overdue ? "roadmap-due-overdue" : due.dueSoon ? "roadmap-due-soon" : "roadmap-card-due"}>
                              {due.label}
                            </div>
                          )}
                        </div>
                      );
                    })}
                    {remaining > 0 && (
                      <button
                        type="button"
                        className="btn btn-secondary load-more"
                        aria-label={`Show ${remaining} more ${col.label} Missions`}
                        onClick={() => setColumnLimit((c) => ({ ...c, [col.key]: shown + CARDS_PER_COLUMN_PREVIEW }))}
                      >
                        Show more ({remaining} remaining)
                      </button>
                    )}
                  </>
                )}
              </section>
            );
          })}
        </div>
      )}
    </div>
  );
}
