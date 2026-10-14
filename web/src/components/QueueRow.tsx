import React from "react";
import type { Receipt, RunRow } from "../api/types";
import { formatAge, formatReceiptStats, formatRunPhase, formatRunTask } from "../format/labels";

export function RunQueueRow(props: { run: RunRow }): React.ReactElement {
  const { run } = props;
  return (
    <div className="qrun">
      <span className="qphase">{formatRunPhase(run.phase)}</span>
      <span className="qproject">{run.project}</span>
      <span className="qtask">{formatRunTask(run)}</span>
      {run.live && <div className="qlive">{run.live}</div>}
      {run.err && <div className="qerr">{run.err}</div>}
    </div>
  );
}

export function ReceiptRow(props: { receipt: Receipt }): React.ReactElement {
  const { receipt } = props;
  return (
    <div className="qrcpt">
      <span className="qproject">{receipt.project}</span>
      <span className="qreason">{receipt.reason}</span>
      <span className="qstats">{formatReceiptStats(receipt)}</span>
      {receipt.branch && <span className="qbranch">{receipt.branch}</span>}
      <span className="qage">{formatAge(receipt.finished_at)}</span>
    </div>
  );
}
