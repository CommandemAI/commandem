---
mission_id: m-8aa6573a
---
# Tool image results in chat

## Trigger and evidence

During the physical iPhone pairing check, Codex generated a valid QR image with
the image-view tool. The tool result was visible to the agent, but Commandem's
chat transcript showed no image, so the user could not scan it. Opening the same
PNG in Preview worked immediately.

The transport explains the difference. `ChatEvent` exposes tool-result content
only through its `Text` field, and `flattenToolResult` turns every typed image
block into the literal `[image]` placeholder. The transcript's Markdown renderer
can display an image URL, but no image payload or durable reference survives the
tool-result decoder for it to render.

## Desired behavior

When a provider returns an image content block from a tool, Commandem shows a
bounded image preview inside that tool row. The preview can be opened in the
existing image pane or saved through an explicit user action. Text and error
content in the same result remain visible.

## Design constraints

1. Extend Commandem's provider-neutral event model with an optional bounded
   image reference; do not expose a provider's raw wire format to Swift.
2. Store transient bytes outside the transcript and emit a local reference with
   a declared media type and size. Reject unsupported types and cap decoded
   bytes before writing them.
3. Render a thumbnail lazily so a resumed transcript containing tool images does
   not inflate the normal text layout or decode every image at once.
4. Preserve `[image]` as the fallback for older clients, missing files, and
   providers that disclose only that an image existed.
5. Never place bearer credentials or remote authenticated URLs in Markdown or
   persisted chat text.

## Verification

- A decoder test proves mixed text/image tool results retain both parts.
- A size/type test proves oversized or unsupported payloads remain safe text
  fallbacks.
- A transcript test proves one valid reference renders a bounded preview and a
  missing reference renders the fallback without crashing.
- A scripted chat fixture returns a QR-like PNG and verifies it is visible and
  opens in the image pane.

## Current workaround and claim boundary

Open the generated file in Preview or in Commandem's standalone image pane.
This phase records a confirmed transport gap; it does not claim that every
provider currently emits recoverable image bytes in its CLI event stream.

## Implemented outcome

Mission 510 adds an optional `images` collection to the provider-neutral
`tool_result` event. Claude base64 PNG, JPEG, and GIF blocks are checked against
an 8 MiB per-image limit, a four-image result limit, and their declared file
signature before being atomically written into a private transient directory.
The original `[image]` text marker stays in the event as the compatibility and
missing-file fallback; neither base64 bytes nor remote URLs enter transcript
text.

Expanded tool rows decode referenced files lazily, show mixed text and bounded
previews, and open the exact local artifact in Commandem's image pane. That pane
now includes **Save a Copy…**. Image-bearing rows remain on the interactive
SwiftUI transcript path while visible so the settled TextKit renderer cannot
discard the preview; ordinary history keeps the existing fast path.

Evidence: Go tests cover mixed blocks, permissions, media signatures, invalid
base64, unsupported types, and oversize rejection. Swift tests cover wire
decoding, tool correlation, fallback-marker behavior, row invalidation, and the
settled-renderer seam. The deterministic `30d-chat-tool-image` fixture covers a
visible QR-like PNG plus a missing reference at the real chat-row width. The
claim boundary remains: providers that emit only an opaque string still show
the fallback and cannot supply recoverable bytes.

## Audit F3 correction: document thumbnails

The interactive-row exception above was a performance regression: an early
image moved every subsequent message in the visible window out of TextKit.
The settled/live split now depends only on the normal live-tail rule. Image
results break folded tool runs and render linked NSTextAttachment thumbnails
inside the document, with a four-image render cap and a visible missing-file
fallback. The attachment's file link uses the existing open-file affordance
(system Preview for images); full-size decoding remains an explicit action.

Both the document and streaming tail use ImageIO thumbnail decoding with a
512-pixel maximum edge. A locked, 16-entry path-and-declared-file-size cache
shares decodes; the large text-fragment cache bypasses image messages so it
cannot retain evicted thumbnails. Visible documents still own their displayed
attachments. These bounds apply to thumbnail dimensions and cache retention,
not total process memory or a measured scroll-speed improvement.

TranscriptImageTests exercises a generated 4000 x 3000 PNG, split invariance,
attachment count and link routing, TextKit layout, missing files, cache reuse,
and the per-result render cap. ChatMessageRowTests and TranscriptDocTests
cover the existing invalidation and document behavior.
