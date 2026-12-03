import { ResourceError } from "../components/ErrorRetry";
import React from "react";
import type { ApiClient } from "../api/client";
import { ApiError } from "../api/client";
import type { InboxResponse, ProjectDetail, ProjectDiffResponse, QueueResponse, RoadmapResponse } from "../api/types";
import { ProjectPageSections } from "../components/ProjectPageSections";
import { ProjectActions } from "../components/ProjectActions";
import type { DispatchGate } from "../state/dispatchGate";
import { StalenessLabel } from "../components/StalenessLabel";
import { formatGitState } from "../format/labels";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { showToast } from "../state/toast";

export function ProjectDetailScreen(props: {
  api: ApiClient;
  name: string;
  resource: PolledResource<ProjectDetail>;
  gate: DispatchGate;
  /** The payloads the page's Plan, Queue, Review and Diff sections narrow to
   * this project (Mission m-c47aba14 stage 4). */
  roadmap: PolledResource<RoadmapResponse>;
  queue: PolledResource<QueueResponse>;
  inbox: PolledResource<InboxResponse>;
  diff: PolledResource<ProjectDiffResponse>;
}): React.ReactElement {
  const { api, name, resource, gate, roadmap, queue, inbox, diff } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);

  async function handleDispatch(action: string) {
    try {
      const resp = await api.dispatch(action, name);
      if (resp.ok) {
        showToast(`${action === "ack" ? "Muted" : action === "snooze" ? "Snoozed" : "Opened"} ${name}`);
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
      <div className="loading" role="status" aria-label={`Loading ${name}`}>
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what={name} reason={state.error} resource={resource} />;
  }

  const detail = state.data;
  if (!detail) return <div className="empty-state">Not found.</div>;
  const gitState = formatGitState({
    name: detail.name,
    working_dir: detail.working_dir,
    bucket: detail.bucket,
    summary: detail.summary,
    tags: "",
    suggest: detail.suggest,
    git_branch: detail.git_branch,
    git_dirty: detail.git_dirty,
    git_ahead: detail.git_ahead,
    git_behind: detail.git_behind,
  });

  return (
    <div className="screen screen-project-detail">
      <div className="screen-header">
        <button type="button" className="back-btn" aria-label="Back to Fleet" onClick={() => navigate({ screen: "fleet" })}>
          &larr; Back
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>{detail.name}</h1>
      {detail.summary && <p className="card-summary">{detail.summary}</p>}
      {gitState && <p className="card-git">{gitState}</p>}
      {detail.suggest && <p className="card-suggest">{detail.suggest}</p>}

      {(detail.checks ?? []).length > 0 && (
        <section className="section">
          <h2 className="subsection-header">Checks</h2>
          <div className="checks-row">
            {(detail.checks ?? []).map((c) => (
              <span key={c.name} className={`chk ${c.ok ? "chk-ok" : "chk-fail"}`}>
                {c.name}
              </span>
            ))}
          </div>
        </section>
      )}

      <div className="detail-actions">
        <ProjectActions
          project={name}
          gate={gate}
          onChat={() => navigate({ screen: "chat", project: name })}
          onDispatch={(action) => void handleDispatch(action)}
        />
      </div>

      <ProjectPageSections project={detail.name} roadmap={roadmap} queue={queue} inbox={inbox} diff={diff} />

      <p className="working-dir muted">{detail.working_dir}</p>
    </div>
  );
}
