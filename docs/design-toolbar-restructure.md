# Toolbar restructure (project tab bar)

Owner-approved 2026-11-04; built by lane claude-toolbar on top of the landed Overview polish.
Shortcuts, next/previous order and global renames belong to claude-toolbarnames and are only
referenced here. The owner changed the structure several times on 2026-11-04; the FINAL one below
is what is built, except that **FINAL v3's bar is superseded by FINAL v4 (2026-11-05), next section.**
The section contents, the strip, the Overview pane and the persisted-value rules below still stand.

## FINAL v4 (owner decision 2026-11-05): seven direct buttons
Trigger: the owner saw the v3 bar (Chat, Project pull-down, Code, Terminal) and said: "wait i thought
we would have buttons for plan, monitor and review for each project". The work-loop sections were
correct but sat behind a menu; Plan, Monitor and Review are things you reach for constantly.

The bar is now **Chat, Overview, Plan, Monitor, Review, Code, Terminal**. The Project dropdown is gone.
- **Overview** is a plain single-tab button. **Plan, Monitor and Review are DIRECT buttons**, not
  pull-downs: one click opens the last pane used in that section for this project. First time: Plan =
  Missions, Monitor = Control, Review = News (the first entry of `ProjectNavStrip.Section.entries`, which
  is also the fallback when the remembered pane no longer exists or is hidden). Section contents are
  unchanged. Chat, Code (Files, Search, Diff pull-down) and Terminal are unchanged.
- `ProjectNavStrip` stays the way to move within a section, with the same rules (nothing on Overview,
  Chat, Code, Terminal).
- **Active state is decided by the ENTRY**, tab plus Roadmap sub-tab (`Group.isActive(_:roadmapSub:)`),
  because `.roadmap` belongs to both Plan (Missions, Campaigns) and Review (News). Exactly one button is
  lit. The bar follows a sub-tab change made from the strip (its existing subscription to the Roadmap
  sub-tab memory), so Plan and Review swap as the strip switches Missions/Campaigns/News.
- **Memory**: `ProjectSectionMemory` (`commandem.projectSectionLast`, one JSON map
  `{project:{plan|monitor|review: "tab:<Raw>"|"roadmap:<sub>"}}`) records the last pane per project and
  section. It exists because the Roadmap sub-tab memory holds ONE value per project shared by Plan and
  Review, so it cannot say what Plan last showed once News was visited. The Roadmap sub-tab memory stays
  the truth for what the Roadmap pane shows: every navigation writes it too, and it is the fallback when
  a section has no memory of its own. Written only on explicit navigation (the button, the strip, the
  Roadmap pane's own `selectTab`) and by the pane's own `tab` setter (`ProjectViewState.tab` didSet), so
  the memory follows whatever a section displays however it got there (cycle shortcut, notification,
  deep link); read once at click time. No new `@AppStorage` subscription anywhere. Not cleared by
  Settings reset (view state, like the sub-tab map). Clicking a lit button therefore never changes the pane.
- **Saved layout migration** (`TabLayoutPrefs.retiredTitles`, the pref is never rewritten by reading): a
  saved `Project` expands IN PLACE to Overview, Plan, Monitor, Review; `Roadmap` maps to Plan; `Board`,
  `Comms`, `Messages`, `Activity`, `Actions` to Monitor; `Insights` to Review; `More` and `Manage` to
  Monitor (no committed table ever listed their panes; Monitor is the broadest operational group and holds
  Config, the pane "Manage" stood for, so this is a judgement, not a recovered fact). `Overview` is a
  current title and no longer translates. Hidden tabs still hide by tab raw value, so hiding Roadmap hides
  Missions, Campaigns and News together; a button with no visible entries disappears; the bar is never
  empty. Drag to reorder, the right-click menu (a hide submenu per button listing its panes), icons only
  and icon size are unchanged.
- **Shortcuts**: Cmd-1 to Cmd-7 open the Nth VISIBLE button (`ToolbarShortcuts.buttonTarget`, actions `toolbarButton<N>`, command `bar:<N>`), so a dragged order is honoured and a hidden button is skipped; by default: Chat, Overview, Plan, Monitor, Review, Code,
  Terminal. `section<Title>` actions (command `section:plan` etc.) still exist for custom bindings,
  with no default digit; with every pane of a section hidden the command beeps instead of doing nothing
  silently. Help text comes from the live table and saved layout. Cmd-5, Cmd-6 and Cmd-7 had no existing
  default binding. A user's OWN custom binding on another action that uses one of these chords is not
  touched and can shadow the default digit (registered earlier, so it wins); conflicts are not surfaced.
  Review follow-up 2026-11-05 also made the section memory follow whatever a section displays
  (`ProjectViewState.tab` didSet) and reserved a minimum width for the project name in the header
  (`ProjectBarFit.nameReserve`), so the bar goes icons-only before the name truncates hard.
- **Names and icons**: Plan and Monitor also exist as all-projects windows at the top right. Tooltips
  read "Plan: this project. Missions, ..." on the bar and "Plan: all projects. ..." on the windows. Bar
  icons: Overview `list.bullet.rectangle`, Plan `checklist`, Monitor `waveform.path.ecg`, Review `eye`;
  the windows keep `rectangle.3.group` and `antenna.radiowaves.left.and.right`.
- **Width** (`ProjectBarFit`): the bar renders once per open pane, so it can be narrow in a split. It no
  longer scrolls. It measures the labelled width and steps down to the widest of: all labels, only the lit
  button's label, icons only. Tooltips and accessibility labels stay in every mode. The title in the
  header truncates before the buttons are squeezed (layout priority).
- Weakest points, accepted: Roadmap hiding is all-or-nothing; the strip still lists hidden panes (pre-existing); Review's unread News count reads "Review · 3 news".
- History: FINAL v3's single Project pull-down lasted one day.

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
1. SUPERSEDED by FINAL v4 for the bar (the contents of the sections below still stand). Four groups (FINAL v3, the work loop): **Chat, Project, Code, Terminal.** The Project pull-down has a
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
hashes, so they need a restamp by whoever owns that script. Not run here. (FINAL v4 updated both pages and
restamped; see its commit.)
