---
mission_id: m-85dae99c
---

# Roadmap search misses Campaign rationale, comments, and anything past the display cap

## Trigger, evidence and mechanism

Owner report, 2026-10-10: "command+f still only works for missions instead of
the whole pane." Investigating `RoadmapView.missionMatches` and its two
callers found three separate, narrower gaps than the report's wording
suggests -- the feature is a filter (hide non-matching missions), not a
highlight-and-jump find, and the owner's own next message confirmed
keeping it a filter is correct. The three real gaps:

1. **Campaign rationale is not searched.** `RoadmapMission.campaign` is a
   STRING equal to `RoadmapCampaign.title` (`campaignMissions`'s own doc
   comment: "Missions link to a campaign by TITLE"). `missionMatches`
   already checks that string, so a query matching a Campaign's *title*
   already surfaces its missions. A query matching only the Campaign's
   `why` text (its rationale, a separate field) does not, because
   `missionMatches` never receives the `[RoadmapCampaign]` array at all.
2. **Mission comments are not searched.** `RoadmapMission.comments`
   (`[RoadmapComment]`, each with a `.text`) is never read by
   `missionMatches`.
3. **A search hit beyond the display cap is silently hidden.** Both mission
   lists cap how much is PAINTED, independent of search:
   `interactiveSlice` caps the open list to `missionRowCap` (30) unless
   `showAllMissions` is set; `doneDocText`'s `order.prefix(cap)` caps the
   done list to `doneRecentCap` (10, or `doneDocCap` 300 when "always
   expanded"). `searchFiltered` filters `split.interactive`/`split.done`
   correctly BEFORE these caps apply, but the caps then truncate the
   FILTERED list by recency/workflow order, not relevance -- a matching
   mission ranked 31st among open missions, or the 11th-most-recent done
   mission, is cut with no indication it exists. This reads as "done
   missions aren't searched" even though they technically are.

Scope: `RoadmapView.swift` only (`missionMatches`, `searchFiltered`, the two
cap call sites, `RoadmapSearchTests.swift`). No change to `FindShortcutController`,
`CommandemChatPane.swift`, or the Cmd+F routing landed in c25758d5 -- that
part already works per the owner's confirmation ("Chat Cmd+F works"). No
Go, no new UI chrome beyond what `missionSearchField` already renders.

## Criteria before treatment

| ID | Required behavior | Failure that rejects the change |
| --- | --- | --- |
| C1 | `missionMatches` (or its caller) also matches when the mission's linked `RoadmapCampaign.why` text contains the query, case-insensitively. Campaign *title* matching (existing, via `mission.campaign`) is unchanged. | Matching campaign title only; matching an unrelated campaign's `why`; breaking the existing title-match path. |
| C2 | `missionMatches` also matches when any of the mission's `comments[].text` contains the query, case-insensitively. | Comments ignored; matching on comment `.at` timestamp instead of `.text`. |
| C3 | While `missionQuery` is non-empty, neither the open-mission cap (`missionRowCap`) nor the done-mission cap (`doneRecentCap`/`doneDocCap`) hides a mission that matched the filter. An empty query keeps today's caps and "Show N more" affordances exactly as they are. | A matched mission invisible behind a cap; the fix also lifting the cap with an empty query (changing ordinary browsing behavior). |
| C4 | A reasonable upper bound still exists while searching (reuse `doneDocCap`/a documented constant), so an unbounded match list on a very large roadmap cannot regress the render-perf doctrine (`internal/menubar`'s "a scrolled region renders as a document" rule already governs this file). | A literal `Int.max` cap with no bound at all. |
| C5 | New unit tests, following `RoadmapSearchTests`'s existing style: `missionMatches` matching a Campaign's `why` (not title) and a comment's text; `searchFiltered`/the cap logic keeping a far-ranked match visible once a query is active and NOT once it is cleared. Each new assertion is seen RED against the unmodified code before the fix, then green. | Asserting only the happy path; no RED control; testing `missionMatches` in isolation without also proving the cap no longer hides a result end to end. |
| C6 | `swift build` clean; the full existing `RoadmapSearchTests` / `FindShortcutTests` / `ChatFindTests` / `ChatResumeLatestTests` suites stay green (no regression to the Cmd+F routing or resume-latest work already landed); normal full Swift pre-commit hook passes. | A weakened or skipped existing test; `--no-verify`. |
| C7 | Mission 741 lands normally through a Commandem workbench (`commandem workbench new <agent> Commandem`), with its roadmap entry marked done and this document's front matter intact. No install/restart/push beyond the repo's own post-commit hook; no owner app action required to accept the change (only to verify it, same honest caveat every unit in this session carried: a live keypress still needs the owner). | Editing the primary checkout directly; silently marking the Mission done without landing the commit. |

## Non-goals

Not a highlight-and-jump find (the owner explicitly chose to keep this a
filter). Not a Board-view fix -- Board renders the same `missions` array
and will inherit this fix for free once `missionMatches` is corrected, but
verifying Board's own rendering is covered by Mission 742 (it has no
`missionQuery` field of its own yet; see that document). Not a change to
which fields `missionMatches` checks for `title`/`note`/`stableID`/`tasks`
(unchanged, already correct).

## Results

(Fill in on completion: which RED controls were observed, final test
counts, commit SHA.)
