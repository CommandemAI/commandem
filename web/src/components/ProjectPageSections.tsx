import React from "react";
import type { InboxResponse, ProjectDiffResponse, QueueResponse, RoadmapResponse } from "../api/types";
import { formatDiffFileStatus, formatDiffStat, formatInboxKind, formatMissionStatus } from "../format/labels";
import { PROJECT_SECTIONS, scopeInbox, scopeMissions, scopeReceipts, scopeRuns } from "../format/projectScope";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";
import { ActionButton } from "./ActionButton";
import { ErrorRetry } from "./ErrorRetry";
import { ReceiptRow, RunQueueRow } from "./QueueRow";

const MAX_ROWS = 5;

function Heading(props: { id: string }): React.ReactElement {
  const label = PROJECT_SECTIONS.find((s) => s.id === props.id)?.label ?? props.id;
  return <h2 className="subsection-header project-section">{label}</h2>;
}

/** The four sections of a Fleet project page: Plan, Queue, Review, Diff, in
 * that order, each narrowed to this project from payloads App already polls
 * (roadmap, queue, inbox) plus the project's own diff. The fleet-wide
 * versions stay one tap away (Plan, Review). */
export function ProjectPageSections(props: {
  project: string;
  roadmap: PolledResource<RoadmapResponse>;
  queue: PolledResource<QueueResponse>;
  inbox: PolledResource<InboxResponse>;
  diff: PolledResource<ProjectDiffResponse>;
}): React.ReactElement {
  const { project, roadmap, queue, inbox, diff } = props;
  useResourceLifecycle(roadmap);
  useResourceLifecycle(queue);
  useResourceLifecycle(diff);
  const roadmapState = useResource(roadmap);
  const queueState = useResource(queue);
  const inboxState = useResource(inbox);
  const diffState = useResource(diff);

  const missions = scopeMissions(roadmapState.data?.missions ?? [], project);
  const runs = scopeRuns(queueState.data?.runs ?? [], project);
  const receipts = scopeReceipts(queueState.data?.receipts ?? [], project);
  const items = scopeInbox(inboxState.data?.items ?? [], project);
  const files = diffState.data?.files ?? [];

  // A failed read with nothing cached is an error, never an empty section.
  const failed = <T,>(s: { data: T | null; error: string | null }) => (s.data ? null : s.error);
  const retry = (what: string, err: string | null, r: PolledResource<any>) =>
    err ? <ErrorRetry what={what} reason={err} onRetry={() => r.refreshNow()} /> : null;
  const roadmapErr = failed(roadmapState);
  const queueErr = failed(queueState);
  const inboxErr = failed(inboxState);
  const diffErr = failed(diffState);

  return (
    <>
      <section className="section project-plan">
        <Heading id="plan" />
        {roadmapErr ? (
          retry("The Plan", roadmapErr, roadmap)
        ) : missions.length === 0 ? (
          <div className="empty-state">No Missions for this project.</div>
        ) : (
          <ul className="roadmap-mission-list">
            {missions.slice(0, MAX_ROWS).map((m, i) => (
              <li key={`${m.title}:${i}`} className="roadmap-mission-row">
                <div className="roadmap-mission-title">{m.title}</div>
                <div className="roadmap-mission-meta">
                  <span className={`roadmap-mission-status roadmap-mission-status-${m.status}`}>{formatMissionStatus(m.status)}</span>
                </div>
              </li>
            ))}
          </ul>
        )}
        {missions.length > MAX_ROWS && <p className="muted">{missions.length - MAX_ROWS} more in Plan.</p>}
        <div className="project-section-more">
          <ActionButton label="Open Plan" onClick={() => navigate({ screen: "roadmap" })} />
        </div>
      </section>

      <section className="section project-queue">
        <Heading id="queue" />
        {queueErr ? (
          retry("The runs", queueErr, queue)
        ) : runs.length === 0 && receipts.length === 0 ? (
          <div className="empty-state">No runs for this project.</div>
        ) : (
          <>
            {runs.slice(0, MAX_ROWS).map((run) => (
              <RunQueueRow key={run.run_id} run={run} />
            ))}
            {receipts.slice(0, MAX_ROWS).map((r, i) => (
              <ReceiptRow key={`${r.project}:${i}`} receipt={r} />
            ))}
          </>
        )}
      </section>

      <section className="section project-review">
        <Heading id="review" />
        {inboxErr ? (
          retry("The review list", inboxErr, inbox)
        ) : items.length === 0 ? (
          <div className="empty-state">Nothing to review here.</div>
        ) : (
          items.slice(0, MAX_ROWS).map((item) => (
            <div key={`${item.kind}:${item.ref}`} className="inbox-row">
              <div className="inbox-row-top">
                <span className={`inbox-kind inbox-kind-${item.kind}`}>{formatInboxKind(item.kind)}</span>
              </div>
              <div className="inbox-title">{item.title}</div>
            </div>
          ))
        )}
        <div className="project-section-more">
          <ActionButton label="Open Needs you" onClick={() => navigate({ screen: "inbox" })} />
        </div>
      </section>

      <section className="section project-diff">
        <Heading id="diff" />
        {diffErr ? (
          retry("The diff", diffErr, diff)
        ) : diffState.data?.error ? (
          <div className="empty-state">{diffState.data.error}</div>
        ) : !diffState.data?.dirty || files.length === 0 ? (
          <div className="empty-state">No uncommitted changes.</div>
        ) : (
          <ul className="diff-file-list" aria-label={`${project} changed files`}>
            {files.slice(0, MAX_ROWS).map((f, i) => (
              <li key={`${i}:${f.path}`} className="diff-file-row">
                <span className="diff-file-path">{f.path}</span>{" "}
                <span className="muted">
                  {formatDiffFileStatus(f.status).label} &middot; {formatDiffStat(f)}
                </span>
              </li>
            ))}
          </ul>
        )}
        <div className="project-section-more">
          <ActionButton label="View diff" onClick={() => navigate({ screen: "diff", project })} />
        </div>
      </section>
    </>
  );
}
