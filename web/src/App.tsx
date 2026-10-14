import React, { useEffect, useMemo, useState } from "react";
import { ApiClient, loadStoredToken } from "./api/client";
import type { InboxResponse, ProjectDetail, QueueResponse, StatusResponse } from "./api/types";
import { NavTabs } from "./components/NavTabs";
import { loadCachedSnapshot, saveCachedInbox, saveCachedStatus } from "./state/cache";
import { PolledResource } from "./state/resource";
import { installRouter, navigate, routeSignal } from "./state/router";
import { toastSignal } from "./state/toast";
import { useIsWide } from "./state/useIsWide";
import { AuthScreen } from "./screens/AuthScreen";
import { InboxScreen } from "./screens/InboxScreen";
import { ProjectDetailScreen } from "./screens/ProjectDetailScreen";
import { createQueueLimitSignal, QueueScreen } from "./screens/QueueScreen";
import { StatusScreen } from "./screens/StatusScreen";

// Poll cadences. Status/Inbox are the "glance from my phone" surfaces, so
// they poll briskly; Queue is opened deliberately (the Fleet tab) and polls
// a bit slower since a run's phase doesn't need sub-5s resolution on a
// phone screen the user is actively looking at, not driving automation from.
const STATUS_INTERVAL_MS = 5000;
const INBOX_INTERVAL_MS = 8000;
const QUEUE_INTERVAL_MS = 8000;
const PROJECT_DETAIL_INTERVAL_MS = 10000;

function useRoute() {
  const [route, setRoute] = useState(routeSignal.get());
  useEffect(() => {
    const unsubRouter = installRouter();
    const unsubSignal = routeSignal.subscribe(() => setRoute(routeSignal.get()));
    return () => {
      unsubRouter();
      unsubSignal();
    };
  }, []);
  return route;
}

function useToast() {
  const [message, setMessage] = useState(toastSignal.get());
  useEffect(() => toastSignal.subscribe(() => setMessage(toastSignal.get())), []);
  return message;
}

export function App(): React.ReactElement {
  const [token, setToken] = useState<string>(() => loadStoredToken());
  const route = useRoute();
  const isWide = useIsWide();
  const toast = useToast();

  if (!token) {
    return <AuthScreen onAuthenticated={setToken} />;
  }

  return <AuthenticatedApp token={token} route={route} isWide={isWide} toast={toast} />;
}

function AuthenticatedApp(props: {
  token: string;
  route: ReturnType<typeof routeSignal.get>;
  isWide: boolean;
  toast: string | null;
}): React.ReactElement {
  const { token, route, isWide, toast } = props;
  const api = useMemo(() => new ApiClient(token), [token]);
  const cached = useMemo(() => loadCachedSnapshot(), []);

  const statusResource = useMemo(
    () =>
      new PolledResource<StatusResponse>(() => api.getStatus(), {
        intervalMs: STATUS_INTERVAL_MS,
        initial: cached?.status,
        onSuccess: saveCachedStatus,
      }),
    [api, cached],
  );
  // Status drives the landing screen, so it polls regardless of which tab
  // is open (the single always-on poller the design doc specifies).
  useEffect(() => {
    statusResource.start();
    return () => statusResource.stop();
  }, [statusResource]);

  const inboxResource = useMemo(
    () =>
      new PolledResource<InboxResponse>(() => api.getInbox(), {
        intervalMs: INBOX_INTERVAL_MS,
        initial: cached?.inbox,
        onSuccess: saveCachedInbox,
      }),
    [api, cached],
  );

  const queueLimitSignal = useMemo(() => createQueueLimitSignal(), []);
  const queueResource = useMemo(
    () =>
      new PolledResource<QueueResponse>(() => api.getQueue(queueLimitSignal.get()), {
        intervalMs: QUEUE_INTERVAL_MS,
      }),
    [api, queueLimitSignal],
  );

  const projectName = route.screen === "project" ? route.name : null;
  const projectResource = useMemo(() => {
    if (!projectName) return null;
    return new PolledResource<ProjectDetail>(() => api.getProject(projectName), {
      intervalMs: PROJECT_DETAIL_INTERVAL_MS,
    });
  }, [api, projectName]);

  return (
    <div className={`app-shell${isWide ? " app-shell-wide" : ""}`}>
      <header className="app-header">
        <button type="button" className="brand" aria-label="Commandem home" onClick={() => navigate({ screen: "status" })}>
          Commandem
        </button>
      </header>
      <div className="app-body">
        {isWide && <NavTabs current={route} wide />}
        <main className="app-main">
          {route.screen === "status" && <StatusScreen api={api} resource={statusResource} />}
          {route.screen === "inbox" && <InboxScreen api={api} resource={inboxResource} />}
          {route.screen === "queue" && (
            <QueueScreen api={api} resource={queueResource} limitSignal={queueLimitSignal} />
          )}
          {route.screen === "project" && projectResource && (
            <ProjectDetailScreen api={api} name={route.name} resource={projectResource} />
          )}
        </main>
      </div>
      {!isWide && <NavTabs current={route} wide={false} />}
      {toast && (
        <div className="toast show" role="status">
          {toast}
        </div>
      )}
    </div>
  );
}
