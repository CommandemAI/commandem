# Feature reference verification — 2026-10-04

Mission 646 (`m-cebc0bc3`), following Mission 645's local launch build. Trigger:
the owner requested strong reference/documentation covering app features.
Evidence: six workflow guides were not a feature inventory; independent app
registries could gain entries without changing documentation. Mechanism:
missing declaration-to-document binding, not missing tutorial marketing copy.

## Implemented and locally proven

- Eleven new reference pages: overview/search/glossary and ten chapters covering
  workspaces/Home, project tabs, planning/execution, context/history, Profiles/
  privacy, collaboration/extensions, navigation, Settings, source defaults and
  CLI commands. Shared navigation now exposes Reference on every page; source
  and build links retain `.html` for direct-file preview.
- 304 reviewed app declarations: 16 project tabs, 12 Settings categories, six
  workspaces, 17 Home widgets, five sidebar destinations, eight shortcuts,
  30 static palette entries, 138 static control labels and 72 stored-preference
  initializers. Every tuple maps to a real unique chapter anchor and index link.
- 161 visible CLI commands use the existing `man --json` contract, not a new
  command tree. The real CLI parity test passes without running those commands
  or contacting accounts. The index has 514 entries including explanations and
  glossary terms; that count is not the number of independently implemented
  product capabilities.
- `make site-verify`: 39-page build, source/dist local links, 17 site/publication/
  coverage fixtures, JS search controls and seven freshness fixtures pass. The
  source review binds content/extraction and selected production files to
  `75c8ed66`, dated 2026-10-04. No automatic build-time restamping.
- The negative control really adds a workspace to the source declaration and
  the gate rejects it as undocumented. Removed/changed tuples, malformed/missing
  targets, unsupported/duplicate enum cases and duplicate anchors are rejected.
- Real Chrome checks cover all 39 pages at 320px, 21 representative pages at
  1280px, seven delivered light-palette cases and the previous 22 handbook
  captures. Reference search verifies matching, type filtering, no-match,
  clear/focus and group expansion. Both source and built file layouts pass a
  complete DOM verdict with DNS unavailable and fetch/XHR forbidden, plus
  offline screenshots. Final overview changes received focused reruns.
- All 38 indexable pages score 100 automated accessibility and SEO in local
  Lighthouse. Nine representative light-palette audits also score 100. The six
  full-category representatives score 100 Best Practices and 99–100 Performance.
- Full Go/e2e and `go vet ./...` pass. No Swift production file changed, so no
  new app compile/Swift snapshot claim is made.

Temporary browser/Lighthouse evidence is under
`/tmp/commandem-reference-646.iAueqN`. This is a local evidence location, not a
permanent/public artifact or a research archive. Re-run the documented gates
when auditing another checkout or release.

## Failures and corrections retained

1. The first coverage run rejected all eight shortcut targets: authored anchors
   retained camelCase while the contract requires lowercase anchors. The
   targets, page IDs and search links were corrected together; coverage passed.
2. Initial direct-file Chrome checks emitted a completed passing DOM but the
   Chrome process did not exit before the 30-second deadline. The first run
   failed both cases; it was not reported as passing. This is the same observed
   headless-process behavior documented by the production screenshot helper.
   The test now waits for a complete explicit DOM verdict, then kills/reaps only
   its freshly created browser. Both cases pass without relaxing their search
   or network assertions.
3. Screenshot review found the initial reference search below the chapter
   catalog. Search moved above the catalog and its introduction was shortened
   for the narrow layout. Desktop/narrow/light and offline checks were rerun;
   this is a usability correction, not a new product capability.

## Confidence and remaining gates

Proven: coverage of selected source declarations, target/index consistency,
current CLI parity, bounded local search, specified browser controls and local
automated audit results. Source initializers are not live preference values;
expressions remain explicit rather than invented resolved defaults.

Not proven: every dynamic/contextual control, full implementation semantics,
provider sign-in, external sync writes, physical devices, screen-reader task
completion, live hosting behavior or public release artifacts. A listed surface
can expose limited capability; limitations are documented rather than silently
treated as universal support. Deterministic Matrix is not relabeled as a GNN.

No publication/deployment, source push, app/CLI installation, model run or study
mutation was performed. Installed CLI SHA-256 remains
`5d011b6ffebde7ef4096bbca41570b3872ded3fd6273d16ed596ac2ea2732d12`.
Mission 645's publication/artifact/contact gate and Mission 637's human
acceptance remain separate and open.
