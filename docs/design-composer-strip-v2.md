---
mission_id: m-9661d232
---

# Composer strip v2

## Trigger and approval

The owner requested, on 2026-10-22: “i think we can condense loadout into a
single button but i think we need something separate like / back and the
tab could indicate the model name as well. put the effort level on the /
command and put session info there too. i do want a usage meter back that
shows weekly % with the color indicators.” The coordinator's external
`composer-strip-v2-20261022/SPEC.md` records that request and the subsequent
model-version and lazy tab-hover-card addenda. Base: `d701511a`.

The existing strip hides subscription usage behind telemetry, combines
commands into `+`, and repeats Effort inside the provider picker. Tab
captions identify only the agent. This source review identifies the current
structure; it is not a native runtime verdict.

## Change and boundaries

- Loadout is one icon-only deferred button. Its existing menu/actions and
  right-click Settings route remain; name/scope are available in help and
  accessibility. It stays inline; rare extra controls can scroll rather than
  clip.
- A direct `/` control opens the existing deferred command menu. Effort has
  one checked section there, with the same bound preference/provider model
  choices. The bottom `+` returns to its existing attachment action. Resume,
  fork, capability gates and other command actions retain their paths.
- Session info opens an expanded presentation in `ChatHeaderTelemetry`,
  reusing its context meter and cost caveat. Session ID is selectable and
  copyable; state, cost and touched-file count are explicit. Context beyond
  the window remains cumulative turn spend, never invented occupancy.
- The provider picker keeps Agent, Profile, Model and its existing Mode
  actions, while Effort no longer occupies it or its label.
- A 76pt weekly quota leaf borrows the pane's reports and the shared provider
  windows/help. Under 70% is good; 70 to under 90 is warning; 90 or more or a
  fresh known overage is bad. Stale/invalid data is gray; no exact value is
  invented. Missing supported-provider reports show `7d ?`; an actual Codex
  report without a seven-day window hides the meter, as do other providers.
  Existing Codex staleness is reset-based; this change does not silently
  invent a checked-at age policy. Color uses the shared accessibility palette
  and is paired with a number and fill. The existing quota detail content
  and hover help are reused, not a second fetcher or new polling loop.
  This new trigger refuses malformed numeric detail inputs before invoking
  the existing Claude callback; the existing callback itself is unchanged.
- Chat tabs prefer the session's reported model over configuration. Supported
  explicit model IDs are shortened using only their observed numeric
  components. Configured aliases never acquire a version from the historical
  alias table; unknown IDs remain literal. Full reported IDs remain in the
  hover card. Caption space is reserved for the model; file captions, stable
  tab IDs and drag/close policies retain their meaning.
- Tab hover follows the sidebar's dwell/ownership pattern, in a separate
  nonactivating, click-through panel. Its immutable snapshot includes project,
  model/effort, non-default Profile, state, observed activity, context, loaded
  turns, pending approvals and the same weekly presentation. A scope identity
  prevents an old async result from crossing a project change. The window
  also rechecks project/namespace, agent, model, effort, Profile, session ID
  and chat object after async quota collection, rejecting changed identity.
  Hide/exit/unmount cancels pending work; a late owner cannot hide a newer
  card. Dismissal releases the hosted snapshot content.

## Render and data contract

No new `@AppStorage` key is introduced. No token-rate read is added to the
pane, strip or tab body. Session and quota reads stay in telemetry leaves;
hover metadata is captured imperatively after dwell. An admitted hover may
use the existing coalesced usage readers asynchronously; it never requests
`usage --refresh`, starts a provider turn or reads a file synchronously in a
render path. Nil-path fixtures do not consult shared quota caches.

The card inspects at most 2,000 already-loaded messages once per hover. Its
count is labeled Loaded turns and gains `+` if the inspected tail is partial;
it is not the provider's authoritative lifetime turn count. Last activity
is observed loaded-message/turn-start time, not an inferred stalled state.
Missing chat/context/approval evidence remains unavailable rather than zero.

The requested stalled state is not inferred from silence or a project-wide
flag. `CommandemChat` has no current authoritative per-session stalled flag;
project-wide `CommandemProject.stalled` cannot safely label an individual
tab. This source unit therefore displays observed working/approval/idle/
disconnected state, with activity time separately, and leaves stalled
classification unqualified. A future exact-session join to the existing
stalled ledger needs its own source and admission review. Host acceptance
must retain this explicit limitation rather than certifying every requested
state as implemented.

The common always-visible 360pt budget includes four direct triggers, the
76pt meter, gaps and padding. This arithmetic is an estimate, not a physical
layout measurement. Actual native geometry and the narrow PNG are required
before accepting the fit claim. Conditional controls can use the existing
horizontal safety scroll.

## Host validation written before execution

This lane cannot complete native dependency builds. All new Swift tests and
snapshot cases are source-only until the coordinator host runs them. A parse
success is not a typecheck or UI verdict.

First copy the frozen four-test `ComposerStripV2ReachabilityTests.swift` to
unpatched `d701511a`, hash-check it, then run it there: expected failures are
text Loadout at wide width, missing direct `/` at 360pt, Effort still present
in the provider picker, and missing slash Effort/Session info. Retained
Profile/Model and nil-path/disconnected assertions are healthy controls.
Compilation failure is INSTRUMENT_INVALID, never a product RED.

Apply the source patch and rerun the same four unchanged. Test the actual
native Effort target/action against a mutable binding and a rebuilt checked
row. Then run the quota thresholds/opposites, reported-model/alias/default
controls, hover dwell/scope/exit/async-ownership tests, bounded snapshot
capture and session-copy injection. Existing Profile forwarding, model
routing, tab, telemetry and composer suites remain relevant. Also run
RenderStormGuard, AgentCopyGuard and ResetCompleteness.

Snapshots are registered for the wide and 360pt production composer, expanded
session content, versioned tabs and hover content. Existing composer captures
are also registered so missing files cannot silently pass. All data is
synthetic with nil CLI paths. A native NSMenu is not an ImageRenderer subtree:
menu contents/actions are tested through the production deferred builder;
the session-content PNG is not mislabeled as an open native-menu capture.

## Confidence and remaining work

Source construction and static checks only are claimable in the author lane.
Native RED/GREEN, compilation, offscreen rendering and pixel review belong
to the host acceptance packet. No provider call, installed-app behavior,
publication, install or restart is certified here. The Mission remains now
until host acceptance and separately coordinated integration/delivery.

## Accepted-land and later delivery addendum, 2026-10-23

The source-only status above records the author's state before host execution.
The retained host report
`composer-strip-v2-20261022/codex-source-r1/RESULTS.md` subsequently records
the completed qualification. Its baseline ran the four frozen reachability
methods on otherwise-unmodified `d701511a`; all four completed with the
preregistered semantic failures. Treatment made the same four pass. The first
affected run passed 203 of 204 methods; its one failed Copy observer assumed
a SwiftUI control must be an `NSButton`. The retained R2 section records a
hash-verified, test-only accessibility observer correction, four Copy methods
passing, and the unchanged 204-method affected/guard set passing completely.
The R1 failure remains part of that report, not an omitted product result.

The same R2 host report records `make snapshots` exiting zero after rendering
375 views, and individual visual PASS verdicts for the five originals:
`composer-v2-wide.png`, `composer-v2-360.png`,
`composer-v2-session-info.png`, `composer-v2-model-tabs.png` and
`composer-v2-tab-hover.png`. The originals remain in
`orchestration/screens/composerv2/`. These are attributed host test and pixel
verdicts, not a new independent raw-log regrade or a new capture. They qualify
the historical synthetic, nil-CLI fixtures, not every current app state.

Accepted source `aa5d63a0` is an ancestor of later integrated `89babe8b`.
The retained `codex-composer-refinement-20261022/install-final-r1/RESULT.json`
records the separately authorized standard app install, universal CLI install
and canonical verification all completing successfully for that descendant.
Its `install-independent-review-r1/INDEPENDENT_DELIVERY_GRADE.json` confirms
131 installed package entries matching the receipt, the persistent signature,
ARM64 app and both clean-VCS CLI slices at `89babe8b`. This is disk delivery of
the later descendant, not an assertion that the original `aa5d63a0` package
was installed unchanged. The owner process PID 71745 and recorded birth time
were preserved, so its previously loaded code was not activated by this
installation. No installed interaction, provider behavior, restart or public
publication is certified by these receipts.

Later owner-approved presentation superseded parts of this design:
`dbeb4247` unified Agent/Profile/Model/Effort in one selector and folded weekly
usage into telemetry; `d53e3baa` then established clean tab names such as
`Codex Sol` and the full composer label `Codex GPT-6.1-Sol · High`, with
Thinking controlling update visibility only. Effort under `/` and the
standalone weekly meter above describe the accepted v2 revision, not the
current placement contract. The grouped-options test follow-up also retains
an attributed host acknowledgement on `f14ebae7`: seven options-menu and four
reachability methods passed, with no product change.

These records complete this bounded Mission's original baseline, matching,
image-review and integration/disk-delivery tasks. The per-session stalled
classification caveat remains: no authoritative exact-session stalled state
was joined or certified. Subsequent UI contracts, running-owner activation
and any future stalled-state work are separate from this historical closure.
