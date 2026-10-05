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

## Limits and acceptance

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
