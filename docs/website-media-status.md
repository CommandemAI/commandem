---
mission_id: m-914cd4b5
---

# Commandem website media status

Last checked: 2026-10-19. Controlling Mission: 697 (`m-914cd4b5`).
Machine-readable consumer inventory: [website-media-inventory.json](website-media-inventory.json).
Capture history: [website source refresh](design-697-website-source-refresh.md).

## Findings and remaining stale media

The live marketing screenshots on **commandem.app**, **scarcrux.com** and
**scarpelli.ai** were confirmed stale. The new Home/Table bundle is now published on Commandem. Both portfolio
replacements are now published from their reviewed commits; their separate
Git integration state is recorded below.
A filename containing “current” is not evidence of current product appearance.

- Before this refresh, Commandem's homepage hero lacked the separate Review
  queue row present in the current Home component. Home and an explicitly
  selected Table are now replaced; never relabel a Board capture as Table.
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

## Earlier footer/source release

The owner-approved Commandem website source corrections, footer Marketplace
consolidation and tagline are live in Cloudflare Pages deployment `90206365`,
source `0c83e74e`. All 101 fetchable static files byte-match the reviewed local
package, including the unchanged research PDF. The 104-file upload additionally
contains two hosting-control files and `robots.txt`; the latter is overridden
by hosting. Live Chrome confirms the footer. This publication did **not**
refresh the screenshots or change either portfolio site.

Two new originals are qualified below. Mission 697 stays `now`; the broader
media task remains pending for portfolio publication and remaining view review.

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

## Live media release and portfolio handoff

Commandem media deployment **e2c71fcf**, source **57f66f86**, is live. The
homepage uses these exact content-addressed WebP URLs, both checked HTTP200
and byte-equal to the reviewed bundle (PNG fallback aliases also match):

- `/shots/01-command-center-current.ed092e645d18b51a.webp`
- `/shots/23-plan-current.5e04ed39b2039b6f.webp`

The unchanged research PDF hash also matches. Fresh Chrome verifies loaded
760×760 Home and980×620 Table originals, the new captions, preserved aspect
ratios and no horizontal page overflow at the normal desktop viewport and
a narrower312CSS-pixel viewport (requested390device pixels in the current
zoomed profile). This is a focused media geometry/visual check, not a new
Lighthouse, whole-site accessibility or installed-app certificate.

**Cache trap:** legacy unversioned `*-current.png/.webp` URLs still returned
older cached bytes on the custom domain, even with a no-cache request. Those
were preserved as a failed equality result. The actual new homepage markup
selects the verified content-hash URLs above. Check `currentSrc`/`srcset`, not
a filename or an old bookmark, when diagnosing currency. No broad cache-rule
or credential change was attempted.

Portfolio candidates, each with exact shared Home WebP bytes:

| Site | Candidate | Verified locally | Publication state |
| --- | --- | --- | --- |
| scarcrux.com | `e05ff0d0` in `portfolio-scarcrux-com-codex` |76unit tests, changed-file ESLint, production build/budgets, built home/detail hashes/dimensions/captions; two-image Home/Table gallery |Published `ec8aa9e5` from candidate; Git integration pending, guidance preserved |
| scarpelli.ai | `7e0cad0b` in `scarpelli-ai-codex-media` |98unit tests, ESLint, production build/budget,13SSR routes+404 and built image hash/dimensions/caption |Published `73b4811b` from candidate; Git integration pending, guidance/manifest preserved |

Scarcrux's earlier audit-fix commit `dc619c9` remains underneath its candidate.
Its old saved-views/routing files remain historical, unreferenced assets.
Scarpelli's roadmap command resolves the correct project but refuses edits
without a tracked manifest in the workbench; its unknown primary manifest
was not adopted or overwritten. The Git integration blockers still require reconciliation through the normal
repository path. They do not require changing the reviewed deployment package.
No responsive browser clearance or changes to protected research/decorative
assets are inferred; no forced land, stash or push occurred.

## Owner-authorized direct portfolio publication

The owner requested posting the replacements over the older images. The exact
reviewed, committed workbench builds were deployed directly, preserving all
unrelated primary edits and keeping Git main integration separate:

- **scarcrux.com**: deployment `ec8aa9e5`, source `e05ff0d0`; homepage and
  `/projects/commandem` now select the new Home image, and the project gallery
  also selects the new Plan Table image. The gallery contains these two
  reviewed images instead of the four older active captures.
- **scarpelli.ai**: deployment `73b4811b`, source `7e0cad0b`; the homepage
  Products preview now uses the identical new760×760 Home image.

All three public page responses returned200. Every observed marketing image
byte-matches the reviewed package; intrinsic dimensions/alt text are correct.
Scarcrux's project OG image also selects the new Home asset. Protected
decorative/research images matched their exact existing package hashes. The
first verification selector overselected those illustrations and incorrectly
compared them to Home; both instrument failures were retained, then corrected
using exact package-path/hash comparisons. No product failure was inferred.

The primary guidance files/untracked manifest remain byte-identical to their
pre-publication state. Git main remains behind these deployed candidate
commits: integrate those commits normally before a future main-based release
to avoid restoring older marketing images. No repository visibility change,
source push, live contact submission or app installation occurred.

## 2026-10-21 uniformity fix: the October 19 Home/Table bundle was not uniform

**Trigger:** owner report -- "why are the screenshots not uniform? they
should all use a dark theme and one of them says reconnecting."

**Evidence:** a mean-luminance measurement (64x64 grayscale) over every
published `gallery/shots/*.png` found two light outliers against ten
clustered dark images: `01-command-center-current.png` 244.5 and
`23-plan-current.png` 248.6, vs. 32.7-40.8 for the rest -- both from this
section's own `57f66f86` bundle. Visual inspection confirmed
`01-command-center-current.png` showed "reconnecting..." next to the title
and "Loading role bindings..." in the Command inlet; `23-plan-current.png`
showed a "Plan is partial" banner, an "Accounts" chip reading "Codex
synthetic - unknown unknown", a "1 source issue" sidebar line, and
truncated "synthetic-..." project names.

**Mechanism (from code, not guesswork):** this section's own "Capture-only
Swift fixture drafts are uncommitted" disclosure (the bundle manifest,
`website-media-bundle-20261019.json`) meant the ACTUAL capture harness used
on 2026-10-19 never entered this repo -- so whatever produced these two
images bypassed `menubar/Sources/CommandemMenuBar/Snapshot.swift`'s real
`shot()` helper (an `NSWindow`-hosted `NSHostingView`, which inherits the
render host's ambient system appearance) and instead rendered the raw
SwiftUI view tree with no AppKit window context, falling back to SwiftUI's
light default. Three further, independently-confirmed mechanisms, each
traced to a specific line: `Snapshot.reviewQueueFixtureModel` (the fixture
behind the Home/Command-Center capture) builds its `CommandemModel` by
calling `CommandemStream.handle(line:)` directly against a synthetic
"snapshot" event, never spawning the real stream subprocess that is the
ONLY place `model.streamConnected` is set `true`
(`CommandemStream.swift:204`) -- so it stayed at its `false` default,
rendering "reconnecting..." (`OverviewDialog.swift`'s header dot +
`ConnectionStatusBar.text`). `CommandCenterRoleCaption`'s `reload()`
no-ops on a nil `commandemPath` (`RolesSettings.swift`, the
"dispatch inert" fixture convention), and had no way to inject a fixture
payload, so it was stuck on "Loading role bindings..." forever. The Plan
table's capacity/account data was fabricated placeholder content ("synthetic"
provider/account names, no numeric usage) instead of the complete, honest
fixture rows (`planCapacity`, real provider names and usage percentages)
already defined and used by this file's OWN `23-roadmap-board` case.

**Change:** added `previewPayload`/`previewRolePayload` fixture-injection
parameters to `CommandCenterRoleCaption`/`HomeCommandBar`/`OverviewView`
(mirroring the existing `RolesSettingsPane` convention), fixed
`reviewQueueFixtureModel` to mark the stream connected, and added TWO new,
committed, reviewable `Snapshot.swift` cases --
`"01-command-center-current"` and `"23-plan-current"` -- each with an
explicit `.preferredColorScheme(.dark)` (not dependent on the render host's
ambient appearance) and the complete, already-reviewed fixture data this
file's other cases use. This closes the "uncommitted ad hoc harness" gap
`docs/website-screenshot-audit-2026-10-12.md` already flagged ("a second,
dedicated case should be added"). The SAME "Loading role bindings..."
mechanism was also found, independently, in the already-published
`01-overview.png` (a different, orphaned legacy asset, not linked from any
gallery page); fixed in the same case with the same fixture, since it is
trivially the same pipeline. A third, adjacent defect was found and NOT
fixed: `03-detail.png` (also orphaned, not live on any page) shows
"Connecting... (resolving the commandem binary)" -- the same class of
perpetually-unresolved-CLI-state bug, but a different, unrelated
Snapshot.swift render path with no source capture in this repo to amend.

**Gate added:** `scripts/test_site_screenshots.py`'s
`ScreenshotAppearanceTests` (backed by a dependency-free
`scripts/png_luminance.py` PNG reader and
`docs/website-screenshot-capture.json` capture-metadata, since no
OCR/Vision text-recognition path is committed to this repo) now gates
every published `gallery/shots/*.png` on real-pixel darkness
(threshold 100, grounded in the measured 32.7-40.8 vs. 244.5-248.6 split)
and on a disclosed absence of a "reconnecting"/"loading" connection state.
Confirmed red against the original two images, green after regeneration.

**Effect:** `01-command-center-current.png`/`.webp` and
`23-plan-current.png`/`.webp` (same reviewed dimensions, 760x760/980x620)
and `01-overview.png`/`.webp` (legacy 2x, 1440x1520) were regenerated via
`make snapshots`'s real harness and are committed in this change, along
with lossless-WebP re-encodes for the two `VP8L`-convention assets and a
lossy re-encode for `01-overview.webp` (matching ITS prior convention).
`gallery/index.html`'s Home caption date and Plan caption ("unmeasured
quota" -> "account capacity (Gemini usage unmeasured)", now that two of
three accounts show real numbers) were updated to match.

**Confidence / not done:** this is a WORKBENCH-ONLY fix. Nothing here was
deployed to commandem.app, scarcrux.com, or scarpelli.ai, and the portfolio
sites still serve the October 19 bytes (their own Git-main-integration gap,
recorded above, is unchanged). `make site-verify` passes for everything
this change touches; its one current failure
(`test_reference_inventory.py::test_reviewed_declarations_match`, flagging
undocumented `ProjectNewsRegion`/`workspace:fleet` app surfaces) is
pre-existing, unrelated drift from a different, already-landed commit
(`174db659`), confirmed by `git log`/`git blame` before this section was
written.
