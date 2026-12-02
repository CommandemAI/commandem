import React from "react";

/** The shared read-failure block: says what could not be read and why, and
 * offers Try again. A failed read is never shown as an empty list. Same
 * markup the Bridge and project lists use (`dash-error`). */
export function ErrorRetry(props: { what: string; reason: string; onRetry: () => void }): React.ReactElement {
  return (
    <div className="dash-error" role="alert">
      <div>
        {props.what} could not be read: {props.reason}.
      </div>
      <button type="button" className="btn" onClick={props.onRetry}>
        Try again
      </button>
    </div>
  );
}
