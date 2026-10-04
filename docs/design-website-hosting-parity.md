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

No changes to account-level analytics, other domains, model accounts, installed
CLI/app or experiment resources. Do not call a hostname-specific header
difference a proven rule override until the relevant rule is observed. Current
publication remains valid; this slice protects subsequent content updates.
Complete only when new screenshots cannot inherit an old mutable URL's
immutable cache and clean HTML has a verified freshness policy on both hosts.
