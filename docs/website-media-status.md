---
mission_id: m-914cd4b5
---

# Commandem website media status

Last checked: 2026-10-19. Controlling Mission: 697 (`m-914cd4b5`).
Machine-readable consumer inventory: [website-media-inventory.json](website-media-inventory.json).
Capture history: [website source refresh](design-697-website-source-refresh.md).

## What is stale

The marketing screenshots on **commandem.app**, **scarcrux.com** and
**scarpelli.ai** have not yet been replaced by an accepted new media bundle.
A filename containing “current” is not evidence of current product appearance.

- Commandem's homepage hero lacks the separate Review queue row present in the
  current Home component. The Plan image also needs an explicit Table/Board
  binding; do not relabel a Board capture as Table.
- Scarcrux's homepage and `/projects/commandem` import four marketing captures
  whose source README records October 7 capture from an October 5 debug build:
  overview, saved views, planning and routing. Fresh live HTTPS reads on
  October 19 returned 200 and byte-matched all four local assets.
- Scarpelli's homepage Products component reuses the exact same older overview
  as Scarcrux. It declares 1440×1520 dimensions, which must change with a
  replacement of different dimensions.
- Bounded discovery of the known local website repositories found no further
  marketing screenshot consumers. This is not an exhaustive internet search.

The inventory records the exact source consumers. Replacing unreferenced older
files, or only files named “current”, would miss the actual published assets.

## What has been proved about the capture failure

Early direct Swift invocations selected a different build/cache layout. Using
`menubar/swiftpm.sh` corrected that instrument error; actual builds and the
three privacy/admission controls subsequently passed.

The Home capture then failed its OCR label assertion. A bounded private Home
original, saved **after** the pixel privacy check and retained as NONACCEPTING,
was independently viewed on October 19. It visibly contains Review queue **7**,
projects needing attention **1**, local notifications **3**, and the pull-request
exclusion disclosure. Its SHA256 is
`d2600a957a82cfa06b56f7135f0e0d7656316e9babce850495809a9e8424017f`.
A separate Vision readback of that same original recognized “Revlew queue”.
That convicts an OCR observation failure for this diagnostic, not a missing
product row or a layout defect. It does not prove earlier unseen pixels were
identical. Do not change the Home layout to repair this observation failure.

The diagnostic is not an accepted marketing image. The original failed runs
remain failed/inconclusive as recorded. A context-aware OCR correction is being
qualified; no result is inferred from its proposal. An additional nil-CLI Git
response decoding error appeared in the earlier capture run; its contribution
to the screenshot issue is unproven and it must not be silently regraded.

## Replacement and publication rules

1. Bind each selected original to its actual source/capture date, dimensions,
   hash, synthetic input and observed cleanup. Reused qualified originals need
   a current-source comparison, not a fabricated new capture date.
2. Review the original pixels independently, including counts, privacy and
   clipping. Metadata alone does not establish visible correctness. Keep the
   known-count and unavailable-count states distinct; unavailable is not zero.
3. Describe component fixtures as synthetic examples. Do not claim a full
   installed-window capture, live provider connectivity or exercised workflow
   actions when only a component was mounted with a nil CLI.
4. Transfer one reviewed, hashed bundle to all consumers. Update alt text,
   captions, width/height and provenance alongside the assets. Commandem's build
   already creates byte-derived screenshot URLs to avoid stale edge caches.
5. Keep historical research figures, manuscripts, PDFs, the Scarpelli conceptual
   research SVG and Scarcrux decorative laptop texture unchanged. They are not
   stale marketing screenshots.
6. Record source integration, local build, browser rendering and deployment
   separately for each site. Publication on one site does not update the others.

## Current release state

The owner-approved Commandem website source corrections, footer Marketplace
consolidation and tagline are live in Cloudflare Pages deployment `90206365`,
source `0c83e74e`. All 101 fetchable static files byte-match the reviewed local
package, including the unchanged research PDF. The 104-file upload additionally
contains two hosting-control files and `robots.txt`; the latter is overridden
by hosting. Live Chrome confirms the footer. This publication did **not**
refresh the screenshots or change either portfolio site.

New screenshot replacement remains pending qualification and separate consumer
integration. Mission 697 stays `now`; the media task remains pending.
