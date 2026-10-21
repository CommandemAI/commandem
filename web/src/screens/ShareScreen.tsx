import React, { useState } from "react";
import { ApiClient, ApiError } from "../api/client";
import type { ProjectRow } from "../api/types";
import { composeShareDraft, hasSharedContent } from "../format/share";
import { navigate, type Route } from "../state/router";
import { showToast } from "../state/toast";

type ShareRoute = Extract<Route, { screen: "share" }>;

/** Lands here when another app shares a URL/title/text INTO the installed
 * PWA via Android's native share sheet (Mission m-0dc26132's Web Share
 * Target: see web.go's manifest `share_target` entry + the `/share-target`
 * redirect that forwards the shared fields here as a hash query string --
 * never a server-side stage). This screen only STAGES the shared content as
 * a queued task via the existing token-gated POST /api/dispatch
 * {action:"enqueue"} -- same guardrail as every other dispatch call in this
 * client (plan-only; nothing executes until the runner does, and the whole
 * call 403s when the server wasn't started with --allow-dispatch or this
 * device is read-only-scoped). Nothing here ever runs a command directly. */
export function ShareScreen(props: { api: ApiClient; route: ShareRoute; projects: ProjectRow[] }): React.ReactElement {
  const { api, route, projects } = props;
  const [projectFilter, setProjectFilter] = useState("");
  const [selectedProject, setSelectedProject] = useState("");
  const [task, setTask] = useState(() => composeShareDraft(route.title, route.text, route.url));
  const [staging, setStaging] = useState(false);
  const [error, setError] = useState("");

  if (!hasSharedContent(route.title, route.text, route.url)) {
    return (
      <div className="screen screen-share">
        <div className="screen-header">
          <h1>Share to Commandem</h1>
        </div>
        <div className="empty-state">
          Nothing was shared. Use your phone's Share button from another app, and choose Commandem, to land content
          here.
        </div>
        <button type="button" className="btn" onClick={() => navigate({ screen: "status" })}>
          Back to Status
        </button>
      </div>
    );
  }

  const filter = projectFilter.trim().toLowerCase();
  const filteredProjects = projects.filter((p) => !filter || p.name.toLowerCase().includes(filter));

  async function stage() {
    const trimmedTask = task.trim();
    if (!selectedProject || !trimmedTask) return;
    setStaging(true);
    setError("");
    try {
      await api.dispatch("enqueue", selectedProject, { task: trimmedTask });
      showToast(`Staged for ${selectedProject}. Review it in Fleet before it runs.`);
      navigate({ screen: "queue" });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not reach the server.");
    } finally {
      setStaging(false);
    }
  }

  return (
    <div className="screen screen-share">
      <div className="screen-header">
        <h1>Share to Commandem</h1>
      </div>
      <p className="muted">
        This stages a queued task. Nothing runs until you (or the runner) start it from Fleet -- review the draft
        below first.
      </p>

      <label htmlFor="share-task" className="sr-only">
        Task draft
      </label>
      <textarea
        id="share-task"
        className="share-task-input"
        rows={6}
        value={task}
        onChange={(e) => setTask(e.target.value)}
      />

      <h2 className="subsection-header">Project</h2>
      <input
        type="text"
        className="filter-input"
        placeholder="Filter projects"
        aria-label="Filter projects"
        value={projectFilter}
        onChange={(e) => setProjectFilter(e.target.value)}
      />
      {filteredProjects.length === 0 ? (
        <div className="empty-state">No projects match.</div>
      ) : (
        <div className="share-project-list">
          {filteredProjects.map((p) => (
            <button
              key={p.name}
              type="button"
              aria-pressed={selectedProject === p.name}
              className={`chat-project-row${selectedProject === p.name ? " share-project-row-selected" : ""}`}
              onClick={() => setSelectedProject(p.name)}
            >
              {p.name}
            </button>
          ))}
        </div>
      )}

      <button
        type="button"
        className="btn btn-primary"
        disabled={staging || !selectedProject || !task.trim()}
        onClick={() => void stage()}
      >
        {staging ? "Staging..." : "Stage as a queued task"}
      </button>
      <div className="auth-error" role="alert">
        {error}
      </div>
    </div>
  );
}
