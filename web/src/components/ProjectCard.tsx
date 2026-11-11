import React from "react";
import type { ProjectRow } from "../api/types";
import { formatAttentionReason, formatGitState, formatSuggestion } from "../format/labels";
import type { DispatchGate } from "../state/dispatchGate";
import { ProjectActions } from "./ProjectActions";

export function ProjectCard(props: {
  project: ProjectRow;
  showReason?: boolean;
  onOpenDetail: (name: string) => void;
  onDispatch: (action: string, project: string, flags?: Record<string, string>) => void;
  onChat: (name: string) => void;
  gate: DispatchGate;
}): React.ReactElement {
  const { project, showReason, onOpenDetail, onDispatch, onChat, gate } = props;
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
        <ProjectActions
          project={project.name}
          gate={gate}
          onChat={() => onChat(project.name)}
          onDispatch={(action) => onDispatch(action, project.name)}
        />
      </div>
    </div>
  );
}
