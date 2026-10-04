# Production website publication, October 4, 2026

Mission 645 (`m-95d85e06`). The owner explicitly requested website deployment.
This approves the reviewed website, not repository visibility, source/package
publication, app installation, study intervention or an unverified app download.

## Preparation and causal review

Target: existing Cloudflare Pages project `polaris-gallery`, production branch
`main`, custom domain `commandem.app`. Prior production deployment for recovery:
`b99c1b6d-77f7-410b-9d03-1483546f8143` (source `162dfe9`). Project configuration
reports no Pages analytics token/tag; the existing live homepage has no Insights
script. No CSP exception or unrelated hosting configuration change is needed.

The initial `make site-verify` failed the freshness gate on
`cmd/commandem/cobracmd.go`. Review of its diff from source `75c8ed66` identifies
only the new Board history/privacy filters and explicit reply/acknowledgement
flags from Mission 644. The visible `man --json` contract is unchanged: still
161 commands and 514 reference search rows. The collaboration guide/reference
now describe read-only retained history, bounded opt-in Board excerpts, Strict
and Incognito suppression, exact reply references and peer-claim limitations.
The freshness contract additionally pins `board.go` and the history projector.
Review metadata binds the actual source `9c0718f9`, not an installed version.

The corrected gate passes all 39 pages, local links/fragments, 17 site/coverage
fixtures, JavaScript failure/search controls and seven freshness fixtures.
The build publishes explicit reviewed HTML/assets and builtin/community catalog
data, not private state or arbitrary repository files. Public app artifacts and
a monitored support/security contact remain explicitly unavailable; no invented
downloads or contacts are introduced. Human handbook acceptance remains 637.

## Publication evidence

Initial production deployment: `3530821a-bca1-430c-af92-54039e5e862e`,
source `8762abbde21e35099fea58ad38fac795bf80d825`. All 76 served static
assets (39 HTML pages) match the reviewed build byte-for-byte. Six clean-URL
redirects take one 308 hop; an unknown route returns the actual custom 404.
Static CSP, HSTS, frame, MIME and referrer headers pass. RSS and sitemap match.
Eight real live desktop/mobile renders pass the functional assertions; reference
search has 514 rows, 34 account matches, working no-match and clear controls.

The strict production browser gate failed: browser HTML receives an injected
Cloudflare Insights script even though project metadata has no analytics field
and ordinary HTTP responses lack the injection. Reproduced with HTML Accept,
compression and a Chrome user agent; CSP correctly blocks it. The earlier
project-only analytics inference was incomplete. Existing deployment credentials
cannot read RUM configuration (403), so removal needs the owner's hosting
dashboard or appropriately scoped credentials. Do not widen CSP or count this
as a clean browser diagnostic gate.

Registry GET/HEAD fail with 502, while direct upstream HTTP returns valid JSON.
The deployment-host response preserves the proxy's JSON unavailable state;
custom-domain responses can instead return an HTML/plain Cloudflare 502 page.
POST 405 and an unlisted path 404 pass. Bundled entries remain available and
remote refresh is explicitly incomplete, not a successful empty catalog.

A preview-only routing hypothesis test added `global_fetch_strictly_public`
without changing production: deployment `79103151`. All three endpoints still
returned 502. This did not support the routing hypothesis. Revert the preview
flag; instrument only finite public failure codes to identify the actual stage
without leaking exception text, credentials or upstream bodies.

## Convicted runtime defect and correction

The finite preview failure code identifies the fetch stage. A local control
through the installed Cloudflare Miniflare/workerd runtime reproduces a
`TypeError` for `new Request(..., {redirect:"error"})`: the edge runtime
supports only follow/manual. The manual control is accepted. The earlier Node
fetch mock accepted the unsupported option, so it did not validate edge-runtime
compatibility. Change only to manual mode; the existing non-2xx check still
rejects every redirect. Node controls explicitly retain a 302 failure case,
finite failure codes and no credential/exception-body disclosure.

Cloudflare documents that `Cache-Control: public, no-transform` prevents
automatic beacon injection. Add this versioned payload-preservation contract,
not a CSP exception or account-level analytics change. Existing specific cache
lifetimes remain in the Pages build; custom-domain overrides need separate live
comparison. It can also prevent intermediary compression/optimization;
verify actual browser headers and rendering rather than assume a zero-cost
change. Source: https://developers.cloudflare.com/web-analytics/faq/

A second handbook reminder caught two newly landed metrics flags, not a new
command or reference surface. Reviewed their actual help and read-only privacy
implementation, documented Strict/Incognito and incomplete evidence, and bound
product contracts to `70bbf6c9`. Hosting headers/proxy are separately pinned
authored website assets. Public copy now distinguishes publishing the Journal
from releasing the app.

## Verified corrected production

Deployment `48b0f87b-4904-4fff-897a-4f3c2a407fc3`, production branch `main`,
source `31e1bb613a428805e81086e61a485f063f98957d`.

- All 39 pages and 76 served static files match the reviewed build exactly.
- Six checked clean-URL redirects are one-hop 308s; the custom unknown-route
  response is 404, not a homepage fallback. RSS and sitemap match.
- CSP, HSTS, MIME, frame and referrer protections pass. Actual browser responses
  carry `no-transform` and no injected beacon. Eight strict live desktop/mobile
  checks report zero JavaScript, resource or CSP diagnostics. New screenshots
  were inspected. The 514-row reference filters, no-match and clear work.
- Recipes, plugins and skills proxy GET return 200 with valid real JSON:
  zero recipes, zero plugins, three skills. These are actual upstream results,
  not the empty local fixture. Bundled catalog entries remain independent.
  HEAD 200, POST 405 and unknown proxy path 404 prove the read-only allowlist.
- Corrected proxy through real local workerd returns HTTP 200 as well. All
  site/freshness/control fixtures and focused updated-page/offline/CLI checks
  pass after the corrections; the earlier full website browser suite passed.
- Support and release pages explicitly withhold unverified contacts, SLA and
  public app downloads. Website publication is not source or app publication,
  physical-device/screen-reader certification, or Mission 637 human acceptance.
- Installed CLI SHA-256 remains
  `5d011b6ffebde7ef4096bbca41570b3872ded3fd6273d16ed596ac2ea2732d12`.
  No study roots, scorer, containers, app or model accounts were changed.

The initial failed production probe, refuted preview flag and conditional
analytics discovery above remain part of the record. A Miniflare-generated
local CF trace cache temporarily blocked landing; it was removed without
publishing it. The deployment contained only allowlisted website assets and
the Functions bundle, never that cache.

## Remaining hosting parity follow-up

Current screenshot bytes are correct. However, GET and HEAD for
`/shots/01-command-center-current.webp` show one-year immutable caching on
`commandem.app`, versus one hour/revalidation on the deployment hostname.
The hostname-specific cause is not established; no cache-rule or credential
mutation was attempted. Clean HTML has `public, no-transform` without an
explicit max-age. Track versioned screenshot URLs and explicit clean-route
freshness separately on Mission 647. This does not invalidate the observed
current renders, but future replacements must not assume client cache refresh.
