---
mission_id: m-5d574c56
---

# Website documentation and guides

Status: procedures and automated checks verified locally; human/accessibility
acceptance remains open. Owner requested this Mission on 2026-10-03; publication is
a separate decision. This is not the deferred blog or editorial calendar.

## Causal chain

Trigger: the owner wants more release-ready workflows and a website guides
section. Evidence: product contracts live in repository designs and CLI help;
the public-facing handbook has not been certified against those contracts.
Mechanism: implementation evidence is organized for contributors rather than
someone trying to configure a project, recover a session, or resolve a sync.
Change: create a task-oriented, searchable, version-aware handbook with explicit
capability limits and verified examples. Confidence: the need is owner-stated;
task-finding usability remains unmeasured. The inventory and responsive defects
below are observed, not inferred from older architecture prose.

## Information architecture

- Start: installation, prerequisites, first project and first agent conversation.
- Configure: Profiles, accounts, Loadouts, workspace settings, Saved Views and
  project defaults; explain which values are pane-, project- or Profile-scoped.
- Work: Plan, Campaigns/Missions, Monitor, approvals, receipts and Replay.
- Collaborate: Private Notes, Local Comments, addressed Board Messages, optional
  tracker destinations, exact review, retries and conflict resolution.
- Connect: Matrix context bridges, provider/account switching, capability and
  privacy limits. Deterministic retrieval is not described as an active GNN.
- Recover: quota/model-capacity errors, notifications, offline state, session
  ownership, update/relaunch and diagnostics without exposing credentials.
- Reference: navigation glossary, CLI links, supported/degraded/unavailable
  capabilities, troubleshooting and release-specific changes.

Each guide names its verified release/commit, intended platform, prerequisites,
steps, expected result, recovery route, capability limits and evidence source.
Use fictional fixtures only; screenshots must not contain personal data,
private projects, credentials or transcript content from real users.

## Implementation and acceptance

1. Audit the website repository and select its existing build/navigation/content
   mechanism; do not introduce a separate documentation app without evidence.
2. Add a Docs entry and guide landing page, task categories, accessible headings,
   breadcrumbs and stable URLs. Preserve the existing `.html` local-preview
   contract and validate source and built-output cross-links.
3. Write and verify the installation, Profile/account, Saved Views, notifications,
   Notes/Comments and provider-transition guides against the shipped contracts.
   Planned features are labelled planned; unavailable actions have alternatives.
4. Add a bounded static search/index and release metadata using the existing site
   stack, with empty/no-result/error states and no analytics or remote search
   dependency by default. Define an update check in the release checklist.
5. Run the site build/link checks, desktop and narrow-screen screenshots,
   keyboard/accessibility checks, stale-example checks and task-finding review.
   Prepare an offline preview. Deploy only after separate publication approval.

## Guide procedures slice, 2026-10-03

Trigger: Task 3 was still a set of primers, not usable procedures. Change:
the handbook now names prerequisites, steps, expected outcomes, recovery and
capability limits for installation/first project, named accounts/Profiles,
project-default two-agent Saved Views, notification controls, local
Notes/Comments versus external delivery, and reviewed provider transitions.
The Work section still labels guided dispatch examples as planned; this slice
does not imply a complete product manual.

Source review caught the incorrect `comment destination show PROJECT` example;
the real-binary test then rejected the invented plural `comments` command.
The corrected contract is `comment destination PROJECT` and
`comment thread PROJECT`. Both failures informed the guide before landing.
Nineteen real CLI cases now run in an isolated HOME, including account-root
creation and durable Mission-comment write/read. Provider login and dependency
readiness are help-only; no live authentication or model generation is tested.

Review coverage deliberately expands from four to fifteen source contracts:
build commands, CLI routing, account/roles, comment/notes, transitions/retries,
Saved Views, Settings/Profile controls and notification policy/feed. The
handbook metadata and byte manifest reference reviewed source `149401cd`.
Hashes detect specified drift, not semantic correctness or installed parity.

Browser verification adds six fragment-targeted guide captures at 1280 and
320 pixels to the existing sixteen page/search/offline captures. Twenty live
DevTools renders passed JS-error, overflow, visible navigation and DOM-focus
checks, including the search behavior/error fixtures; two direct-file captures
passed PNG dimension checks, not JavaScript diagnostics. Actual ordered
procedure presence is asserted. Desktop collaboration
and narrow account/notification pixels were inspected; no clipping was observed
in those captures. These are scripted and agent-inspected results, not a human
task-finding or screen-reader study. Task 5 remains open for that acceptance.

Build/link checks, five link fixtures, seven expanded freshness fixtures and
the real CLI cases pass. Installation examples are documented but not executed;
no shared binary replacement, live private-provider write, website deployment
or other experiment intervention is part of this slice.

## Non-goals

No blog launch, undocumented SaaS promises, automatic public deployment,
provider-consent claims, account credentials or new training requirements.
Developer architecture remains in the repository rather than duplicated as a
second competing source of truth. Guides link to verified reference material.

## First slice: navigation and evidence, 2026-10-03

### Observed inventory and mechanism

The actual `scripts/build-gallery.py` baseline produced seven pages: index,
recipe gallery, storefront, playground, privacy, security and 404. There was
no Docs page or primary Docs entry. The older recipe-gallery document's
two-page inventory and playground-removal statement did not describe the
current builder; that historical note is retained with an explicit supersession.
The build already uses self-contained HTML and local assets, so this slice
does not introduce a documentation framework, remote search or dependency.

The Marketplace Product link targeted `index.html#showcase`, but the homepage
uses `#product`. The previous checker validated file existence, not fragments.
It now checks static fragment destinations in both source and built layouts,
with five hermetic fixtures, and is run by `make site-verify`. Extensionless
links still fail the local-file contract; no hosting-specific fallback was added.

The initial browser assertions measured horizontal overflow of 447 pixels on
Marketplace and 696 pixels on Playground at both 390- and 320-pixel viewports.
The navigation rows were wider than the viewport. Responsive wrapping and
hiding the non-interactive GitHub-soon badge removed those measured failures;
Docs remains visible and focusable. Homepage and Docs passed those same
assertions before the fix. No unrelated page structure was rewritten.

### Frozen navigation and scope

`gallery/docs.html` and built `dist/docs.html` use the seven categories above,
with stable `docs.html#start`, `#configure`, `#work`, `#collaborate`, `#connect`,
`#recover` and `#reference` destinations. The page has a Home breadcrumb,
focusable skip destination, current-page navigation and visible review date
and source commit. Metadata references `f9c5b7da`, the recovery implementation
actually reviewed, rather than claiming that all installed builds include it.

The short primers explicitly distinguish local save from external delivery,
agent completion from verified outcome, native resume from cross-provider
handoff, and deterministic Matrix retrieval from a trained GNN. Full
installation, account, Saved Views, notification, collaboration and transition
procedures remain Task 3. The metadata is not a static search implementation
or the release-checklist freshness gate; Task 4 remains open.

### Verification and confidence

- `make site-verify`: eight built pages, five checker fixtures, source and built
  local links/fragments intact. Source and built Docs bytes are identical.
- `TestSiteDocsCLIExamples`: nine real CLI cases in an empty test HOME passed.
  Dependency preflight was checked via help only: no provider auth probe or
  model turn was launched. This proves spellings and safe empty-state wiring,
  not provider readiness on a physical installation.
- Opt-in `TestSiteDocsBrowser`: twelve Chrome renders passed across Docs, Home,
  Marketplace and Playground at 1280, 390 and 320 pixels. No captured JS errors,
  no document-width overflow, and the Docs entry stayed visible and focusable.
- Two additional desktop Chrome screenshots opened source and built Docs via `file://`.
  Desktop and narrow Docs plus corrected narrow navigation pixels were inspected.
  Evidence remains local; it is not published or represented as a public release.
- A first attempt at narrow `file://` capture through the older command-line
  screenshot helper produced clipped images: the layout did not match the
  requested capture width. A minimum browser window width is a suspected cause,
  not diagnosed here. Those images were rejected, not
  accepted as mobile evidence. The direct-file checks use 1280 pixels; mobile
  evidence uses the verifier's actual DevTools viewport metrics above.
- Reusing a non-empty offline PNG path also exposed the older helper's early
  poll: it can accept the existing image before Chrome writes a new one. The
  test now allocates a fresh empty destination for every capture and checks
  decoded PNG dimensions. It does not weaken verification or patch the shared
  capture implementation based on an unmeasured browser-layout hypothesis.
- Focus assertions prove DOM focusability and a real skip-link destination.
  They do not certify full keyboard sequencing, screen-reader behavior or human
  task finding. Task 5 remains open for that broader acceptance and final guides.

Reproduce after building the local site:

```sh
make site-verify
COMMANDEM_SITE_DOCS_BROWSER=1 go test -count=1 -v ./test/e2e -run '^TestSiteDocs'
```

An optional `COMMANDEM_SITE_DOCS_EVIDENCE_DIR` retains the generated PNGs in a
dedicated local directory. Normal Go runs skip Chrome unless explicitly opted
in; the command-example test always runs. No app/CLI installation, experiment
control, account switching or website deployment is part of this slice.

## Search and release freshness slice, 2026-10-03

Trigger: Task 4 remains unfinished after the navigation foundation. Evidence:
the handbook has seven primers but no search; its review labels alone cannot
detect a changed source contract. Mechanism: unbound metadata survives code
and content changes. Change: derive a bounded search index from the visible
sections and bind handbook review to explicit source/file evidence.

Search is self-contained in `gallery/docs.html`, uses no fetch, storage,
analytics or dependency, and matches all entered words against the seven
visible sections. Queries are limited to 80 characters and eight words;
results never exceed seven. Query text is never interpolated as HTML. Results
link to existing category anchors and show bounded text around the matched
term. Empty, no-result, over-limit and initialization-error states are
explicit. JavaScript-disabled or error states retain the full handbook and
category navigation, not an empty results-only page.

`gallery/docs-review.json` pins the handbook bytes and the four actual account,
roles, transition and retry contracts named by the current CLI examples. The
metadata still describes pre-release source `f9c5b7da`, not an installed build
or complete handbook. `scripts/verify_docs_freshness.py` checks exact coverage,
SHA-256 digests, unique schema/metadata, matching review labels, a review age
of 0 through 30 days and the pinned source's ancestry and contract bytes.
It fails closed and does not rewrite or automatically restamp evidence.
`make site-verify` runs this gate; the deliberate review workflow and coverage
limits are in `docs/website-release-checklist.md`.

Verification:

- Full Go/e2e suite passed. No Swift implementation changed.
- Site build, five link fixtures and seven freshness fixtures passed. Negative
  fixtures reject changed content/contracts, stale/future dates, coverage loss,
  invalid schema/digests/source, duplicate evidence and mismatched source bytes.
- Sixteen opt-in Chrome captures passed: the twelve existing desktop/narrow
  renders, two search behavior/error fixtures and two direct-file desktop
  previews. All nine actual CLI example cases passed again.
- Browser assertions exercised empty results, account and multiword queries,
  actual fragment destinations, no-result and markup-shaped queries, the word
  bound, clearing/focus restoration and deliberate index failure. Desktop,
  320-pixel and result/error screenshots were inspected. An initial result
  snippet was legally correct but unhelpfully showed a generic section opening;
  it was changed to matched context and the browser suite rerun successfully.

Confidence: Task 4's bounded search, metadata and freshness workflow are
verified locally. Hashes detect specified drift, not semantic truth. Four
contracts are a coverage floor that must expand with new procedures. Task 3's
full guides and Task 5's full keyboard, screen-reader and human task-finding
acceptance remain open. No deployment, blog, installed artifact refresh or
experiment change is included.

## Queued acceptance slice, 2026-10-04 (item 3 of 4)

Owner request: finish handbook visual, accessibility and navigation verification
following the reliability report. Preserve authored .html links and offline
preview. Re-run existing site build/link/freshness contracts, inspect narrow and
desktop screenshots, verify keyboard navigation, headings, accessible controls,
search empty/error states and guide deep links. Fix only observed defects and
record the exact page/viewport/interaction evidence. Scripted task-finding checks
and agent inspection are useful evidence, but do not satisfy the remaining human
or screen-reader study by renaming them. Keep publication, slides, capstone
presentation edits and active product/experiment files outside this slice.

## Approved product queue, 2026-10-05

Trigger: the owner approved the recommended follow-ups and confirmed Claude owns
Mission 662. Evidence: installed build 3141 identifies chat-tabs commit
`6dc3d227`; the handbook freshness check reports seven changed source contracts.
Mission 658 still has failed fallback receipts and unverified Never callbacks;
Mission 608's mobile reader conflates failed reads with empty comments; Mission
663 distinguishes local queue acceptance from actual provider steering.

The following durable records are staged for project Commandem, provider Codex,
role super and mode plan. No runner was started. Model, effort, Profile and
available quota must be checked at dispatch; omitted values are unresolved,
not claims about which account or model will execute the work.

| Order | Mission and bounded scope | Queue record |
| --- | --- | --- |
| 1 | 637: release identity checks and semantic handbook freshness review | `1791218213-1471d0d95ed1` |
| 2 | 658: fallback scrolling acceptance and queued Never controls | `1791218258-f622e8df6256` |
| 3 | 608: mobile Local Comments errors, Retry, timestamps and reply context | `1791218258-a55ac74924d3` |
| 4 | 663: steering preregistration and synthetic validation readiness | `1791218258-aed9adecce78` |

### Dispatch order and ownership

Finish item 1 before dispatching items 2 and 3. Items 2 and 3 may proceed in
separate durable workbenches; serialize native compilation and verification.
Prepare item 4 afterward, or record why an unresolved earlier blocker permits
independent readiness work. These are advisory prerequisites in the task
descriptions, not an enforced dependency graph: the current queue is FIFO per
project, with no success-dependency or per-record hold field. A single runner
does not parallelize these same-project records; a coordinating agent must
explicitly dispatch the independent work.

Claude retains all Mission 662 work, including chat tabs, file-preview tabs and
Saved Views. Announce any overlap before editing shared chat-pane files. Keep
other agents' WIP, running studies, controllers, scorers and installed study
executables untouched. Do not spawn a competing native build or publish output
as a side effect. No automatic provider fallback is authorized by this batch;
review dispatch policy before running because queue records do not enforce a
provider lock. Mode plan alone also does not stop an auto-executing runner.

### Verification and confidence

For item 1, review the actual Agents CLI/UI, auto-scroll preferences, chat-pane,
window and Guardrail-label changes before modifying their seven source pins.
Do not auto-restamp the release gate. Verify current artifacts and the relevant
site build/link/freshness and browser contracts; identity/signing checks alone
are not runtime acceptance. Preserve local `.html` previews.

Items 2–4 retain their existing linked designs and acceptance limits. Mobile
fixture/simulator checks do not imply physical-device acceptance. Item 4 is
local synthetic readiness only: criteria, discriminating controls, treatment
delivery and a verdict precede any scale-up. Check existing owner-approved
budget before a real sample; a full quota-consuming run still requires a
validated sample verdict and owner go-ahead. This queue does not close any
Mission or authorize a new steering implementation in the research-only one.

Effect claim: four inspectable work records and this editable dispatch plan
exist. Feature completion, full fallback acceptance, mobile device behavior
and comparative upstream steering performance remain unverified.

## Task 5 scripted acceptance, 2026-10-06

Trigger: Task 5 (`t-60fe6d2c`) remained open; prior slices verified pages,
links, pixels, search states and freshness but explicitly did NOT run human
task-finding or keyboard/screen-reader acceptance, and warned that DOM
focusability and agent inspection must not be renamed as that study.

Evidence and mechanism: the handbook's findability rests on the on-page search
in `gallery/docs.html`, which derives its index from the seven `section.guide`
elements. Keyboard and assistive-technology use rest on the skip link, the
`#main` landmark, the named `<nav>` landmarks, the heading outline, image alt
text and link text across `docs.html` and the `guide-*` / `troubleshooting`
pages. None of that was exercised by a browser in CI; it was asserted.

Change: `scripts/check_docs_findability.cjs` (wired as `make docs-a11y`) drives
real headless Chrome over the built `dist/` and, in one pass:
- types eleven realistic newcomer queries (first project, documents workspace,
  profiles, accounts, saved views, plan missions, notifications, collaboration,
  comment, transition, handoff) and asserts each surfaces the correct guide
  section AND excludes a named wrong section, with the live-region found-count;
- activates a result link and asserts it reaches the matching section in view;
- asserts the empty / no-result / over-length / reset search states;
- asserts keyboard order (skip link first, no positive tabindex, search + a
  topic card + a guide link all reachable), that the skip link becomes visible
  and moves focus into `#main`, and that a real Tab-key walk traverses controls
  each with a >=2px focus ring;
- audits screen-reader SEMANTICS on eight pages (one h1, unbroken heading
  outline, named/distinct landmarks, skip target == main id, img alt present,
  descriptive link text), after a self-test that plants defects and asserts the
  auditor flags them -- the gate is known to go red.

Effect (verified 2026-10-06, three stable runs): all phases PASS -- self-test
caught every planted defect; 11/11 task-finding cases; all four search states;
44 focusable controls, skip link first, zero positive tabindex, skip moves
focus to `#main` with a 3px ring, 8/8 Tab stops ringed; 8/8 pages semantically
clean. Evidence JSON + a focused-search screenshot are written to the /tmp
evidence dir.

Observed minor finding, recorded not force-fixed: the newcomer synonym "switch
engines" / "switch providers" does not surface the Connect/transition guide
(its text says "changing engines"); it is reachable via "transition",
"handoff", "change engines" and "bridge". A content fix would change the
sha256-pinned `gallery/docs.html` and require a freshness restamp, which is out
of this task's scope; logged here for a future content pass.

Confidence: proven is the scripted browser BEHAVIOR above. NOT proven and still
open: a live screen-reader (VoiceOver/NVDA) announcement pass and human
task-finding usability -- this gate does not certify those, and does not change
any installation or publication claim. The handbook's full freshness gate
retains its 22 inherited failures (20 contracts + two pages); this task touched
none of them and added none.
