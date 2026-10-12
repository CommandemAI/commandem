# Native screenshot validation: task t-95228c10 close-out

Mission 697 task 2 ("Validate release-facing native screenshots against the
current app chrome after a scoped artifact update"). This is the third and
closing pass on task t-95228c10: `a3cb39d9` (06:27) regenerated 9 of 17
checked-in images and flagged two as open; `99d7f954`/`9da1964c` (09:52)
closed one (`docs/img/command-center.png`, a snapshot-fixture overflow bug,
fixed by wrapping the fixture's feed in a `ScrollView`). This pass closes the
remaining one (`docs/img/roadmap-board.png`) and re-verifies every
release-facing image against a fresh `make snapshots` build at HEAD
(`89b236f7` + this change), so the close-out is evidence-based, not assumed.

## Method

A fresh debug build (`make snapshots`, 296 views) was compared against every
committed release-facing image via `magick compare -metric RMSE` (the same
method the prior two passes used). For the six legacy 2x `gallery/shots/*`
assets (no 2x render path exists in the off-screen harness; these were
produced by an external 2x capture), the fresh 1x render was nearest-neighbor
upscaled 2x before comparison to avoid resampling noise masquerading as
drift. `docs/img/*` and the six actively-referenced `-current` gallery shots
are compared directly (both already at 1x). Per-file `git log` since the
last confirmed-current pass (`9da1964c`, 09:51:59) confirms which source
views could even have drifted, independent of the pixel diff.

## Inventory

| Image | App surface | Verdict | Action |
| --- | --- | --- | --- |
| `docs/img/overview.png` | Overview pane (attention buckets + command inlet) | current (RMSE 0) | none |
| `docs/img/project-detail.png` | Project detail pane (Chat/Code/Shell/Activity/Insights/Actions/Roadmap tabs) | current (RMSE 0) | none |
| `docs/img/command-center.png` | Command Center super-pane overlay (Fleet, Committee audit, Approvals, Chats) | current (RMSE 0; fixed earlier today in `99d7f954`) | none |
| `docs/img/roadmap-board.png` | Plan workspace, **Board** tab | was stale-misleading: the pane renamed Roadmap->Plan and its default tab changed Kanban->Table (Mission 532), so the README's "cross-project kanban... Later/Next/Now/Done" caption no longer matched the default render | **fixed**: `previewPlanMode: "Board"` added to the `23-roadmap-board` snapshot case (the parameter already existed for exactly this purpose); regenerated from the Board-tab render |
| `docs/img/guided-new.png` | Guided new-project wizard, step 1 | current (RMSE 0) | none |
| `gallery/shots/01-command-center-current.png` + `.webp` | Overview pane (same render as `01-overview`, published under the site's "Command Center" vocabulary) | current (RMSE 0) | none |
| `gallery/shots/23-plan-current.png` + `.webp` | Plan workspace, Table tab (default) | current (source view `RoadmapBoardView.swift` unchanged since the last RMSE-0 confirmation; not independently re-rendered this pass because the shared snapshot case now renders Board, not Table -- see note below) | none |
| `gallery/shots/44-context-current.png` + `.webp` | Context inspector | current (RMSE 0) | none |
| `gallery/shots/44-experiments-current.png` + `.webp` | Experiments index | current (RMSE 0) | none |
| `gallery/shots/44-replay-current.png` + `.webp` | Replay workspace | current (RMSE 0) | none |
| `gallery/shots/60-monitor-current.png` + `.webp` | Monitor workspace (release-gate signal) | current (RMSE 0, matches the `60-monitor-gate` case; `14-monitor` is a different, unrelated case at the same canvas size) | none |
| `gallery/shots/01-overview.png` | Overview pane, legacy 2x (orphaned: not linked from any published gallery page; kept only for old-bookmark back-compat per `site_screenshots.py`) | current (content matches; normalized RMSE ~0.02 after 2x correction is expected 1x-upscale-vs-native-2x antialiasing noise, not drift) | none |
| `gallery/shots/03-detail.png` | Project detail pane, legacy 2x, orphaned (no `.webp` in the allowlist) | current (same caveat) | none |
| `gallery/shots/20-session-graph.png` | Cross-agent session graph, legacy 2x, orphaned | current (same caveat) | none |
| `gallery/shots/23-roadmap-board.png` + `.webp` | Plan workspace, **Board** tab, legacy 2x, orphaned | was stale (showed Table under a filename whose own name promises "board") | **fixed**: regenerated 2x from the same new Board-tab render used for `docs/img/roadmap-board.png` |
| `gallery/shots/24-peer-review.png` | Peer review surface, legacy 2x, orphaned | current (same caveat) | none |
| `gallery/shots/32-feed.png` | Activity feed, legacy 2x, orphaned | current (same caveat) | none |
| `gallery/apple-touch-icon.png`, `gallery/og-card.png` | Brand icon / social preview card | not an app screenshot; out of scope for chrome currency | none |
| handbook (`docs/design-*.md`, `gallery/guide-*.html`) | n/a | no embedded live app screenshots found. `docs/design-182-*.md` and `docs/design-615-*.md` cite screenshot filenames only as historical SHA256 evidence records from past landed changes, not live-displayed images. `gallery/guide-*.html` pages reference only `og-card.png` (social preview), no UI capture. | none |

Note on `23-plan-current.png`: the Table-mode render and the Board-mode
render now share one Snapshot.swift case (`23-roadmap-board`), so capturing
one state means the case can no longer produce the other without a temporary
revert. Re-rendering Table mode was skipped because `RoadmapBoardView.swift`
(and every other view this pass touches) has not changed since the last
confirmed-current pass; a second, dedicated case should be added if the two
states need to be captured in the same `make snapshots` run going forward.

Known, accepted caption imprecision (not fixed, out of this task's scope):
the README alt text for `roadmap-board.png` says the kanban is "grouped into
Campaigns." The current Board tab does not visually group columns or cards
by Campaign (campaigns are used for search/scope only); this was true before
today's fix too and is a caption-wording question, not an image-currency one.

## Verification

- `python3 scripts/test_site_screenshots.py`: 10/10 pass (the SCREENSHOTS
  allowlist, content-addressing and publish-path exercise).
- `python3 scripts/verify_docs_freshness.py` (Mission 637 gate): reports
  pre-existing staleness unrelated to this change (Settings/Input/gesture
  and planning-sync files from other in-flight work); none of the files
  this pass touched (`Snapshot.swift`, `docs/img/*`, `gallery/shots/*`)
  appear in its output, and the output is unchanged from an unmodified
  `main` checkout. Not fixed here -- it predates and is independent of
  this change.
- `make snapshots`: 296 views rendered, no crash, no truncation.
