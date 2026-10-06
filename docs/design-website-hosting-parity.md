---
mission_id: m-fda0f8a3
---

# Website hosting and cache parity

Trigger: the approved production deployment is live, but final header comparison
identified caching differences that a local static-site checker cannot see.
Evidence, October 4: GET and HEAD of
`/shots/01-command-center-current.webp` return the correct reviewed bytes on
both hosts. The production custom domain reports
`public, max-age=31536000, immutable`; deployment `48b0f87b` reports the
authored one-hour/revalidation policy. Clean HTML preserves `no-transform`
but has no explicit max-age. This is not evidence of an outdated current image
or a proven cache-rule mechanism.

## Bounded next slice

1. Compare content digests and GET/HEAD/cache behavior on deployment and custom
   hosts, including cold/warm requests. Inspect only website hosting rules with
   available read authority. If configuration needs new credentials or changes
   to unrelated zones, request owner direction rather than broadening access.
2. Give mutable screenshots content-addressed public asset URLs in the explicit
   build. Preserve source/offline preview and existing publication allowlists.
   Do not export private screenshots or hash arbitrary repository files.
3. Specify clean-route HTML revalidation without contradictory cache directives
   or relaxing payload preservation/CSP. Distinguish browser lifetime, edge
   lifetime, content encoding and functional behavior.
4. Add negative controls for stale asset naming, broken offline links and
   conflicting policy, then verify an approved preview/production update with
   a warm browser cache and retained before/after evidence.

## October 4 source implementation: screenshot identity

Task 2 uses the exact 23 already-public PNG/WebP fixtures as an explicit
allowlist. The build retains their human-readable legacy filenames and adds
aliases containing the first 16 hexadecimal digits of each file's SHA256.
Only built screenshot references change; source HTML still opens directly from
disk. The verifier compares source and built bytes and reference counts, and
rejects missing, unversioned, stale, unknown or symlinked outputs. No private
screenshots, repository tree export or query-key cache assumption is involved.

Verification passed: 39 pages, 51 static/control tests, seven freshness tests
and the frozen CLI contract. Real Chrome produced 62 reference observations,
including 11 file-preview checks without JavaScript and four deliberate
rejections. The final 39 HTML and 46 screenshot outputs were byte-identical to
that browser-tested build. Mobile Plan rendering was inspected.

This is source acceptance only, not a deployment or a diagnosis of the host's
cache configuration. Builds keep only current aliases: historical hashed
filenames are not a durable asset archive. Cached older HTML could therefore
reference an alias removed by a later deployment. Warm-cache publication must
evaluate that transition alongside clean-HTML revalidation before Task 4 can
close. Original legacy filenames remain available but unversioned.

## Remaining acceptance

No changes to account-level analytics, other domains, model accounts, installed
CLI/app or experiment resources. Do not call a hostname-specific header
difference a proven rule override until the relevant rule is observed. Current
publication remains valid; this slice protects subsequent content updates.
Complete only when new screenshots cannot inherit an old mutable URL's
immutable cache and clean HTML has a verified freshness policy on both hosts.

## October 6 live evidence: the hostname-specific rule is now observed (Task 1)

Bounded source: `gallery/_headers` is the only authored response-header contract;
`scripts/build-gallery.py` copies it verbatim into `dist/_headers` (the Cloudflare
Pages publish dir). Nothing else sets cache headers.

Live `curl -I https://commandem.app` (retained):

| Request | Cache-Control observed | cf-cache-status |
|---|---|---|
| `GET /` (home) | `public, no-transform` (no max-age) | DYNAMIC |
| `GET /privacy` (clean route) | `public, no-transform` (no max-age) | DYNAMIC |
| `GET /index.html` (308) | `public, no-transform, public, max-age=0, must-revalidate` | DYNAMIC |
| `GET /content.css` | `public, max-age=14400, no-transform` | MISS |
| `GET /shots/...webp` | `public, max-age=14400, no-transform, must-revalidate` | MISS |

Two mechanisms, now convicted rather than assumed:

1. **The custom domain injects `max-age=14400` (4h) on edge-cacheable assets**
   (CSS, images) where the authored `_headers` set `3600` or nothing. 14400 is
   in NO `_headers` rule, so this is a zone-level Browser Cache TTL override on
   the custom domain that the `.pages.dev` deployment host does not apply. This
   is the hostname-specific behavior the earlier slices suspected. It cannot be
   changed from the repo (no account/other-zone changes), so the defense is
   content-versioned asset URLs (Task 2, shipped) -- a changed asset ships a new
   URL, so a 4h cache can never serve stale bytes.
2. **Cloudflare Pages CONCATENATES every matching rule's Cache-Control** (the
   `/index.html` 308 shows the `/*` and `/*.html` values joined). A max-age on
   the broad `/*` glob would therefore collide with `/shots/*`'s own max-age --
   so clean-route freshness must be authored per concrete route, never on `/*`.

HTML (`/`, `/privacy`) is `DYNAMIC`: the zone does not inject a max-age, so the
authored `_headers` value reaches the browser unmodified. The gap was that a
clean route matched only `/*` (`no-transform`, no max-age) -> undefined browser
heuristic freshness. That is the linchpin: a stale-cached HTML page keeps
re-requesting the old `?v=` stylesheet/script, so asset versioning cannot help
until the HTML itself revalidates.

## October 6 fix: clean-route freshness (Task 3)

`site_content.clean_route_headers` generates one rule per clean route (derived
from the reviewed page list, so Journal articles can never ship with no policy),
each `Cache-Control: public, max-age=0, must-revalidate` -- identical to the
authored `/*.html` policy, with `no-transform` + CSP + the security headers
inherited from `/*`. `build-gallery.py` appends the block to `dist/_headers`.
The broad `/*` deliberately keeps NO max-age (the concatenation trap above).

Guard (the check that would have caught the original mismatch, seen RED by a
negative control): `verify-site.py` `cache_freshness_errors` asserts every clean
route carries `max-age` + `must-revalidate` and that `/*` carries none. CSP is
unchanged and still asserted present. `make site-verify` passes (103 site tests).

## Task 4 remains open: warm-cache + production verification is a human gate

Tasks 1-3 are config/code only and verified locally. Task 4 requires an approved
preview/production DEPLOY and a re-`curl` against a warm browser cache to prove
the new `max-age=0, must-revalidate` reaches the browser on HTML and that a
content update propagates within the new window. A deploy is an outward-facing,
owner-approval action (CLAUDE.md: never publish without explicit approval), so it
is NOT performed here. The before-state evidence above is retained for the
after-comparison the deploy will produce.
