# Windows P3 navigation and conversation parity

Mission `m-eced4d8a`, task `t-3864e422`.

The owner reviewed the P2 Windows screenshots and found a serialized transcript,
manual loading buttons and no visible route back to status or review items.
Android P2 screenshots and the web client's navigation and message components
provide the comparison. This unit changes Windows presentation and read
scheduling; generated payloads and server mutation semantics remain unchanged.

## Evidence and mechanism

Native controls on immutable baseline `26ea074b` deliver project/provider and
Approvals/Chat navigation events without clicking a load button. Both fake read
counts stay zero. The existing manual buttons then produce reads through the
same fake API. Two known history messages successfully render, but share one
read-only text box with serialized role prefixes rather than distinct message
elements. The actual product's top-level menu exposes only Status,
Inbox and Workspace. These are behavioral failures, not missing-source or
compile failures.

The causes are explicit click-only load handlers, `RenderChat` joining history
into one string, and a workspace Pivot nested under another Pivot. The baseline
controls and retained launcher-metadata failures are recorded under support
`orchestration/evidence/codex-windows-p3-20261015/`.

## Behavior

One persistent navigation pane exposes Status, Needs you, Chat, Approvals,
Roadmap, and the existing Runs and tasks destination. Chat uses a recent-chat
sidebar and separate selectable, wrapped message cards. Known speakers use
You, Agent, System or Tool; an unknown role has the neutral label Message, with
its original generated role and content retained in controller state. An
unfinished response has one transient message row; completed history is not
duplicated. This is plain-text message presentation, not Markdown parity.

Navigation loads the selected screen automatically. Chat context edits coalesce
for 350 milliseconds; recurring refresh waits 30 seconds after the preceding
callback completes. Each loop serializes its own callbacks, including a
cancellation-ignoring old callback. Switching sections, changing connection or
closing stops that loop's delayed work and cancels outstanding requests. The
overview and workspace have separate loops; this is not a global one-request
concurrency claim. Canceled or old-connection responses cannot replace current
state. Failures retain an explicit stale/error message.

Background session refresh preserves the selected transcript, draft and retry
identity. It skips active sends and transcript loads; New chat remains an
explicit reset. Session-list errors are separate from an uncertain turn's
error. Fresh permission refusals invalidate previously allowed action state,
including when a simultaneous session-list request fails. Mutations still
check server permission immediately before sending. Retry reuses the same
logical request; the server's bounded deduplication cache can expire or be lost,
so this does not promise that a late retry cannot execute again.

## Qualification boundary

The internal supplied-client constructor shares the actual production shell
XAML and event/render code. That composition path constructs neither local
connection storage nor Credential Locker and cannot edit saved settings. The
private native fixture supplies synthetic generated payloads and makes no HTTP
or provider call; its title and capture records identify it as synthetic.

Focused callback, cancellation, permission and presentation tests supplement
the existing contract/controller suite. Windows VM tests, zero-warning ARM64 Debug
builds, matching UI assertions and individually inspected fresh full-shell
screenshots are separate acceptance gates. Actual counts and outcomes belong
in [the validation record](../windows/VALIDATION.md).

The final qualification passes 223 tests on source-equivalent inputs, an ARM64
Debug build with zero warnings/errors, both synthetic Full flows and all eight
individually viewed/native-buffer-verified screenshots. The durable gallery is
under support `orchestration/screens/windows/819eb199a16645879f955df32f75dd29/`.
The validation record distinguishes the exact test checkpoint, private capture
instrument repairs and actual product source; it does not imply a fresh test
rerun or a measured testhost CPU identity.

The earlier [x64 VM gate](windows-x64-release-gate.md) identifies its own qualified
checkpoint. This P3 unit does not claim new physical x64 acceptance, real-server
UI observation, provider execution or a distribution installer. The owner's
physical x64 release task remains open.
