import React, { useEffect, useMemo, useRef, useState } from "react";
import { ApiClient, ApiError } from "../api/client";
import type { ProjectRow, SessionsResponse } from "../api/types";
import { ChatMessageBubble } from "../components/ChatMessageBubble";
import { StalenessLabel } from "../components/StalenessLabel";
import { formatAge } from "../format/labels";
import {
  appendStreamingDelta as reduceAppendDelta,
  applyStreamingActivity,
  finishStreamingRequest,
  finalizeAssistantMessage as reduceFinalize,
  type LiveChatMessage,
} from "../state/chatReducer";
import { PolledResource, useResource, useResourceLifecycle } from "../state/resource";
import { NEW_CHAT_SESSION, navigate, type Route } from "../state/router";

type ChatRoute = Extract<Route, { screen: "chat" }>;


const SESSIONS_INTERVAL_MS = 10000;

export function ChatScreen(props: {
  api: ApiClient;
  route: ChatRoute;
  projects: ProjectRow[];
  deviceScope: string;
}): React.ReactElement {
  const { api, route, projects, deviceScope } = props;
  if (!("project" in route)) {
    return <ChatProjectPicker projects={projects} />;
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
    />
  );
}

// ---- Project picker (no project chosen yet) -------------------------------

function ChatProjectPicker(props: { projects: ProjectRow[] }): React.ReactElement {
  const [filter, setFilter] = useState("");
  const q = filter.trim().toLowerCase();
  const filtered = props.projects.filter((p) => !q || p.name.toLowerCase().includes(q));
  return (
    <div className="screen screen-chat">
      <div className="screen-header">
        <h1>Chat</h1>
      </div>
      <input
        type="text"
        className="filter-input"
        placeholder="Filter projects"
        aria-label="Filter projects"
        value={filter}
        onChange={(e) => setFilter(e.target.value)}
      />
      {filtered.length === 0 ? (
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
            onClick={() => navigate({ screen: "chat", project, session: s.id })}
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

function ChatTranscript(props: {
  api: ApiClient;
  project: string;
  initialSession: string;
  deviceScope: string;
}): React.ReactElement {
  const { api, project, initialSession, deviceScope } = props;
  const isNew = initialSession === NEW_CHAT_SESSION;
  const [resumeId, setResumeId] = useState(isNew ? "" : initialSession);
  const [messages, setMessages] = useState<LiveChatMessage[]>([]);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [loadingHistory, setLoadingHistory] = useState(!isNew);
  const [error, setError] = useState<string | null>(null);
  const [lastSendKey, setLastSendKey] = useState<string | null>(null);
  const streamingTextRef = useRef("");
  const abortRef = useRef<AbortController | null>(null);
  const requestCounterRef = useRef(0);
  const activeRequestRef = useRef<string | null>(null);
  const canDispatch = deviceScope === "dispatch";

  useEffect(() => {
    if (isNew) return;
    let cancelled = false;
    setLoadingHistory(true);
    api
      .getSessionMessages(project, initialSession)
      .then((resp) => {
        if (!cancelled) setMessages(resp.messages ?? []);
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof ApiError ? err.message : "Could not load this session.");
      })
      .finally(() => {
        if (!cancelled) setLoadingHistory(false);
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [api, project, initialSession, isNew]);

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

  async function send(text: string, key?: string) {
    const trimmed = text.trim();
    if (!trimmed || sending) return;
    if (!canDispatch) {
      setError("This device is read-only (scope=read). Send from your Mac or iPhone, or re-pair with dispatch scope.");
      return;
    }
    const idempotencyKey = key ?? newIdempotencyKey();
    setLastSendKey(idempotencyKey);
    setError(null);
    setSending(true);
    setDraft("");
    const requestID = String(++requestCounterRef.current);
    activeRequestRef.current = requestID;
    streamingTextRef.current = "";
    setMessages((prev) => [...prev, { role: "user", text: trimmed, clientRequest: requestID }]);
    const controller = new AbortController();
    abortRef.current = controller;
    try {
      await api.streamChat(
        { project, resume: resumeId, message: trimmed, idempotency_key: idempotencyKey },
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
                setResumeId(event.session_id);
                // Silent URL reconciliation for shareability -- does not
                // remount ChatTranscript (its parent keys it by PROJECT
                // only, see ChatScreen), so an in-flight stream is
                // untouched.
                if (isNew) navigate({ screen: "chat", project, session: event.session_id });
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
      if (err instanceof ApiError && err.status === 409) {
        // duplicate idempotency key -- a retry of a turn already in flight
        // elsewhere; not a user-facing error.
      } else {
        setError(err instanceof ApiError ? err.message : "Lost the connection mid-turn.");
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
      {!canDispatch && (
        <div className="banner banner-info">
          This device is read-only (scope=read). Approve/send from your Mac or iPhone, or re-pair this device
          with dispatch scope.
        </div>
      )}
      {error && (
        <div className="banner banner-error">
          {error}
          {lastSendKey && (
            <button
              type="button"
              className="btn btn-secondary chat-retry"
              onClick={() => {
                const text = messages[messages.length - 1]?.role === "user" ? messages[messages.length - 1].text : "";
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
        ) : messages.length === 0 ? (
          <div className="empty-state">{isNew ? "Say something to start." : "No messages yet."}</div>
        ) : (
          messages.map((m, i) => (
            <ChatMessageBubble
              key={i}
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
      </div>
      <form
        className="chat-compose"
        onSubmit={(e) => {
          e.preventDefault();
          void send(draft);
        }}
      >
        <label htmlFor="chat-compose-input" className="sr-only">
          Message
        </label>
        <textarea
          id="chat-compose-input"
          value={draft}
          disabled={!canDispatch || sending}
          placeholder={canDispatch ? "Message..." : "Read-only device"}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              void send(draft);
            }
          }}
        />
        <button type="submit" className="btn btn-primary" disabled={!canDispatch || sending || !draft.trim()}>
          Send
        </button>
      </form>
    </div>
  );
}
