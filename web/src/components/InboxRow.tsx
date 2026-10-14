import React from "react";
import type { InboxItem } from "../api/types";
import {
  formatAge,
  formatInboxKind,
  formatInboxPrimaryAction,
  formatInboxSecondaryAction,
} from "../format/labels";
import { ActionButton } from "./ActionButton";

export function InboxRow(props: {
  item: InboxItem;
  onDecision: (item: InboxItem, decision: "approve" | "deny") => void;
  dispatchDisabledReason?: string;
}): React.ReactElement {
  const { item, onDecision, dispatchDisabledReason } = props;
  const primary = formatInboxPrimaryAction(item);
  const secondary = formatInboxSecondaryAction(item);
  const age = formatAge(item.age ?? item.created);

  return (
    <div className="inbox-row">
      <div className="inbox-row-top">
        <span className={`inbox-kind inbox-kind-${item.kind}`}>{formatInboxKind(item.kind)}</span>
        {age && <span className="inbox-age">{age}</span>}
      </div>
      <div className="inbox-project">{item.project}</div>
      <div className="inbox-title">{item.title}</div>
      {item.detail && <div className="inbox-detail">{item.detail}</div>}
      {(primary || secondary) && (
        <div className="inbox-actions">
          {primary && (
            <ActionButton
              label={primary}
              variant="primary"
              disabled={!!dispatchDisabledReason}
              disabledReason={dispatchDisabledReason}
              onClick={() => onDecision(item, "approve")}
            />
          )}
          {secondary && (
            <ActionButton
              label={secondary}
              variant="danger"
              disabled={!!dispatchDisabledReason}
              disabledReason={dispatchDisabledReason}
              onClick={() => onDecision(item, "deny")}
            />
          )}
        </div>
      )}
    </div>
  );
}
