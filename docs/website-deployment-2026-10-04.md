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
