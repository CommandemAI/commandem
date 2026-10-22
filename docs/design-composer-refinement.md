---
mission_id: m-e6db295d
---

# One target selector and a quieter writing surface

The owner prioritized the input area after its October22 screenshot, then named
the concrete problems: both tab rows look messy, dot separators are unwelcome,
Profile and model configuration feel disconnected, and effort should have a
slider. Their example caption is `Claude Opus 5.5 (H)`.

Three independent reviewers inspected the current source and the actual adjacent
screenshots. The named screenshot ends in47 and contains only one pixel; the
44 and37 images show the composer. Those private images are reference only and
are not committed. Product captures use synthetic identities, text and settings.

## Findings and decisions

The current header exposes the same Profile actions twice: a conditional Profile
pill and a section inside the Agent/Model picker. Effort lives in the separate
slash menu. Compact width replaces the target label with an empty icon. The
conversation tab concatenates a title and model with a dot, clips that string by
character count, then clips it again from the front by pixel width. Its idle icon
and close glyph compete with the text. These are source findings; the reference
pixels independently show the crowded control strip and disconnected lower deck.

Use one lazy selector containing Agent, Profile, Model and Effort. Existing
Profile actions and deferred switching stay intact. The trigger remains readable
at narrow widths. Current and queued Profile identities remain explicit in the
menu/accessibility description; hiding a duplicate trigger must not hide a
pending switch or mutate its state. A supplied live account binding rejects old
slider actions after account changes; that is narrower than claiming actual
pending-pane lifecycle acceptance.

The horizontal effort slider has discrete named stops. It uses the same
model/Profile-specific admitted choices as the previous menu, including provider
default, and never invents a continuous value. Opening it writes nothing. Native
mouse-release, keyboard and accessibility actions commit an existing value once.
A held control cannot borrow a new agent, model or supplied Profile, and a later
external effort change cannot turn a legitimate adjustment into a stale no-op.
Unsupported/default-only targets have no effort slider.

Captions use plain spaces and a parenthesized configured effort: `L`, `M`, `H`,
`XH`, `Max`, with distinct Codex `Min` and `Ultra`. Unknown or unsupported effort
gets no confident suffix. A suffix is requested configuration, not a reported
provider guarantee. Actual model IDs may supply versions; aliases never invent
one. Full original model detail remains accessible. Legacy custom titles and file
extensions retain their existing treatment; no tab identity or placement changes.

The composer keeps the text field primary. Its quieter header carries one target
selector and meaningful privacy/workbench state. Attach, Commands and Loadout
share the footer's leading action group; Send/Stop keeps its trailing target.
Secondary quota detail folds into existing telemetry at narrow widths. There is
one canvas and a restrained focus border. Moving Loadout into the isolated footer
also requires its identity in the index-matched boundary key.

Both tab rows keep their existing theme style and target heights, with a simpler
corner treatment, clearer selected text and quieter inactive close glyphs. Idle
chat icons are redundant; file and busy indicators remain. The theme-resolved
accent supplies the busy marker. Selection must repaint existing chip objects;
click, close, drag, drop, hover ownership and latest callbacks remain unchanged.

## Qualification

Criteria and exact source revisions are in the local support directory under
`orchestration/evidence/codex-composer-refinement-20261022/`. Seven existing-API
controls were frozen before treatment, with six expected semantic failures and
one healthy opposite. Compile/fixture/cleanup failures are invalid instruments,
not product failures. Implementation drafts remain outside the workbench until
that run closes and is graded.

Candidate controls cover supported model catalogs, stale agent/model/account
menus, fresh effort values, lazy control construction, captions, geometry and
existing menu callbacks. Intentional old expectation changes are recorded with
original bytes: Effort moves from Commands to the unified picker, utility controls
move from the header to the footer, and captions lose dot punctuation. No check
is removed merely to make a gate pass.

Grade two actual composed synthetic samples before expanding: default dark wide
and default light360, including both tab rows, writing area and primary action.
Inspect the original PNGs and actual native control frames. Off-screen pixels do
not establish real glass compositing, keyboard menu tracking or provider delivery.
Initial fixture state must not be described as an observed live pending Profile
transaction. The other Codex lane independently reviews compact acceptance and
pixels; one frozen union goes through the native gates and normal hooks.

This is presentation and configuration reachability only: no send policy,
authorization, tab persistence, preference writer, provider calls, app restart or
privacy-override enablement. E11 privacy and R6 resizing remain separately frozen.
At this source stage native results, captures, hooks and integration are pending.

## Actual controls through the first combined run

The unchanged-source baseline compiled and reached the native menu: six intended
failing methods, one healthy method, ten assertion failures, natural exit1 after
824.383 seconds. Its seven test methods remain byte-exact in the candidate.

Candidate R1 and R2 stopped at compile with zero tests. Adding a defaulted custom
view closure changed Swift's trailing-closure matching; moving the property did
not restore compatibility. The correction preserves the original explicit Item
initializer and uses a separate custom factory. An extracted actual-source check
then compiled and executed ordinary trailing actions, named actions with symbols,
and lazy custom construction successfully. These failed preparations are kept,
not graded as product controls.

R3 compiled and completed218 methods:210 passed, four capture-opt-in skips and
four failing methods with12 assertions. All seven baseline methods, thirteen
slider methods, four compact-composer methods and the Profile forwarding controls
passed. The failures named specific follow-through: the repository copy guard
required a provider-derived canonical prefix; two old fixtures still placed
Effort/Commands in the header/slash; one new geometry fixture compared Auto Layout
alignment dimensions to AppKit ornament frames. Existing effort values, delivered
binding changes and session-popover assertions are preserved at their new
locations.

A separate observation retained those geometry failures and measured the16-point
alignment rectangle within a20-point close frame, two-point vertical insets,
non-overlap and independent hit delivery. The fixture now uses the real host's
fitting-width offer and checks layout dimensions in alignment coordinates while
keeping physical frame and hit checks. This observation does not justify a
product geometry change. One interleaved JSON trace is invalid and remains so.

Final matching tests, pixels, full merge acceptance and distribution remain open.


The compact sample then exposed tail truncation hiding the requested effort in a
long model-aware conversation label. A native-field control failed first; middle
truncation now preserves the provider and suffix, while legacy custom titles keep
their prior behavior. The corrected wide/dark and360/light samples passed root
and independent peer inspection.

A separate actual slider sample exposed equal-column tick captions offset from
native tick centers. The failing-first geometry control measured six wrong
centers. Captions now follow the actual native cell rectangles, with measured
endpoint insets and containment. The final focused run completed221 methods:
217 passed, four explicitly opt-in legacy capture skips, zero failures. Eight
geometry observations cover Claude6/Codex8/Antigravity4/subset3 at320/360, with
all center, containment, neighbor and no-write controls passing. All three actual
synthetic PNGs were viewed; the original baseline and every negative result remain
retained. Full merge acceptance, normal hooks and distribution are still pending.


## Full-suite legacy help regression

The first unfiltered batch completed 4,355 unique identities: 4,285 passed,
69 explicitly skipped and one failed. The unchanged ChatTabsTests legacy
help assertion exposed our unconditional default-effort detail on callers that
supply no model metadata. This was an owned compatibility regression. Keep
exact legacy help for nil or blank model plus default effort, while preserving
model-aware default, explicit effort, Working and file-path detail. The original
assertion stays unchanged; all eight owned caption methods and their 47
assertions stay, with their contradictory no-metadata expectations corrected.
Two new controls cover legacy nil/blank/default and explicit/model-aware/file
opposites. Matching 52 identities passed; the required full rerun is recorded
separately. No failed full run is treated as acceptance.
