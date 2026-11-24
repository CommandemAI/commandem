import React, { useMemo, useState } from "react";
import type { ApiClient } from "../api/client";
import { ApiError } from "../api/client";
import type { ProjectRow, StatusResponse } from "../api/types";
import type { DispatchGate } from "../state/dispatchGate";
import { ProjectCard } from "./ProjectCard";
import { PolledResource, useResource } from "../state/resource";
import { navigate } from "../state/router";
import { showToast } from "../state/toast";

// "Needs you", not "Needs Attention": the Mac app's wording (web dashboard
// audit 2026-11-24, section 4).
const SECTIONS: Array<{ key: "attention" | "active" | "idle"; label: string }> = [
  { key: "attention", label: "Needs you" },
  { key: "active", label: "Active" },
  { key: "idle", label: "Idle" },
];

/** Every registered project in its attention bucket: the list that used to
 * be the whole Status screen and now sits under the Bridge tiles and cards.
 * `filter` comes from the Bridge command bar. Polling is owned by App. */
export function ProjectSections(props: {
  api: ApiClient;
  gate: DispatchGate;
  resource: PolledResource<StatusResponse>;
  filter: string;
}): React.ReactElement {
  const { api, resource, gate, filter } = props;
  const state = useResource(resource);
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
    // A failed read is not an empty registry.
    return (
      <div className="dash-error" role="alert">
        <div>The project list could not be read: {state.error}. Your projects are not deleted.</div>
        <button type="button" className="btn" onClick={() => resource.refreshNow()}>
          Try again
        </button>
      </div>
    );
  }

  return (
    <>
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
    </>
  );
}
