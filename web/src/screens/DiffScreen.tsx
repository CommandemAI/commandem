import { ResourceError } from "../components/ErrorRetry";
import React, { useState } from "react";
import type { ApiClient } from "../api/client";
import type { ProjectDiffFile, ProjectDiffResponse } from "../api/types";
import { StalenessLabel } from "../components/StalenessLabel";
import { formatDiffFileStatus, formatDiffStat } from "../format/labels";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { navigate } from "../state/router";

// A project's own UNCOMMITTED changes (GET /api/project/diff), read-only --
// file list first, then one file's hunks (docs/design-web-client.md
// section 2.8). This is the project-working-tree sibling of the Fleet
// "review a run's branch" diff (QueueRow's receipts link GET /api/run/
// diff instead); that surface is a SEPARATE slice and is not touched here.
//
// No stage/unstage/discard exists anywhere in this screen or client.ts's
// getProjectDiff -- the server already runs read-only `git diff`/`git diff
// --cached`, never a mutation, and this client adds no write path on top.

const DIFF_INTERVAL_MS = 15000;
const FILE_PAGE_SIZE = 50;

export function createProjectDiffResource(api: ApiClient, project: string): PolledResource<ProjectDiffResponse> {
  return new PolledResource<ProjectDiffResponse>(() => api.getProjectDiff(project), { intervalMs: DIFF_INTERVAL_MS });
}

function fileKey(file: ProjectDiffFile, index: number): string {
  return `${index}:${file.staged ? "staged" : "unstaged"}:${file.path}`;
}

/** Renders one file's patch as ONE text block -- the render-performance
 * doctrine's "a scrolled region renders as a document, never a stack of
 * composed rows" rule, applied to the web client the way DiffDoc.colorize
 * applies it in the menubar (CLAUDE.md names this exact class of bug: a
 * read/byte cap is not a render cap on its own). Each line is one <span>
 * inside a single <pre> -- inline color runs within one block, never a
 * separate laid-out row/card per line. Color is a REINFORCEMENT, not the
 * only signal: every line keeps its leading +/-/space character from the
 * unified diff text itself, which is the non-color marker a color-blind
 * reader (or a screen reader) still gets. */
function DiffPatch(props: { patch: string }): React.ReactElement {
  const lines = props.patch.split("\n");
  return (
    <pre className="diff-patch">
      {lines.map((line, i) => (
        <span key={i} className={classifyDiffLine(line)}>
          {line}
          {"\n"}
        </span>
      ))}
    </pre>
  );
}

function classifyDiffLine(line: string): string {
  if (line.startsWith("+++") || line.startsWith("---")) return "diff-line-meta";
  if (line.startsWith("@@")) return "diff-line-hunk";
  if (line.startsWith("+")) return "diff-line-add";
  if (line.startsWith("-")) return "diff-line-del";
  if (
    line.startsWith("diff --git") ||
    line.startsWith("index ") ||
    line.startsWith("new file") ||
    line.startsWith("deleted file") ||
    line.startsWith("rename ") ||
    line.startsWith("similarity") ||
    line.startsWith("Binary files") ||
    line.startsWith("GIT binary patch")
  ) {
    return "diff-line-meta";
  }
  return "diff-line-ctx";
}

function FileListRow(props: { file: ProjectDiffFile; onOpen: () => void }): React.ReactElement {
  const { file, onOpen } = props;
  const status = formatDiffFileStatus(file.status);
  return (
    <li className="diff-file-row">
      <button
        type="button"
        className="diff-file-btn"
        onClick={onOpen}
        aria-label={`${status.label} ${file.path}${file.staged ? ", staged" : ", unstaged"}, ${formatDiffStat(file)}`}
      >
        <span className={`diff-file-glyph diff-file-glyph-${file.status}`} aria-hidden="true">
          {status.glyph}
        </span>
        <span className="diff-file-path">
          {file.old_path ? (
            <>
              <span className="muted">{file.old_path} &rarr; </span>
              {file.path}
            </>
          ) : (
            file.path
          )}
        </span>
        <span className="diff-file-stat">
          {file.staged && <span className="diff-file-staged">Staged</span>}
          <span>{formatDiffStat(file)}</span>
        </span>
      </button>
    </li>
  );
}

export function DiffScreen(props: {
  project: string;
  resource: PolledResource<ProjectDiffResponse>;
}): React.ReactElement {
  const { project, resource } = props;
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const [openIndex, setOpenIndex] = useState<number | null>(null);
  const [fileLimit, setFileLimit] = useState(FILE_PAGE_SIZE);

  if (state.loading && !state.data) {
    return (
      <div className="loading" role="status" aria-label={`Loading ${project}'s diff`}>
        Loading...
      </div>
    );
  }
  if (state.error && !state.data) {
    return <ResourceError what="The diff" reason={state.error} resource={resource} />;
  }

  const data = state.data;
  const files = data?.files ?? [];
  const openFile = openIndex !== null ? files[openIndex] : undefined;

  if (openFile) {
    const status = formatDiffFileStatus(openFile.status);
    return (
      <div className="screen screen-diff">
        <div className="screen-header">
          <button type="button" className="back-btn" aria-label="Back to the changed-file list" onClick={() => setOpenIndex(null)}>
            &larr; Back
          </button>
          <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
        </div>
        <h1 className="diff-file-heading">{openFile.path}</h1>
        <p className="muted diff-file-sub">
          {status.label} ({status.glyph}) &middot; {formatDiffStat(openFile)}
          {openFile.staged ? " · staged" : ""}
        </p>
        {openFile.binary ? (
          <div className="empty-state">Binary file -- open the project on the Mac to view it.</div>
        ) : (
          <>
            {openFile.truncated && (
              <div className="banner banner-info diff-truncated-note">
                This file's diff was too large to show in full here. Open the project on the Mac for the rest.
              </div>
            )}
            <DiffPatch patch={openFile.patch} />
          </>
        )}
      </div>
    );
  }

  return (
    <div className="screen screen-diff">
      <div className="screen-header">
        <button
          type="button"
          className="back-btn"
          aria-label={`Back to ${project}`}
          onClick={() => navigate({ screen: "project", name: project })}
        >
          &larr; Back
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>{project}: Diff</h1>
      {data?.error ? (
        <ResourceError what="The diff" reason={data.error} resource={resource} />
      ) : !data?.dirty || files.length === 0 ? (
        <div className="empty-state">No uncommitted changes.</div>
      ) : (
        <>
          <p className="muted diff-summary">
            {files.length} changed file{files.length === 1 ? "" : "s"}
            {data?.truncated ? ` of ${data.total_files} — open on the Mac for the rest` : ""}
          </p>
          <ul className="diff-file-list" aria-label={`${project} changed files`}>
            {files.slice(0, fileLimit).map((f, i) => (
              <FileListRow key={fileKey(f, i)} file={f} onOpen={() => setOpenIndex(i)} />
            ))}
          </ul>
          {files.length > fileLimit && (
            <button
              type="button"
              className="btn btn-secondary load-more"
              aria-label={`Show ${files.length - fileLimit} more changed files`}
              onClick={() => setFileLimit((n) => n + FILE_PAGE_SIZE)}
            >
              Show more ({files.length - fileLimit} remaining)
            </button>
          )}
        </>
      )}
    </div>
  );
}
