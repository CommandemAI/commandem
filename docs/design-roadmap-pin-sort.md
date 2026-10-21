# Design: pinning Missions/Campaigns + a Sort menu for Roadmap/Plan

Trigger: owner request 2026-10-21 ("Add both pinning and a sort menu"),
approved. Evidence of the current state at the time of this design:

- The Roadmap pane (`RoadmapView.swift`) always renders Missions in a fixed
  workflow sort (now -> next -> later -> done, file-order tiebreak within a
  status) with no user control over ordering.
- The Plan board (`RoadmapBoardView.swift` / `CommandemRoadmapBoard.swift`)
  has scope filters (project/tag/status) but no sort control at all, despite
  cards already carrying `priority`, `estimate`, `due`, `planned_start`/
  `planned_end`, and (since Mission m-fed79cd3) a derived `step` object.
- No Mission/Campaign pin concept exists anywhere. `registry.PinnedLinks`
  is an unrelated, pre-existing feature: a list of per-project URLs
  (docs/dashboards), not a pin on a roadmap item.

## What "pin" means here

A pin is OWNER VIEW STATE, not roadmap content. It says "keep this at the
top of my view" -- it carries no meaning for an agent, a gate, or a sync.
Consequences of that framing:

- Pins are **not** written to `commandem.toml` (the in-repo, agent-visible,
  git-tracked manifest). Pinning is not a roadmap edit: it must not show up
  in a diff, must not trip the managed-block rewrite guard, and must not
  require the cross-worktree write guard (`guardWriteTarget`) that protects
  the manifest from a workbench accidentally repointing the primary
  checkout -- pins have nothing to do with *which worktree* is making the
  call.
- Pins live in the **support dir** (`~/Library/Application Support/
  commandem/roadmap_pins.json`), exactly like `state.json`'s ack/snooze
  state: local app state, shared by every surface that reads through Go
  (CLI, the macOS app, `commandem web`, iOS), per-machine (not synced to
  iCloud by default, matching `nodes.json`'s secret-file precedent of
  opting OUT of the sync-state allowlist by omission -- pins are harmless
  to lose on a fresh machine, so no special sync handling is added).
- Pins are keyed by the **durable ref**, not a positional index:
  `Project@m-xxxxxxxx` for a Mission, `Project@c-xxxxxxxx` for a Campaign --
  the exact convention `MissionRef.String()` and the board's `CampaignCard`
  refs already use fleet-wide (`internal/roadmap/mission_ref.go`). This is
  why a pin survives `--move`, a reorder, or any other write that shuffles
  positions: the ref follows the Mission/Campaign's assigned identity, not
  its slot.
- A Mission/Campaign only gets its durable id on the FIRST write through
  `registry.WriteRoadmap` (`internal/registry/manifest.go`'s id-assignment
  pass). In the ordinary case every already-persisted item already has one
  (any roadmap that has been saved once has ids for everything in it); the
  CLI pin command still checks and reports a clear, non-crashing error for
  the rare pre-id edge case rather than silently no-op'ing.

## Storage

`internal/roadmap/pins.go`, following `cmd/commandem/state.go`'s existing
ack/snooze pattern (the CLAUDE.md "contract resilience" doctrine already
requires this shape for every state file: additive-only fields, a
schema-version ceiling on write-back, corruption quarantined rather than
silently dropped):

```go
type pinsDoc struct {
    SchemaVersion int                  `json:"schema_version"`
    Missions      map[string]time.Time `json:"missions"`  // ref -> pinned_at
    Campaigns     map[string]time.Time `json:"campaigns"` // ref -> pinned_at
}
```

- `loadPins`/`savePins`/`mutatePins` mirror `loadState`/`saveState`/
  `mutateState`: `store.WithLock` for the cross-process read-modify-write,
  `store.WriteAtomic` for the durable write, `store.QuarantineCorrupt` on a
  parse failure (the file is preserved as `roadmap_pins.json.corrupt` and
  the store self-heals empty -- a corrupt pins file must never block
  `roadmap`/`status`/the app from loading). A `SchemaVersion` greater than
  this binary's `PinsSchemaVersion` refuses the write-back (the ceiling),
  exactly like state.json.
- Pinned_at is kept (not just a bare set) for the same reason
  `AttentionEntry` keeps a timestamp: cheap provenance, and a natural tie-
  break if a future "most recently pinned first" ordering is wanted inside
  the pinned group. Not used by anything yet beyond that option being
  open.
- `PinMission`/`UnpinMission`/`PinCampaign`/`UnpinCampaign` validate the
  project name and the id shape (`m-`/`c-` + 8 hex chars, the same shape
  `validMissionID`/`validCampaignID` already enforce) before writing, so a
  malformed ref can never enter the store.
- `PinnedMissionRefs`/`PinnedCampaignRefs` are the read side: a plain
  `map[string]bool` (ref -> pinned) for callers that only need membership,
  degrading to an empty map (never an error surfaced to a roadmap render)
  if the file can't be read -- pins are supplementary, not required data.
- `PruneStalePins` is opportunistic GC: given the FULL fleet-wide set of
  live Mission/Campaign refs (which only a fleet-wide caller like
  `BoardData` actually has), it removes any pinned ref that no longer
  matches a real Mission/Campaign anywhere in the registry. It is a no-op
  write (via the same `errPinsNoChange` convention `mutateState` uses) when
  nothing is stale, so a normal `roadmap --board` call costs nothing extra
  on the common path. This realizes "a pin of a removed Mission is pruned"
  from the fleet-visible side; the single-project view (`roadmap <project>
  --json`) only ever sees its OWN missions, so a removed item there simply
  never matches a pin lookup -- inert, never a crash, without needing
  fleet knowledge at that smaller scope.

## Wire contract (additive)

- `roadmap.MissionView` (used by `roadmap <project> --json`'s `missions`
  array) and the CLI-local `campaignView` (its `campaigns` array) each gain
  `Pinned bool \`json:"pinned,omitempty"\`` -- present only when true, so an
  older client that doesn't know the key sees no change at all.
- `roadmap.MissionCard` and `roadmap.CampaignCard` (the board's wire types,
  shared by the CLI `--board --json`, the web `/api/roadmap` endpoint, and
  the MCP `commandem_roadmap` tool) gain the same `Pinned bool
  \`json:"pinned,omitempty"\`` field, annotated once in `BoardData` after the
  fleet-wide card list is built (one pin-store read for the whole board,
  not one per project).

## CLI surface

Four new flags on the existing `roadmap` verb, deliberately mirroring the
existing Mission/Campaign index convention (`--set`/`--rm`/`--move` operate
on a 1-based position within THIS project's own manifest) rather than
inventing a second addressing scheme:

```
commandem roadmap <project> --pin N             # pin Mission N
commandem roadmap <project> --unpin N           # unpin Mission N
commandem roadmap <project> --pin-campaign N    # pin Campaign N
commandem roadmap <project> --unpin-campaign N  # unpin Campaign N
```

Named `--pin-campaign`/`--unpin-campaign` (not `--pin-N-campaign` or a
separate sub-verb) to match the existing `--set-campaign`/`--rm-campaign`
naming the verb already uses for every other Campaign-scoped action.

These are terminal, non-mutating-to-the-manifest actions handled EARLY in
`cmdRoadmap` (same spot as `--promote`/`--pull`/`--sync`, before the
manifest-mutation switch), so they are deliberately **excluded** from
`roadmapOrdinaryMutationRequested` -- they never acquire
`registry.LockRoadmap` and never run `guardWriteTarget`, because they never
touch `commandem.toml`. They print a one-line confirmation per action, or
with `--json` emit `{"project":...,"results":[{"action":"pin","kind":
"mission","index":N,"title":...,"ref":"Project@m-..."}]}`.

**Not refused for an unattended agent or a plugin.** A pin is harmless view
state with no execution authority and no repo-content effect -- it does
not belong to the self-escalation class (`agentSelfGate`) that blocks
policy/roadmap-content/manifest writes from an unattended run. This is
stated explicitly here because it is a deliberate departure from
`roadmapOrdinaryMutationRequested`'s gating, not an oversight.

## App surface (macOS)

- **Pin/unpin** joins the existing Mission/Campaign context menus (right-
  click in the Roadmap list, the Plan board's card menu) and the selected-
  Mission live row in the Roadmap pane, each shelling `commandem roadmap
  <project> --pin N` / `--unpin N` (or the `-campaign` forms) the same way
  every other app mutation shells the CLI (`CommandemDispatch.swift`'s
  fire-and-forget pattern). The pin state rides in on the next
  `--json`/board poll; no new streaming event is needed since pins are
  low-frequency, owner-driven edits like ack/snooze.
- **Sort** is a per-project VIEW PREFERENCE, not server state: a
  `@AppStorage("commandem.roadmapSort.<project>")` key (Roadmap pane) and
  `@AppStorage("commandem.planSort")` (Plan board, which is cross-project
  and has no single project to key by) holding one of: `workflow` (today's
  fixed order, the default), `priority`, `due`, `step` (Shape -> Build ->
  Verify -> Land -> Done, via `missionstep.Index`), `updated` (most-
  recently-commented first, using `last_comment_at`; the board's own
  `MissionCard.LastCommentAt` already carries this, so no new data source
  is needed -- if a given card has no comment timestamp it sorts last
  within this mode rather than being dropped), or `manual` (authored/file
  order, i.e. no reordering at all -- the explicit escape hatch for
  "don't touch my order").
  - `ResetCompletenessTests`' resettable-keys list must classify both new
    `@AppStorage` keys so a full-reset test doesn't fail on an unclassified
    key (per the lane's own CLAUDE.md-cited render-discipline rule).
  - A single `SortMenu` SwiftUI component is shared by the Roadmap pane
    header and the Plan board toolbar (one picker-menu implementation,
    not two) to avoid drift between the two surfaces' option lists.
  - **Pinned-first, within every sort mode:** pinned Missions/Campaigns
    render in a compact "Pinned" group at the top of the list/board,
    regardless of which sort mode is active, each still showing its own
    status/step/etc. Below the Pinned group, the chosen sort mode applies
    to the remaining (unpinned) items. This is a pure, stable-sort
    transform over already-fetched data -- comparator-level, not a second
    fetch -- so it is unit-testable without any process/network dependency
    and composes with every sort mode uniformly.
  - Stable tiebreak for every mode: workflow order, then the item's
    original file index -- i.e. the SAME tiebreak the server-side default
    already uses, so "Workflow" sort is byte-identical to today's
    behavior and every other mode degrades predictably on a tie (e.g. two
    Missions with equal priority keep their workflow order relative to
    each other).

## Render doctrine compliance

The Roadmap pane's open/done lists are ATTRIBUTED DOCUMENTS
(`openDocText`/`doneDocText`, per CLAUDE.md's "a scrolled region renders as
a document, never a stack of composed rows" rule, measured at 40.5x/22.7x
over the SwiftUI-row alternative). Sort/pin changes feed the *data* that
builds those attributed strings -- reordering `missions`/filtering into a
pinned group happens before `openDocText`/`doneDocText` are built, never by
converting either list to a `ForEach` of composed rows. The Plan board's
cards are already cards (not a scrolled text document), so its sort is a
plain comparator over the card array before `LazyVGrid`/whatever layout
already renders them -- no new render-cost class introduced either way.

## What this does NOT do (explicitly out of scope)

- No pin-ordering WITHIN the pinned group beyond the chosen sort mode
  applied to it too (i.e. "Pinned" is a visual grouping, not a second,
  independent manual-drag order). A future `manual` pin order is a
  separate, larger feature (drag-to-reorder pins) and is not requested
  here.
- No sync of pins to iCloud/other machines. Per-machine view state, by
  design, like window layout.
- No pin badge/affordance on iOS/web in this pass -- the Go-side wire
  contract (`pinned` field) is shared so those clients CAN pick it up
  later with zero backend work, but rendering it there is not part of
  this task.
