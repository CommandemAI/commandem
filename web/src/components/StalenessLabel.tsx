import React, { useSyncExternalStore } from "react";
import { eventsHealthSignal } from "../state/events";
import { formatAge } from "../format/labels";

/** Mirrors iOS's StalenessLabel precedent (design doc section 3.5): shows
 * "updated Nm ago" wherever cached/stale data might be shown, so the UI
 * never silently claims freshness it can't back up. */
export function StalenessLabel(props: {
  generatedAt?: string;
  stale?: boolean;
}): React.ReactElement | null {
  const { generatedAt, stale } = props;
  // Silent while the change stream is live or absent; only a stream that was
  // live and is not says the screen is back on timed polling.
  const health = useSyncExternalStore(eventsHealthSignal.subscribe, eventsHealthSignal.get, eventsHealthSignal.get);
  if (!generatedAt) return null;
  const age = formatAge(generatedAt);
  return (
    <span className="staleness-label" role="status">
      {stale ? `Showing cached data from ${age}` : `Updated ${age}`}
      {health === "degraded" && <span className="staleness-polling">{" \u00b7 Updating every 8s"}</span>}
    </span>
  );
}
