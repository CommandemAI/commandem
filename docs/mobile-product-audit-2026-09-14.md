# Mobile product audit — 2026-09-14

## Question

Is the native iOS app useful as Commandem's remote command center, beyond
compiling and satisfying its HTTP contracts?

## Evidence reviewed

- Every native iOS view, API method, model, and test under `ios/`.
- The Mac-owned `WebServerSupervisor` and Connect-your-phone flow.
- The authenticated web API, including endpoints the iOS app does not consume.
- The existing simulator captures under `ios/build/`.
- Current automated evidence: all 15 iOS logic tests pass in both the fast
  SwiftPM runner and the iPhone 16 / iOS 18.2 simulator; the Go pairing,
  streamed chat, idempotency, and approval-decision integration tests pass. A
  physical iPhone turn and approval remain unverified (roadmap phase 349).

This is a code-and-artifact audit. It does not claim field usability on a
physical phone.

## What is useful today

| Mobile job | Current surface | Assessment |
| --- | --- | --- |
| Connect securely | QR pairing, manual URL/token fallback, Keychain token | Good first-run foundation; per-device tokens are revocable |
| See what needs attention | Status buckets with project summaries and pull/auto refresh | Useful at-a-glance home |
| Inspect a project | Status, suggestion, tags, branch, dirty/ahead/behind | Useful triage, but it renders the status-list snapshot rather than the richer `/api/project` response |
| Take small actions | Acknowledge, snooze, open on Mac | Useful remote dispatch basics |
| Monitor running work | In-flight runs, live activity, receipts, cost/tokens, per-run Kill and Stop all | Strong remote-operations surface, though Fleet is hidden behind an unlabeled toolbar icon |
| Start work | Queue one task; preview and dispatch a conductor plan | Material remote-control value with explicit confirmation |
| Read and continue chat | Project/session browser, transcript, streamed new or resumed turn | Useful for Claude conversations when the connection remains foreground-active |
| Answer a tool request | Allow/Deny sheet for the exact streamed turn | The core steering loop exists |
| Evaluate without a server | Demo mode exercises status, fleet, chat, and approval | Good review/onboarding fallback |

## Findings ranked by product impact

### P0 — remote access is not durable

The Mac pairing token survives, but the server does not. `WebServerSupervisor`
is explicitly never auto-started and `stopAll()` terminates it when the app or
last window exits. After a Mac relaunch, the paired phone is unreachable until
someone uses the Mac to open Connect your phone and press Start. That breaks the
milestone's "pair once" expectation and the main away-from-desk use case.

Add an explicit **Keep phone access available** preference. Once authorized, it
should restore the supervised server on app launch, show its bound network
address, retain the existing Stop control, and report launch failure visibly.

### P0 — the visible chat Stop control does nothing

While streaming, the composer changes its icon to `stop.circle.fill`, but the
button still calls `send()`. `send()` immediately returns when `streaming` is
true. No task handle is retained and no server cancellation endpoint exists.
The control promises a brake that is not connected.

Retain and cancel the streaming request task, then prove that disconnecting the
HTTP request cancels the server-side agent through its request context. Add a
separate cancellation endpoint only if transport cancellation is insufficient.

### P0 — approvals require the exact chat screen to stay alive

An approval appears only as an in-view sheet emitted by that view's open chat
stream. There is no native notification, global pending-approval inbox, or deep
link back to the waiting turn. iOS may suspend the foreground stream when the
app backgrounds. The phone therefore cannot yet serve as a dependable remote
approval device.

The server already has Web Push for the PWA. Add a native notification path or
a polled pending-approval inbox, with a deep link to a revalidated decision
screen. The server remains the authority and must reject stale decisions.

### P1 — evidence needed for decisions is missing

- `/api/run/diff` exists and is tested, but the native app never calls it.
  Receipts name a branch without letting the user review its changes.
- `/api/roadmap` exists, but there is no roadmap view.
- `/api/project` exists, but project detail displays the earlier status-list
  snapshot and cannot refresh independently.

Add run-diff review first, then a compact roadmap/current-work view and fresh
project detail. These complete the observe → inspect → decide loop.

### P1 — provider and permission parity is narrow

Mobile sessions and turns have no provider selector. The server accepts model
and effort but no agent field, the iOS client sends neither control, and the UI
is written around Claude history. The desktop now supports Claude, Codex,
Antigravity, Gemini, and local agents.
Mobile approval offers only Allow or Deny for the current request; it does not
show the shared conversation/project/all-project duration scopes.

Expose provider-owned histories and the existing provider controls only after
the durable connection and approval-inbox work, then reuse the shared grant
scope vocabulary.

### P1 — failures are inconsistently visible

`ChatSessionView` records `loadError` but never renders it. Chat and Fleet lack
the Status screen's reachability banner. A failed transcript can therefore look
like an empty conversation, and recovery depends on navigating away or pulling
to refresh where available.

Use one connection-state component across all tabs and give transcript errors a
visible Retry action while preserving any draft.

### P2 — discoverability and presentation lag the capability

- Fleet is reached through an icon-only Status toolbar button even though it
  contains queue, conductor, receipts, cost, and emergency controls.
- The setup screen still says to run `commandem pair` on the Mac instead of
  directing users to Home → Connect your phone.
- Chat renders plain text only: no Markdown/code treatment, tool/thinking rows,
  file links, usage, or provider identity.
- The app forces dark appearance and supports only one Mac connection profile.
- There are 15 useful logic tests and no XCUITest/UI regression suite or
  accessibility identifiers for the main workflows.

Promote Fleet to a first-class tab, update onboarding copy, then add chat
rendering polish and a small UI suite covering pair → status → chat → approval.

## Recommended delivery order

1. **Mobile reliability:** opt-in server restoration, real chat cancellation,
   visible transcript/reachability errors, then the phase-349 physical-device
   round trip.
2. **Remote attention:** pending-approval inbox plus notification/deep-link
   delivery, with stale-decision rejection.
3. **Decision evidence:** run diff, fresh project detail, compact roadmap.
4. **Agent parity:** provider/session/model/effort selection and shared approval
   durations.
5. **Navigation and polish:** Fleet tab, current onboarding, richer transcript,
   system appearance, multiple Mac profiles, and UI regression coverage.

## Verdict

The current app is already useful when the Mac server is manually running and
the user keeps the relevant view open. It can triage projects, operate the
fleet, continue Claude chats, and answer an approval. It is not yet reliable as
an unattended remote companion because availability and approval delivery are
not durable, and it lacks the evidence views needed to review work from the
phone. The first two delivery rungs determine whether the mobile milestone can
support its "pair once, steer remotely" claim.
