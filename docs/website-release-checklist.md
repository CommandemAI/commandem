---
mission_id: m-5d574c56
---

# Website handbook release check

Run this before any approved website publication or product release. This is
not publication authorization. The Journal is now part of the local launch build.

Mission 645 now includes an owner-approved local Commandem Journal build.
Publishing it remains separately approved. Node is required for the site's
dependency-free JavaScript failure controls; no npm package install is needed.

Mission 646 adds the complete declared-feature reference to this build. Follow
`docs/reference-maintenance.md` when changing registries, controls or CLI help.
Coverage of selected declarations is not certification of every runtime path.

Cloudflare Web Analytics is intentional (owner decision 2026-12-02): the Pages
project injects the beacon and the CSP allows its two hosts. Never hand-add the
tag to static pages (double count). Before deployment, prevent any OTHER
unwanted injection rather than widening the CSP further. Keep the versioned `public, no-transform` response contract
or verify a scoped hosting configuration disables it. Inspect real browser
requests: a Pages project read and ordinary curl can miss conditional injection.
Production previously injected a script CSP blocked. Require
same-origin `/api/registry` for catalog requests and inspect degraded states.
Never publish a catalog compiled with an obsolete external registry override.
Workers supports `redirect: "manual"`, not `"error"`; reject the resulting
3xx status explicitly. A Node mock alone does not certify edge compatibility.
Inspect finite proxy failure codes and verify all three real registry routes.

1. Run `make site-verify` in the repository. It builds locally, checks links
   and fragments in both layouts, and verifies handbook freshness. It does
   not install the app or CLI, contact a provider, or deploy the site.
2. If the freshness gate fails, review the changed source contracts and the
   handbook's actual examples. A matching hash is not a correctness proof.
   Rewrite affected copy, verify examples, then deliberately update the review
   date, source commit, release label and SHA-256 evidence in
   `gallery/docs-review.json`. Keep the three corresponding metadata values in
   `gallery/docs.html` consistent. Never automatically restamp to pass a build.
3. The reviewed source must be an ancestor of the checkout and contain the
   pinned build, account, roles, Saved Views, settings, notification,
   collaboration and transition contracts. The manifest
   also pins the entire handbook, including its search. A changed pinned file,
   missing/ambiguous evidence or review older than 30 days fails closed.
   Expand `CONTRACTS` in `scripts/verify_docs_freshness.py` when new procedures
   depend on other implementation files. This coverage is a floor, not a claim
   that every product behavior is captured by those files.
4. Run the real CLI/example and Chrome checks after building:

   ```sh
   COMMANDEM_SITE_DOCS_BROWSER=1 go test -count=1 -v ./test/e2e -run '^TestSite(Docs|Launch|Reference)'
   make docs-a11y   # scripted task-finding + keyboard + screen-reader-semantics
   ```

   `make docs-a11y` drives real headless Chrome over the built handbook and
   fails if a reader cannot find a guide for a common task through the search,
   if a control is not keyboard reachable with a visible focus ring, or if a
   page's heading outline, landmarks, image alt text or link text regress. It
   self-tests against planted defects first, so the gate is known to go red. It
   is scripted behavior, NOT a live screen-reader announcement or human study.

   Inspect desktop and narrow screenshots, including result and error states.
   Search indexes seven page sections with at most 80 query characters and
   eight words. It never sends or persists a query; the whole handbook remains
   readable without JavaScript or if index initialization fails.
   The separate reference index covers declared app surfaces and CLI summaries,
   with a 160-character local query and type filter. Check match, no-match,
   clear, group expansion and direct-file search with networking unavailable.
   Its exact declaration-to-anchor coverage and real CLI contract parity must
   pass; do not replace a missing target with an unreviewed placeholder.
5. Open `gallery/docs.html`, `gallery/reference.html` and their `dist/`
   counterparts directly for offline preview.
   Keep `.html` navigation; do not require hosting-specific suffix guessing.
   Scripted task-finding, keyboard reachability and screen-reader SEMANTICS are
   gated by `make docs-a11y` (step 4). That proves the DOM and ARIA behave
   correctly; it does not prove what a real screen reader actually SAYS. The
   genuinely scriptable remainder of that gap is closed by
   `scripts/check_docs_voiceover.cjs`, which drives the real macOS VoiceOver
   engine through its own AppleScript dictionary (not a simulation) and
   asserts its REAL spoken announcements:

   ```sh
   make docs-a11y-voiceover-check   # safe: inspects the dictionary + permission
                                     # state only; never launches VoiceOver
   COMMANDEM_DOCS_VOICEOVER=1 node scripts/check_docs_voiceover.cjs --run /tmp/commandem-voiceover
   ```

   The `--run` form is a separate, loud opt-in on purpose: it genuinely mutes
   system volume, launches VoiceOver, and briefly takes over a Safari window
   (muted, and it restores your volume and quits VoiceOver's helper
   processes afterward even on failure), so it is intentionally not wired
   into `make docs-a11y`, `site-verify`, or any other target that could run
   it by accident. On a macOS account where VoiceOver has never run, the
   first `--run` may show VoiceOver's own one-time Quickstart tutorial
   window and/or an Apple Events consent prompt; both need a human to
   dismiss/approve once (see the script's own header and
   `docs/design-637-website-documentation-guides.md` for the directly
   observed evidence), after which it runs unattended.

   What remains genuinely human even after that one-time setup: whether the
   announcement sounds natural (voice, pacing, phrasing) is a perceptual
   judgment no script can make, and cross-screen-reader parity (NVDA/JAWS on
   Windows) cannot be exercised from macOS at all. Both stay a separate,
   still-open acceptance; the scripted gates above do not certify them.
   Optional cached-Lighthouse audit (no dependency installation):

   ```sh
   node scripts/audit_site.cjs /tmp/commandem-site-audit
   node scripts/audit_site.cjs /tmp/commandem-site-light-audit --light-only
   ```

   The local registry is an explicitly empty fixture, not a production health
   check. The light-palette fixture suppresses authored dark media overrides;
   it does not certify OS theme switching. RSS excludes drafts/future dates,
   and sitemap/build outputs come from explicit reviewed inputs, never a glob
   of arbitrary/private HTML. Inspect the new pages, not only the handbook.
6. Compare the release label and examples against the artifact being released.
   `pre-release` and a reviewed source SHA are not an installed app version or
   a public download promise. Planned guides must remain explicitly planned.
7. Record launch verification on Mission 645 and keep Mission 637's human
   acceptance open until observed. Obtain separate publication approval before
   deployment.
8. Deploy the reviewed `dist/` from the same checkout after approval.

   ```sh
   ./scripts/deploy-website.sh
   ```

   The script rechecks the static site and confirms that the package matches a
   fresh tracked-input build before running
   `wrangler pages deploy dist --project-name polaris-gallery --branch main`.
   Record the returned deployment ID and check the live pages, headers, and
   browser requests. Source publication and visibility changes require their
   own approval.

## Why this gate exists

Trigger: the owner asked for usable, current website guides. Evidence: the
first slice had only primers and review metadata; nothing detected a changed
contract or stale review. Mechanism: date labels alone survive implementation
changes. Change: bounded offline search derives from visible text, while the
release check binds that text and named source contracts to explicit review
evidence. Confidence: hashes and fixtures detect specified drift, not semantic
truth, screen-reader usability, installed-version parity or training consent.
