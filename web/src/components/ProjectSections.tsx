import React, { useMemo, useState } from "react";
import type { ApiClient } from "../api/client";
import { ApiError } from "../api/client";
import type { ProjectRow, StatusResponse } from "../api/types";
import type { DispatchGate } from "../state/dispatchGate";
import { ProjectCard } from "../components/ProjectCard";
import { StalenessLabel } from "../components/StalenessLabel";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { showToast } from "../state/toast";

const SECTIONS: Array<{ key: "attention" | "active" | "idle"; label: string }> = [
  { key: "attention", label: "Needs Attention" },
  { key: "active", label: "Active" },
  { key: "idle", label: "Idle" },
];

/** The attention-first landing screen: attention bucket shown first and
 * expanded by default (iOS parity), then active, then idle collapsed by
 * default -- matching the existing mental model while replacing raw CLI
 * strings/unlabeled icons with real labels (design doc section 5.2). */
export function StatusScreen(props: {
  api: ApiClient;
  gate: DispatchGate;
  resource: PolledResource<StatusResponse>;
}): React.ReactElement {
  const { api, resource, gate } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [filter, setFilter] = useState("");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({ idle: true });

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    const matches = (p: ProjectRow) =>
      !q ||
      p.name.toLowerCase().includes(q) ||
      p.summary.toLowerCase().includes(q) ||
      p.tags.toLowerCase().includes(q);
    return {
      attention: (state.data?.attention ?? []).filter(matches),
      active: (state.data?.active ?? []).filter(matches),
      idle: (state.data?.idle ?? []).filter(matches),
    };
  }, [state.data, filter]);

  async function handleDispatch(action: string, project: string, flags?: Record<string, string>) {
    try {
      const resp = await api.dispatch(action, project, flags);
      if (resp.ok) {
        const verb = action === "ack" ? "Muted" : action === "snooze" ? "Snoozed" : "Opened";
        showToast(`${verb} ${project}`);
        resource.refreshNow();
      } else {
        showToast(resp.error || "That action failed");
      }
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Network error");
    }
  }

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label="Loading projects">
        Loading projects...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <div className="empty-state">Could not reach the server: {state.error}</div>;
  }

  return (
    <div className="screen screen-status">
      <div className="screen-header">
        <h1>Status</h1>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <input
        type="text"
        className="filter-input"
        placeholder="Filter projects"
        aria-label="Filter projects"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {SECTIONS.map(({ key, label }) => {
        const list = filtered[key];
        const isCollapsed = !!collapsed[key];
        return (
          <section className={`section section-${key}`} key={key}>
            <button
              type="button"
              className="section-header"
              aria-expanded={!isCollapsed}
              onClick={() => setCollapsed((c) => ({ ...c, [key]: !c[key] }))}
            >
              <span>
                {label} ({list.length})
              </span>
            </button>
            {!isCollapsed && (
              <div className="section-body">
                {list.length === 0 ? (
                  <div className="empty-state">{filter ? "No matches" : "Nothing here"}</div>
                ) : (
                  list.map((p) => (
                    <ProjectCard
                      key={p.name}
                      project={p}
                      showReason={key === "attention"}
                      onOpenDetail={(name) => navigate({ screen: "project", name })}
                      onDispatch={handleDispatch}
                      onChat={(name) => navigate({ screen: "chat", project: name })}
                      gate={gate}
                    />
                  ))
                )}
              </div>
            )}
          </section>
        );
      })}
    </div>
  );
}
