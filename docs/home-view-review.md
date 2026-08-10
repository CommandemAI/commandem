# Home-view review (three-judge panel, 2026-08)

Three independent judges reviewed the app's home surfaces -- the assembled
home (OverviewDialog), the fleet feed (HomeCommandCenter + FleetRows), the
Broadcast pane (CommandCenterDialog), the command superpane, and the palette
-- each from a different chair: a power-user judge (actionability, keyboard,
no dead ends), a visual-design judge (color semantics, typography, control
consistency), and a thesis-fit judge (does the screen embody "across 44
repos: here are the 3 things that need you"). This doc merges their
verdicts: duplicate findings folded, consensus findings first, ranked by
severity x agreement, ending in a prioritized fix list.

## Grades

| Judge | Grade | One-line verdict |
|---|---|---|
| Power-user | **C+** | The bones are right, but the view shows instead of letting you act, acts without showing exactly where showing matters most (the Always policy write), and its most urgent action is mouse-only in a keyboard-first product. |
| Visual design | **C+** | Real token discipline underneath, but the flagship surface fails its own shipped density preference, inverts color semantics where they matter most, and typesets its primary entity four different ways in one scroll. |
| Thesis-fit | **B-** | The skeleton is thesis-true (urgency-ranked attention, live fleet with kill switches), but the presentation inverts it: prime real estate goes to a chat composer, and two of the four moat axes (memory, fleet nodes) have zero pixels. |

The shared shape of all three verdicts: the underlying engineering is right
(Go-side urgency ranking, Equatable-row render discipline, inline
kill/approve, tokenized spacing) and the home repeatedly stops one step
short of the product's own written doctrine -- actionable output, disclosure,
no dead ends, keyboard-first, attention as the hero.

## Consensus findings (2+ judges)

Ranked by severity x agreement. File references are as the judges cited
them; line numbers drift, symbols do not.

### C1. The approval card -- the highest-stakes surface -- fails on both disclosure and risk affordance

*Power-user #1 + visual #2 + visual #6; thesis #5 lands the same doctrine
hit one level up.*

Four failures stack on one card
(`HomeCommandCenter.swift` approval rows + `FleetRows.swift`):

- **The "Always" menu writes policy it never shows you, and the derived
  pattern is dangerously broad.** The pattern is
  `a.preview.split(separator: " ").first` -- for the fixture command
  `rm -rf build/ && npm run docs` that is the bare token `rm`, so one
  click standing-allowlists **rm itself**, with no preview of the pattern
  written. The floor doctrine's invariant is DISCLOSURE; this is a silent
  escalation built into the flagship view.
- **Dangerous and safe actions are visually identical.** Always / Allow /
  Deny render as three equal small gray buttons; `role: .destructive` on
  Deny/Kill (`FleetRows.swift`) does not tint macOS bordered buttons, so
  the role is decorative. `rm -rf` renders in plain monospace with zero
  risk affordance.
- **The expandable preview is undiscoverable.** The tap-to-expand exists
  (shipped to fix "one truncated line made it impossible to tell WHAT was
  being approved") but the only affordance is a hover tooltip -- users who
  don't hover never learn it expands.
- **The standing posture is invisible** (thesis #5): the rows act on
  guardrails, but nothing on home states the active persona, floor mode,
  or `unsafe_allow` lifts. "Under which rules" is a third of the
  positioning sentence and the GUI discloses none of it.

Fix direction: Always menu items name the exact pattern they will write
("Always allow `rm` in Design System" -- which immediately exposes how bad
token-one derivation is); derive from the full command prefix or
tool+first-arg; `.tint(StatusPalette.bad)` on Deny/Kill/Stop all (red the
only accent, Allow stays neutral); badge destructive previews via the
risky-command classifier the Go side already has (`policy test` knows this
command is scary); a chevron/"more" affordance on truncated previews; a
posture chip in the Fleet header ("balanced · floor intact · 0 lifts",
red when a lift is active).

### C2. Semantic color inverts exactly on the glance layer

*Power-user #7 + visual #3.*

Both judges independently cite the same line: "to review" is green
(`reviewRows.isEmpty ? .secondary : StatusPalette.good`,
`HomeCommandCenter.swift`) -- the color of "nothing to do" applied to the
one artifact class (agent branches) the owner must not forget. The visual
judge adds two more breaks in the same frame: two zero idioms from the
same `glance()` helper (top row grays zeros, git row colors zeros green),
and section-header icons spending the status palette decoratively
(Fleet=info, Approvals=warn, Branches=good), diluting the same hues in the
stat digits an inch below. The power-user judge adds "dirty" appearing
twice on one screen (~350px apart, same number).

Fix direction: one rule -- zero = `.secondary` everywhere;
nonzero-actionable = warn/info by urgency ("to review" -> info, never
good); section icons use `.secondary` or accent, never StatusPalette; drop
the duplicate dirty tile (the Git section is its home) and give the slot
to something the row lacks (stalled sessions).

### C3. Broadcast/dispatch surface triplication with drifting vocabularies

*Power-user #4 + visual #5 + thesis #4 and #8.*

The same three actions (run command / queue task / broadcast goal) exist
as three surfaces: the HomeCommandBar mode picker, the Broadcast pane
(`CommandCenterDialog.swift`), and the command superpane (which re-renders
the home fleet feed over the working panes with the bottom ~45% empty).
Scope vocabulary already drifted: `All | Group | Tag | Name` in one
section vs `Group | All projects` in another, and Tag exists in one
surface only. The Broadcast pane has no visual primary action ("Run"
identical to "Preview targets", zero `.borderedProminent` in the file) and
wandering action placement. The thesis judge extends the count: home also
carries three chat frames (inlet message mode, Live sessions grid,
LiveChatFlow with its own second composer) -- majority of the home's
interactive square footage is chat, the one feature CLAUDE.md says never
to lead with. And the Broadcast dialog orders rungs weakest-first (exec
before conduct).

The repo already wrote this lesson (PWA de-scope): one honest surface
beats two drifting ones.

Fix direction: make the home inlet canonical; reduce the Broadcast pane to
a palette command that focuses the inlet in the right mode; the superpane
is either killed or becomes exactly inlet + approvals (compact,
content-sized); merge Live sessions / chats / flow into one read-mostly
"Agents live" section with at most one composer on home; one scope
segmented control, same vocabulary and order, everywhere;
`.borderedProminent` on each commit action, consistently trailing;
moat-first ordering (conduct before exec).

### C4. Dead-end rows: branches and stat tiles are passive pixels

*Power-user #3 + visual #8 (convergent: bare-text branch rows break the
"card = a thing you can act on" grammar).*

`branchesSection` renders pure Text -- a row saying an agent spent $0.42
producing a branch offers no way to review, diff, or merge it; that branch
is the product's payoff moment. The five glance tiles are plain VStacks:
clicking "1 approvals" or "2 dirty" does nothing. This is the doctrine
violation the repo names explicitly (actionable output, not passive
status) and the owner's own no-dead-ends positioning decision.

Fix direction: branch row tap opens the Review & Merge cockpit / project
Diff tab on that branch (the `chat.pendingDraft` / navigation plumbing
already exists); each glance tile navigates (approvals -> section, dirty ->
repos rollup, to review -> cockpit); branch rows get the same card fill as
Fleet/Approval rows.

### C5. The assembled home shipped unverified -- the exact gap the repo's own doctrine names

*Power-user #8 + visual #7.*

All snapshots are 600-760px fixtures; the fixture seeds no chats, so the
Chats, Live flow, composer, and Command inlet sections appear in no
snapshot -- and the one live capture was on a project split, never home.
The live-snapshot doctrine exists because every past shipped-broken UI
regression went through exactly this gap. Compounding: the feed is a
full-width single VStack with no max-width, so at the real ~2560px window
the 54px tiles and one-line rows float against two-thirds empty margin;
the LiveChatFlow hash-tint (`brightness: 0.85` pastel) is dark-mode-only
math that will approach invisibility on light backgrounds; and section
hide/reorder exists only behind a bare `.contextMenu` (zero visible
affordance, zero keyboard path).

Fix direction: add a home state to `LiveSnapshot.run` and fixture
chats/flow entries to `HomeFleetFixture` (+ a `32b-home-flow` off-screen
case); eyeball before further home work; add a max-width / two-column
layout above ~1000pt; appearance-aware tint (or confine it to the
avatar); a visible "Customize" affordance in a section header.

### C6. The palette ignores attention and moat ordering

*Power-user #6 + thesis #8 (partial).*

Empty-query palette results are four static commands then an alphabetical
per-project verb enumeration (~250+ flat rows at 43 repos), with generic
navigation before the cross-project verbs and the internal word "verb"
leaking as a row label. No attention badges, no urgency ordering -- and the
ranking is free, because the Go core already ships `urgency` in the
stream.

Fix direction: seed empty-query results with attention-bucket projects
ranked by wire urgency (bucket color + suggested action as subtitle);
pending approvals as top-ranked rows; demote the exhaustive verb matrix to
query-time matches.

## Single-judge findings (ranked by severity)

### S1. Attention is not the hero of the assembled home; a chat composer is (thesis #1, HIGH)

Home order today: mascot/brand header -> glance tiles -> HomeCommandBar
defaulting to "Message a project" -> reminders -> stuck sessions -> and only
then "Needs attention" as plain rows that vanish when empty. The one
irreplaceable output -- the urgency-ranked attention list, which the code
computes correctly -- renders as an afterthought below the fold, while the
prime interactive slot markets the proxy CLAUDE.md says never to market.
Fix: attention block directly under the glance tiles, styled as the hero
(project + suggested action + one-tap dispatch); command bar below it,
defaulting to "Broadcast goal". Related (thesis #7): the empty state
should claim victory ("All clear across 26 repos · last event 2h ago")
instead of deleting the section -- for a proactive product, "nothing needs
you" is the deliverable.

### S2. The control-density preference is not honored anywhere on home (visual #1)

`ControlDensityPrefs` (default now regular, after the owner's "buttons are
too small" feedback) is adopted by chat, roadmap, and sidebar -- but
`HomeCommandCenter.swift`, `FleetRows.swift`, and `CommandCenterDialog.swift`
contain zero references. Every home control is hard-coded
`.controlSize(.small)`, including the highest-stakes Allow/Deny -- the
preference shipped-but-not-honored on the surface that motivated it. Fix:
thread density as value data the way ChatTranscriptViews does
(`densityName` prop in `==` so Equatable rows re-render on change).

### S3. The most latency-critical action is mouse-only (power-user #2)

A pending approval blocks an agent's turn and tops `rules.Urgency`, yet
Allow/Deny have no `keyboardShortcut`, the file has no `@FocusState`, and
the palette lists "Snooze 24h" but no approvals. The whole attention
pipeline surfaces a thing whose dispatch path is: grab mouse, hunt row,
click. Fix: global shortcut to focus the newest approval, cmd-return
Allow / cmd-delete Deny on the focused card, approvals in the palette
(overlaps C6).

### S4. Two of the four moat axes have zero home pixels (thesis #2 + #3, HIGH)

- **PERSISTENT:** "recall" appears on no home surface -- no lessons count,
  no recall search, no "seeded N lessons" badge on `--seed` runs. A moat
  the user never sees retains nobody.
- **Fleet nodes:** nothing renders `commandem fleet` (no node names,
  reachability, run counts); remote runs fold into the queue unlabeled;
  and `fleet_attention` exists only in `commandem status` -- the stream
  doesn't carry it (the documented fast-follow), so a failed run on a
  node you own raises nothing on the home screen of the product pitched
  as "one attention view."

Fix: fleet_attention -> stream fold-in (Go), node chips in the Fleet
header, `<node>:` origin tags on remote rows; a compact Memory section
(lessons this week, recall search, seed badges).

### S5. Silent truncation of the queues that need you (power-user #5)

`approvals.prefix(6)` and `reviewRows.prefix(5)` cap the two needs-you
sections with no "+N more"; the Approvals header has no count. Seven
pending approvals renders identically to six -- the glance tile says 7, the
section shows 6, and the discrepancy reads as a bug or is never noticed.
Fix: count in the header, trailing "+N more" rows linking to the full
inbox.

### S6. The project name is typeset four ways in one stack (visual #4)

Fleet row `.callout.semibold`; Approvals/Branches `.caption.semibold`;
HomeChatRow `.body` monospaced (reads as code beside previews that ARE
code); LiveChatFlowRow `.caption.semibold` hue-tinted. The feed's scanning
anchor can't build a column. Fix: one project-name token
(`.callout.semibold` + ProjectAvatar); per-project tint lives in the
avatar only.

### S7. The span claim is never stated as copy (thesis #6)

The only scale indicator is "6/6 repos" inside the git subsection. "The
cross-view IS the product," and the sentence that sells it is absent from
the screen that embodies it. Fix: subtitle under the header -- "26 repos ·
3 agents · 1 node · all local." Cheap, honest, checkable.

## Prioritized fix list

Ordering: consensus x severity, then leverage per hour. Quick wins are
style/affordance threads shippable independently; structural items move
layout or cross the Go/Swift boundary.

### Quick wins

| # | Fix | Findings | Effort |
|---|---|---|---|
| 1 | Always menu discloses the exact pattern it writes; derive from full command prefix (or tool+first-arg), never token one | C1 | ~half day |
| 2 | `.tint(StatusPalette.bad)` on Deny/Kill/Stop all; destructive-preview badge via the risky-command classifier; chevron affordance on expandable previews | C1 | ~half day |
| 3 | Color semantics pass: "to review" -> info; zero = `.secondary` everywhere; section icons off StatusPalette; drop the duplicate dirty tile | C2 | ~2h |
| 4 | Thread `ControlDensityPrefs` through HomeCommandCenter / FleetRows / CommandCenterDialog (densityName as Equatable value data) | S2 | ~2-3h |
| 5 | Approvals header count + "+N more -> inbox" rows on approvals and branches | S5 | ~1-2h |
| 6 | Keyboard path: focus-newest-approval shortcut, cmd-return / cmd-delete on the focused card | S3 | ~half day |
| 7 | One project-name typography token + avatar-only tint | S6 | ~2h |
| 8 | Broadcast pane: `.borderedProminent` commit actions, consistently trailing; one scope vocabulary/order everywhere; conduct before exec | C3 (partial) | ~2-3h |
| 9 | Span subtitle ("N repos · M agents · K nodes · all local") + all-clear line replacing the hidden empty-attention state | S7, S1 (partial) | ~1-2h |
| 10 | Posture chip in the Fleet header (persona · floor mode · lifts, red when lifted) | C1 (partial) | ~half day |

### Structural

| # | Fix | Findings | Effort |
|---|---|---|---|
| 1 | Reorder the assembled home: attention hero directly under glance tiles (project + suggested action + one-tap dispatch), command bar below, default mode Broadcast goal | S1 | ~1-2d |
| 2 | Kill the dead ends: branch rows open the Review cockpit / Diff on that branch; glance tiles navigate; card fill on branch rows | C4 | ~1-2d |
| 3 | Consolidate dispatch to the canonical home inlet: Broadcast pane becomes a palette command that focuses the inlet; superpane killed or reduced to inlet + approvals | C3 | ~2-3d |
| 4 | Merge Live sessions / chats / flow into one read-mostly "Agents live" section, one composer on home | C3 | ~1-2d |
| 5 | fleet_attention -> stream fold-in (Go, additive event) + node chips + `<node>:` row tags | S4 | ~2-3d |
| 6 | Palette: urgency-seeded empty-query results, approvals as top rows, verb matrix demoted to query-time | C6, S3 | ~1d |
| 7 | Memory home section (lessons this week, recall search, seed badges) | S4 | ~1-2d |
| 8 | Verification debt: home state in `LiveSnapshot.run`, fixture chats/flow + `32b-home-flow` case, max-width/two-column layout above ~1000pt, appearance-aware flow tint, visible Customize affordance | C5 | ~1d |

Sequencing note: quick wins 1-2 (the approval card) ship first -- the
highest-severity finding is a disclosure violation on the guardrail
surface itself, which is the product's pitch. Structural 8 (live
verification) gates the rest: per the repo's own doctrine, no further
window-level home change ships on faith.
