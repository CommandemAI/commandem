import React, { useState } from "react";
import type { ApiClient } from "../api/client";
import type { StatusResponse } from "../api/types";
import { ActionButton } from "../components/ActionButton";
import { ResourceError } from "../components/ErrorRetry";
import { ProjectSections } from "../components/ProjectSections";
import type { DispatchGate } from "../state/dispatchGate";
import { PolledResource, useResource } from "../state/resource";
import { navigate } from "../state/router";

/** The shared Fleet tab: every registered project in its attention bucket,
 * each opening a project page that carries Plan, Queue, Review and Diff.
 * The web keeps its fuller fleet-wide views (Plan, Review, Squadrons)
 * reachable from here, since the phone bar has no tab for them. Polling is
 * owned by App. */
export function FleetScreen(props: {
  api: ApiClient;
  status: PolledResource<StatusResponse>;
  gate: DispatchGate;
}): React.ReactElement {
  const { api, status, gate } = props;
  const [filter, setFilter] = useState("");
  const state = useResource(status);
  return (
    <div className="screen screen-fleet">
      <div className="screen-header">
        <h1>Fleet</h1>
      </div>
      <div className="fleet-views">
        <ActionButton label="Plan" onClick={() => navigate({ screen: "roadmap" })} title="Open the fleet-wide Plan" />
        <ActionButton label="Review" onClick={() => navigate({ screen: "queue" })} title="Open the fleet-wide Review" />
        <ActionButton label="Bots" onClick={() => navigate({ screen: "bots" })} title="Open Bots" />
        <ActionButton label="Squadrons" onClick={() => navigate({ screen: "squadrons" })} title="Open Squadrons" />
      </div>
      <input
        type="text"
        className="filter-input"
        placeholder="Filter projects"
        aria-label="Filter projects"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {/* With no data ProjectSections shows the blocking error; with data on screen a failed refresh is
          shown here, above the last good projects. */}
      {state.error && state.data && <ResourceError what="Fleet status" reason={state.error} resource={status} />}
      <ProjectSections api={api} gate={gate} resource={status} filter={filter} />
    </div>
  );
}
