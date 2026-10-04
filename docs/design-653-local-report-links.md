---
mission_id: m-026f7e35
---

# Open local reports in the active chat renderer

## Trigger and evidence

The owner still gets “The application can’t be opened” when clicking the
recovery reports. The installed app is build 3028 at `db42cc16`; its stored
`commandem.appkitChat` preference is enabled and no file destination override
is stored, so the destination defaults to Commandem's preview pane.

`TranscriptDocView.Coordinator` already passes local Markdown links through
`FileLinkOpen.routeMarkdownURL`. The active `AppKitTranscriptView.Coordinator`
only handles Commandem action URLs and roadmap references. A scheme-less
absolute report path therefore returns false from the delegate, allowing
NSTextView to send it to macOS instead of the existing `openFile` action.

## Change and verification

- Render the actual Markdown report-link shape to an attributed URL and call
  the active native click delegate. On current code, it must fail to consume
  the link and must not invoke the file action (RED).
- Route local Markdown URLs through the existing pane action, before the
  generic action parser. Keep destination preferences, project containment,
  missing-file feedback and external file handling in `FileLinkOpen`.
- Verify exact decoded paths and single dispatch for both recovery reports,
  local file URLs and paths with spaces; HTTP and remote file URLs must remain
  available to the system and must not invoke the pane action.
- Verify the callback reaches an actual `FileOpenRequest` for a registered
  project, rather than merely counting a callback.
- Run the focused Swift tests and required full native/visual gate, land and
  push the source, then perform one coordinated release install. Verify the
  installed revision, architecture and signing before reporting it ready.

## Effect and limits

The claim is that the enabled AppKit renderer consumes local report links and
uses the same file-opening policy as the other renderer. Native delegate and
preview-request checks prove that path; the running app needs a relaunch to
load the installed fix. No experimental input, scoring or model call changes.

Static review also found a separate potential gap in `ChatListView`'s isolated
SwiftUI row hosts. Its activation has not been established in this incident;
it is not the mechanism being fixed here.

## Verified result — 2026-10-04

The active-delegate regression failed on the previous code (nine assertions
in two tests); the correction passes all 18 file-link tests, including an
existing report under a temporary registered project becoming a real preview
request. Independent review confirmed the production pane/delegate wiring.
The mandatory full native/visual commit gate and full Go push gate passed;
rendered transcript and source-editor pixels were inspected.

Build 3077, revision `f656174639ab538285e91389bb234f457b0d86b8`, is installed.
`make verify-install` confirms executable equality, six ARM64-capable Mach-O
components, deep/strict certificate-backed signing, matching designated
requirements and the universal CLI's exact version. The owner was told it is
ready to relaunch; no claim of a post-relaunch owner click is made.
