---
mission_id: m-914cd4b5
---

# Cross-site media and website currency audit

Owner trigger (2026-10-18): are the website screenshots outdated, should media
elsewhere such as scarcrux.com be updated, and should the whole website be audited?
This is the bounded audit `t-bfd8fb6b`, not a website deployment or a new public
release. Prior Mission 697 screenshot/review tasks remain completed for their
original source revisions; this audit does not reopen or replay them.

## Answer and measured scope

Yes: refresh product-marketing media across Commandem and the related portfolio,
and review the dated handbook at the same time. Preserve historical research
figures and the separately approved manuscript/publication package.

Read-only audit baseline: accepted Commandem source `84a10d45`; public content
observed late October 18 local time (raw timestamps October 19 UTC). No site source,
contact submission, provider call, app installation or deployment was performed.

- Commandem: 103 bounded GETs, comprising 78 clean/HTML aliases for 39 distinct
  HTML routes, 23 referenced assets and robots/sitemap. All returned 200. The
  retained crawl found no broken referenced internal links or anchors.
- Portfolio: 20 principal route/redirect/negative-route probes behaved as expected;
  a separate 28 final asset/article/www GETs returned 200. These sets are separate
  checks, not a claimed unique-URL total. Four portfolio Commandem images matched
  their checked repository sources exactly.
- Actual Chrome observations covered both homepages and the Commandem portfolio
  detail. At measured 390x844 CSS pixels, Commandem scroll width was 385 and the
  portfolio detail 378: no horizontal overflow in those views. A narrower measured
  312px Commandem view also had no overflow; its navigation occupied three rows.
- The real portfolio screenshot dialog opened with Close focused; Right advanced
  image 1/4 to 2/4; Escape closed it and restored focus to the original trigger.
  The mobile menu opened with Close focused and Escape restored its trigger.
  These are specific runtime checks, not universal accessibility certification.

Requested browser viewport pixels initially differed from measured CSS pixels
because of the existing browser scale. Only measured dimensions are claimed.
Temporary overrides were reset or removed by closing the owned audit tabs.

## Prioritized findings

| Priority | Finding and evidence | Action and claim limit |
|---|---|---|
| P1 | Live Commandem hero still shows the older Message a project/Fan-out inlet and Needs attention tiles; the accepted Overview component now includes a separate Review queue and a more precise Projects needing attention label. Live PNG SHA256 `f504f381b1e7d0cc68f8c5c2817e8bef16bec135789cd13abf4e457b66a34c94` differs from the repository image too. | Capture a publication-safe current-source product sample. The accepted comparison is a synthetic production-component witness, not a new whole-window/installed-app capture or permission to publish a private test image. |
| P1 | Scarcrux's four Commandem screenshots retain October 5/7 fixture provenance and omit later workflows. Their age alone is not the defect; their old Home presentation differs from accepted product source. The research portfolio also reuses older product imagery. | Refresh marketing galleries and project/social media from the same reviewed set. Keep meaningful demo/fixture captions; do not replace dated study figures with new UI. |
| P1 | Live and local release copy says native Windows compilation is unavailable because of Unix APIs. Current source has Windows Go cross-build targets; separate accepted Windows records document ARM64 product/fixture builds and supplied-API native shell tests. | Replace the categorical statement with measured platform boundaries. Go cross-build commands are not native GUI/runtime proof; ARM64 fixtures do not certify physical x64, installation, live services or a public installer. |
| P1 currency | Public CLI reference has 161 named commands; accepted source contract has 167. Missing names are acp, codescan, op, setup, swarm and waste; 11 existing summaries differ. | Review and update the handbook/source contract together. The public page explicitly pins October 4/source `28f803ae`: its historical count is not itself false, and 167 declarations do not certify all runtime behaviors. |
| P1 before a broad deployment | The current documentation review manifest covers 186 files; 56 current byte hashes differ. The live broad handbook remains on an older reviewed package while paper publication was narrowly updated. | Review affected claims and preserved artifacts before rebuilding the wider site. Hash drift does not mean all 56 statements are wrong. Never update review hashes merely to pass the gate. |
| P1 process | Scarcrux's canonical guidance names the research-site deployment project, while its actual package configuration targets scarcrux-com. | Correct the specific deployment guidance through that repository's own isolated workbench; preserve its three already-dirty guidance files. No wrong deployment was performed or observed in this audit. |
| P1 investigation | The real portfolio detail logged React 418/423 hydration errors at load; a browser-extension DOM error occurred at the same instant. The gallery/menu still worked afterward. | Reproduce with a clean control or deterministic SSR/client test before changing product code. Site cause and user impact remain unconvicted; do not disable an owner's extensions or label this a proven site regression. |
| P2 | Portfolio availability promises an open-source release within the next few weeks without anchoring a date. | Replace with current, approved availability wording or an explicit dated target. This audit grants no repository visibility/public-release authority. |
| P2 | Stable screenshot URLs and a four-hour media cache lifetime make future updates harder to bind to a source revision. Four of 12 sampled Commandem media variants differ live vs local; the other eight match. | Use versioned/content-bound media with an explicit capture manifest. A deliberately older deployment can explain the difference; no cache failure or failed deployment was convicted. |
| P2 | Six landing/policy pages lack a skip-to-content link. Existing title/H1/main/image-alt checks passed for the crawled pages. | Add a consistent bypass/focus target in a reviewed site unit. A missing skip link alone is not a comprehensive WCAG verdict. |
| Needs control | Contact source lacks an adjacent data-use explanation and appears to lack an explicit timeout/HTTP-status check. | Use mocked network/error controls before treating these as runtime defects. No live contact request, email or form submission was made. |

The React documentation identifies 418 with server/client hydration mismatch and
423 with recovery through client rendering. It also names browser extensions as
one possible mismatch source: [418](https://react.dev/errors/418),
[423](https://react.dev/errors/423). Those references explain the signal, not the
cause in this specific browser.

## Media refresh contract

The private `MEDIA_REFRESH_MATRIX.json` maps the six Commandem landing views,
four portfolio views and five shared research/brand artifacts. Before any new
public media set is accepted:

1. Bind each image to a real capture case, accepted source revision, binary and
   driver identity, synthetic fixture and privacy review. A current filename is
   not provenance. Do not copy a private test PNG into the website by assumption.
2. Use a sample before a broad recapture: current Home with distinct review and
   attention counts, plus one Plan view. Inspect original pixels and the actual
   website crop at desktop/mobile widths, including a negative missing/stale-image
   control. Record a verdict for capture identity, privacy, semantics and rendering.
3. Establish an honest Plan case. Current `23-roadmap-board` forces Board; it
   cannot prove the Table/Plan workspace advertised by a different filename.
   Either add a dedicated fixture or caption the real Board image accurately.
4. Update Commandem, Scarcrux, README/docs images and marketing/social cards from
   one reviewed asset inventory, with explicit keep/replace decisions. Historical
   research/manuscript assets remain separately pinned and unchanged.
5. Review handbook/release/CLI changes before regeneration using the documented
   generator paths; run typed source parity and deployed-route/media checks on
   the exact candidate. Preserve the verified paper/author publication bytes.
6. Prepare a reviewable package before any publishing action. After an authorized
   deployment, verify actual public GET hashes, clean routes, thumbnails, crops,
   keyboard navigation and cache behavior. A local source update is not live proof.

## What remains unknown

This pass did not run Lighthouse/field Core Web Vitals, comprehensive contrast or
screen-reader checks, all interactive flows, the light palette, contact delivery,
download/installer validation, fresh native captures or a paid experiment. The
observed 390px layouts and two dialog behaviors cannot certify every page or
assistive technology. No Windows VM/native build was repeated.

Below-fold images reporting natural dimensions zero before scrolling were not
classified as broken: their direct public image GETs succeeded. Initial browser
connection/capture errors recovered after a fresh audit tab; they were not site
failures. An incomplete crawler attempt hit its own unique-page accounting guard;
the corrected bounded collector retained that negative and completed the stated
103-GET pass. No response or failure was silently excluded from the claim.

## Evidence and next work

Private audit root: `cm-website-media-audit-20261018`. It retains source/HTTP hashes,
raw crawl responses, per-site inventories, claim tables, root browser observations,
and independent provenance/core-copy reviews. The independently checked report
set includes:

- `COMMANDEM_MEDIA_INVENTORY.json`, `COMMANDEM_TECHNICAL_AUDIT.json` and
  `COMMANDEM_CLAIM_TABLE.json`.
- `PORTFOLIO_AUDIT.json`, `PORTFOLIO_SOURCE_TECHNICAL_ADDENDUM.json` and
  `ROOT_BROWSER_AUDIT.json`.
- `INDEPENDENT_REPORT_TRIAGE.json` and `INDEPENDENT_CORE_COPY_FINDINGS.json`.
- `MEDIA_REFRESH_MATRIX.json`, which proposes captures and acceptance, not new
  runtime or publication evidence.

Only the audit child closes. Mission 697 remains current for source-bound media
refresh; Mission 637's handbook work and Mission 647's versioned media/cache work
remain their own existing tasks. Portfolio guidance/media fixes belong in the
portfolio repository's own Mission/workbench. No existing publication, provider
certification, public release or broad Mission is restamped by this report.
