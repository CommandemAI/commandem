import React from "react";
import { DISPATCH_GATE_MESSAGES, type DispatchGate } from "../state/dispatchGate";
import { ActionButton } from "./ActionButton";

/** Chat (always available: reading and, where allowed, sending) as the
 * primary action, with the mutating Mute / Snooze / Open-on-Mac actions
 * folded into an overflow that is disabled, with a VISIBLE reason, when the
 * server or this device's scope forbids dispatch. Shared by the Status card
 * and the project detail screen so both gate identically. */
export function ProjectActions(props: {
  project: string;
  gate: DispatchGate;
  onChat: () => void;
  onDispatch: (action: "ack" | "snooze" | "open") => void;
}): React.ReactElement {
  const { project, gate, onChat, onDispatch } = props;
  const disabled = gate !== "ok";
  const reason = gate === "ok" ? undefined : DISPATCH_GATE_MESSAGES[gate];
  return (
    <div className="project-actions">
      <ActionButton label="Chat" variant="primary" title={`Chat about ${project}`} onClick={onChat} />
      <details className="card-overflow">
        <summary aria-label={`More actions for ${project}`}>More</summary>
        <div className="card-overflow-menu">
          <ActionButton label="Mute" disabled={disabled} disabledReason={reason} onClick={() => onDispatch("ack")} />
          <ActionButton label="Snooze" disabled={disabled} disabledReason={reason} onClick={() => onDispatch("snooze")} />
          <ActionButton label="Open on Mac" disabled={disabled} disabledReason={reason} onClick={() => onDispatch("open")} />
          {reason && <p className="card-overflow-reason">{reason}</p>}
        </div>
      </details>
    </div>
  );
}
