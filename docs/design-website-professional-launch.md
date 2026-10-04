---
mission_id: m-95d85e06
---

# Professional website launch

Owner-approved scope, October 4, 2026. Mission 645 implements the full website
audit remediation, professional handbook, release hub, capability matrix,
research center and Commandem Journal. Publication was explicitly approved
later that day and completed; see `docs/website-deployment-2026-10-04.md`
for actual production evidence. Further publication remains separately approved.
Mission 637 retains its human task-finding/screen-reader acceptance; automated
checks here do not close that task.

## Trigger, evidence, mechanism and confidence

The owner requested a professional launch site after a live/local audit.
Production Docs and Blog returned 404. Marketplace targeted a missing
`#showcase` fragment and an obsolete registry host blocked by its CSP. Its
fallback hid the registry failure. Cloudflare injected an Insights script
blocked by CSP. Both catalog copy helpers reported success when clipboard
access rejected or was absent (executed negative controls). Local handbook
freshness failed on the additive announce help change in `cobracmd.go`.

Fresh mobile Lighthouse: Home 100/100/92/100; Marketplace 99/96/92/91;
Recipes 99/95/92/91; Privacy, Security and Playground 99/100/92/100;
local Docs 100/96/100/100 (performance/accessibility/best-practices/SEO).
Contrast, accessible card names and color-only handbook links failed. Local
22 Chrome captures, 19 CLI cases, five link fixtures and seven freshness
fixtures passed. The overall freshness release gate correctly remained red.
Six live pages, 60 references and 18 unique local targets were checked.

Mechanism: source/deployment drift, success-shaped fallback states and
incomplete adoption/evidence navigation. Correct those mechanisms and provide
task-oriented material; do not claim that adding more prose repairs runtime
or hosting configuration. No legal compliance or screen-reader certification
is implied. The live research study, account roots, installed CLI/app and
scorer are outside this Mission.

## Architecture and publication boundaries

Keep the dependency-free static site and `.html` file-preview contract.
Use shared local styles/navigation helpers, permanently addressable pages,
semantic headings and bounded client-side interactions. All essential prose,
links and catalog fallback content remain understandable without JavaScript.
No remote fonts, analytics, signup, comment service or new CMS dependency.

Use authored, reviewed copy, fictional illustrations and public-safe excerpts.
No raw private research roots, account identities, transcripts, secrets or
private source links. Source revisions identify a review, not installed or
published artifact parity. Never invent available downloads, signing,
notarization, contact addresses, support SLAs, provider parity or causal rates.

Hosting's Insights injection is a deployment setting, not a reason to expand
script-src. Preserve CSP; document disabling unwanted injection and verify it
after authorized deployment. Version screenshots before assigning immutable
cache lifetimes; do not promise an unverified hosting change is deployed.

## Deliverables

1. Catalog reliability: same-origin registry only, explicit degraded/offline
   state and bounded request deadline; truthful clipboard success/failure with
   selectable fallback; source-unavailable disclosure for remote artifacts;
   readable badges and accessible card labels.
2. Shared navigation and dedicated workflow pages for install/first project,
   named accounts, Saved Views, bounded dispatch/gates, collaboration and
   context handoff; troubleshooting and provider capability matrix. Illustrate
   important scope/flow relationships with native HTML/SVG, not marketing art.
3. Release hub, requirements, update/uninstall guidance, release-note policy,
   safe support and contribution paths. No working public download until an
   approved artifact exists. Private security contact provisioning is an
   explicit owner prerequisite, never a fabricated mailbox.
4. Research center: methods, instrument controls, treatment delivery,
   completion versus scoring, infrastructure exclusions, separate arms and
   confidence. Retain negative/amended results. Dated snapshots never become
   a live scoreboard or an active-GNN claim.
5. Commandem Journal with Development, Research and Release categories,
   stable article URLs, reviewed dates/versions, correction policy and RSS.
   Initial articles explain verification, experimental limits, cross-provider
   continuity and local-first multi-account architecture. Development posts
   link relevant guides; research posts separate observation from inference.
6. Freshness, source/output links, metadata, RSS, interaction controls,
   desktop/narrow screenshots, automated accessibility and local CLI tests.
7. Separately approved deployment and post-deploy verification. This stays
   pending until the owner approves publication and required contacts/artifacts
   are available. The Mission is not marked complete on a local build alone.

## Acceptance and falsification

- Missing guide/RSS/article targets, unsafe external catalog URLs, absent
  evidence fields or a fabricated download fail the local release check.
- Copy rejection must show failure, not Copied. A timed-out/unavailable
  registry must preserve the baked catalog and identify degraded freshness.
- All catalog kinds preserve distinct trust boundaries; unavailable source
  cannot be presented as reviewed source.
- Freshness remains fail-closed on changed contracts/content and expired
  review. Deliberate review updates are recorded, never automatic restamps.
- Verify true 320/390/1280-pixel layouts, keyboard focus, search/filter states,
  JS errors, light/dark contrast and actual pixels. Lighthouse is evidence,
  not certification of human usability or all WCAG requirements.
- RSS must be parseable, deterministic and link stable public article URLs;
  future/scheduled drafts are not exposed as published articles.
- Full Go/e2e and mandatory commit gates pass before landing. No installs,
  study launches, Docker scoring, account switches or public deploys occur.

## Editorial cadence

Prepare a substantive launch set first. Thereafter target one development
update weekly and research reports only when an adjudicated milestone warrants
them; publish negative results as readily as positive ones. Release notes track
actual approved releases, not every internal build. A backlog or failed study
does not justify an invented result. Human review, privacy/export review and
explicit publication approval are required before the initial public launch.

## Reliability foundation verification

The shared helper passes actual success/rejection/unavailable clipboard
controls, registry success/schema/error/offline/deadline controls and proxy
method/path/upstream-failure controls. Bundled items render before community
requests finish. Remote artifact source is explicitly unavailable, not claimed
reviewed. The proxy admits only catalog GET/HEAD and refuses upstream redirects.
The site builder refuses an external registry override.

The first build correctly rejected this session's inherited obsolete registry
override. A prematurely parallel browser run then failed because that rejected
build had produced no Docs page; its CLI cases passed. With both registry
override variables explicitly unset, site build, six link/control fixtures,
seven freshness fixtures, 22 Chrome captures and 19 real CLI cases passed.
Actual 390-pixel degraded-catalog and 320-pixel handbook pixels were inspected.
Full Go/e2e passed, including the 47.170-second e2e package. No tests were
weakened and no installed executable changed.

Manual freshness review compared source 805fbdfb with 9254d714: only the
additive exact-address announce help descriptions changed in the pinned CLI
contract, with no handbook command change. The reviewed metadata and hash were
deliberately updated after that inspection, and the browser/CLI gates rerun.
Hosting analytics removal, final Lighthouse and public deployment remain open.

## Expanded launch slice

The site now has 28 explicit pages, six dedicated workflow guides, release/support
paths, capabilities/troubleshooting, two dated research reports and four substantive
Journal articles. RSS/sitemap are deterministic reviewed outputs; drafts and future
dates are excluded. The editorial calendar lives in
`docs/website-editorial-calendar.md`. The launch audit records exact scope, failed
link controls and corrections in `docs/website-launch-audit-2026-10-04.md`.

Final local evidence: 60 ordinary/offline/search browser captures and four authored
light-palette captures; 19 isolated CLI cases plus verification-help flags; ten
site/publication/JavaScript fixtures and seven freshness fixtures; full Go/e2e and
vet. All 27 indexable pages now score 100 automated accessibility and SEO. Six
full-category Lighthouse pages score 100 best practices and 99–100 performance;
six representative light fixtures score 100 accessibility/SEO. Local empty registry
fixtures do not prove live service health. Human acceptance and hosting removal
remain separate. No source push, deployment, install, model run or study mutation.

The first expanded audit caught regressions in two newly added inline links:
Home accessibility 95 and Playground 96, both color-only link failures. Their
selectors and measurements are preserved in the audit. Underlined inline text
links fix the convicted mechanism; real focused reruns return 100. Screenshot
review also exposed an oversized mobile TOC, now initially collapsed with an
expandable native details control. No failing test was removed or weakened.
