import React from "react";
import { READ_FAILURE_LABELS } from "../api/readFailure";

/** The shared read-failure block: says what could not be read and why, and
 * offers Try again. A failed read is never shown as an empty list. Same
 * markup the Bridge and project lists use (`dash-error`). */
export function ErrorRetry(props: { what: string; reason: string; onRetry: () => void }): React.ReactElement {
  return (
    <div className="dash-error" role="alert">
      <div>
        {props.what} could not be read: {props.reason.replace(/\.+$/, "")}.
      </div>
      <button type="button" className="btn" onClick={props.onRetry}>
        {READ_FAILURE_LABELS.retry}
      </button>
    </div>
  );
}

/** ErrorRetry wired to a polled resource: Try again refetches it now. */
export function ResourceError(props: {
  what: string;
  reason: string;
  resource: { refreshNow(): void };
}): React.ReactElement {
  return <ErrorRetry what={props.what} reason={props.reason} onRetry={() => props.resource.refreshNow()} />;
}
