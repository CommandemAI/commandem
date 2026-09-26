# Design: stable Mission identity

Status: implemented through durable writers and migration (Mission
`m-91c364bc`, 2026-09-22). This file is deliberately slug-named, not
number-named, because the defect it describes is that mission numbers move.

## Trigger

While auditing 2026-09-22, the design docs for the causal workspaces named
their missions 527-530 but the roadmap showed them at 528-531, and two
mission notes cited numbers that no longer resolve (mission 527's note says
"phase 528 Experiments"; mission 529's task says "import Missions 503 and
526"). Diffing `commandem.toml` at `9743f958` (2026-09-21 23:04) against HEAD
shows why: commit `27103352` (2026-09-22 10:21) inserted "Antigravity native
parity when vendor contracts exist" at position 420. Every mission from 420
onward moved by +1 (535 -> 541 missions; one insert, five appends).

## Evidence that the number is load-bearing

`roadmap.MissionRef` is `Project#N` with `N` the 1-based position
(`internal/roadmap/mission_ref.go:14-19`). It is persisted, not just
displayed:

- session anchors: `sessiongraph.Anchor.MissionRef` (`sessiongraph.go:47`),
  `session_anchors.jsonl`;
- chat graph metadata: `RoadmapRef` (`internal/agents/chat.go:519`);
- Week commitments and receipt joins: `roadmap_refs` (`cmd/commandem/week.go:39`);
- gate contracts: `gatecontract.MissionRef` (`types.go:153`), which is part
  of the authored fields hashed into the contract revision (`hash.go:16`);
- deep links `commandem://roadmap/<project>/<n>`;
- every `docs/design-<n>-*.md` filename and every "phase N" cross-reference
  in notes and docs.

`roadmap --move`, `--rm`, and any mid-list insert renumber all later
missions. On this machine `session_anchors.jsonl` does not yet exist, so the
persisted blast radius today is the docs and notes; the mechanism is live and
the Plan workspace (design-521) is specified on "stable `Project#N`
identities" that are not stable.

## Decision

Give each mission a stable `id` and make `N` display-only.

1. **Schema (additive).** `[[mission]]` gains `id = "m-<8 hex>"` (random,
   assigned once, never reused). The managed roadmap block writer assigns an
   id to any mission lacking one on the next write; no other field changes.
   Older binaries ignore the key (TOML decode of unknown keys is tolerant on
   this path; verify with the registry decode test).
2. **Reference form.** `MissionRef` gains `ID string`. String form becomes
   `Project@m-xxxxxxxx` when the id is known; `Project#N` remains accepted on
   READ (a legacy alias, the `phase_ref` precedent in sessiongraph) and is
   resolved to an id at read time by position, then rewritten on the next
   write. Deep links accept both; new links emit the id form.
3. **Writers.** session anchors, chat `RoadmapRef`, Week `roadmap_refs`, and
   `gatecontract.MissionRef` write the id form. The gate contract hash
   covers the id, so a renumbering no longer changes a contract's revision.
4. **Migration.** A one-shot `commandem doctor --missions` (dry-run first,
   `--apply` writes) reports refs still in `#N` form and rewrites them by
   current position. It must run BEFORE any further `--move`/`--rm`/insert,
   and `roadmap` refuses those operations while unmigrated refs exist unless
   `--force` (recorded as a comment on the affected missions).
5. **Docs.** New design docs are slug-named (`design-<slug>.md`) with the
   mission id in the status line; existing `design-<n>-` files keep their
   names and gain a `mission_id:` front-matter key. A numbered umbrella that
   deliberately specifies multiple Missions uses a `mission_ids:` list and
   must bind every listed id to a live Mission. A "Mission mapping"
   table in `docs/design-527-causal-analysis-workspaces.md` records the
   2026-09-22 renumbering for the four docs it affected.
6. **Tooling.** `roadmap --json` emits both `index` and `id`. The app's
   Roadmap/Plan/Week/Matrix views key rows by `id`; `index` is a label.

## Not chosen

- Making position stable by forbidding inserts/moves: `--move` is a real
  planning affordance and the app reorders by drag.
- Title as identity: titles are edited freely.
- GitHub issue number as identity: only promoted missions have one.

## Acceptance

- Inserting a mission at position 1 in a fixture repo leaves every
  persisted anchor, Week commitment, and gate-contract revision unchanged
  and still resolving to the same mission title.
- `roadmap --move` on a project with an unmigrated `#N` anchor is refused
  with the migration command named.
- A legacy `Project#N` deep link opens the same mission before and after
  migration.
- `commandem doctor --missions` on this repository reports zero unmigrated
  refs after `--apply`.

## Immediate corrections made with this design (docs only)

- `docs/design-527-causal-analysis-workspaces.md`: headings re-numbered to
  the current missions (Replay 528, Experiments 529, Automations 530,
  Knowledge & Context 531) with the mapping table.
- Roadmap comments on missions 527 and 529 stating the corrected
  cross-references (Experiments is 529; the gate contrast study is 504 and
  receipt comprehension is 527).
