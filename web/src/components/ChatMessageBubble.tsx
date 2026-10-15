import React from "react";
import type { ChatMessage } from "../api/types";
import { parseOptionsBlock, stripOptionsBlock } from "../format/options";
import { Markdown } from "./Markdown";
import { OptionChips } from "./OptionChips";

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
      {!!message.details?.length && (
        <div className="chat-details">
          {message.details.map((d, i) => (
            <details key={i} className={`chat-detail ${d.failed ? "chat-detail-failed" : ""}`}>
              <summary>{d.title || (d.kind === "thinking" ? "Thinking" : "Tool call")}</summary>
              {d.text && <pre className="md-code">{d.text}</pre>}
              {d.output && <pre className="md-code">{d.output}</pre>}
              {d.filePath && <div className="chat-detail-path">{d.filePath}</div>}
            </details>
          ))}
        </div>
      )}
      {parsedOptions && onSendOption && (
        <OptionChips parsed={parsedOptions} onSend={onSendOption} disabled={optionsDisabled} />
      )}
    </div>
  );
}
