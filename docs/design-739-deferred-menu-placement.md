---
mission_id: m-660b986a
---

# Deferred menu screen-edge placement

## Trigger and mechanism

The owner's October 10 screenshot shows the Effort popup near the screen
bottom displaying only Provider default, Low and Medium plus a scroll arrow.
The shared DeferredMenu popup anchors the **top** of its content at the low
composer button (`positioning: nil`); it does not account for native menu
height or available screen space. AppKit's installed NSMenu.h explicitly
documents that top-content anchoring. All effort choices are still constructed.
The October 8 chip-unification change (1ea2bea7) moved the selectors onto this
existing lazy popup path; truncating their opened menus was not its goal.

Keep the one-button/zero-items closed state, compact trigger styling, complete
choice lists, checked states, actions, headers, separators and submenus. The
secondary-click path already uses AppKit's context-menu positioning and is not
changed. Only primary popup placement is in scope.

## Criteria written before the control

1. A real native menu, measured with NSMenu.size, fits wholly inside a supplied
   screen's usable rectangle when that menu is smaller than that rectangle.
   Bottom-edge composer buttons open upward; top-edge buttons open downward.
2. Left/right edges, negative display origins, right-to-left layout, and a
   button with insufficient space on either side still yield a fully fitting
   menu if it fits the screen overall. Oversized menus retain native scrolling
   rather than claiming all rows can fit.
3. Primary and secondary builders stay lazy. Opening constructs every item,
   preserves checked/disabled/header/separator/submenu state, and invokes the
   selected action once without invoking other actions.
4. The old top-anchor behavior must actually fail the bottom-edge fitting
   control; a result that is always green would not validate this regression.
5. Restored treatment passes the scripted native sizing/placement controls and
   the complete normal unfiltered Swift commit gate. No installed-app/live
   mouse or pixel claim is inferred from geometry checks alone.

## Result

The compiled old-placement control actually failed (one case, two intended
assertions, no unexpected failures): AppKit measured the seven-row native menu
at 149 x 178 points and its top-anchored frame at (540, -99, 149, 178), outside
the supplied screen (0, 30, 1280, 750). The treatment instead opens it above
the bottom-edge button, at (540, 79, 149, 178).

The first affected run exposed a fixture assumption, not a product regression:
native section headers report enabled even though they are not actions. The
test now checks isSectionHeader, preserving the unchanged native header.
That failed run is retained. A separate near-screen-sized menu control
convicted the initial treatment's unconditional eight-point safety margin
(one intended failure); the margin is now used only when the complete menu
still fits. Menus genuinely larger than the screen keep all items and use
native scrolling.

Final affected controls: **25 tests, zero failures**, including all ten new
placement/laziness checks plus existing settings and composer menu checks.
Criteria 1–4 PASS; criterion 5 passed at the later normal source gate recorded
below. Verification measures real NSMenu
sizing and real NSButton/NSWindow coordinate conversions (including flipped
views) in an off-screen fixture. It does not claim an installed-app mouse/pixel observation. Raw
baseline/treatment/margin-control logs are retained in the private evidence
directory `/private/tmp/commandem-menu-placement.TOKTPo/`.

Evidence SHA256: baseline `16bbe2df648629407017a279c4f5a0e43325cd010876c69e992b1b030eeea1ef`;
first treatment `2140dd9b319345a68373d0b0ce230055ed9fb3bb49d692438f4c00f4c029bbdf`;
margin control `33c31b91a395159d3cbbf6b6c874b0c8e2bb1aad19c690c2ece2d38285feefa4`;
final focused `29e9d2d985af9f32f733fb1ce1cbc1cde25d09b829a71e42a5fd24aa3f48317e`.

## Snapshot prerequisite (criteria before the correction)

The first full normal gate did not pass. Its snapshot child stalled; an
unchanged isolated SnapshotTests invocation stalled at the same call.
Both process samples name SpeechPlaybackSettingsSection.voices ->
AVSpeechSynthesisVoice.speechVoices -> TextToSpeech/AXCoreUtilities semaphore
wait, while the dispatch soft limit of 80 threads was reached. The speech
service's underlying reason is unknown. This is not evidence against menu
placement, which has no role in voice enumeration.

After exact PID/PPID/PGID/birth/argv checks, only the two owned stalled snapshot
children were terminated. Both negatives and samples remain in the evidence
directory. The first full gate also had an elapsed-clock paint assertion
failure; its mechanism is unknown and it must pass without being skipped.

The smallest prerequisite change is **snapshot-only**: use an empty voice
catalog (System default remains visible) instead of calling a real system
service while rendering deterministic fixture pictures. Production voice
enumeration, playback, storage and permissions stay unchanged.

S1: a synthetic counted voice supplier must NOT be called in snapshot mode;
the old unconditional path must actually fail this assertion.
S2: outside snapshot mode the same supplier must still be called exactly once.
S3: unchanged SnapshotTests must complete naturally, produce all its required
PNGs, and pass. All affected menu/clock controls and the full normal unfiltered
gate remain required. No timeout stop is counted as a passing render and no
real-voice availability certificate follows from this fixture correction.

The compiled old-path supplier control ran both cases: snapshot mode actually
called the supplier once and failed its required-zero assertion; ordinary mode
called it once and passed. Actual exit 1, two cases, one intended assertion
failure, zero unexpected failures. This validates the discriminator before
adding the snapshot-only guard. Raw `voice-fixture-control.log` SHA256:
`105908c0a8bfe03b63fc6ee3dc4e2506e0b57c3275cceeed41625649786caca3`.
The guarded affected treatment completed naturally with exit 0: **32 tests,
zero failures**. The counted supplier was called zero times in snapshot mode
and once outside it, so S1/S2 PASS. Unchanged SnapshotTests completed naturally
and checked every required PNG; the unchanged elapsed-clock paint test also
passed. S3's affected render/clock checks PASS; its full-gate requirement and
menu criterion 5 also passed in the later normal source acceptance.

I personally viewed the generated Audio settings PNG: the Voice row still
shows System default, with the remaining playback controls rendered. This is
an off-screen fixture observation, not a live audio or system-voice claim.
Affected treatment log SHA256:
`217dc400abda81418a8bc497c9ced1306d0ff3f552b8a46f48c75c6481b99693`;
retained `snapshot-audio-treatment.png` SHA256:
`375d70dac02ded1887847f1071a738398d70009ff632af6bc41c010be760cb54`.

## Source acceptance

Source `dce1e0e5ecad82c61f88ce592c5d642fc5d49037` passed the **normal full,
unfiltered Swift pre-commit gate**, secret scan, roadmap guard and workbench
gate, and immediately landed with exit 0. Go formatting/vet/module hooks were
inapplicable skips because this unit changes no Go source. The four reviewed
production/test SHA256 values remained exact on main after landing.

Menu criteria 1–5 and snapshot prerequisite S1–S3 PASS. No assertion was
weakened, no test was skipped to obtain acceptance, and the unchanged clock
test passed in the affected treatment. The earlier stopped snapshot negatives
and clock paint failure remain qualified historical results; the clock failure
mechanism is not established by a passing retry.

Actual normal commit exit 0 log SHA256:
`5769430d67bc26db6742173433b5f6cfbb55f836cb248f87473014e300a9da7a`;
actual land exit 0 log SHA256:
`944986a023a249fd99b2a3e0ab6b1ab74d2fa9f1af8e7f8b1968b96d56e418f2`.
This is source/scripted-native acceptance. Normal installation is a separate
post-acceptance step; no installed-app mouse or opened-popup pixel claim is
part of this receipt.
