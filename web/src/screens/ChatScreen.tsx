import React, { useEffect, useMemo, useRef, useState } from "react";
import { AccessModePicker } from "../components/AccessModePicker";
import { chatTurnBody, effectiveMode, resolveModeChange, type ChatMode } from "../format/chatMode";
import { loadChatMode, loadConfirmFull, loadSessionAgent, saveChatMode, saveSessionAgent } from "../state/chatModeStore";
import { ApiClient, ApiError } from "../api/client";
import type { ProjectRow, SessionsResponse } from "../api/types";
import { ChatMessageBubble } from "../components/ChatMessageBubble";
import { StalenessLabel } from "../components/StalenessLabel";
import { continueProjects, newestSession } from "../format/chatEntry";
import { formatAge } from "../format/labels";
import { showToast } from "../state/toast";
import {
  appendStreamingDelta as reduceAppendDelta,
  applyPrivacyLabel,
  applyStreamingActivity,
  ensureMessageIds,
  finishStreamingRequest,
  finalizeAssistantMessage as reduceFinalize,
  type LiveChatMessage,
} from "../state/chatReducer";
import { classifyChatFailure, describeChatFailure, dispatchGate, DISPATCH_GATE_MESSAGES } from "../state/dispatchGate";
import { ErrorRetry } from "../components/ErrorRetry";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { loadTranscript, resyncMessages } from "../state/chatLoad";
import { shouldLoadHistory } from "../state/chatSession";
import { NEW_CHAT_SESSION, navigate, type Route } from "../state/router";

type ChatRoute = Extract<Route, { screen: "chat" }>;


const SESSIONS_INTERVAL_MS = 10000;

export function ChatScreen(props: {
  api: ApiClient;
  route: ChatRoute;
  projects: ProjectRow[];
  deviceScope: string;
  allowDispatch?: boolean;
  /** Why the project list could not be read, and how to read it again. A
   * failed read is shown as an error, never as "No projects match". */
  projectsError?: string | null;
  /** Required: a Try again that does nothing is worse than none (web audit item 2). */
  onRetryProjects: () => void;
}): React.ReactElement {
  const { api, route, projects, deviceScope, allowDispatch = true } = props;
  if (!("project" in route)) {
    return (
      <ChatProjectPicker api={api} projects={projects} error={props.projectsError} onRetry={props.onRetryProjects} />
    );
  }
  if (!("session" in route)) {
    return <ChatSessionList key={route.project} api={api} project={route.project} />;
  }
  return (
    <ChatTranscript
      key={route.project}
      api={api}
      project={route.project}
      initialSession={route.session}
      deviceScope={deviceScope}
      allowDispatch={allowDispatch}
    />
  );
}

// ---- Project picker (no project chosen yet) -------------------------------

function ChatProjectPicker(props: {
  api: ApiClient;
  projects: ProjectRow[];
  error?: string | null;
  onRetry?: () => void;
}): React.ReactElement {
  const { api } = props;
  const [filter, setFilter] = useState("");
  const [opening, setOpening] = useState<string | null>(null);
  const q = filter.trim().toLowerCase();
  const filtered = props.projects.filter((p) => !q || p.name.toLowerCase().includes(q));
  const cont = q ? [] : continueProjects(props.projects);

  // One tap: open the project's newest session straight into the composer, or
  // a new chat when it has none (iOS MobileChatEntry). A failed lookup falls
  // back to the project's session list rather than stranding the tap.
  async function openNewest(project: string) {
    setOpening(project);
    try {
      const resp = await api.getSessions(project);
      const newest = newestSession(resp.sessions ?? []);
      if (newest) {
        saveSessionAgent(project, newest.id, newest.provider);
        navigate({ screen: "chat", project, session: newest.id });
      } else {
        navigate({ screen: "chat", project, session: NEW_CHAT_SESSION });
      }
    } catch (err) {
      showToast(err instanceof ApiError ? err.message : "Could not load sessions");
      navigate({ screen: "chat", project });
    } finally {
      setOpening(null);
    }
  }

  return (
    <div className="screen screen-chat">
      <div className="screen-header">
        <h1>Chats</h1>
      </div>
      {cont.length > 0 && (
        <section className="section chat-continue">
          <h2 className="subsection-header">Continue</h2>
          {cont.map((p) => (
            <button
              key={p.name}
              type="button"
              className="chat-project-row"
              disabled={opening === p.name}
              aria-label={`Continue chat in ${p.name}`}
              onClick={() => void openNewest(p.name)}
            >
              {p.name}
            </button>
          ))}
        </section>
      )}
      <h2 className="subsection-header">All projects</h2>
      <input
        type="text"
        className="filter-input"
        placeholder="Filter projects"
        aria-label="Filter projects"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {props.projects.length === 0 && props.error ? (
        props.onRetry ? (
          <ErrorRetry what="The project list" reason={props.error} onRetry={props.onRetry} />
        ) : (
          <div className="dash-error" role="alert">
            The project list could not be read: {props.error.replace(/\.+$/, "")}.
          </div>
        )
      ) : filtered.length === 0 ? (
        <div className="empty-state">No projects match.</div>
      ) : (
        filtered.map((p) => (
          <button
            key={p.name}
            type="button"
            className="chat-project-row"
            onClick={() => navigate({ screen: "chat", project: p.name })}
          >
            {p.name}
          </button>
        ))
      )}
    </div>
  );
}

// ---- Session list for one project -----------------------------------------

function ChatSessionList(props: { api: ApiClient; project: string }): React.ReactElement {
  const { api, project } = props;
  const resource = useMemo(
    () =>
      new PolledResource<SessionsResponse>(() => api.getSessions(project), {
        intervalMs: SESSIONS_INTERVAL_MS,
      }),
    [api, project],
  );
  useResourceLifecycle(resource);
  const state = useResource(resource);
  const sessions = state.data?.sessions ?? [];

  return (
    <div className="screen screen-chat">
      <div className="screen-header">
        <button type="button" className="back-btn" aria-label="Back to Chat projects" onClick={() => navigate({ screen: "chat" })}>
          &larr; Back
        </button>
        <StalenessLabel generatedAt={state.fetchedAt ?? undefined} stale={state.stale} />
      </div>
      <h1>{project}</h1>
      <button
        type="button"
        className="btn btn-primary chat-new-session"
        onClick={() => navigate({ screen: "chat", project, session: NEW_CHAT_SESSION })}
      >
        Start a new chat
      </button>
      {state.loading && !state.data ? (
        <div className="loading" role="status" aria-label="Loading sessions">
          Loading...
        </div>
      ) : sessions.length === 0 ? (
        <div className="empty-state">No chat sessions yet for this project.</div>
      ) : (
        sessions.map((s) => (
          <button
            key={s.id}
            type="button"
            className="chat-session-row"
            onClick={() => {
              saveSessionAgent(project, s.id, s.provider);
              navigate({ screen: "chat", project, session: s.id });
            }}
          >
            <span className="chat-session-title">{s.title || "(untitled session)"}</span>
            <span className="chat-session-meta">
              {s.provider} &middot; {s.messages} message{s.messages === 1 ? "" : "s"}
              {s.last_activity ? ` · ${formatAge(s.last_activity)}` : ""}
            </span>
          </button>
        ))
      )}
    </div>
  );
}

// ---- Transcript + compose ---------------------------------------------------

/** Generates a per-turn idempotency key (design doc section 2.5: "the
 * client sends a stable idempotency_key per turn attempt -- the SAME key
 * on a retry"). crypto.randomUUID() is available in every browser this
 * PWA targets (secure context, which `commandem web` requires anyway for
 * installability). */
function newIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) return crypto.randomUUID();
  return `turn-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

/** window.confirm, kept behind one name so the Full confirmation is the
 * browser's own modal (no inline script or style, content-policy safe). */
/** The agent a web turn runs on when none is named (the server default). */
const DEFAULT_CHAT_AGENT = "claude";

function confirmInBrowser(message: string): boolean {
  return typeof window !== "undefined" && typeof window.confirm === "function" ? window.confirm(message) : false;
}

function ChatTranscript(props: {
  api: ApiClient;
  project: string;
  initialSession: string;
  deviceScope: string;
  allowDispatch: boolean;
}): React.ReactElement {
  const { api, project, initialSession, deviceScope, allowDispatch } = props;
  const isNew = initialSession === NEW_CHAT_SESSION;
  const [resumeId, setResumeId] = useState(isNew ? "" : initialSession);
  const [messages, setMessagesRaw] = useState<LiveChatMessage[]>([]);
  // Every write goes through ensureMessageIds so a row's React key follows
  // the message itself (stable across streaming -> final), never its index.
  const setMessages = (u: LiveChatMessage[] | ((prev: LiveChatMessage[]) => LiveChatMessage[])) =>
    setMessagesRaw((prev) => ensureMessageIds(typeof u === "function" ? u(prev) : u));
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [loadingHistory, setLoadingHistory] = useState(!isNew);
  const [error, setError] = useState<string | null>(null);
  // A failed transcript read, kept apart from send errors so it can offer Try again (web audit item 5).
  const [loadError, setLoadError] = useState<string | null>(null);
  const [loadTick, setLoadTick] = useState(0);
  const [lastSendKey, setLastSendKey] = useState<string | null>(null);
  const streamingTextRef = useRef("");
  // Session id this view created itself (from a `session` event); its URL
  // update must not trigger a history fetch.
  const ownSessionRef = useRef("");
  const abortRef = useRef<AbortController | null>(null);
  const requestCounterRef = useRef(0);
  const activeRequestRef = useRef<string | null>(null);
  const gate = dispatchGate(allowDispatch, deviceScope);
  const canDispatch = gate === "ok";
  // Access mode, remembered per chat. The agent is the listed session's
  // provider when this chat was opened from the list, else the server's
  // default agent. A stored mode the agent cannot honor falls back to Ask.
  const agent = useMemo(
    () => (isNew ? null : loadSessionAgent(project, initialSession)) ?? DEFAULT_CHAT_AGENT,
    [project, initialSession, isNew],
  );
  const [mode, setMode] = useState<ChatMode>(() => effectiveMode(loadChatMode(project, initialSession), agent));
  function changeMode(requested: string) {
    const next = resolveModeChange(mode, requested, agent, { confirmFull: loadConfirmFull(), confirm: confirmInBrowser });
    if (next === mode) return;
    setMode(next);
    saveChatMode(project, resumeId || initialSession, next);
  }

  // Keep the newest message in view as the transcript grows or streams.
  useEffect(() => {
    bottomRef.current?.scrollIntoView?.({ block: "end" });
  }, [messages, sending]);

  useEffect(() => {
    if (!shouldLoadHistory(initialSession, ownSessionRef.current)) {
      setLoadingHistory(false);
      return;
    }
    let cancelled = false;
    setLoadingHistory(true);
    setLoadError(null);
    void loadTranscript(api, project, initialSession).then((result) => {
      if (cancelled) return;
      if ("error" in result) setLoadError(result.error);
      else setMessages(result.messages);
      setLoadingHistory(false);
    });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, project, initialSession, isNew, loadTick]);

  useEffect(() => () => {
    activeRequestRef.current = null;
    abortRef.current?.abort();
  }, []);

  function appendStreamingDelta(text: string, requestID: string) {
    streamingTextRef.current += text;
    const accumulated = streamingTextRef.current;
    setMessages((prev) => reduceAppendDelta(prev, accumulated, requestID));
  }

  function finalizeAssistantMessage(text: string, requestID: string) {
    streamingTextRef.current = "";
    setMessages((prev) => reduceFinalize(prev, text, requestID));
  }

  function finishRequest(requestID: string) {
    if (activeRequestRef.current === requestID) activeRequestRef.current = null;
    setMessages((prev) => finishStreamingRequest(prev, requestID));
  }

  function stop() {
    abortRef.current?.abort();
  }

  async function send(text: string, key?: string) {
    const trimmed = text.trim();
    if (!trimmed || sending) return;
    if (gate !== "ok") {
      setError(DISPATCH_GATE_MESSAGES[gate]);
      return;
    }
    const isRetry = key !== undefined;
    const idempotencyKey = key ?? newIdempotencyKey();
    setLastSendKey(idempotencyKey);
    setError(null);
    setSending(true);
    if (!isRetry) setDraft("");
    const requestID = String(++requestCounterRef.current);
    activeRequestRef.current = requestID;
    streamingTextRef.current = "";
    // A retry re-sends the bubble already on screen: re-tag it for this
    // request instead of appending a second copy of the same message.
    setMessages((prev) => {
      const last = prev[prev.length - 1];
      if (isRetry && last?.role === "user" && last.text === trimmed) {
        return [...prev.slice(0, -1), { ...last, clientRequest: requestID }];
      }
      return [...prev, { role: "user", text: trimmed, clientRequest: requestID }];
    });
    const controller = new AbortController();
    abortRef.current = controller;
    try {
      await api.streamChat(
        chatTurnBody({ project, resume: resumeId, message: trimmed, idempotencyKey, mode, agent }),
        (event) => {
          if (activeRequestRef.current !== requestID) return;
          const kind = typeof event.event === "string" ? event.event : "";
          const hasOmission = typeof event.earlierSteps === "number" && event.earlierSteps > 0;
          // Text events first establish their own message. Terminal metadata
          // must be applied before request ownership is released.
          if (hasOmission && kind !== "thinking" && kind !== "tool" && kind !== "tool_result" &&
              kind !== "delta" && kind !== "message" && kind !== "assistant") {
            setMessages((prev) => applyStreamingActivity(prev, event, requestID));
          }
          switch (kind) {
            case "thinking":
            case "tool":
            case "tool_result":
              setMessages((prev) => applyStreamingActivity(prev, event, requestID));
              break;
            case "delta":
              if (typeof event.text === "string") {
                appendStreamingDelta(event.text, requestID);
                if (hasOmission) setMessages((prev) => applyStreamingActivity(prev, event, requestID));
              }
              break;
            case "message":
            case "assistant":
              if (event.role === "assistant" && typeof event.text === "string") {
                finalizeAssistantMessage(event.text, requestID);
                if (hasOmission) setMessages((prev) => applyStreamingActivity(prev, event, requestID));
              }
              break;
            case "session":
              if (typeof event.session_id === "string" && event.session_id) {
                ownSessionRef.current = event.session_id;
                setResumeId(event.session_id);
                // The chat now has its own id: its mode and agent follow it.
                saveChatMode(project, event.session_id, mode);
                saveSessionAgent(project, event.session_id, agent);
                // Silent URL reconciliation for shareability -- does not
                // remount ChatTranscript (its parent keys it by PROJECT
                // only, see ChatScreen), so an in-flight stream is
                // untouched.
                if (isNew) navigate({ screen: "chat", project, session: event.session_id });
              }
              break;
            case "notice":
              // Only a privacy label is shown, as one chip on the sent
              // message. Every other notice stays ignored, as before.
              if (event.privacy_label) {
                setMessages((prev) => applyPrivacyLabel(prev, event, requestID));
              }
              break;
            case "result":
              finishRequest(requestID);
              break;
            case "error":
              finishRequest(requestID);
              setError(typeof event.message === "string" ? event.message : "The agent reported an error.");
              break;
            default:
              break; // forward-compatible: every other event type is ignored, not fatal
          }
        },
        controller.signal,
      );
    } catch (err) {
      if (controller.signal.aborted) {
        // The user pressed Stop: not an error. The server cancels the agent
        // when the request closes.
        setError(null);
      } else {
        const status = err instanceof ApiError ? err.status : undefined;
        const kind = classifyChatFailure(status, err instanceof ApiError ? err.message : "");
        setError(describeChatFailure(kind, err instanceof ApiError ? err.message : ""));
        if (kind === "duplicate" && resumeId) {
          // The server already ran this attempt: show what it produced.
          void resyncMessages(api, project, resumeId).then((r) => {
            if (r.messages) setMessages(r.messages);
            if (r.warning) showToast(r.warning);
          });
        }
      }
    } finally {
      const ownsLatestRequest = activeRequestRef.current === requestID || activeRequestRef.current === null;
      finishRequest(requestID); // EOF/network failure is terminal too.
      if (ownsLatestRequest) {
        setSending(false);
        abortRef.current = null;
      }
    }
  }

  return (
    <div className="screen screen-chat screen-chat-transcript">
      <div className="screen-header">
        <button
          type="button"
          className="back-btn"
          aria-label="Back to sessions"
          onClick={() => navigate({ screen: "chat", project })}
        >
          &larr; Back
        </button>
        <span className="chat-transcript-project">{project}</span>
      </div>
      {gate !== "ok" && <div className="banner banner-info">{DISPATCH_GATE_MESSAGES[gate]}</div>}
      {error && (
        <div className="banner banner-error">
          {error}
          {lastSendKey && (
            <button
              type="button"
              className="btn btn-secondary chat-retry"
              onClick={() => {
                const lastUser = [...messages].reverse().find((m) => m.role === "user");
                const text = lastUser?.text ?? "";
                if (text) void send(text, lastSendKey);
              }}
            >
              Retry
            </button>
          )}
        </div>
      )}
      <div className="chat-transcript">
        {loadingHistory ? (
          <div className="loading" role="status" aria-label="Loading the conversation">
            Loading...
          </div>
        ) : messages.length === 0 && loadError ? (
          <ErrorRetry what="This chat" reason={loadError} onRetry={() => setLoadTick((n) => n + 1)} />
        ) : messages.length === 0 ? (
          <div className="empty-state">{isNew ? "Say something to start." : "No messages yet."}</div>
        ) : (
          messages.map((m, i) => (
            <ChatMessageBubble
              key={m.id ?? i}
              message={m}
              onSendOption={canDispatch ? (text) => void send(text) : undefined}
              optionsDisabled={sending}
            />
          ))
        )}
        {sending && (
          <div className="chat-typing" role="status" aria-label="The agent is responding">
            &hellip;
          </div>
        )}
        <div ref={bottomRef} />
      </div>
      <form
        className="chat-compose"
        onSubmit={(e) => {
          e.preventDefault();
          void send(draft);
        }}
      >
        <AccessModePicker agent={agent} mode={mode} disabled={!canDispatch || sending} onChange={changeMode} />
        <label htmlFor="chat-compose-input" className="sr-only">
          Message
        </label>
        <textarea
          id="chat-compose-input"
          value={draft}
          disabled={!canDispatch}
          placeholder={canDispatch ? "Message..." : gate === "server_off" ? "Dispatch is off" : "Read-only device"}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void send(draft);
            }
          }}
        />
        {sending ? (
          <button type="button" className="btn btn-danger chat-stop" aria-label="Stop the agent" onClick={stop}>
            Stop
          </button>
        ) : (
          <button type="submit" className="btn btn-primary" disabled={!canDispatch || !draft.trim()}>
            Send
          </button>
        )}
      </form>
    </div>
  );
}
