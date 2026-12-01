import React, { useState } from "react";
import { formatAge, formatAttentionReason, formatInboxKind } from "../format/labels";
import { NEEDS_YOU_ACTION_LABELS, type NeedsYouAction, type NeedsYouRow } from "../format/needsYou";
import { ActionButton } from "./ActionButton";

/** One Needs you row with its decision inline. The action list comes from
 * buildNeedsYouRows (same set and order as the iOS tab); this only renders it.
 * Stop is irreversible, so it takes a second tap (design doc 2.7). */
export function InboxRow(props: {
  row: NeedsYouRow;
  onAction: (row: NeedsYouRow, action: NeedsYouAction) => void;
  dispatchDisabledReason?: string;
}): React.ReactElement {
  const { row, onAction, dispatchDisabledReason } = props;
  const [confirmingStop, setConfirmingStop] = useState(false);
  const item = row.item;
  const age = item ? formatAge(item.age ?? item.created) : "";
  const kind = item ? formatInboxKind(item.kind) : formatAttentionReason(row.reason) || "Needs you";
  const disabled = !!dispatchDisabledReason;

  return (
    <div className="inbox-row">
      <div className="inbox-row-top">
        <span className={`inbox-kind inbox-kind-${item?.kind ?? "project"}`}>{kind}</span>
        {age && <span className="inbox-age">{age}</span>}
      </div>
      <div className="inbox-project">{row.project}</div>
      <div className="inbox-title">{row.why}</div>
      {item?.detail && <div className="inbox-detail">{item.detail}</div>}
      <div className="inbox-actions">
        {row.actions.map((action, i) => {
          if (action === "stop" && confirmingStop) {
            return (
              <ActionButton
                key={action}
                label="Confirm stop"
                variant="danger"
                disabled={disabled}
                disabledReason={dispatchDisabledReason}
                onClick={() => {
                  setConfirmingStop(false);
                  onAction(row, action);
                }}
              />
            );
          }
          const variant = action === "deny" || action === "stop" ? "danger" : i === 0 ? "primary" : "secondary";
          return (
            <ActionButton
              key={action}
              label={NEEDS_YOU_ACTION_LABELS[action]}
              variant={variant}
              disabled={disabled}
              disabledReason={dispatchDisabledReason}
              onClick={() => (action === "stop" ? setConfirmingStop(true) : onAction(row, action))}
            />
          );
        })}
      </div>
    </div>
  );
}
