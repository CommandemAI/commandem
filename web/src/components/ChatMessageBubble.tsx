import React from "react";
import type { ChatMessage, ChatMessageDetail } from "../api/types";
import { parseOptionsBlock, stripOptionsBlock } from "../format/options";
import { groupChatActivity } from "../format/chatActivity";
import { Markdown } from "./Markdown";
import { OptionChips } from "./OptionChips";
import { privacyKindLabel } from "../state/chatReducer";

/** Per-message content fold (design doc section 3.6, porting the Mac
 * client's `contentFoldThreshold`): a giant tool dump or pasted file folds
 * to a preview + "Show full message" toggle, so one outlier message can't
 * force the whole transcript to lay out at full size. Smaller than the
 * Mac's 6000 (a phone screen is far narrower, so the same character count
 * is a much taller scroll). */
const FOLD_THRESHOLD = 2000;

export function ChatMessageBubble(props: {
  message: ChatMessage;
  onSendOption?: (text: string) => void;
  optionsDisabled?: boolean;
}): React.ReactElement {
  const { message, onSendOption, optionsDisabled } = props;
  const [expanded, setExpanded] = React.useState(false);
  const isUser = message.role === "user";
  // Client-only: set by applyPrivacyLabel on a live send (never on the wire).
  const personalData = (message as { personalData?: string[] }).personalData ?? [];
  const text = message.text ?? "";
  const parsedOptions = !isUser ? parseOptionsBlock(text) : null;
  const displayText = parsedOptions ? stripOptionsBlock(text, parsedOptions) : text;
  const folded = !expanded && displayText.length > FOLD_THRESHOLD;
  const shown = folded ? displayText.slice(0, FOLD_THRESHOLD) : displayText;

  return (
    <div className={`chat-bubble ${isUser ? "chat-bubble-user" : "chat-bubble-assistant"}`}>
      <div className="chat-bubble-role">{isUser ? "You" : "Agent"}</div>
      {shown && <Markdown text={shown} />}
      {folded && (
        <button type="button" className="btn btn-secondary chat-show-full" onClick={() => setExpanded(true)}>
          Show full message
        </button>
      )}
      {personalData.length > 0 && (
        <div className="chat-privacy-chip" title="Sent, not blocked. Commandem recorded that this message holds personal data, never the value.">
          Personal data sent: {personalData.map(privacyKindLabel).join(", ")}
        </div>
      )}
      {(message.earlierSteps ?? 0) > 0 && (
        <div className="chat-detail chat-earlier-steps">{message.earlierSteps} earlier steps not shown</div>
      )}
      {!!message.details?.length && (
        <div className="chat-details">
          {groupChatActivity(message.details).map((group) => {
            const key = group.sourceIndexes[0];
            const failed = group.details.some((d) => d.failed);
            const className = `chat-detail ${failed ? "chat-detail-failed" : ""}`;
            if (group.kind === "reasoning" && group.allEmpty) {
              return <div key={key} className="chat-detail chat-reasoning-empty">
                {group.steps} reasoning step{group.steps === 1 ? "" : "s"} (Reasoning text unavailable)
              </div>;
            }
            if (group.kind === "reasoning" && !group.expandable) {
              return <div key={key} className={className}><ActivityContent detail={group.details[0]} /></div>;
            }
            const label = group.kind === "tools" ? `${group.steps} steps`
              : group.kind === "reasoning" ? `${group.steps} reasoning steps`
              : group.details[0].title || "Tool call";
            return <details key={key} className={className}>
              <summary>{group.kind === "tools" && <span aria-hidden="true">⚙ </span>}{label}{failed && group.kind !== "detail" ? " · failed" : ""}</summary>
              {group.details.map((detail, i) => <div key={group.sourceIndexes[i]} className="chat-activity-member">
                {group.kind === "tools" && detail.title && <div className="chat-activity-title">{detail.title}</div>}
                <ActivityContent detail={detail} />
              </div>)}
            </details>;
          })}
        </div>
      )}
      {parsedOptions && onSendOption && (
        <OptionChips parsed={parsedOptions} onSend={onSendOption} disabled={optionsDisabled} />
      )}
    </div>
  );
}


function ActivityContent({ detail }: { detail: ChatMessageDetail }): React.ReactElement {
  const steps = Math.max(1, detail.stepCount ?? 1);
  return <>
    {detail.text && <pre className="md-code">{detail.text}</pre>}
    {detail.kind === "thinking" && !detail.text.trim() &&
      <span className="chat-reasoning-empty">{steps} reasoning step{steps === 1 ? "" : "s"} (Reasoning text unavailable)</span>}
    {detail.output && <pre className="md-code">{detail.output}</pre>}
    {detail.filePath && <div className="chat-detail-path">{detail.filePath}</div>}
  </>;
}
