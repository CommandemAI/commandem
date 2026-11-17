# View modes for a planning screen: what users actually use, and how many is too many

Prepared 2026-11-12. Web research with a standard search tool; several pages were read only through search snippets or a small summarizing fetcher, so quotes are marked "verified" only where the fetched page text returned them. Source dates were mostly not exposed by the tools; where a date is unknown it says so. Vendor and blog material is labelled as marketing/opinion.

Our measurable roadmap (context): ~1,600 items; 11 planned dates (0.7%), 33 due dates (2.1%), 123 priority (7.7%), 166 size (10.4%), 59 dependency (3.7%).

## 1. What the leading tools offer, and the default view

| Tool | Views offered | Default / stance | Source |
|---|---|---|---|
| Linear | Issue views: list, board (Cmd/Ctrl+B toggles). Project/initiative views: list, timeline, board. Timeline is projects/initiatives only, not individual issues. | Docs do not name a default layout (verified: page states only that manual ordering is default for boards). Board is opt-in per view via "Set as default"; cannot be a workspace-wide default. Board groups by Status by default. Deliberately opinionated: "there may not be one right way to do something in Linear, but there is a default way" (Figma blog on Linear Method; verified). "Flexible software lets everyone invent their own workflows, which eventually creates chaos as teams scale." (same; this is vendor opinion). | https://linear.app/docs/display-options ; https://linear.app/docs/board-layout ; https://www.figma.com/blog/the-linear-method-opinionated-software/ |
| GitHub Projects | Table, Board, Roadmap (timeline). Each view has its own layout; a project can hold many views. | Docs do not state a default (verified). Table is listed first. Roadmap positions items by date/iteration fields. | https://docs.github.com/en/issues/planning-and-tracking-with-projects/customizing-views-in-your-project/changing-the-layout-of-a-view |
| Jira (Software/Work Mgmt) | Board (scrum/kanban), backlog, list, timeline, calendar. Jira Product Discovery: list, matrix, board, timeline, "as many views as you like". Jira Service Mgmt spaces with views enabled get all three by default. | Default not stated in what I retrieved. | https://www.atlassian.com/software/jira/guides/boards ; https://www.atlassian.com/software/jira/product-discovery/guides/views/overview ; https://support.atlassian.com/jira-service-management-cloud/docs/enable-new-views-for-your-service-project/ |
| Notion databases | Table, board, timeline, calendar, list, gallery. Timeline needs a date property (help page says it plots nothing without a date range). | Table is the usual starting view (not verified from a primary source). Choosing which date drives the timeline is explicit ("Show timeline by"). | https://www.notion.com/help/timelines |
| Trello | Board native; Timeline, Calendar, Table, Dashboard are paid-tier views (third-party claim, plan details unverified). | Board. | https://www.plutio.com/features/task-views (secondary) |
| Asana | List, Board, Calendar, Timeline; "switch at any time". Plan gating of Timeline is reported inconsistently by sources. | Not verified. | https://asana.com/features/project-management/project-views |
| Plane | List, Board, Calendar, Gantt (timeline), Spreadsheet/table. Workspace views render as spreadsheet; views export to CSV. | Not verified. Sources disagree on exact layout names. | https://docs.plane.so/core-concepts/issues/layouts ; https://docs.plane.so/views |
| Basecamp / Shape Up | Lists and "hill charts" (unknown to known to done). No Gantt, per a third-party review; no backlog. | Deliberate rejection: foreword says "No backlogs, no Kanban, no velocity tracking, none of that." (verified). Chapter 7 "No backlogs": "Dozens and eventually hundreds of tasks pile up that we all know we'll never have time for. The growing pile gives us a feeling like we're always behind even though we're not." (via search excerpt of https://basecamp.com/shapeup/2.1-chapter-07). Gantt absence rests on a review, not Basecamp text. | https://basecamp.com/shapeup/0.1-foreword |
| Height, Shortcut | Not found. Height's current documentation status could not be established; Shortcut views not retrievable in my searches. | - | - |

Takeaway for section 1: every mainstream tool offers the same core trio (list or table, board, timeline), usually as per-view layouts the user creates, not five fixed tabs. Nobody I found ships a dependency graph as a peer view; dependencies appear as arrows inside timeline/Gantt or as relations on items. The only tools that limit views on principle are Linear (defaults over configuration) and Basecamp (rejects backlog/kanban/Gantt as method).

## 2. Published data on which views people actually use

| Finding | Source |
|---|---|
| I found NO published vendor statistic, survey or talk giving the share of teams using board vs list vs timeline vs table. Searches for such figures returned only marketing pages. I am not inventing numbers. | (absence; searches listed under gaps) |
| Closest evidence is indirect: tools gate or default views (Trello paywalls timeline/calendar/table; Linear keeps timeline to projects only), which implies vendors treat board/list as the core and timeline as the add-on. This is inference, not data. | Trello via https://www.plutio.com/features/task-views (secondary) |
| Our own telemetry is the best data available: 0.7% of items have planned dates, 3.7% have dependencies. Any date- or dependency-driven view has almost nothing to draw on. | internal figures from the brief |

## 3. What users say

Caveat up front: my search tool returned very few direct forum threads. Several "Reddit/HN" quotes below are second-hand through mirrors or vendor blogs and are labelled. I could not retrieve primary Reddit or Hacker News threads.

| Theme | Representative remark | Source and quality |
|---|---|---|
| View sprawl | Breeze lists "too many views and fields" among common frustrations: "boards, lists, spaces, statuses, and views multiply until nobody shares the same reality"; ClickUp users hit "too many layers and views". | https://www.breeze.pm/articles/what-people-hate-most-about-popular-project-management-tools (vendor of a competing tool: marketing) |
| Notion customization | "Limit views, databases, and properties"; too much customization leads to decision fatigue. | ones.com blog (competitor vendor: opinion). No primary Reddit thread found. |
| Solo devs: plain text | One poster: a plain TODO.md worked for a side project, though the done section grew as fast as the to-do section. Another: a text file is fine for small projects but hard to manage once references pile up. | HN Q&A mirror, e.g. https://ask.live.com.de/24257286 (mirror of HN; second-hand) |
| Solo devs: tools heavy | "Too many features that get in the way in tools like Asana" for solo projects; Trello common for personal work but "too limited to break down tasks". Several said tool choice mattered less than avoiding over-organizing. | Indie Hackers threads, e.g. https://www.indiehackers.com/post/whats-your-preferred-solo-project-management-method-449cd1f3e2 and https://www.indiehackers.com/post/as-a-solo-indie-hacker-do-you-use-any-project-task-management-software-a7b7581583 (anecdotes) |
| Gantt for solo | Solo-oriented products (Obsidian plugin, Tane Planner, YAPL) bundle Gantt with kanban, and one launch complains existing Gantt charts "feel like spreadsheets from 2005". This shows supply and some demand, not usage. No solo developer testimony that they live in Gantt was found. | https://community.obsidian.md/plugins/runalone-project-manager ; https://www.producthunt.com/products/yapl (product marketing) |
| Dependency graph | A ClickUp request asks for an Obsidian-style graph view to show dependencies "when start or due dates are not always available"; a practitioner says switching from table to graph made long chains easier to see for impact analysis. A Smartsheet thread asking for best practice on dependency maps had no replies in the snippet. Valued by a vocal minority; no usage evidence. | https://feedback.clickup.com/feature-requests/p/consolidated-list-of-dependencies ; https://community.smartsheet.com/discussion/69035/visualizing-dependencies |
| Dependency lines in Gantt | Dependency arrows are one of the most commonly requested Gantt features across tools (Airtable, ClickUp, Monday, Fibery, Anaplan, Vikunja). People want dependencies, but mostly drawn on a timeline. | e.g. https://community.fibery.io/t/dependency-tracking-gantt-chart/1085 |
| Tables | No direct user testimony retrieved on when people reach for tables. Plane's docs make CSV export and spreadsheet layout first-class for workspace views, and GitHub's table is the field-editing surface, which supports bulk-edit/sort/export as the use case. Inference only. | https://docs.plane.so/views |

## 4. Solo and personal-scale planning

| Finding | Source |
|---|---|
| Personal Kanban has two rules: visualize work, limit work in progress. "If you're not limiting your WIP, then there is no flow." | https://www.personalkanban.com/pk/primers/the-basics-of-limiting-wip-why-limit-wip-series-post-1 (authors' site) |
| A secondary source says the authors suggest starting at a WIP limit of 3 for individuals; I could not confirm this in the book or authors' site. The authors' own site warns people obsess over the number. | https://www.personalkanban.com/pk/uncategorized/how-to-setting-your-personal-wip-limit ; secondary blogs |
| Shape Up's argument that large backlogs make people feel perpetually behind is directly relevant to a 1,600-item list; it argues for not keeping them. Opinion from a method author, not measured. | https://basecamp.com/shapeup/2.1-chapter-07 |
| Solo developers report plain text or one file per repo as the low-overhead baseline; boards when work has many subtasks or bug flow. Anecdote only. | Indie Hackers / HN mirror links above |
| I found no study giving a workable item or status count for a personal board. WIP-3 is a rule of thumb. | gap |

## 5. AI-agent coding tools: board or list?

Evidence here is weak: mostly 2026 comparison blogs from vendors and directories, with conflicting status claims. Treat as marketing/secondary.

| Tool | Surface | Source |
|---|---|---|
| Vibe Kanban | Board-first: tasks in columns, each task in its own git worktree; dispatch to Claude Code, Codex, Gemini CLI and others. Several sources report the company is shutting down (April 2026); not confirmed on the official page. | https://github.com/BloopAI/vibe-kanban ; https://superset.sh/compare/superset-vs-vibe-kanban (competitor) |
| Conductor | Sidebar list with diff review, described as "lower ceremony than a kanban board". One source says it stopped taking new users 2026-11-04 after joining Meta; single source, unconfirmed. | https://nimbalyst.com/blog/best-agent-management-tools-2026/ (competitor) |
| Devin Desktop | "Agent Command Center", described as a Kanban-style board of local and cloud agents, grouped in "Spaces". | https://www.getorchestra.io/knowledge-hub/comparisons/ai-coding-agent ; https://techjournal.org/best-ai-coding-assistants-2026 (secondary) |
| Cursor background agents, Copilot coding agent, Codex cloud, Claude Code | Cursor: agent list with VM playback. Copilot: issue-assigned flow producing PRs (the issue tracker is the surface). Codex/Claude Code task-list internals: not retrieved. | https://amux.io/guides/background-agents-compared/ (vendor-adjacent) |
| Paseo | Not found. | - |

Reading: boards are used where the unit is "an agent session moving through states" (running, needs review, done); lists/sidebars where throughput and diff review dominate; GitHub's flow reuses the issue list. No source shows one metaphor clearly winning, and none gave usage numbers. Importantly, these boards track agent RUNS, not a long-lived roadmap, which is a different object from our Missions.

## 6. UX research on choice and modes

| Finding | Source |
|---|---|
| Progressive disclosure is endorsed by NN/g (2006 definition: defers advanced or rarely used features to a secondary screen), but secondary sources note rigorous controlled evidence is thin; Carroll and Carrithers' 1984 "training wheels" study is the classic support, and Carroll and Rosson (1997) argued it covered a narrow case. | https://www.nngroup.com/articles/training-wheels-user-interface/ ; https://ixdf.org/encyclopedia/progressive_disclosure.html (secondary) |
| Hick's law (Hick 1952, Hyman 1953): choice reaction time grows with log2 of equally likely alternatives. It covers deciding, not whole-task time, and is easily over-applied; at 3 vs 5 tabs the predicted difference is a fraction of a second. | https://zerca.tail8f5ad8.ts.net/wiki/human-centered-design-kb/hicks-law (secondary) |
| Choice overload is not robust: Scheibehenne, Greifeneder & Todd (2010), 63 conditions, 50 experiments, N=5,036, mean effect "virtually zero but considerable variance"; more options hurt mainly when options are hard to compare and people lack clear preferences. | https://econpapers.repec.org/RePEc:oup:jconrs:v:37:y:2010:i:3:p:409-425 |
| Empty states: NN/g says well-designed empty states raise confidence, learnability and help users start key tasks. A view that is empty for lack of data is the case. (Guidelines themselves not retrieved.) | https://www.nngroup.com/videos/empty-states-in-application-design-guidelines/ |
| Tools that tie a view to data: Notion's timeline needs a date property and asks which date field to use; Linear confines timeline to projects/initiatives; GitHub's Roadmap needs date or iteration fields. These are requirements-based, mostly shown as an explicit choice with an empty result, not hidden. | https://www.notion.com/help/timelines ; https://linear.app/docs/display-options |

## 7. Conditional / adaptive views in practice

I did not find a documented tool that hides a view tab until data exists, nor any user reaction (discoverability complaint or praise) to such a pattern. The nearest examples are the data-requiring timelines above, which stay visible and render empty. Jira Service Management enables views per space, a configuration switch, not data detection. The evidence base for "appears when data exists" is therefore design reasoning plus the progressive-disclosure literature, not user research. The known risk is discoverability: a hidden view cannot be wanted by someone who does not know it exists, which an inline "N items have dates, show timeline" affordance mitigates.

## What users actually do (synthesis)

1. The cross-tool consensus is a trio: a list/table, a board, and a timeline, as per-view layouts the user adds, never five fixed tabs.
2. Board and list are the daily surfaces; nothing I found shows people living in timeline or graph views, though both have vocal requesters.
3. Dependencies are wanted mostly as arrows on a timeline or relations on an item, not as a standalone graph.
4. Solo developers gravitate to the lowest-overhead surface: a text file or one board, and report over-organizing as the real risk.
5. Fear of backlog growth is a recurring, sourced theme (Shape Up); at 1,600 items the planning problem is triage, not visualisation.
6. Views that need data (timeline, graph) are only useful when that data is filled, and ours is at 0.7% dates and 3.7% dependencies.
7. Choice-overload theory is weak at 3 to 5 tabs; the cost of extra views is maintenance, render cost and clutter, not decision time.
8. Agent tools split between boards (session state) and lists (diff review); no clear winner and no usage data.

## Strongest evidence FOR keeping many views

- Every major tool ships the trio plus a calendar or more, and users request dependency arrows constantly; vendors would not build and maintain them without demand.
- Choice overload evidence is near zero on average (Scheibehenne 2010), so five tabs are unlikely to harm decision speed by themselves.
- Different jobs need different shapes: sorting/bulk edit (table), flow (board), schedule (timeline), impact analysis (graph); a minority of users strongly value the graph.
- Hiding views has a real discoverability cost, and I found no research showing data-conditional views work well.

## Strongest evidence AGAINST

- Data: planned dates 0.7%, dependencies 3.7%. A timeline of 11 items and a graph of 59 are nearly empty for 1,600 items, and Notion/GitHub-style date-driven views are useless without dates.
- Shape Up and Linear both argue that fewer, opinionated views beat configurable sprawl (vendor philosophy, not measured), and competitor blogs report view sprawl as a pain point (also marketing).
- Solo developers say they under-use heavy planning surfaces; no solo testimony for Gantt.
- Agent-tool surfaces (the closest analogues) show a board or a list, not timelines or graphs.
- Each view is a long-term cost: for our app, repo rules already document multi-week render freezes in composed row panes, so every extra view is a performance and maintenance liability.

## Recommendation

Choose (c) with one amendment: **two always-visible views (list with sorting, filtering and multi-select; board), and table-like capability folded into the list as sortable columns/export; timeline and dependencies conditional.** That is option (c). Reasons: the list with multi-select covers the table's evidenced jobs (sort, bulk edit, export), so a separate table tab adds little; the board matches both the personal-kanban and agent-orchestrator metaphors; timeline and graph have too little data here (11 dates, 59 dependencies) to earn permanent space.

Make the conditional views discoverable, not hidden: show a quiet entry such as "Timeline (11 dated)" in a view menu or as a filter-scoped view when the current filter holds dated items, and appear automatically in the context of items that have the data (a dependency list on the item; "blocked by" as a filter) before a full graph view. Do not auto-remove a view the user has opened.

Confidence: moderate-low (about 55%) that (c) beats (b); moderate (about 70%) that "not all five always visible" is right. The reasoning rests mainly on our own data and design logic, because published usage data and user-research on conditional views were not found.

Evidence that would change it:
- Our own usage logs showing the table tab is opened often or used for bulk edit that a list cannot do, which would move toward (b).
- Real usage of the timeline by anyone with more than a few dozen dated items, or the owner planning to date items as a habit, which would keep timeline always on.
- A test showing users do not find conditional views (e.g. people ask where the timeline went), which would favour always-visible but quiet tabs.
- Vendor telemetry, if any is ever published, showing meaningful graph or timeline share.

## Gaps and unverified items

- No published per-view usage statistics for any tool (searched Linear, GitHub, Jira, Notion, Asana, Trello, Plane; found none).
- No primary Reddit or Hacker News threads retrieved; forum quotes are through mirrors, Indie Hackers or vendor blogs. Specific commentary on tables, timelines for solo developers, and dependency-graph shelfware was not found.
- Default view not verified for Linear, GitHub, Jira, Notion, Asana, Plane. Not covered: Height (status unknown), Shortcut.
- Basecamp's lack of Gantt rests on a third-party review, not Basecamp documentation.
- Agent tools: no first-party documentation fetched for Conductor, Devin, Cursor, Copilot, Codex cloud, Claude Code task list or Paseo; the Vibe Kanban shutdown and Conductor/Meta claims are single-source and unconfirmed.
- NN/g empty-state guidelines and the Hick's law primary papers not read, only summaries.
- No research found on data-conditional view visibility and its discoverability.
- Most source dates are unknown; treat as 2024 to 2026 vintage unless a page says otherwise.
