import React, { useEffect, useMemo, useState } from "react";
import { ApiClient, loadStoredToken } from "./api/client";
import type { BridgeResponse, HealthResponse, InboxResponse, ProjectDetail, ProjectDiffResponse, ProjectRow, QueueResponse, StatusResponse } from "./api/types";
import { buildNeedsYouRows } from "./format/needsYou";
import { NavTabs } from "./components/NavTabs";
import { BrandWordmark } from "./components/BrandWordmark";
import { loadCachedSnapshot, saveCachedInbox, saveCachedStatus } from "./state/cache";
import { parsePairingCode } from "./state/pairing";
import { PolledResource } from "./state/resource";
import { EventsStream } from "./state/events";
import { createEventsWatch } from "./state/eventsWatch";
import { pauseWhileHidden } from "./state/poller";
import { installRouter, navigate, routeSignal } from "./state/router";
import { toastSignal } from "./state/toast";
import { useIsWide } from "./state/useIsWide";
import { AuthScreen } from "./screens/AuthScreen";
import { BridgeScreen, createBridgeResource } from "./screens/BridgeScreen";
import { applyServedTheme } from "./state/theme";
import { dispatchGate } from "./state/dispatchGate";
import { ChatScreen } from "./screens/ChatScreen";
import { createProjectDiffResource, DiffScreen } from "./screens/DiffScreen";
import { FleetScreen } from "./screens/FleetScreen";
import { InboxScreen } from "./screens/InboxScreen";
import { PairScreen } from "./screens/PairScreen";
import { ProjectDetailScreen } from "./screens/ProjectDetailScreen";
import { createQueueLimitSignal, QueueScreen } from "./screens/QueueScreen";
import { createRoadmapResource, RoadmapScreen } from "./screens/RoadmapScreen";
import { SettingsScreen } from "./screens/SettingsScreen";
import { ShareScreen } from "./screens/ShareScreen";
import { createSwarmDetailResource, SquadronDetailScreen } from "./screens/SquadronDetailScreen";
import { BotsScreen, createBotsResource } from "./screens/BotsScreen";
import { createSwarmsLimitSignal, createSwarmsResource, SquadronsScreen } from "./screens/SquadronsScreen";

// Poll cadences. Status/Inbox are the "glance from my phone" surfaces, so
// they poll briskly; Queue/Roadmap/Health are opened deliberately (or run
// in the background for a banner) and poll slower since none needs
// sub-5s resolution on a phone screen.
const STATUS_INTERVAL_MS = 5000;
const INBOX_INTERVAL_MS = 8000;
const QUEUE_INTERVAL_MS = 8000;
const PROJECT_DETAIL_INTERVAL_MS = 10000;
const HEALTH_INTERVAL_MS = 15000;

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
  // Captured ONCE at mount, from the URL the page actually loaded with --
  // see state/pairing.ts's doc comment. PairScreen (below) is the one place
  // that consumes it; once it's done (paired or dismissed) this state drops
  // back to null and every later render falls through to the normal
  // token-gated flow, even if the user reloads with the same stale URL
  // (PairScreen always scrubs `/pair?c=...` from the address bar first).
  const [pairingCode, setPairingCode] = useState<string | null>(() =>
    typeof window !== "undefined" ? parsePairingCode(window.location.pathname, window.location.search) : null,
  );
  const route = useRoute();
  const isWide = useIsWide();
  const toast = useToast();

  if (pairingCode) {
    return (
      <PairScreen
        code={pairingCode}
        onPaired={(tok) => {
          setToken(tok);
          setPairingCode(null);
        }}
        onDismiss={() => setPairingCode(null)}
      />
    );
  }

  if (!token) {
    return <AuthScreen onAuthenticated={setToken} />;
  }

  return (
    <AuthenticatedApp
      token={token}
      route={route}
      isWide={isWide}
      toast={toast}
      onSignOut={() => setToken("")}
    />
  );
}

function AuthenticatedApp(props: {
  token: string;
  route: ReturnType<typeof routeSignal.get>;
  isWide: boolean;
  toast: string | null;
  onSignOut: () => void;
}): React.ReactElement {
  const { token, route, isWide, toast, onSignOut } = props;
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
  // Status drives the landing screen AND the Chat project picker, so it
  // polls regardless of which tab is open (the single always-on poller
  // the design doc specifies).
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

  // The inbox poller runs for the whole session (like status) so the tab
  // badge stays current from any screen.
  useEffect(() => {
    inboxResource.start();
    return () => inboxResource.stop();
  }, [inboxResource]);
  // The tab badge counts what the Needs you list shows: attention projects
  // plus inbox items, merged the same way (buildNeedsYouRows).
  const countNeedsYou = () =>
    buildNeedsYouRows(
      statusResource.stateSignal.get().data?.attention ?? [],
      inboxResource.stateSignal.get().data?.items ?? [],
      [],
    ).length;
  const [inboxCount, setInboxCount] = useState(countNeedsYou);
  useEffect(() => {
    const update = () => setInboxCount(countNeedsYou());
    const unsubInbox = inboxResource.stateSignal.subscribe(update);
    const unsubStatus = statusResource.stateSignal.subscribe(update);
    return () => {
      unsubInbox();
      unsubStatus();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inboxResource, statusResource]);

  // The Bridge (the default screen) polls only while it is open; the
  // resource lives here so its last read survives a tab switch.
  const bridgeResource = useMemo((): PolledResource<BridgeResponse> => createBridgeResource(api), [api]);

  // Colors follow the Mac app's active theme (Midnight when none is set).
  // One read per sign-in: a failed read keeps the stylesheet's Midnight.
  useEffect(() => {
    let cancelled = false;
    api
      .getThemes()
      .then((themes) => {
        if (!cancelled) applyServedTheme(themes);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [api]);

  const queueLimitSignal = useMemo(() => createQueueLimitSignal(), []);
  const queueResource = useMemo(
    () =>
      new PolledResource<QueueResponse>(() => api.getQueue(queueLimitSignal.get()), {
        intervalMs: QUEUE_INTERVAL_MS,
      }),
    [api, queueLimitSignal],
  );

  // Live change notifications (behind `commandem web --events`; a server
  // without it answers 404 and this stays silent). A `changed` refetches the
  // matching resource; while the stream is healthy their polls relax to 60s.
  useEffect(() => {
    const stream = new EventsStream({
      watch: createEventsWatch(token),
      targets: {
        bridge: [bridgeResource],
        needs_you: [inboxResource, statusResource],
        lanes: [queueResource],
      },
    });
    stream.start();
    const unsubscribeVisibility = pauseWhileHidden(stream);
    return () => {
      unsubscribeVisibility();
      stream.stop();
    };
  }, [token, bridgeResource, inboxResource, statusResource, queueResource]);

  const roadmapResource = useMemo(() => createRoadmapResource(api), [api]);

  // Health (and this device's own dispatch scope) is cheap and every
  // dispatch-capable screen needs it, so -- like status -- it polls in the
  // background regardless of the active tab, rather than each screen
  // re-deriving "am I allowed to act" from a failed POST.
  const healthResource = useMemo(
    () => new PolledResource<HealthResponse>(() => api.getHealth(), { intervalMs: HEALTH_INTERVAL_MS }),
    [api],
  );
  useEffect(() => {
    healthResource.start();
    return () => healthResource.stop();
  }, [healthResource]);
  const [deviceScope, setDeviceScope] = useState("dispatch");
  // Server-wide dispatch ceiling (started with --allow-dispatch or not) --
  // distinct from deviceScope (this credential's OWN power under that
  // ceiling). Defaults true so a slow first health fetch never hides the
  // Stop-swarm control that a genuinely dispatch-enabled server would
  // show; a disallowed server still refuses the POST and the detail
  // screen surfaces that 403 as plain text either way.
  const [allowDispatch, setAllowDispatch] = useState(true);
  useEffect(
    () =>
      healthResource.stateSignal.subscribe(() => {
        const health = healthResource.stateSignal.get().data;
        if (health?.device_scope) setDeviceScope(health.device_scope);
        if (health) setAllowDispatch(health.allow_dispatch);
      }),
    [healthResource],
  );

  const gate = dispatchGate(allowDispatch, deviceScope);

  const projectName = route.screen === "project" ? route.name : null;
  const projectResource = useMemo(() => {
    if (!projectName) return null;
    return new PolledResource<ProjectDetail>(() => api.getProject(projectName), {
      intervalMs: PROJECT_DETAIL_INTERVAL_MS,
    });
  }, [api, projectName]);

  // The project page's Diff section reads the same per-project diff the
  // full Diff screen does.
  const projectPageDiffResource = useMemo(
    () => (projectName ? createProjectDiffResource(api, projectName) : null),
    [api, projectName],
  );

  const diffProjectName = route.screen === "diff" ? route.project : null;
  const diffResource = useMemo((): PolledResource<ProjectDiffResponse> | null => {
    if (!diffProjectName) return null;
    return createProjectDiffResource(api, diffProjectName);
  }, [api, diffProjectName]);

  // Swarms (S11): the list only polls while the Swarms screen is actually
  // open (lazy, like diffResource above) -- a swarm record read is cheap,
  // but there's no reason to poll it from every other screen.
  const swarmsLimitSignal = useMemo(() => createSwarmsLimitSignal(), []);
  const swarmsResource = useMemo(() => {
    if (route.screen !== "squadrons") return null;
    return createSwarmsResource(api, swarmsLimitSignal);
  }, [api, swarmsLimitSignal, route.screen]);

  const botsResource = useMemo(() => {
    if (route.screen !== "bots") return null;
    return createBotsResource(api);
  }, [api, route.screen]);

  const swarmID = route.screen === "squadron" ? route.id : null;
  const swarmDetailResource = useMemo(() => {
    if (!swarmID) return null;
    return createSwarmDetailResource(api, swarmID);
  }, [api, swarmID]);

  // The Chat project picker needs the flat project list; derived from the
  // SAME status resource everything else already polls (no new fetch).
  // A plain useMemo only recomputes on resource IDENTITY change, so this
  // subscribes directly to pick up each new status snapshot as it lands.
  function flattenProjects(data: StatusResponse | null): ProjectRow[] {
    if (!data) return [];
    return [...(data.attention ?? []), ...(data.active ?? []), ...(data.idle ?? [])];
  }
  const [projects, setProjects] = useState<ProjectRow[]>(() =>
    flattenProjects(statusResource.stateSignal.get().data),
  );
  const [projectsError, setProjectsError] = useState<string | null>(() => statusResource.stateSignal.get().error);
  useEffect(
    () =>
      statusResource.stateSignal.subscribe(() => {
        const s = statusResource.stateSignal.get();
        setProjects(flattenProjects(s.data));
        setProjectsError(s.error);
      }),
    [statusResource],
  );

  // A chat thread is a full-height column with a pinned composer: the bottom
  // tab bar would sit on top of the composer, so it is hidden on that route.
  const inChatThread = route.screen === "chat" && "session" in route;

  return (
    <div className={`app-shell${isWide ? " app-shell-wide" : ""}${inChatThread ? " app-shell-chat" : ""}`}>
      <header className="app-header">
        <button type="button" className="brand" aria-label="Commandem home" onClick={() => navigate({ screen: "status" })}>
          <BrandWordmark />
        </button>
        <button
          type="button"
          className={`header-settings${route.screen === "settings" ? " header-settings-active" : ""}`}
          aria-label="Settings"
          aria-current={route.screen === "settings" ? "page" : undefined}
          onClick={() => navigate({ screen: "settings" })}
        >
          <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
            <circle cx="12" cy="12" r="3" />
            <path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" />
          </svg>
        </button>
      </header>
      <div className="app-body">
        {isWide && <NavTabs current={route} wide inboxCount={inboxCount} />}
        <main className="app-main">
          {route.screen === "status" && (
            <BridgeScreen api={api} gate={gate} bridge={bridgeResource} status={statusResource} />
          )}
          {route.screen === "fleet" && <FleetScreen api={api} status={statusResource} gate={gate} />}
          {route.screen === "inbox" && <InboxScreen api={api} resource={inboxResource} status={statusResource} queue={queueResource} gate={gate} />}
          {route.screen === "queue" && (
            <QueueScreen
              api={api}
              resource={queueResource}
              limitSignal={queueLimitSignal}
              deviceScope={deviceScope}
              allowDispatch={allowDispatch}
            />
          )}
          {route.screen === "project" && projectResource && projectPageDiffResource && (
            <ProjectDetailScreen
              api={api}
              name={route.name}
              resource={projectResource}
              gate={gate}
              roadmap={roadmapResource}
              queue={queueResource}
              inbox={inboxResource}
              diff={projectPageDiffResource}
            />
          )}
          {route.screen === "diff" && diffResource && <DiffScreen project={route.project} resource={diffResource} />}
          {route.screen === "squadrons" && swarmsResource && (
            <SquadronsScreen resource={swarmsResource} limitSignal={swarmsLimitSignal} />
          )}
          {route.screen === "bots" && botsResource && <BotsScreen resource={botsResource} />}
          {route.screen === "squadron" && swarmDetailResource && (
            <SquadronDetailScreen
              api={api}
              id={route.id}
              resource={swarmDetailResource}
              allowDispatch={allowDispatch}
              deviceScope={deviceScope}
            />
          )}
          {route.screen === "chat" && (
            <ChatScreen api={api} route={route} projects={projects} deviceScope={deviceScope} allowDispatch={allowDispatch} projectsError={projectsError} onRetryProjects={() => statusResource.refreshNow()} />
          )}
          {route.screen === "roadmap" && <RoadmapScreen resource={roadmapResource} />}
          {route.screen === "settings" && <SettingsScreen api={api} onSignOut={onSignOut} />}
          {route.screen === "share" && <ShareScreen api={api} route={route} projects={projects} />}
        </main>
      </div>
      {!isWide && !inChatThread && <NavTabs current={route} wide={false} inboxCount={inboxCount} />}
      {toast && (
        <div className="toast show" role="status">
          {toast}
        </div>
      )}
    </div>
  );
}
