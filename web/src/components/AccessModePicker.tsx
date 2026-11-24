import React from "react";
import { accessCaption, modeDescription, modeLabel, modesFor, unavailableReason, type ChatMode } from "../format/chatMode";

/** The Access picker in the chat composer. It lists exactly the modes the
 * chat's agent supports; a mode the agent cannot honor is shown disabled
 * with the reason beneath, and Gemini's rule-skipping disclosure is always
 * visible while it applies. */
export function AccessModePicker(props: {
  agent: string;
  mode: ChatMode;
  disabled?: boolean;
  onChange: (requested: string) => void;
}): React.ReactElement {
  const { agent, mode, disabled, onChange } = props;
  const modes = modesFor(agent);
  const blocked = modes.map((m) => unavailableReason(m, agent)).filter((r): r is string => !!r);
  const caption = accessCaption(agent, mode);
  // Gemini words its own modes through the disclosure above.
  const description = agent === "gemini" ? "" : modeDescription(mode, agent);
  return (
    <div className="chat-access">
      <label htmlFor="chat-access-mode" className="chat-access-label">
        Access
      </label>
      <select
        id="chat-access-mode"
        className="chat-access-select"
        value={mode}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      >
        {modes.map((m) => (
          <option key={m} value={m} disabled={unavailableReason(m, agent) !== null}>
            {modeLabel(m, agent)}
          </option>
        ))}
      </select>
      {description && <span className="chat-access-desc">{description}</span>}
      {caption && (
        <span className="chat-access-note chat-access-warn" role="note">
          {caption}
        </span>
      )}
      {blocked.map((reason) => (
        <span key={reason} className="chat-access-note">
          {reason}
        </span>
      ))}
    </div>
  );
}
