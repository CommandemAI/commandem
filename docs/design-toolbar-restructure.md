# Toolbar restructure (project tab bar)

Owner-approved 2026-11-04; built by lane claude-toolbar on top of the landed Overview polish.
Shortcuts, next/previous order and global renames belong to claude-toolbarnames and are only
referenced here. The owner changed the structure several times on 2026-11-04; the FINAL one below
is what is built.

## Trigger
The project toolbar had eight groups. The project home was buried two levels deep (Roadmap pane,
then its Overview sub-tab), Actions and Board were lone top-level buttons, and an "Insights"
pull-down mixed unrelated things. The demo runbook had to tell the presenter to click Roadmap and
then Overview by hand, because a saved sub-tab of `missions` wins over the default.

## Evidence
- `ProjectDetailView.Tab(rawValue:)` has ten call sites, one a force unwrap (saved-view restore).
- Persisted values that must keep working: the pane tab, the project default view,
  `commandem.roadmapTabByProject`, `commandem.roadmapDefaultTab`, `commandem.tabHidden`,
  `commandem.tabGroupOrder` (group titles), and `tab<RawValue>` keybinding keys.

## Decisions (FINAL)
1. Four groups (FINAL v3, the work loop): **Chat, Project, Code, Terminal.** The Project pull-down has a
   bare Overview row and three labelled sections (real `NSMenuItem.sectionHeader` rows, macOS 14, no custom
   AppKit leaf):
   - **Overview** (no header: a header over one row of the same name is redundant): where things stand.
   - **Plan** (before): Missions, Campaigns, Notes, Links.
   - **Monitor** (during): Control, Messages, Checks, Log, Config.
   - **Review** (after): News, History, Stats, Matrix.
   Weakest fit, accepted: Config is not "during"; it sits beside Control because Control's Set up links
   there. News lives in Review and is not moving into Overview, which keeps its own short news excerpt.
   Missions, Campaigns and News are rows for the one `.roadmap` tab; each remembers its sub-tab for the
   project and then opens Roadmap. Messages is the raw tab "Board", Control is "Actions" (title in one
   constant, `ProjectDetailView.Tab.controlTitle`), Checks is the display name of `.activity`. Icon
   `list.bullet.rectangle` (never a house).
   - Code: Files, Search, Diff. Terminal: unchanged.
   - `ProjectNavStrip` is SECTION-SCOPED: on a pane it shows only that pane's section, in menu order, and
     nothing on Overview. The menu sections are built from the strip's own `Section.entries`, so they
     cannot drift. It only switches the existing tab (raw values unchanged), hosts nothing and owns no
     pane state; an equatable leaf with no @AppStorage and no chat reads. Fit is checked in snapshot
     cases 59e3-*, longest section (Monitor, five entries) at 760, 560 and 420.
   - On Missions and Campaigns the Plan strip REPLACES the Roadmap segmented picker, and on News the Review
     strip does. Switching goes through the same `selectTab` (persisted) as the picker did, so the
     remembered sub-tab, the Settings default-tab pref, and every deep link keep working;
     `RoadmapTab.allCases` still contains News. The unread News count (the same figure RoadmapView's existing badge refresh computes,
     shared through `ProjectNewsUnreadStore`, no new polling) shows on the Project chip, the News menu row
     and the strip's News entry. It refreshes only while a Roadmap or Overview pane is mounted, so on other
     panes it can be stale until one is. The old picker views are deleted, and so are the two instruments that drove them
     (`NewsBadgeMountedTests`, `NewsBadgeAXLifecycleTests`): their subject, the native segmented control and
     its painted badge, no longer exists.
   - Chip rule: every Project tab is in the menu, so the chip shows the selected member's own name and
     stays highlighted; on the Roadmap tab that name is the remembered sub-tab (Missions, Campaigns or
     News), never "Roadmap". In the companion pane (no project toolbar) the strip offers only the three
     Roadmap sub-tabs.
   - History of this decision, kept honest: eight groups, then Manage, then Manage removed with three
     blocks, then Comms sections, then nine-row Monitor, then this work-loop menu, all on 2026-11-04.
2. `ProjectDetailView.Tab.overview = "Overview"` is additive and appended last. No raw value changed;
   "Board", "Shell", "Activity" and "Graph" stay the persisted values and only display names differ.
3. Overview renders `RoadmapView(surface: .overview)`: the same dashboard owner and controller as the
   former Overview sub-tab, with no Roadmap header and no sub-tab switch. Find, refresh and anchors
   answer the same pane key (`FindShortcut` routes `.overview` like `.roadmap`).
4. Roadmap loses its Overview sub-tab. A stored "overview" resolves to Missions when something navigates
   to Roadmap; a Roadmap pane being RESTORED at launch whose remembered sub-tab is "overview" opens the
   top-level Overview instead (`ProjectViewState.restoringRetiredSubTab`). The stored string is never
   rewritten. The Roadmap default sub-tab is Missions.
5. Overview links "Open Missions" / "Open News" remember the sub-tab and switch the project to Roadmap
   (`openProjectTab`).
6. Fallbacks: last-chat-closed (`ChatTabFallbackPrefs.Mode.roadmap`, stored value unchanged, label
   "Show Overview"), the pin default for a project with a manifest, and a new second pane open on
   Overview. A project with a saved tab or default view keeps it.
7. Saved group orders: any retired title (Roadmap, Board, Overview, Comms, Messages, Activity, Insights,
   Actions, More, Manage) translates to Project when read; the first appearance of each new title wins, so
   the user's relative order survives. Orders using only current titles are untouched. The pref string is
   not rewritten until the user moves a group. Hidden-tab raw values keep working. Saved-view restore no
   longer force-unwraps an unknown tab; it opens Chat.
8. The composer's session-list icon gains a "History…" entry that opens the History view for that pane.

## Not done, and why
- **News inside Overview** was dropped by the owner: News stays in Monitor and the Overview pane keeps its
  short excerpt.
- Shortcuts and next/previous tab order: claude-toolbarnames.
- Moving Actions' contents into Overview/Config: a later step.

## Docs to restamp
`gallery/reference-navigation.html` and `gallery/reference.html` changed; `gallery/docs-review.json` pins
hashes, so they need a restamp by whoever owns that script. Not run here.
