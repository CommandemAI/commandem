# Website visual polish audit

Mission 648 responds to the owner's criticism of the deployed link styling.
The inspected desktop Journal and mobile Docs screenshots show permanent
underlines in primary navigation, article titles, breadcrumbs and outlines.
The mechanism is explicit in `site.css` and `content.css`: broad link rules
failed to distinguish structural navigation from links embedded in prose.

## Changes

Both page families now use spaced navigation controls with a bordered current
section. Journal and reference cards use foreground titles, directional cues,
expanded hit areas and focus feedback. Page outlines use a quiet vertical rule;
breadcrumbs and footer links have no permanent underline. Sentence-level links
keep a thin, subdued underline that strengthens on hover. The implementation
uses the existing palettes and system fonts, respects reduced motion, and adds
no remote assets, storage, telemetry or dependency.

The initial 320-pixel capture wrapped navigation onto three rows. A tighter
mobile type/spacing rule keeps every link visible within a two-row layout,
with 40-pixel-high targets. A browser height assertion guards this regression.

## Retained negative results

The first real-browser control failed on the deployed-style navigation, before
the CSS changes. The initial revised run caught an actual specificity error on
Docs' breadcrumb and a missed `aria-current="location"` case on reference
chapters. Both were corrected in the stylesheets. The first negative-control
assertion wrongly treated an expected browser diagnostic error as a test
failure; it now requires HTTP 200, a failed result and the exact intended cause.

Immediate focus checks intermittently failed while pages were settling. The
test now waits 150 ms and requests visible focus explicitly; three repeated
focused runs pass. Diagnostic output retains document/element focus and the
computed outline rather than obscuring any recurrence. This is not a claim
that a visual redesign fixed a proven application focus bug.

## Verification scope

`make site-verify` passes: 39 pages with intact local references, 17 site and
coverage fixtures, shared JavaScript controls and seven freshness fixtures.
Only the two reviewed stylesheet digests changed; product contract dates and
source identity were not blindly refreshed.

Desktop Journal, mobile Journal, desktop Docs and the light Reference index
were inspected as actual Chrome PNGs. The final narrow Docs capture was also
inspected after measuring the link widths and tightening horizontal padding.

The complete hierarchy suite passes 25 page/palette/viewport cases and four
deliberate regressions. After the final mobile-spacing change, all 15 narrow
cases and four regressions pass again, including the header-height assertion.
The broader Docs, 39-page Launch and source/dist offline Reference checks pass.
Search behavior, search failure, TOC expansion and local-file preview are
included. Evidence is retained in a private temporary audit directory.

All 38 indexable pages score 100 in automated accessibility and SEO checks.
The primary pages also pass best-practices checks; Marketplace performance is
99 and the other measured primary pages are 100 in the local empty-registry
fixture. The audit overlapped the styling refinements; the final mobile rules
were separately rerun as stated above. These are scoped automated results, not
performance promises or human acceptance. Mission 637 remains open.

## Publication boundary

Only the existing authored static website is eligible for this visual update.
Before publication, custom-domain HEAD responses for both stylesheets reported
`public, max-age=14400, no-transform`. Existing browser caches may retain those
mutable URLs for four hours; a fresh-profile live proof cannot establish warm
cache acceptance. This finding is recorded on Mission 647 for asset versioning.
No broad account-level cache rule changes are authorized by this visual pass.

The initial production update, `dd8ff9bb`, published the correct two stylesheets
but failed the custom-domain live check. The base URLs returned the exact old
digests with cache HIT and ages 3,192/3,194 seconds. The deployment hostname and
content-hash query URLs returned the new bytes. An exact two-URL purge was
refused with HTTP 401; no alternate credentials or broader authority were used.

The build now gives only the two declared public stylesheets content-derived
query identities, while source filenames and local preview remain unchanged.
The publication gate rejects stale/unversioned/unreviewed style URLs and copied
styles that differ from the reviewed source. The old build failed this gate
before regeneration. Four hermetic cache-identity controls, the updated 21-test
site suite, seven freshness fixtures and all 39 pages pass. The rebuilt output
passes the full 25 hierarchy cases, four browser regressions and source/dist
offline Reference checks. Nine version-aware light-palette Lighthouse fixtures
also score 100 in automated accessibility and SEO.

A fresh-browser attempt could no longer reproduce the old warm-cache baseline
and was not counted as cache acceptance. Reopening the retained audit profile
from the first failed live check did reproduce seven underlined navigation
links on the current public homepage. That same running browser is retained
for the second publication's retained-profile proof.

Final publication: `c6337bd5.polaris-gallery.pages.dev`, source `a9e21adb`.
Custom-domain GET checks match all 39 built HTML pages and both versioned
stylesheet digests exactly. The retained audit profile now passes eight actual
light/dark Chrome checks across Home, Docs, Journal and Reference. Navigation,
card titles, outlines, breadcrumbs and footer have no permanent underline;
inline cues, focus, palette and viewport bounds pass, with zero browser errors
or injected analytics. Live Journal and mobile Docs PNGs were inspected.

The execution tool had closed the staging process's stdin, so the planned
in-memory publication handshake could not be resumed. Only that owned headless
browser was stopped, and the same private audit profile was reopened. This is
a retained-profile cache proof, not an uninterrupted-window acceptance test.
No user Chrome session or installed app was restarted. Mission 647's general
warm-cache, screenshot and clean-HTML tasks remain open.

The work stays in the website workbench. No installed app/CLI, agent accounts,
model, experiment root, scorer or container is changed. The study CLI remains
at its recorded SHA256. Website publication does not make the repository public.
