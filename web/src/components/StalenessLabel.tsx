import React from "react";
import { formatAge } from "../format/labels";

/** Mirrors iOS's StalenessLabel precedent (design doc section 3.5): shows
 * "updated Nm ago" wherever cached/stale data might be shown, so the UI
 * never silently claims freshness it can't back up. */
export function StalenessLabel(props: {
  generatedAt?: string;
  stale?: boolean;
}): React.ReactElement | null {
  const { generatedAt, stale } = props;
  if (!generatedAt) return null;
  const age = formatAge(generatedAt);
  return (
    <span className="staleness-label" role="status">
      {stale ? `Showing cached data from ${age}` : `Updated ${age}`}
    </span>
  );
}
