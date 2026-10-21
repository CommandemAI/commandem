import React, { useState } from "react";
import { loadStoredToken } from "../api/client";
import { runConnectivityChecks, type DiagResult } from "../state/connectivity";

const STATUS_ICON: Record<DiagResult["status"], string> = {
  pass: "✓", // checkmark
  fail: "✕", // cross
  warn: "!",
  skip: "–", // en dash
};

/** On-device pairing/connection diagnostics (Mission m-c85bb551): a plain-
 * language, step-by-step checklist (server reachable, token valid, scope,
 * push support) instead of one generic "could not pair" message. Reads the
 * CURRENTLY stored token itself (never a prop the caller could accidentally
 * log or display) and never renders the token's value anywhere -- only
 * pass/fail/warn/skip + plain-language detail and fix text. See
 * state/connectivity.ts for the classification logic and its honest
 * platform-limit caveat (a browser's fetch() cannot distinguish DNS/TCP/TLS
 * failures from each other). */
export function ConnectivityDiagnostics(): React.ReactElement {
  const [results, setResults] = useState<DiagResult[] | null>(null);
  const [running, setRunning] = useState(false);

  async function run() {
    setRunning(true);
    try {
      const results = await runConnectivityChecks(loadStoredToken());
      setResults(results);
    } finally {
      setRunning(false);
    }
  }

  return (
    <div className="diag-panel">
      <p className="muted">
        Checks whether this device can reach the server, whether its stored token still works, its current scope,
        and whether this browser can receive push notifications. Every check runs from this device only -- nothing
        is sent anywhere beyond the server itself, and no token is ever shown.
      </p>
      <button type="button" className="btn" disabled={running} onClick={() => void run()}>
        {running ? "Checking..." : "Run diagnostics"}
      </button>
      {results && (
        <div role="status">
          {results.map((r) => (
            <div key={r.id} className="diag-row">
              <span className={`diag-icon diag-icon-${r.status}`} aria-hidden="true">
                {STATUS_ICON[r.status]}
              </span>
              <div className="diag-body">
                <div className="diag-label">
                  {r.label}
                  <span className="sr-only"> ({r.status})</span>
                </div>
                <div className="diag-detail">{r.detail}</div>
                {r.fix && <div className="diag-fix">{r.fix}</div>}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
