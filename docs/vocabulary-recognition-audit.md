---
mission_id: m-c5179ff7
---
# Vocabulary recognition and task-finding audit (Mission 532 task 3)

Status: this audit is complete, but it does NOT close roadmap task 532.3 on
its own. Mission 532's own comment history (2026-09-25, 2026-09-28,
2026-10-07) already established -- three times, the last after building and
running a separate scripted check (`make vocab-recognition`) -- that task
3's acceptance bar is a **human** five-second recognition/task-finding
study with real participants, and that an automated or agent-run proxy is
explicitly NOT sufficient to mark it done. This audit is another
agent-run proxy (CLI help text + app labels, read and reasoned about by an
agent, not tested on a person), so it is filed as a second piece of proxy
evidence, not a closure. The roadmap task is left in `ask` state (not
`done`, not plain `pending`) for the owner to decide whether two
independent proxies are now enough, or whether the human study is still
required.

## Scope and method

This is a UX audit of the vocabulary actually shown to a user today, not a
rename. It surveys the six concept families the Mission names -- Fleet,
Missions, graph/GNN/Matrix, runs, evidence, and orchestration -- across
every surface a user reads them in: `commandem -h` (the grouped top-level
listing and each verb's own `-h`), the generated man page, the macOS app's
sidebar/menu/dialog labels (read from source, not from running the GUI), the
iOS app, and `README.md`/`docs/`. For each family it asks two separate
questions:

1. **Inconsistency** -- is the SAME concept named differently across
   surfaces, or (worse) does the SAME name mean DIFFERENT things on
   different surfaces?
2. **Task-finding friction** -- starting from nothing but the verb/label
   text, can a plausible user goal be resolved to the right verb or pane?

The task-finding check below is the cheap, concrete version of the design
doc's "five-second recognition" test: 8 plausible goals, resolved using only
CLI help text and app menu/label strings, no prior knowledge of the
codebase assumed.

## Findings table

| Concept family | Surfaces checked | Inconsistency found | Friction found | Evidence |
| --- | --- | --- | --- | --- |
| **Fleet** | CLI (`fleet -h`, top-level listing), macOS app (`HomeWidget` "Fleet" section, `MonitorDialog` "Fleet nodes" scope), iOS (`FleetView`) | **Y** | **Y** | `commandem fleet` manages ONLY remote Outpost nodes (`add`/`ls`/`rm`/token). The macOS Home "Fleet" section and iOS's `FleetView` (`navigationTitle("Fleet")`) both use "Fleet" for the running+queued **agent-run queue** -- a different, broader thing than Outpost nodes. `MonitorDialog`'s "Fleet nodes" scope button agrees with the CLI's narrow meaning. The design doc's own definition ("Agents, models, accounts, and nodes") matches NEITHER shipped meaning literally. |
| **Missions** (Mission/Campaign) | CLI (`roadmap -h`), app (`RoadmapView`, `RoadmapBoardView`, `MissionDetailSheet`, `CampaignDetailSheet`), README, CLAUDE.md | N | N | Mission/Campaign are used consistently end to end, matching design-531's own "architecture contract." Legacy `phase`/`milestone` survive only as documented compatibility aliases. The one apparent wrinkle -- roadmap numbering ("Mission 589") coexisting with the unrelated AgentRun `phase` state machine (`queued`/`planning`/`executing`/...) -- is already called out and deliberately kept separate in design-531's own text, so it is not a new finding. |
| **graph/GNN -> Matrix** | App (`ProductWorkspace.matrix`, `AllSessionsGraphView`, the "Tools" menu's "Matrix..." item, the per-project "Graph" tab's `displayName`), CLI (`transition -h`, `--policy matrix_bridge`, `cmd/commandem/matrix_index.go`) | **Y -- sharpest finding** | **Y -- sharpest finding** | The app's rebrand of the cross-project session/agent relationship view from "Graph/GNN" to **"Matrix"** collides head-on with a pre-existing, unrelated concept of the same name: `commandem transition`'s **"Matrix bridge"** (`--policy matrix_bridge`, `MatrixIndex`, `matrix_bridge_feedback.jsonl`) is a context-handoff mechanism for resuming a CHAT SESSION across providers/accounts -- nothing to do with visualizing relationships. Both now answer to the bare word "Matrix." Compounding it: there is **no CLI verb at all** for the app's Matrix (relationship-graph) view (`commandem graph` does not exist), so a user who greps the CLI surface for "matrix" is led ONLY to the unrelated `transition` feature. |
| **runs** | CLI (`run`, `runner`, `queue`, `retry`, `kill --run`, `steer --run`, `evidence <run-id>`, `replay <run-id>`, `trace`), app (`MissionStageRow`/`AgentRunRow`/`ReceiptRow`, Home "Fleet" section) | **Y** | **Y** | "run" is overloaded by design in one place and by accident in another. `commandem run <pattern>` starts a project's long-lived `run_command`; every other "run"-shaped verb (`queue`, `replay`, `evidence`, `retry`, `kill --run`, `steer --run`) means an **AgentRun** (one bounded agent-task execution) -- a different unit entirely. `run -h` and `runner -h` already disambiguate that specific pair ("not `runner`" / "not `run`"), per CLAUDE.md's own convention. `trace`, though, sits in the same word-family (it is about a provider CHAT SESSION's messages/tools, not an AgentRun) with no disambiguation -- a plausible point of confusion for "why did my run fail," since the answer is `replay <run-id>`, not `trace`. |
| **evidence** | CLI (`evidence`, `gate`, `replay`, `queue --receipts`, `deploy`), app (`ReceiptsView`, `CommandemGate.swift` "Gate", `RunMonitorDialog` -> Replay; no in-app "Evidence" label anywhere) | **Y** | **Y** | Four verbs each carry a slice of "what happened, and is it proven": `evidence <run-id>` (a JSON export bundle), `replay <run-id>` (a causal timeline reconstruction), `gate` (a completion CONTRACT -- the design doc's "Proof Gate," shipped everywhere as plain "Gate"), and `queue --receipts` (cost/outcome rows). None of their `-h` text points at the other three. A second, narrower collision: `deploy`'s own one-liner says "the pre-deploy readiness **gate**" (an ad hoc git-clean + tests + health bundle) -- an unrelated feature reusing the word "gate" that a user could mistake for the `gate` verb's Proof Gate contract system. |
| **orchestration** (orchestrate/conduct/autopilot) | CLI (`orchestrate -h`, `conduct -h`, `autopilot -h`), README | **Y -- asymmetric, fixed in this pass** | **Y -- reduced in this pass** | `conduct -h` already carried a "Related verbs" paragraph naming `orchestrate` and `autopilot`. `orchestrate -h` had **no reciprocal pointer** to `conduct` before this change, so a user who found the shorter, more literal `orchestrate` first would not learn that `conduct`'s LLM-decompose exists. `autopilot -h` already disambiguates itself from `ask`. README's "Plural" bullet lists `orchestrate --all`/`conduct`/`recall` together, so the doc-level pairing existed even where the CLI help text did not (now fixed; see Changes). |

## Task-finding check (8 goals, CLI help text + app labels only)

Each goal is resolved using nothing but the top-level `commandem -h`
one-liners, the per-verb `-h` long text, and the macOS/iOS label strings
quoted above -- no prior knowledge of the codebase.

| # | Goal | Resolves to | Friction | Evidence |
| --- | --- | --- | --- | --- |
| 1 | "See what needs my attention across all my projects right now." | `status`, `inbox`, or `week` (app: Home/Command Center, the default landing view) | Y (CLI only) | Three verbs plausibly answer this and none cross-reference each other (`status -h`, `inbox -h`, `week -h` checked directly). The app has no such ambiguity -- Home IS the attention view by construction. |
| 2 | "Run the same task across many of my repos at once." | `orchestrate --goal --all`, `conduct`, or `recipe run <name> --all` | Y | `orchestrate`'s and `conduct`'s one-liners both state the broadcast capability directly (low friction once found). `recipe`'s top-level one-liner ("Reusable prompt library: render a curated/your-own template with project context; search/install/publish to a registry.") never mentions its `--all`/`--group`/`--tag` fan-out at all -- that capability is invisible until you already know to read `recipe run -h`. |
| 3 | "Find out why a particular agent run failed." | `replay <run-id>` | Partial | `replay`'s one-liner ("Reconstruct one run's bounded causal timeline...") is a direct, well-worded match -- low friction once you have a run id. But getting that id (from `queue` or `status`) is never stated in `replay -h`'s own text, and `trace` (a same-word-family verb for chat-session messages, not AgentRuns) is a plausible false lead. |
| 4 | "See how much an agent run cost me." | `cost`, `tokens`, or `queue --receipts` | Low | All three verb names are literal enough to find directly; mild redundancy (three places) but no misdirection. |
| 5 | "See how my chats/agents/projects relate to each other." | App: Tools menu "Matrix..." / Cmd-K palette "Matrix" | Y -- hardest failure found | **No CLI verb exists for this at all.** Searching CLI help for the literal word "matrix" surfaces only `transition`'s unrelated "Matrix bridge." A user relying on the CLI surface alone cannot find this feature; it is discoverable only by exploring the macOS app's "Tools" menu or command palette. |
| 6 | "Check whether a change is actually done/verified before I ship it." | `gate`, or `deploy --check` | Y | `gate`'s one-liner is a strong, direct match for "proof of done." But `deploy`'s own one-liner also uses the word "gate" ("pre-deploy readiness gate") for an unrelated, ad hoc bundle of checks -- a second collision on the same word, smaller than Matrix's but the same shape. |
| 7 | "Hand a task off to another project without starting it myself." | `handoff` | None | Direct, exact match, and `handoff -h` already ends with "See also: enqueue, tell, board." -- the convention working as intended. Included as a positive control: not every family has friction. |
| 8 | "See my fleet of agents/nodes/models available to use." | No single verb; spread across `fleet`, `roles`, `account`, `provider`, `model` | Y | Typing `commandem fleet -h` (the most literal guess) returns ONLY remote Outpost node management, not the broader "available execution resources" the design doc's own Fleet definition promises. The rest of the picture is assembled from four other, unrelated-sounding verb names. |

5 of 8 goals showed real friction; 1 (goal 5, the Matrix/graph family) is a
hard failure with no CLI path at all; 1 (goal 7) is a clean positive
control showing the cross-reference convention works when it is applied.

## Changes made in this pass

Narrowly scoped `-h` text additions, consistent with CLAUDE.md's existing
"Confusable names cross-reference in their `-h`" convention (`brief` vs
`brief-me`; `doctor` vs `health` vs `monitor`; `run` vs `runner`). No verb,
flag, policy value, or branded label was renamed -- every edit below is
additive help text only, verified against `go build`, `go vet`, `gofmt`,
and the e2e/golden tests that pin visible CLI text
(`TestSiteReferenceCLIContract`, `TestGoldenOutputs`), both updated to
match.

1. **`orchestrate -h`** gained a `Long` body (mirroring `conduct`'s
   existing one) with a reciprocal "Related verbs" paragraph naming
   `conduct` and `autopilot` -- closing the asymmetry in the orchestration
   family (table row 6, goal 2).
2. **`fleet`**'s one-liner gained one clause: "For local agent/model/account
   bindings, see `roles`, `account`, `provider`, or `model` instead." --
   directly answers the goal-8 failure at the exact point a user would hit
   it (`commandem fleet -h`).
3. **`transition -h`** gained a `Long` body with a one-paragraph note
   disambiguating its "Matrix bridge" `--policy` from the app's Matrix
   (cross-project relationship) workspace, since the CLI surface has no
   verb for that view and would otherwise be the only thing a "matrix"
   search turns up (table row 3, goal 5).

## Recommendations not applied in this pass

Listed for triage, not implemented here -- each would touch more than one
file, a different surface (Swift, not CLI help text), or risks scope creep
beyond a single audit pass:

- **Fleet**: resolve the three-way meaning split (Outpost nodes only vs.
  the agent-run queue vs. the design doc's "all execution resources") by
  either renaming the Home/iOS "Fleet" section to something queue-shaped
  (e.g. "Runs"), or narrowing the design doc's Fleet definition to match
  what is actually shipped. This is a product decision, not a doc fix.
- **Matrix**: the app-side collision is the headline finding and is only
  half-addressed (the CLI side now disambiguates; `ProductLanguage.swift`'s
  `ProductWorkspace.matrix` explanation string does not). Consider adding
  the same one-line disambiguation there, or revisiting whether "Matrix"
  was the right name for the relationship-graph view given the pre-existing
  `matrix_bridge` concept -- this needs an app rebuild/review cycle this
  CLI-text-only pass did not take on.
- **Gate**: `deploy`'s "pre-deploy readiness gate" phrase and the `gate`
  verb's Proof Gate contract are unrelated features sharing one word. A
  one-clause disambiguation in `deploy -h` (mirroring the `transition -h`
  fix above) would close this cheaply.
- **The run-investigation cluster** (`queue --receipts` / `replay` /
  `evidence` / `gate`): none cross-reference the other three. A single
  "See also" line added to each would close goal 3's residual friction
  (locate a run id) and visibly connect the four.
- **"Needs You"**: design-531's vocabulary table names "Needs You" as the
  product term for actionable work, but no shipped surface uses that
  exact label -- the Home widget and CLI verb are both named "Inbox"
  instead (`inbox -h` does use the lowercase phrase "needs you" in prose).
  Either ship the label, or update design-531's table to record "Inbox" as
  the shipped term and "Needs You" as a dropped candidate, so the design
  doc does not claim an unshipped label as delivered.
- **Communication-verb cluster** (`a2a`, `board`, `tell`, `handoff`,
  `assist`, `steer`, `announce`): `handoff` and `assist` already
  cross-reference `enqueue`/`board`/`tell`, but `a2a`, `steer`, and
  `announce` sit outside that web with no pointers in either direction.
  Not audited goal-by-goal here; flagged for a follow-up pass given its
  size (7 verbs).

## 2026-10-12 re-verification pass (third proxy, still not the human study)

A later same-day pass re-ran the automated check and ran an INDEPENDENT
legacy-terminology grep this audit's findings table above does not cover
directly (it audits *collisions* between new and pre-existing concepts;
this pass instead hunts for literal leftover PRE-532 names that should
have been replaced outright).

**Automated check, re-run clean against the current HEAD** (`make
vocab-recognition`, after this file's own 3 `-h` fixes landed):
`all_gates_can_fail=true` (the self-test proving the harness is
non-vacuous); recognition 12/12 terms; task-finding 9/9 cases;
consistency 0 retired-label hits. No regression.

**Independent grep for literal pre-532 leftovers**, against
`menubar/Sources/CommandemMenuBar/*.swift`, `ios/**/*.swift`,
`gallery/*.html`, `README.md`, and `docs/cli-reference.md`, for the
retired roadmap unit **Milestone**, the retired AgentRun-unrelated
**Phase** (as a roadmap-unit label), **Session Graph**, **Command
Graph**, **Conversation Graph**, **Run Detail**, **Proof Lab**, a bare
mislabeling **GNN**, and the old tray label **Monitor & Links** (the
exact retired-term list implied by Mission 532's own comment history and
design-531's navigation-treatment table). Result: zero live user-facing
leftovers.

- Every `Milestone`/`Phase` hit in `menubar/Sources/` is either a code
  comment explicitly documenting the legacy-compatibility parse path
  (`ChatTranscriptDoc.swift`'s `"M2" / "Milestone 2"` and `"phase 4" /
  "Phase 4.2"` legacy-chat-reference comments; `ActivityFeed.swift`'s
  comment on resolving an old `Phase: 411` board reference), or synthetic
  TOML fixture data the soak-test harness writes to a throwaway manifest
  (`LiveSoak.swift:469`, `title = "Phase \(i): ..."`) -- never a rendered
  label a user reads. None are live UI strings, so none were changed.
- `gallery/*.html`, `README.md`, and `docs/cli-reference.md` have zero
  hits for any retired label. The only matches for the literal substring
  `GNN` are the deliberate, in-scope honesty caveats the script's own
  `RETIRED_LABELS` comment already carves out ("a graph index is not an
  active GNN") -- distinguishing the deterministic Matrix feature from an
  actual trained model, not a vocabulary leftover.
- `ios/**/*.swift` has zero hits for any retired label.

**What this adds, and what it still does not close.** This is a third
independent proxy (two prior same-day proxies: the 2026-10-07 scripted
check and the earlier 2026-10-12 manual CLI/app-label audit above), and
it is narrower in kind: a pure legacy-leftover sweep rather than a
collision/friction audit. It found nothing to fix. It is still an
agent-run check, not a person finding a screen -- it answers "did any old
name survive in the shipped surfaces we can grep" (no), not "can a
newcomer find the right screen" (unmeasured). Task 532.3 stays in `ask`
state for the same reason the prior two passes left it there: the
Mission's own 2026-09-25/2026-09-28/2026-10-07 comments name a human
five-second recognition/task-finding study with real participants as the
acceptance bar, and no amount of additional scripted or agent-reasoned
proxy evidence substitutes for that. This note does not invent a
task-finding harness that pretends to be that study.

## Honest scope note

Mission tasks 532.1 ("Inventory user-facing terminology and freeze
canonical terms") and 532.8 ("Roll out Command Center, Matrix, Monitor,
Experiments, and Replay consistently") are both marked done, and correctly
so for the terms they covered. This audit's Matrix and Gate findings are
not a regression of that work -- they are collisions with PRE-EXISTING,
unrelated concepts (`matrix_bridge`, `deploy`'s readiness gate) that an
inventory of the NEW vocabulary alone would not have surfaced. That is
exactly the risk this task (532.3) exists to catch before further rollout,
and exactly why it is a separate, later step in design-531's own plan
rather than folded into the inventory/rollout tasks.
