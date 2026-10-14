import React from "react";
import type { ProjectRow } from "../api/types";
import { formatAttentionReason, formatGitState, formatSuggestion } from "../format/labels";
import { ActionButton } from "./ActionButton";

export function ProjectCard(props: {
  project: ProjectRow;
  showReason?: boolean;
  onOpenDetail: (name: string) => void;
  onDispatch: (action: string, project: string, flags?: Record<string, string>) => void;
}): React.ReactElement {
  const { project, showReason, onOpenDetail, onDispatch } = props;
  const gitState = formatGitState(project);
  const suggestion = formatSuggestion(project);
  const reason = showReason ? formatAttentionReason(project.attention_reason) : "";

  return (
    <div className="card">
      <div className="card-top">
        <div className="card-info">
          <button
            type="button"
            className="card-name-btn"
            onClick={() => onOpenDetail(project.name)}
            aria-label={`Open ${project.name} details`}
          >
            {project.name}
          </button>
          {reason && <div className="card-reason">{reason}</div>}
          {project.summary && <div className="card-summary">{project.summary}</div>}
          {gitState && <div className="card-git">{gitState}</div>}
          {suggestion && <div className="card-suggest">{suggestion}</div>}
        </div>
        <div className="card-actions">
          <ActionButton label="Mute" onClick={() => onDispatch("ack", project.name)} />
          <ActionButton label="Snooze" onClick={() => onDispatch("snooze", project.name)} />
          <ActionButton
            label="Open"
            variant="primary"
            onClick={() => onDispatch("open", project.name)}
          />
        </div>
      </div>
    </div>
  );
}
