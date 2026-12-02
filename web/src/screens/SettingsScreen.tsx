import React, { useEffect, useState } from "react";
import { loadConfirmFull, saveConfirmFull } from "../state/chatModeStore";
import { ApiClient, ApiError, clearStoredToken } from "../api/client";
import type { HealthResponse, PairDevicesResponse } from "../api/types";
import { ErrorRetry } from "../components/ErrorRetry";
import { ConnectivityDiagnostics } from "../components/ConnectivityDiagnostics";
import { urlBase64ToUint8Array } from "../format/push";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { showToast } from "../state/toast";

const DEVICES_INTERVAL_MS = 30000;
const HEALTH_INTERVAL_MS = 30000;

/** The scope/health banner, paired-device roster, PWA install affordance,
 * and Web Push opt-in -- docs/design-web-client.md section 2.10 + P3's
 * push/install scope. `onSignOut` lets the parent drop back to the auth
 * screen after a self-unpair (the stored token is now dead). */
export function SettingsScreen(props: {
  api: ApiClient;
  onSignOut: () => void;
  /** Test seams: inject the polled resources instead of creating them. */
  healthResource?: PolledResource<HealthResponse>;
  devicesResource?: PolledResource<PairDevicesResponse>;
}): React.ReactElement {
  const { api, onSignOut } = props;
  const ownHealth = React.useMemo(
    () => new PolledResource<HealthResponse>(() => api.getHealth(), { intervalMs: HEALTH_INTERVAL_MS }),
    [api],
  );
  const ownDevices = React.useMemo(
    () => new PolledResource<PairDevicesResponse>(() => api.getPairDevices(), { intervalMs: DEVICES_INTERVAL_MS }),
    [api],
  );
  const healthResource = props.healthResource ?? ownHealth;
  const devicesResource = props.devicesResource ?? ownDevices;
  useResourceLifecycle(healthResource);
  useResourceLifecycle(devicesResource);
  const health = useResource(healthResource);
  const devices = useResource(devicesResource);

  async function handleUnpair() {
    try {
      await api.unpairCurrent();
    } catch {
      // best-effort: even if the server call fails (already revoked,
      // network blip), dropping the local token is still the right move --
      // it can no longer be trusted to work.
    }
    clearStoredToken();
    showToast("This device has been unpaired");
    onSignOut();
  }

  return (
    <div className="screen screen-settings">
      <div className="screen-header">
        <h1>Settings</h1>
      </div>

      <section className="section">
        <h2 className="subsection-header">This device</h2>
        {health.data ? (
          <div className="settings-row">
            <span>
              {health.data.device_scope === "dispatch"
                ? "Can approve, send chat messages, and stop runs."
                : "Read-only: can view status but cannot dispatch actions."}
            </span>
            {!health.data.allow_dispatch && (
              <p className="muted">
                Dispatch is off server-wide (the Mac was started without --allow-dispatch); no device can act
                until that changes.
              </p>
            )}
          </div>
        ) : health.error ? (
          <ErrorRetry what="This device's permissions" reason={health.error} onRetry={() => healthResource.refreshNow()} />
        ) : (
          <div className="loading" role="status" aria-label="Checking this device's permissions">
            Checking...
          </div>
        )}
        <button type="button" className="btn btn-danger settings-unpair" onClick={() => void handleUnpair()}>
          Unpair this device
        </button>
      </section>

      <FullAccessConfirmSetting />

      <section className="section">
        <h2 className="subsection-header">Paired devices</h2>
        {!devices.data && devices.error ? (
          <ErrorRetry what="The paired devices" reason={devices.error} onRetry={() => devicesResource.refreshNow()} />
        ) : !devices.data ? (
          <div className="loading" role="status" aria-label="Checking paired devices">
            Checking...
          </div>
        ) : (devices.data.devices ?? []).length === 0 ? (
          <div className="empty-state">No other devices paired.</div>
        ) : (
          (devices.data.devices ?? []).map((d) => (
            <div key={d.name} className="settings-row">
              <span className="settings-device-name">{d.name}</span>
              <span className="muted">{d.scope === "dispatch" ? "Can dispatch" : "Read-only"}</span>
            </div>
          ))
        )}
      </section>

      <InstallSection />
      <PushSection api={api} />

      <section className="section">
        <h2 className="subsection-header">Connection diagnostics</h2>
        <ConnectivityDiagnostics />
      </section>
    </div>
  );
}

// ---- PWA install ------------------------------------------------------

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

function InstallSection(): React.ReactElement {
  const [deferred, setDeferred] = useState<BeforeInstallPromptEvent | null>(null);
  const [installed, setInstalled] = useState(false);

  useEffect(() => {
    const onPrompt = (e: Event) => {
      e.preventDefault();
      setDeferred(e as BeforeInstallPromptEvent);
    };
    const onInstalled = () => setInstalled(true);
    window.addEventListener("beforeinstallprompt", onPrompt);
    window.addEventListener("appinstalled", onInstalled);
    return () => {
      window.removeEventListener("beforeinstallprompt", onPrompt);
      window.removeEventListener("appinstalled", onInstalled);
    };
  }, []);

  return (
    <section className="section">
      <h2 className="subsection-header">Install</h2>
      {installed ? (
        <p className="muted">Commandem is installed on this device.</p>
      ) : deferred ? (
        <button
          type="button"
          className="btn btn-primary"
          onClick={() => {
            void deferred.prompt();
            void deferred.userChoice.then(() => setDeferred(null));
          }}
        >
          Install Commandem
        </button>
      ) : (
        <p className="muted">
          On iPhone/iPad: tap Share, then "Add to Home Screen". On Android/desktop Chrome, an install prompt
          appears here once the browser decides the page qualifies.
        </p>
      )}
    </section>
  );
}

// ---- Web Push -----------------------------------------------------------

function PushSection(props: { api: ApiClient }): React.ReactElement {
  const { api } = props;
  const [supported] = useState(() => typeof window !== "undefined" && "serviceWorker" in navigator && "PushManager" in window);
  const [subscribed, setSubscribed] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!supported) return;
    let cancelled = false;
    navigator.serviceWorker.ready
      .then((reg) => reg.pushManager.getSubscription())
      .then((sub) => {
        if (!cancelled) setSubscribed(!!sub);
      })
      .catch(() => {
        if (!cancelled) setSubscribed(false);
      });
    return () => {
      cancelled = true;
    };
  }, [supported]);

  async function subscribe() {
    setBusy(true);
    try {
      const { key } = await api.getPushKey();
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        // Cast: TS's DOM lib types BufferSource's ArrayBufferView as
        // generic over ArrayBuffer specifically (excluding the
        // SharedArrayBuffer-backed case a plain `Uint8Array` type covers
        // in the abstract) -- the real Uint8Array this helper constructs
        // is always backed by a fresh, non-shared ArrayBuffer, so this is
        // a type-system gap, not an actual runtime concern.
        applicationServerKey: urlBase64ToUint8Array(key) as BufferSource,
      });
      await api.pushSubscribe(sub.toJSON());
      setSubscribed(true);
      showToast("Notifications turned on");
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Could not turn on notifications");
    } finally {
      setBusy(false);
    }
  }

  async function unsubscribe() {
    setBusy(true);
    try {
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.getSubscription();
      if (sub) {
        await api.pushUnsubscribe(sub.endpoint);
        await sub.unsubscribe();
      }
      setSubscribed(false);
      showToast("Notifications turned off");
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Could not turn off notifications");
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="section">
      <h2 className="subsection-header">Notifications</h2>
      {!supported ? (
        <p className="muted">This browser does not support Web Push.</p>
      ) : (
        <button
          type="button"
          className={`btn ${subscribed ? "btn-secondary" : "btn-primary"}`}
          disabled={busy || subscribed === null}
          onClick={() => void (subscribed ? unsubscribe() : subscribe())}
        >
          {subscribed ? "Turn off notifications" : "Turn on notifications"}
        </button>
      )}
    </section>
  );
}

/** "Confirm before switching to Full access": an opt-in check on this
 * browser, off by default (owner decision 2026-11-24). When on, the chat
 * Access picker asks before Full; when off, it switches without a dialog. */
export function FullAccessConfirmSetting(): React.ReactElement {
  const [on, setOn] = React.useState(() => loadConfirmFull());
  return (
    <section className="section">
      <h2 className="subsection-header">Chat access</h2>
      <label className="settings-check">
        <input
          type="checkbox"
          checked={on}
          onChange={(e) => {
            saveConfirmFull(e.target.checked);
            setOn(e.target.checked);
          }}
        />
        <span>Confirm before switching to Full access</span>
      </label>
      <p className="muted">
        Off unless you turn it on. In Full, agents on your Mac run commands and change files without asking. This
        setting is kept in this browser only.
      </p>
    </section>
  );
}
