import React from "react";
import type { BridgeCard, BridgeRow } from "../api/types";
import { cardCountLabel } from "../format/bridge";

const ROW_LABELS: Record<string, string> = {
  waiting: "Decisions",
  running: "Running",
  queued: "Queued",
  failed: "Failed",
};

function rowMeta(row: BridgeRow): string {
  return [row.detail, row.age, row.node ? `on ${row.node}` : ""].filter(Boolean).join(" · ");
}

/** One active project on the Bridge: its counts, a capped list of what is
 * waiting, running, queued or failed, and where to act on it. The server
 * caps the rows; this only says how many more there are. */
export function BridgeProjectCard(props: {
  card: BridgeCard;
  onOpenProject: (name: string) => void;
  onChat: (name: string) => void;
  onInbox: () => void;
  onReview: () => void;
}): React.ReactElement {
  const { card, onOpenProject, onChat, onInbox, onReview } = props;
  const chips: Array<[string, string | null]> = [
    ["needs", cardCountLabel("decisions", card.waiting, "decision")],
    ["neutral", cardCountLabel("running", card.running)],
    ["neutral", cardCountLabel("queued", card.queued)],
    ["failed", cardCountLabel("failed in 24h", card.failed)],
  ];
  const rows = card.rows ?? [];
  const hidden = Math.max(0, (card.rows_total ?? rows.length) - rows.length);
  const hasWaiting = (card.waiting ?? 0) > 0;
  // A null count is unknown, so the Review link stays: it may have runs.
  const hasRuns = card.running !== 0 || card.queued !== 0 || card.failed !== 0;
  return (
    <article className="card dash-card" data-project={card.project}>
      <div className="dash-card-head">
        <button
          type="button"
          className="card-name-btn"
          onClick={() => onOpenProject(card.project)}
          aria-label={`Open ${card.project} details`}
        >
          {card.project}
        </button>
        <div className="dash-chips">
          {chips.map(([tone, text]) =>
            text ? (
              <span key={text} className={`dash-chip dash-chip-${text.endsWith("unknown") ? "unknown" : tone}`}>
                {text}
              </span>
            ) : null,
          )}
        </div>
      </div>
      {rows.length > 0 && (
        <ul className="dash-rows">
          {rows.map((row, i) => {
            const meta = rowMeta(row);
            return (
              <li key={`${row.kind}:${row.run_id ?? ""}:${i}`} className={`dash-row dash-row-${row.kind}`}>
                <span className="dash-row-kind">{ROW_LABELS[row.kind] ?? row.kind}</span>
                <span className="dash-row-title">{row.title || "Untitled run"}</span>
                {meta && <span className="dash-row-meta">{meta}</span>}
              </li>
            );
          })}
        </ul>
      )}
      {hidden > 0 && <div className="dash-more">{hidden} more in this project</div>}
      <div className="dash-actions">
        {hasWaiting && (
          <button type="button" className="btn btn-primary" onClick={onInbox}>
            Decide in Inbox
          </button>
        )}
        {hasRuns && (
          <button type="button" className="btn" onClick={onReview}>
            Open in Review
          </button>
        )}
        <button type="button" className="btn" onClick={() => onChat(card.project)}>
          Chat
        </button>
      </div>
    </article>
  );
}
