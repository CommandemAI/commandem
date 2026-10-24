---
mission_id: m-3997af8e
---

# Shared DEBUG app test driver: architecture and existing seam inventory

Status: DESIGN ONLY. No production implementation, tests, native run, owner data or provider call is included. This document and its roadmap record are the proposed design deliverable. The current S1 native candidate remains separate.

## Trigger and mechanism

Recent UI work repeatedly needed screen-specific AX discovery and fixed-delay diagnostics. Source shows several independent drivers with different completion and capture channels. This does not establish that any production action is broken. The mechanism to address is duplicated action/readiness instrumentation: command consumption, controller completion, native control delivery and faithful pixels are different facts and must not substitute for one another.

## Source boundary and current inventory

The primary source is current local source, not a claim that a new driver or the external Operation/Guided changes shipped. The exact private worktree hashes are retained under support-relative `orchestration/evidence/codex-settings-autosave-s1-20261024/test-driver-design/author-a/SOURCE_PINS.json`.

| Source | Actual seam | Useful existing evidence | Limit |
|---|---|---|---|
| Primary PrivateDemoLaunch.swift:9-19 | CommandemEntry dispatches before CommandemApp construction | Correct location for explicit Debug admission before model/AppStorage construction | Existing private mode is not a reusable named-action registry |
| Primary CommandemModel.swift:496; CommandemWindow.swift:3865-4018 | pendingWindowCommand string and existing one-shot switch | Production menu/window actions already route here | Switch clears the pending string before executing; nil means consumed, not presented/loaded/successful. Request has no typed per-window result |
| Primary CommandemWindow.swift:3603-3629,4036 | Existing appear/disappear lifecycle | A registration/retirement call can reuse existing lifecycle bodies | No new body modifier, AppStorage field or render-time observation should be added |
| Primary LiveSnapshot.swift:260-276,731 onward | Env-selected runner, feature-probe chain and hasRun | Existing real assembled-window entry | Enabled by env, not wholly Debug-only; not a release-absence precedent; normal launch can use real registry |
| Primary LiveSnapshot.swift:131-158,410-481 | WindowSelfCapture typed result and LiveSnapshot composed-first capture | Source/completeness are distinct; common opacity floor0.80 | View-only fallback is not a composited success. A successful bitmap alone does not prove the requested state/action |
| UNLANDED Operation LiveSnapshot.swift:262-293,771-1043 | One state-ledger case operation-plan and nested named string phases | Failure phase, exact retained sheet attachment, composited before/after/failure pixels, owned cleanup, later-state attempts with final failure retained | These are private candidate source. Phase waits poll AX every50ms up to30s; selected/previews are inferred from text/AX, not typed controller state |
| UNLANDED CommandemOperationPlan.swift:7-76; OperationPlanSheet.swift:61-68 | Actual MainActor controller has phase/isBusy/canPreview/canSave and preview()/save() | A named read-only preview action can invoke the same controller and inspect its actual phase | Driver must receive the sheet's exact installed instance, not make a second controller; response/message contain contents and must not be blindly exported |
| PRIVATE GuidedNewDialog.swift:91-99,144-161; GuidedCreationFixtureProbe.swift:7-62 | Debug fixture installs closures inside actual task-installed SwiftUI State | startOnce invokes the existing createProject pipeline and exposes creating/finished/canCreate/progress; owned task joined before uninstall | Explicitly not native-button delivery. It is private baseline source, not landed architecture. Creation requires its existing private/fake CLI admission; no generic driver authorization to create owner projects |

Operation nested phases currently include main-admission, plan-controls, selectable-missions, mission-one/two-checked, selection-summary, open-operation, operation-controls, capture-before, press-preview, preview-settled, capture-after, complete and cleanup-operation/cleanup-plan. The ledger stores operation-plan failures, not a general action registry.

## Proposed smallest architecture

1. A NEW entirely `#if DEBUG` AppTestDriver module owns a non-Observable MainActor registry and one scenario coordinator. The registry is process-local; it creates no AppStorage or rendering dependencies. There is no general code/script evaluation, socket or release automation API. Root decides a concrete first vertical slice before code; Operation read-only preview is the smallest source-supported candidate. Guided is a later adapter unless explicitly included.
2. Admission is checked in the existing CommandemEntry preconstruction branch. Require explicit scenario ID plus an owned private run root and the scenario's existing fake/private CLI contract. An absent request takes the unchanged normal path. A malformed request fails before normal/private application construction. Do not make env-only LiveSnapshot enablement a release driver.
3. A typed closed ActionID enum maps names to already-installed action/controller closures, scoped by opaque in-memory WindowToken and owner generation. Registry installation comes from an existing controller/lifecycle site. For window-only actions, reuse the current pendingWindowCommand handler and existing appear/disappear bodies; do not add a new modifier to CommandemWindow. Any endpoint backed by captured SwiftUI State requires a hosted calibration proving it reads the installed live state, as the private Guided probe proposes and its separate acceptance must qualify.
4. Each registration exposes a read-only typed StateSnapshot: owner generation, loading/idle/result enum, selected-item count or synthetic fixture token, semantic visible-panel IDs, attached-sheet kind and exact parent/child ownership. Do not serialize controller document/message, names, paths, prompts or arbitrary object descriptions. Snapshot reads never load, save, reset or start work.
5. ActionResult distinguishes admitted/dispatched/completed/refused/cancelled/unknown. An action request ID is one dispatch. A direct controller action is labelled controller-seam delivery; it is not called a native click. Existing real menu/AX tests and compositor captures remain separate evidence channels. `pendingWindowCommand == nil` may be an acknowledgement but never readiness.
6. Waiting uses an event subscription plus one monotonic deadline task, not a recurring poll. Existing controller transitions publish a fresh read snapshot after the mutation transaction. `objectWillChange` fires before mutation, so a raw synchronous sink must not certify the old state; use an explicit post-transition callback or one coalesced MainActor hop followed by a fresh read. Ignore old owner generations/completions. Normal app rendering has no new periodic task.
7. Each failure records scenario/action/phase, last typed state, closed reason, exact owned attachment and capture result. Attempt a composited capture of that owned window and label unavailable/incomplete honestly. Preserve the original action failure even if a later capture or cleanup succeeds. Cleanup closes/joins only retained owned work; no search-and-close of unrelated app windows.
8. The runner writes one bounded synthetic receipt per phase under its private run root. Reuse the existing strict web verification idea: ready/completed/schema version, nonzero expected action count and exact source/scenario hashes. These facts prove instrument delivery, not final visual semantics. Independent pixel review remains required for user-facing layout claims.

## Explicit state/authority limits

A new driver does not make arbitrary app commands safe to execute. Scenario declarations list permitted effects, and the initial slice uses read-only Operation preview with the exact fake/private CLI configuration. Guided creation, auth actions, provider calls, real preference writes, installation and deployment require their existing separate authorization/admission. No new privacy alerts or owner-facing prompts are introduced. Debug-only state is not a new user preference.

Release must contain no registry, transport, scenario-name entry or env-enabling path. Current WindowReuseNativeProbe is a source-guard precedent; existing WindowReuseTests references it unconditionally, so a whole release XCTest run is not assumed to be a valid absence test. C owns the exact Release build/symbol/wiring controls; a Debug positive control is needed to reject vacuous absence.

## Preregistered controls required before implementation acceptance

- A registered exact controller action changes its real state and action counter once; a duplicate request ID does not dispatch twice. An unknown action refuses without invoking any production closure.
- Consumed command with panel still loading must not satisfy ready; wrong visible panel/opposite selection must fail. No title text or command nil substitutes for typed state.
- A retired/wrong-window owner and a stale previous-generation completion cannot satisfy the new request. Multi-window registration selects the exact window, not first available.
- For a SwiftUI-backed endpoint, invoke and read the installed task-owned instance, with an opposite detached-copy control.
- A failure before, during and after action emits the named phase and typed state; capture-incomplete and missing attachment remain categorical failures. Owned cleanup is observed and does not erase the original failure.
- Timeout/cancellation is bounded and event-driven; late completion cannot publish successful current state after timeout/retirement. No sampling timer or AppStorage modifier is installed in normal CommandemWindow.
- Invalid explicit private admission constructs neither the normal app/model nor the private driver. Absent env follows ordinary startup unchanged.
- Debug known-positive registration/action succeeds; actual Release app build cannot activate the driver and has no driver symbols/wiring, plus a discriminating misplaced-guard negative fixture. No owner app/restart is part of that proof.

These are a design and source inventory. No controls have been executed, no driver code is proposed as shipped, and no native resources are claimed.

## Browser harness follow-through (Mission m-607916b1)

This follows the shared app driver; it does not widen browser access authority.
The source inventory distinguishes production page liveness from scenario
correctness. A nonempty body or a screenshot cannot certify a delivered action.
The existing strict docs scenario receipts provide a reuse precedent.

- **Readiness loop can exhaust silently:** check_docs_findability navigate polls readyState+site-nav100 times then continues without asserting success or final URL. check_site_interactions uses path condition but likewise falls through after100. Later assertions often fail, but navigation readiness has no terminal failure receipt and prior-document controls could be mistaken for target readiness. This is a source-bound instrument gap, not an observed false PASS. Sources: `scripts/check_docs_findability.cjs:135-143`, `scripts/check_site_interactions.cjs:105-114`.
- **Generic nonempty content is weaker than app readiness:** meaningfulExpression accepts any nonempty body text or any img/svg/canvas/input/button. Loading/error shells can meet it. Keep production liveness contract intact; scenario harness must independently require expected state/revision and nonzero scenario assertions. Sources: `internal/webverify/chrome_unix.go:141-152`, `internal/webverify/webverify.go:194-198`.
- **Driver-owned Chrome launch semantics differ:** Docs-findability and opt-in Go site QA request mock OSCrypt provider on macOS; check_site_interactions launches Chrome directly without it. Existing site QA source records a controlled HTTP-delivery contrast, not historical browser-prompt ownership. Uniform test-only launcher policy is a proposal requiring source/argv tests, not a production browser/security change. Sources: `scripts/check_docs_findability.cjs:102-108`, `scripts/check_site_interactions.cjs:29-34`, `test/e2e/site_browser_keychain_test.go:17-45,49-109`.
- **Incomplete stage evidence:** Most CJS failures end as a thrown message, while successful cases print JSON. Add bounded structured start/readiness/action/assertion/teardown terminal records so timeout before navigate cannot be confused with a product assertion. Preserve raw error and failed runs. Sources: `scripts/check_docs_findability.cjs:124-143`, `scripts/check_site_interactions.cjs:159-185`.

Proposed first slice: a shared, test-only CDP adapter and narrow integration in
`check_docs_findability.cjs` and `check_site_interactions.cjs`. Preserve existing
production `webverify` success meaning and browser launch/sandbox policy.

- Existing private-pipe/fresh synthetic profile only. Preserve existing browser flags and sandbox unless a separately qualified test-launcher change is approved.
- navigateAndAdmit requires exact requested final document identity, new loader/frame or locally injected scenario nonce, ready condition true within bounded deadline; exhaustion is INVALID_NOT_READY.
- Each case preregisters expected action and assertion IDs. Driver reports actual invoked action, controller/revision witness when supplied by shared DEBUG/test fixture, positive assertion count and explicit completed terminal result. Missing/empty results never pass.
- Content-ready does not imply action-delivered; controller-ready does not imply pixel-readable. Retain separate state/assertion/screenshot evidence and explicit unavailable channels.
- Record bounded closed stage/reason categories; private raw diagnostics and screenshots stay in explicit owned evidence root. No owner credentials, browser profile, cookies, transcript or owner-window capture.
- Join actual owned Chrome/server termination and emit teardown terminal state; do not infer closure from PID absence or suppress unrelated failures.

Use lifecycle events/subscriptions and one deadline instead of adding readiness
polling. Exact document identity plus a fresh loader/scenario nonce must be
admitted before actions. Completion requires the preregistered nonempty set of
action/assertion IDs; missing or empty completion is invalid. A controller
receipt and pixels remain independent channels.

Future RED/healthy sample controls, written before any browser execution:

- Healthy local fixture completes exact loader+scenario nonce, delivered action, controller state/revision and nonzero assertions.
- Wrong prior document has same site-nav but wrong identity/nonce: readiness must refuse.
- Local loading shell is nonempty and has controls but never reaches expected controller state: no PASS.
- Action callback omitted while page renders: product action/assertion failure, not readiness success.
- Deliberate JS exception/console error remains rejected with exact diagnostics.
- Missing/malformed/empty completion witness is INVALID; omission control produces known semantic failure.
- Fake protocol tests qualify timeout, malformed frame, Chrome exit and cancellation before the real browser sample.

The browser-prompt owner remains unknown. No test receipt grants tool, provider,
site, OS or privacy permission. No browser execution, sign-in, deployment,
provider request or production code change is part of this design.

## Dedicated Release absence and phase acceptance

The useful existing bootstrap seam is CommandemEntry in PrivateDemoLaunch.swift, before construction of CommandemApp. An init-only request guard is too late because the App owns a stored model/AppStorage. Existing PrivateDemoLaunch.dispatch already has a pure negative-control shape: invalid admission must construct neither branch. WindowReuseNativeProbe is a complete DEBUG-only source precedent; LiveSnapshot and AutoScrollLiveProbe are environment-gated and are not Release-absence proof.

A named registry should bind actions to actual mounted owner/window/generation, never construct a detached replacement. S1 makes the distinction concrete: Add now qualifies the same mounted PromptSnippetPersistence controller plus real store3rows, while the original AX Add channel remained invalid. A PNG shows the button exists; it does not prove a native click. A shared driver receipt should retain that action-mechanism distinction.

Use typed state and event-driven phase completion. Subscribe before dispatch, respect pre-change Observation semantics, and associate every immutable phase image with action sequence, state revision and exact window/sheet. Missing or superseded rendered phases stay explicit. No polling or AppStorage control channel; no additional modifiers on the large CommandemWindow body. Existing pendingWindowCommand routes window actions.

Capture must pass explicit admitted phase directories to existing primitives. Record compositor versus view-hierarchy fallback and actual completeness. Never change privacy settings or capture another process to satisfy a test. Original pixels still need review; script artifact delivery is not semantic UI acceptance.

Release absence needs a real gate, not an environment convention. Compile every driver definition and entry under DEBUG; test Debug known-positive registration, real Release absence and a synthetic misplaced-guard opposite. Existing WindowReuseTests references a DEBUG-only type unconditionally, so do not blindly promise the entire swift test -c release target already works. Makefile has no current make check target: a proposed dedicated absence target and make check dependency require later coordinated source work.

Detailed file:line inventory, exact source-reference hashes, proposed controls and limits are retained under support-relative `orchestration/evidence/codex-settings-autosave-s1-20261024/test-driver-design/author-c/INVENTORY_AND_ACCEPTANCE.json`. S1 candidateR1 is107PASS1FAIL: ProfileBlur remains under diagnosis, and the existing clipped profile avatar row is a separate coordinator-confirmed follow-up. This document does not certify S1 green or all four images clean.

Implementation remains unapproved. Before source work, select one concrete
vertical slice and preregister the exact positive, wrong-owner, omitted-action,
incomplete-state, cancelled, compositor-incomplete and Release-leak controls.
A source-guard scan is useful but insufficient alone. The Release build check
needs a known-positive Debug witness and an injected unguarded fixture that
actually makes the checker fail. Test actions remain unavailable in ordinary
launches and cannot mutate owner preferences or authorize provider work.
