---
mission_id: m-914cd4b5
---

# Commandem website media status

Last checked: 2026-10-19. Controlling Mission: 697 (`m-914cd4b5`).
Machine-readable consumer inventory: [website-media-inventory.json](website-media-inventory.json).
Capture history: [website source refresh](design-697-website-source-refresh.md).

## What is stale

The live marketing screenshots on **commandem.app**, **scarcrux.com** and
**scarpelli.ai** were confirmed stale. A new Home/Table bundle is now qualified
and replaced in Commandem source; publication and portfolio transfer are
tracked separately below.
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

Cross-site replacement remains pending consumer integration and live
verification; two new originals are qualified below. Mission 697 stays `now`;
the broader media task remains pending.

## Qualified October 19 Home/Table bundle

[Bundle manifest](website-media-bundle-20261019.json) binds the exact original
PNG and lossless WebP hashes, source revision/fixture hash, test binary and
capture interval. All three controls and the bounded three-image capture
passed after enabling Vision language correction with the actual product
label as vocabulary. The unrelated Table control confirms the observer does
not invent a Review queue label. No product layout or count rule changed.

Root and independent original-pixel reviews pass the known Home7/1/3 and
selected Table cases; no personal data or secrets are visible. Narrow Home
correctly shows an unavailable count as a dash, but its lower viewport is
clipped; it remains private validation evidence and is not in the marketing
bundle. The public selection is two synthetic component originals, not a
full installed-window or connected-provider demonstration.

Commandem source now uses these two images with matching dimensions, truthful
alt text and visible synthetic/capture captions. Its other four screenshot
families remain in the inventory for separate freshness review. The Swift
fixture drafts remain private/uncommitted pending their own full native
acceptance; this static media unit does not merge app or test code.
