---
mission_id: m-3b5a01df
---
# Phase 520 — Open local Markdown links from chat

## Trigger and evidence

The assistant returned a repository file using the app's standard clickable
Markdown form, `[label](/absolute/path/file.md)`. The file existed and the same
path already opened through a tool-row file chip, but clicking the prose link
did nothing.

Inspection convicted the renderer boundary: Foundation retains an absolute
path target as a URL without a scheme. Both chat render paths delegated that
URL to the system link opener, which treated it as neither a file URL nor a web
URL. The visible underline therefore advertised an action that could not run.

## Change

- Recognize only absolute schemeless paths and local `file:` URLs as file-link
  intents. Leave HTTP, custom schemes, network file hosts, and relative links
  on their existing paths.
- Route those intents through `FileLinkOpen`, preserving the user's in-app-pane
  versus VS Code preference and its registered-project containment behavior.
- Apply the route to both chat implementations: the SwiftUI live tail and the
  TextKit settled transcript.

## Acceptance

- A real Markdown link with spaces resolves to the expected absolute file path.
- HTTP, Commandem deep links, relative paths, and remote file hosts are not
  mistaken for local files.
- The focused Swift tests pass and a scripted transcript click dispatches the
  exact Phase 519 design-link shape to the local file opener.
- The release app is rebuilt and installed from the verified source. Physical
  click confirmation may be recorded separately without weakening the
  deterministic route evidence.
