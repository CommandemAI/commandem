import React, { useState } from "react";
import type { Receipt, RunRow } from "../api/types";
import {
  formatAge,
  formatReceiptStats,
  formatRunAgent,
  formatRunMission,
  formatRunPhase,
  formatRunTask,
  formatRunTime,
} from "../format/labels";
import { ActionButton } from "./ActionButton";

const TERMINAL_PHASES = new Set(["done", "failed", "killed"]);

export function RunQueueRow(props: {
  run: RunRow;
  onKill?: () => void;
  killDisabled?: boolean;
  killDisabledReason?: string;
}): React.ReactElement {
  const { run, onKill, killDisabled, killDisabledReason } = props;
  const killable = !!onKill && !TERMINAL_PHASES.has(run.phase);
  // Stopping a run is irreversible and one thumb-slip away on a phone, so it
  // takes a second, explicit tap (design doc 2.7: kill confirmation).
  const [confirming, setConfirming] = useState(false);
  const reasonId = `qkill-reason-${run.run_id}`;
  return (
    <div className="qrun">
      <span className="qphase">{formatRunPhase(run.phase)}</span>
      <span className="qproject">{run.project}</span>
      <span className="qtask">{formatRunTask(run)}</span>
      <div className="qmeta">
        {[formatRunAgent(run.agent), formatRunMission(run.mission_ref), formatRunTime(run)]
          .filter(Boolean)
          .map((part) => (
            <span key={part}>{part}</span>
          ))}
      </div>
      {run.live && <div className="qlive">{run.live}</div>}
      {run.err && <div className="qerr">{run.err}</div>}
      {killable && (
        <div className="qactions">
          {confirming ? (
            <div role="group" aria-label={`Confirm stopping the ${run.project} run`} className="qconfirm">
              <span>Stop this run?</span>
              <ActionButton
                label="Confirm stop"
                variant="danger"
                disabled={killDisabled}
                onClick={() => {
                  setConfirming(false);
                  onKill?.();
                }}
              />
              <ActionButton label="Keep running" onClick={() => setConfirming(false)} />
            </div>
          ) : (
            <ActionButton
              label="Stop"
              variant="danger"
              disabled={killDisabled}
              disabledReason={killDisabledReason}
              onClick={() => setConfirming(true)}
            />
          )}
          {killDisabled && killDisabledReason && (
            <span id={reasonId} className="qkill-reason">
              {killDisabledReason}
            </span>
          )}
        </div>
      )}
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
