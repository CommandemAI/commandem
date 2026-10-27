---
mission_id: m-914cd4b5
---

# Documentation freshness review, 2026-10-21

The freshness guard reported 39 changed reviewed files. Each row below was
reviewed against its exact pinned contents, and its published handbook/guide
claims checked before the pin was advanced. The source checkpoint is
`5bbddfd6d5b581c4ad2bdc4ef0721475d21ee3a3`. Most contract pins came from
`d1ca2d14a46a91a7d8c9478123c28cb59758bb90`; four authored-page pins came
from later commits, located by exact content hash rather than assuming the
global source field covered them. The range column records that distinction.

Changed means a hash difference, not automatically a documentation impact.
`none` means the linked claims survived review; `updated` names a correction;
`needs-owner` records a remaining product decision after the prose was made
honest. No source, native app, provider, release, installation or publication
change is part of this review. Existing screenshots remain historical; this
review did not refresh captures or certify installed appearance.

| Changed source/file | Changed? | Commit range | Doc impact | Evidence and published target |
|---|---|---|---|---|
| `Makefile` | yes | `d1ca2d14..5bbddfd6` | updated | Hook installation now has a native-only target; Universal distribution and worktree guard retained. Capture-path quoting, completeness propagation and full-gate control additions require no new screenshot or source behavior claim. Source lines: 98-194,251-254,379-454. Targets: gallery/contribute.html. Changed commits: 8fe47a710, ad65af3c5, 5beb02f6d, 85c5e5f7f. |
| `cmd/commandem/agentq.go` | yes | `d1ca2d14..5bbddfd6` | updated | Queued local runs/receipts carry canonical MissionRef; grouped and fleet-node Mission flags refuse rather than drop the reference. Source lines: 340-358,408-443,475-494,521-529,596-600. Targets: gallery/reference-cli.html#command-enqueue, docs/cli-reference.md. Changed commits: 5fddf3a72. |
| `cmd/commandem/autopilot.go` | yes | `d1ca2d14..5bbddfd6` | updated | Mission reference resolves before dispatch and is retained on AgentRun and receipt. Existing quota/worktree authority limits unchanged. Source lines: 85-106,680-686,1037-1043. Targets: gallery/reference-cli.html#command-autopilot, gallery/guide-verified-run.html. Changed commits: 5fddf3a72. |
| `cmd/commandem/cobracmd.go` | yes | `d1ca2d14..5bbddfd6` | updated | Reviewed each changed declaration: setup statuses, Mission flags, theater, deployment caps, write guards, activity filters, agent raw source, web-pair QR, hidden lanes and metered local model actions. Current short summaries/generated CLI already reflect flags; add relevant hand-written boundaries. Source lines: 227-233,615-619,774-841,883-905,1008-1024,1256-1262,1285-1308,1482,1761-1815,1991-1997. Targets: gallery/reference-cli.html, gallery/reference.html, docs/cli-reference.md, gallery/reference-planning.html. Changed commits: eda613840, f38fa14f2, 5fddf3a72, 2bcb66387, e1ffe6dfc, bbda5c408, 48c069ef7, 05e3bfdd9, 0a2728c6d, 020821481, add89cf2f, 1aabd256d, 0e8ef0ec1, fd47693f1. |
| `cmd/commandem/manifest.go` | yes | `d1ca2d14..5bbddfd6` | updated | Project writes refuse a different worktree unless deliberate primary override; read path unchanged. Source lines: 36-43. Targets: gallery/reference-cli.html#command-manifest. Changed commits: add89cf2f. |
| `cmd/commandem/model.go` | yes | `d1ca2d14..5bbddfd6` | updated | Read-only model JSON now labels tier source/default and advisory client/name-based size/RAM estimates; grade JSON saved before emission. Try action delegates to bounded prompt helper and may use a metered server. Source lines: 146-208,211-216,330-365,449-462,542-610. Targets: gallery/reference-cli.html#command-model, gallery/reference-settings.html. Changed commits: fd47693f1. |
| `cmd/commandem/prefs.go` | yes | `d1ca2d14..5bbddfd6` | updated | Distinguish unset/default, explicit empty and clear for attention_exclude_tags; project role writes guarded across worktrees. Source lines: 232-235,291-300,393-413,547-563,741-769,868-872. Targets: gallery/reference-cli.html#command-prefs, gallery/reference-preferences.html. Changed commits: add89cf2f, 1aabd256d. |
| `cmd/commandem/roadmap.go` | yes | `d1ca2d14..5bbddfd6` | updated | Default aggregate workbench exclusion/opt-in, scope counts and additive derived work steps. Explicit project edits use shared worktree guard. Source lines: 98-124,599-625,1297-1381. Targets: gallery/reference-cli.html#command-roadmap, gallery/reference-project.html#roadmap. Changed commits: eda613840, 84fee7c8a, 160616506, add89cf2f. |
| `cmd/commandem/roles.go` | yes | `d1ca2d14..5bbddfd6` | updated | Project-scoped role setter uses worktree guard; precedence/dispatch authority unchanged. Source lines: 117-126. Targets: gallery/reference-cli.html#command-manifest, gallery/reference-profiles.html#loadouts. Changed commits: add89cf2f. |
| `contract/gen/swift/ProjectNews.g.swift` | yes | `d1ca2d14..5bbddfd6` | none | Adds optional decoded significance; no published field-level claim requires correction. Project News consumers still pass nil to classification, so documentation must not claim that Project News uses server-supplied significance. No classification product fix is included. Source lines: 12; 22; 34. Targets: gallery/reference-project.html:25#project-news. Changed commits: 0e8ef0ec1. |
| `gallery/content.css` | yes | `b1d2da77..5bbddfd6` | none | Reviewed quiet prose underline and pointer-fine color/chip hover changes; no behavior or capture-provenance claim changes. Existing images untouched. Source lines: 29-65. Targets: gallery reference/guide pages. Changed commits: 5351727a3. |
| `gallery/docs.html` | yes | `b1d2da77..5bbddfd6` | none | Pinned-to-current difference removes an inline hover underline rule; handbook content unchanged apart from final source-review metadata. Source lines: 16. Targets: gallery/docs.html. Changed commits: 5351727a3. |
| `gallery/reference-cli.html` | yes | `b040618b..5bbddfd6` | updated | Reviewed previous supplemental handbook source, all changed command summaries plus new bounded CLI guidance; copied summaries remain equal to reviewed JSON. Source lines: 111-215,370-400. Targets: gallery/reference-cli.html, docs/cli-reference.md. Changed commits: eda613840, f38fa14f2, 2bcb66387, a55baf950, e2ccb9817. |
| `gallery/reference-cli.json` | yes | `d1ca2d14..5bbddfd6` | none | Reviewed changed live-Cobra summaries and new deployment row; existing frozen JSON already matches current CLI. No schema/verb edit needed. Source lines: schema1; verbs named setup/agents/deployment/digest. Targets: gallery/reference-cli.html, gallery/reference.html. Changed commits: eda613840, 2bcb66387, a55baf950, e2ccb9817. |
| `gallery/reference.html` | yes | `97613660..5bbddfd6` | updated | Prior Fleet/deployment identities already reviewed. Correct stale aggregate source-coverage prose from327 to336 with exact per-kind counts; CLI168 already fixed upstream. No row/key/anchor changes. Source lines: 575-576. Targets: gallery/reference.html#coverage. Changed commits: 5bbddfd6, eda61384. |
| `gallery/site.css` | yes | `d1ca2d14..5bbddfd6` | none | Reviewed legacy page link hover parity; no feature capability or release change. Source lines: 17-35. Targets: gallery/index.html and shared legacy pages. Changed commits: 5351727a3. |
| `internal/recipe/recipe.go` | yes | `d1ca2d14..5bbddfd6` | updated | MCP server/glob facets are parsed and preserved as inert metadata, not automatic wiring or authorization. Source lines: 45-52,94-106,141-145. Targets: gallery/reference-cli.html#command-recipe, gallery/contribute.html. Changed commits: cb7680756. |
| `menubar/Sources/CommandemMenuBar/AgentModelPreferences.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Non-default Local rows expose badge/size/estimate information and explicit Try, Grade and Chat-with-it actions. Chat-with-it selects the Local agent/model for the current scope and dismisses Settings. Test preferences and builder-capture injection add no product claim. Source lines: 512-545: local badge, size caption and estimate advisory; 570-578: LocalModelActionsRow and post-grade catalog refresh; 677-682: scoped Local agent/model selection and dismiss. Targets: gallery/reference-settings.html#current-profile-refresh-boundary. Changed commits: ae1b0d3ec, b61543931, fd47693f1. |
| `menubar/Sources/CommandemMenuBar/AgentPersonaSettings.swift` | yes | `d1ca2d14..5bbddfd6` | updated | The project Personas pane adds Agent Builder alongside starters. Its button opens project-definition authoring, not an agent launch or hosted deployment. Harness-only auto-open is not a capability claim. Source lines: 275-286: project/CLI-bound Builder button alongside Starter personas; 327-331: AgentBuilderSheet and list reload. Targets: gallery/reference-settings.html#current-profile-refresh-boundary. Changed commits: ae1b0d3ec. |
| `menubar/Sources/CommandemMenuBar/AppKitTranscript.swift` | yes | `d1ca2d14..5bbddfd6` | none | Only the scroll-anchor preference read changes to TestPrefsOverride.defaults; production resolves to standard, with the same key/default and renderer policy. Source lines: menubar/Sources/CommandemMenuBar/AppKitTranscript.swift:822-827. Targets: gallery/reference-project.html:41 #current-chat-boundaries, gallery/reference-settings.html:19 #conversation-style, docs/design-autoscroll-preference.md. Changed commits: b61543931. |
| `menubar/Sources/CommandemMenuBar/ChatPrefs.swift` | yes | `d1ca2d14..5bbddfd6` | none | All diff hunks are defaults-store substitutions; normalized pinned/current comparison is exact. Provider/account/session ownership, fresh-tab picks, drafts, lifecycle choices, appearance and last-tab fallback defaults are unchanged. Source lines: menubar/Sources/CommandemMenuBar/ChatPrefs.swift:123-157; menubar/Sources/CommandemMenuBar/ChatPrefs.swift:253-369; menubar/Sources/CommandemMenuBar/ChatPrefs.swift:479-639; menubar/Sources/CommandemMenuBar/ChatPrefs.swift:676-810; menubar/Sources/CommandemMenuBar/ChatPrefs.swift:818-1466. Targets: gallery/reference-project.html:13 #chat, gallery/reference-navigation.html:19 #views,#shortcuts, gallery/reference-settings.html:19 #conversation-style,#mouse-gestures, gallery/reference-preferences.html #settingswindow,#last-chat-tab-fallback, gallery/reference-profiles.html:13 #profiles, gallery/guide-accounts.html:13-20, gallery/docs.html:59-60 #configure. Changed commits: b61543931. |
| `menubar/Sources/CommandemMenuBar/ChatStylePreset.swift` | yes | `d1ca2d14..5bbddfd6` | none | Only injectable defaults argument changes. Preset names, bundles, matching and apply behavior are unchanged; standard remains production store. Source lines: menubar/Sources/CommandemMenuBar/ChatStylePreset.swift:78-92. Targets: gallery/reference-settings.html:19 #conversation-style, gallery/reference-preferences.html #chat-style, docs/design-chat-style-presets.md. Changed commits: b61543931. |
| `menubar/Sources/CommandemMenuBar/ChatTabs.swift` | yes | `d1ca2d14..5bbddfd6` | none | Only preference-store access is redirected for tests. Transfer ownership, closed-tab retained preference admission, bounds and root identity are unchanged. Source lines: menubar/Sources/CommandemMenuBar/ChatTabs.swift:252-256; menubar/Sources/CommandemMenuBar/ChatTabs.swift:290-294; menubar/Sources/CommandemMenuBar/ChatTabs.swift:553-556; menubar/Sources/CommandemMenuBar/ChatTabs.swift:607-618; menubar/Sources/CommandemMenuBar/ChatTabs.swift:669-677. Targets: gallery/reference-project.html:13 #chat, gallery/reference-navigation.html:19 #views, gallery/reference-settings.html:19 #mouse-gestures, docs/design-pane-tab-transfer.md, docs/design-multi-chat-tabs.md. Changed commits: b61543931. |
| `menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift` | yes | `d1ca2d14..5bbddfd6` | none | Only LongUserBubbleStyle.current storage access changes. The block fallback, preview thinking scope and option-to-draft behavior remain unchanged. Source lines: menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift:1989-1995. Targets: gallery/reference-project.html:41 #current-chat-boundaries, gallery/reference-settings.html:19 #conversation-style, gallery/reference-preferences.html #long-user-bubble-style, docs/design-chat-style-presets.md. Changed commits: b61543931. |
| `menubar/Sources/CommandemMenuBar/CommandemApp.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Documented the partial default-off startup transport reservation before orphan reconciliation, without claiming complete app adoption or default restart survival. Added Tools Fleet route; test isolation changes require no user-facing feature claim. Source lines: menubar/Sources/CommandemMenuBar/CommandemApp.swift:651-660; menubar/Sources/CommandemMenuBar/CommandemApp.swift:1820-1825; menubar/Sources/CommandemMenuBar/CommandemApp.swift:1982-1985; menubar/Sources/CommandemMenuBar/CommandemApp.swift:2187-2196. Targets: gallery/reference-navigation.html:21 #current-sidebar-boundaries, gallery/reference-workspaces.html:35 #fleet, gallery/reference.html:27 Fleet feature row, gallery/reference-project.html:40 #current-chat-boundaries, gallery/releases.html:12 #update, docs/design-chat-proxy-adoption.md:561-714. Changed commits: 786e2e641, a98952def, 081bf8080. |
| `menubar/Sources/CommandemMenuBar/CommandemChatPane.swift` | yes | `d1ca2d14..5bbddfd6` | needs-owner | Reviewed the merged provider/conditional controls and moved Find route. Corrected account-guide reachability and dated privacy chronology; preserved manual-send/session-ownership boundaries. General default-account Profile picker reachability remains a product follow-up; no source treatment in this review. Source lines: menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:505-548; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:569-638; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:695-780; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:1479-1485; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:1774-1783; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:1820-1845; menubar/Sources/CommandemMenuBar/CommandemChatPane.swift:2192-2232. Targets: gallery/reference-project.html:13 #chat (updated by this lane), gallery/guide-accounts.html:19 #select, gallery/reference-profiles.html:29 #privacy (existing boundaries retained), gallery/reference-settings.html:19 #appearance,#conversation-style (defaults retained), docs/design-852-privacy-preview-availability.md:19-33, docs/design-697-handbook-acceptance-refresh.md:54 (historical prior review; do not rewrite old evidence). Changed commits: d895330ce, 17f8a232f, b61543931. |
| `menubar/Sources/CommandemMenuBar/CommandemWindow.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Updated selected Markdown tabs to passive bounded document Find, preserving inline editor Find; Fleet routing already documented and navigation route clarified. Test harness changes require no product claim. Source lines: 919-933; 1095-1097; 3277-3283; 3894-3895; 6259-6279. Targets: gallery/reference-project.html:13#chat, gallery/reference-project.html:13#files, gallery/reference-navigation.html:19#palette, gallery/reference-workspaces.html:35#fleet, gallery/reference.html:576. Changed commits: 03e390e61, 786e2e641, ae1b0d3ec, b61543931, 081bf8080. |
| `menubar/Sources/CommandemMenuBar/DeferredMenu.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Additive row symbols/tooltips and density-scaled compact icon-only capsule triggers. Deferred click-time construction and context menus persist. Chat page now describes compact controls; existing density preference remains valid. No claim of menu placement change or live/native verification. Source lines: menubar/Sources/CommandemMenuBar/DeferredMenu.swift:31-41; menubar/Sources/CommandemMenuBar/DeferredMenu.swift:49-66; menubar/Sources/CommandemMenuBar/DeferredMenu.swift:129-175; menubar/Sources/CommandemMenuBar/DeferredMenu.swift:203-250; menubar/Sources/CommandemMenuBar/DeferredMenu.swift:277-285; menubar/Sources/CommandemMenuBar/DeferredMenu.swift:398-458. Targets: gallery/reference-project.html:13 #chat (updated), gallery/reference-settings.html:19 #appearance, gallery/reference-preferences.html #settingswindow (Control density default unchanged), docs/design-739-deferred-menu-placement.md (unmodified placement mechanism). Changed commits: d895330ce, fd47693f1. |
| `menubar/Sources/CommandemMenuBar/HomeWidget.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Machine and CLIs, Monitors and deploys, and Spend now default visible. A versioned one-time migration turns these on in saved layouts, including prior hides; subsequent hides persist. Updated only the authorized Home/widget paragraph. Source lines: 29-40; 91-118. Targets: gallery/reference-workspaces.html:35#widgets. Changed commits: 174db6598. |
| `menubar/Sources/CommandemMenuBar/KeyBindings.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Documented assignable Fleet action without inventing a built-in chord or changing the eight built-in-shortcut count. Source lines: menubar/Sources/CommandemMenuBar/KeyBindings.swift:139-155; menubar/Sources/CommandemMenuBar/KeyBindings.swift:189-193; menubar/Sources/CommandemMenuBar/KeyBindings.swift:252-269. Targets: gallery/reference-navigation.html:19 #shortcuts, gallery/reference-workspaces.html:35 #fleet, gallery/reference-settings.html:19 #keyboard, gallery/reference.html:576 #coverage (eight built-in shortcuts unchanged). Changed commits: 786e2e641, b61543931. |
| `menubar/Sources/CommandemMenuBar/NotificationCenterView.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Due agent reminders and roadmap sync conflicts now have distinct kinds, icons and actions. Reminder Dismiss disables the reminder optimistically; project conflicts navigate to Roadmap and fleet conflicts list records without resolving them. Source lines: 774-782: reminder/conflict action labels; 1019-1025: reminder disable command and optimistic removal; 1045-1056: project navigation versus fleet listing; 1143-1146: inbox action retained on merge. Targets: gallery/reference-settings.html#current-notification-boundaries. Changed commits: 871981000, d12c62880. |
| `menubar/Sources/CommandemMenuBar/NotificationPreferences.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Reminders and Sync conflicts are separate per-kind settings and source-default to Alert. Existing stored-policy and OS-permission limits still apply. Source lines: 67-88: per-kind source delivery defaults; 178-179: Reminders and Sync conflicts labels; 197-198: descriptions. Targets: gallery/reference-settings.html#current-notification-boundaries, gallery/reference-preferences.html#notificationpreferences. Changed commits: 871981000, d12c62880. |
| `menubar/Sources/CommandemMenuBar/PaneTextDocument.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Document-local Find responder seam is reflected in the selected passive-Markdown Find exception; other editor paths remain unchanged. Source lines: menubar/Sources/CommandemMenuBar/PaneTextDocument.swift:9-27; menubar/Sources/CommandemMenuBar/PaneTextDocument.swift:38-50; menubar/Sources/CommandemMenuBar/PaneTextDocument.swift:66-72. Targets: gallery/reference-project.html:13 #chat,#files, gallery/reference-navigation.html:19 #shortcuts, docs/design-passive-markdown-document.md:19-51 (already accurate). Changed commits: 03e390e61. |
| `menubar/Sources/CommandemMenuBar/ProductLanguage.swift` | yes | `d1ca2d14..5bbddfd6` | none | Fleet was added to the workspace vocabulary, title and explanation. The current published-source Fleet section already describes standing capacity and bounded Swarms accurately; no duplicate prose change is needed. Source lines: 17: Fleet case; 27: Fleet title; 39: capacity and bounded-fan-out explanation. Targets: gallery/reference-workspaces.html#fleet. Changed commits: 786e2e641. |
| `menubar/Sources/CommandemMenuBar/ProjectNewsRegion.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Existing filter/recovery prose already matched source. Added relative timestamps with absolute hover text and kept client significance classification distinct from merely decoding the server field. Source lines: 59-103; 308-315; 355-405. Targets: gallery/reference-project.html:23-26#project-news, gallery/reference.html:28. Changed commits: 174db6598. |
| `menubar/Sources/CommandemMenuBar/ProjectNewsSessions.swift` | yes | `d1ca2d14..5bbddfd6` | none | Unavailable/busy copy changed; existing Retry and recovery boundaries remain accurate. No new runtime readiness claim. Source lines: 115-128. Targets: gallery/reference-project.html:24#project-news, gallery/reference.html:28. Changed commits: 174db6598. |
| `menubar/Sources/CommandemMenuBar/RoadmapView.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Work on it now prepares a draft with the canonical Mission reference and remaining tasks; handbook states review/send required and no launch on draft preparation. Source lines: 3942-3980. Targets: gallery/reference-project.html:21#roadmap, gallery/reference-planning.html:13#plan. Changed commits: 977914ef8. |
| `menubar/Sources/CommandemMenuBar/RolesSettings.swift` | yes | `d1ca2d14..5bbddfd6` | updated | Role model pickers refresh the shared Local catalog and show a Local badge plus available tier/estimate information. The caption preview injection is a fixture seam only. Source lines: 273-280: refresh shared discovered Local catalog; 318-336: Local agent/model badge and tier/estimate labels; 361-380: preview-only role caption injection. Targets: gallery/reference-preferences.html#rolessettings, gallery/reference-profiles.html#loadouts. Changed commits: 59f340f9e, fd47693f1. |
| `menubar/Sources/CommandemMenuBar/SettingsWindow.swift` | yes | `d1ca2d14..5bbddfd6` | updated | The existing reset action now restores five Home-feed/project-news filter preferences. Other changed reads/writes use a test-only defaults override whose production fallback is unchanged. Source lines: 948-951: existing reset label and retained-state boundary; 1065-1073: five newly classified reset keys. Targets: gallery/reference-preferences.html#settingswindow. Changed commits: c1f43a0e1, b61543931. |

## Coverage and remaining gaps

The existing source inventory and reviewed coverage JSON both contain 336
surfaces: 160 controls, 78 stored preferences, 30 static palette entries,
17 widgets, 16 project tabs, 12 Settings categories, eight built-in shortcuts,
seven workspaces, five sidebar destinations and three conversation styles.
There are no missing, removed or changed evidence entries. The nine additions
since the older source checkpoint were already accounted for: six News
controls, two News preferences and Fleet. Only the stale prose total changed.
The 547 reference identity tuples, their guard and all image bytes remain
unchanged. New local-model/Builder controls outside the extractor's declared
CONTROL_FILES are described in Settings prose; this review does not quietly
widen the coverage contract to claim complete runtime inventory.

The composer hides Profile for a default account and its merged provider
pill has no account-selection section. A configured pane Loadout can select
a supported known account, but a missing saved account can fall back to
default. The guide now discloses that boundary; general picker reachability
is a product follow-up for the owner, not an invented route or a code fix.
The older privacy-header and chat-adoption design records have dated
chronology addenda, preserving their original qualification limits.

## Verification

The final `make site-verify` passed naturally in 124.870 seconds, including
70 site, 16 freshness and eight package Python checks, local JavaScript
controls, all 41 page/reference checks, exact tracked-input package verification
and the final 197-pin freshness check. The build used the required same-origin
`/api/registry` endpoint. The first attempt refused an inherited external
registry override; its value was not logged. A second attempt exposed a real
reference-coverage source/date mismatch, followed by a Python 3.14 traceback
formatter failure. Both failures are retained. After the review metadata was
aligned, all 336 coverage evidence entries remained unchanged and the gate
passed without modifying tests or the interpreter.

`test_777_reference_cli_coverage.py` passed all ten tests (13.399 seconds),
and `test_site_screenshots.py` passed all 15 source/provenance controls
(50.742 seconds). The focused real Go reference/design-ID group passed all
eight identities (20.812 seconds), including the unchanged 547-identity guard
and its physical mutation controls. No full Go suite, native build, new
screenshot, browser-rendering study, live UI or provider check was run.

The review manifest advances 71 explicitly reviewed or metadata-only pins;
126 pins are unchanged. Reference coverage changes only its source/date
metadata. Related area commits form one review stack: intermediate commits
do not imply that the final shared review manifest is fresh.


## Profile picker follow-through, 2026-10-22

The original finding above describes the `5bbddfd6` source checkpoint and
remains historical evidence. The owner subsequently requested the Profile
picker repair. The accepted runtime commits are `4c2dcb41` and `2d66763c`;
this follow-through reviews their behavior at
`7732f463358c11619c73c93068013d0921ed8ec8`.

The merged provider menu now exposes Profile after Agent and before Model
for Claude, Codex and Gemini, including while the current account is
`default`. The separate Profile chip still appears only for a non-default
account or a pending switch. Both triggers use the same existing account
and preference actions; a different account requested during a busy turn
is queued until idle. The account guide, Profiles reference and Project
Chat reference now describe that reachable path and preserve the distinct
Loadout missing-account fallback warning.

Source evidence at this checkpoint:

| Reviewed file | Range | Documentation effect |
|---|---|---|
| `menubar/Sources/CommandemMenuBar/ComposerProviderPill.swift` | `6c82e9dd..7732f463` | Updated the three pages: supported-provider gate at lines 56–58, Profile section at 131–135 before Model. The supplier stays lazy; unsupported providers get no section. This source is reviewed here even though the existing freshness extractor does not pin this file. |
| `menubar/Sources/CommandemMenuBar/CommandemChatPane.swift` | `6c82e9dd..7732f463` | Updated the same pages: the conditional chip stays at 591–593; shared native menu actions are at 623–644, deferred switching at 647–660, and merged-menu wiring at 718–722. The extraction preserves global and inherited preferences. |
| `menubar/Sources/CommandemMenuBar/RoadmapView.swift` | `6c82e9dd..7732f463` | Reviewed the new step-track/trust rendering, shared status palette and selected-row evidence actions. Existing Roadmap prose distinguishes stored completion from verification; no Profile claim depends on these changes. Final pin review is held for the coordinator's pending Roadmap changes. |
| `menubar/Sources/CommandemMenuBar/RolesSettings.swift` | `6c82e9dd..7732f463` | The Command Center model caption becomes a quiet human-readable capsule; its hover/accessibility detail still names planner/workers and global-default scope. Existing Loadout/account and Local-catalog prose remains valid. No new routing or account-authority claim. |

Host qualification is recorded in the private evidence packet
`codex-profile-picker-20261021/RESULTS.md`, with the coordinator's correction
and original `host-baseline-20261021/` log retained: unpatched native menu
baseline 8 cases, six intended missing-Profile failures and two Local
unsupported-provider passes; patched exact eight all pass. The supplemental
four forwarding/lazy/support controls and 36 existing ChatPane tests also
pass, for 48/48. These are offscreen production menu/handler tests, not
physical clicks, provider authentication, a live account switch or installed
app certification. No screenshots were regenerated for this documentation.

This first documentation commit intentionally does not advance review pins
or the manifest's global source checkpoint: concurrent source lanes are
still pending. The final review must inspect their landed diffs, then update
only reviewed pins and run the freshness/gallery/reference gates against the
coordinator's stable source. It must not restamp this intermediate snapshot
as a fresh handbook. Mission: `m-914cd4b5`; related picker Mission:
`m-0e9c5aea`.


## Final source review for the Profile follow-through, 2026-10-22

The coordinator's stable landed checkpoint is
`6a1b057ce14c0b5983782454d331176dca005f76`. The first prose commit was
rebased onto it without source edits. Before advancing the global review
checkpoint, each stale contract was compared against the previous pinned
source `6c82e9dd134b76a64cf79efe5582d428e1e400f6`; unchanged contract
hashes remain unchanged. The following is source review, not a new native,
provider, installed-app or website-deployment verdict.

| Changed contract | Range | Doc impact | Reviewed mechanism and target |
|---|---|---|---|
| `cmd/commandem/cobracmd.go` | `6c82e9dd..6a1b057c` | updated | Four explicit Mission/Campaign pin flags, lines 1755–1756 and 1798–1799. Added their write scope and one-based selection to `gallery/reference-cli.html#command-roadmap`; command identities and summaries remain unchanged. |
| `cmd/commandem/roadmap.go` | `6c82e9dd..6a1b057c` | updated | Lines 239–251 and 681–775 route pin actions to local owner view state using durable references, with missing-ID refusal. Pins do not edit the authored manifest. The same CLI paragraph names these limits; no owner pin was changed by this review. |
| `menubar/Sources/CommandemMenuBar/SettingsWindow.swift` | `6c82e9dd..6a1b057c` | none | Lines 1100 and 1115 preserve per-project Roadmap and global Plan sort choices during Reset; loop at 1121–1131 retains them. Existing reset/retained-state prose does not promise they are erased. No new extracted control. |
| `menubar/Sources/CommandemMenuBar/AppKitTranscript.swift` | `6c82e9dd..6a1b057c` | updated | Lines 420–448 route multi-select changes through draft merge rather than provider send. `gallery/reference-project.html#current-chat-boundaries` now explains live draft updates and the separate manual send. |
| `menubar/Sources/CommandemMenuBar/CommandemChatPane.swift` | `6c82e9dd..6a1b057c` | updated | Profile shared-menu wiring remains as reviewed above. Lines 145–149 track one inserted option block; lines 840–845 render typed privacy notices. Updated Project Chat and Profiles privacy guidance. No general first-request privacy-admission certification. |
| `menubar/Sources/CommandemMenuBar/RoadmapView.swift` | `6c82e9dd..6a1b057c` | updated | Sort declarations at 1799–1817, preference at 1969–1974, trust rendering at 2607 and 2674–2698, and pin actions at 4231–4242/4290–4301. Added visible track/trust and List sort/pin descriptions to `gallery/reference-project.html#roadmap`. Workflow bypasses the comparator (1984); Done reverses its ordering (3231); Campaigns retain status/file order (2202–2207). No universal pinned-first or effective ordering promise. |
| `menubar/Sources/CommandemMenuBar/ChatTranscriptViews.swift` | `6c82e9dd..6a1b057c` | updated | Lines 2032–2043 forward multi-select changes to the shared merge. The Project Chat paragraph now describes edited-selection preservation without promising that all later autofill remains disabled. |
| `menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift` | `6c82e9dd..6a1b057c` | updated | Lines 3177–3201 handle selection and confirmation in the native document. The same paragraph explains that the control labeled Send N selected confirms/focuses the draft rather than sending provider work. |
| `menubar/Sources/CommandemMenuBar/ProjectNewsRegion.swift` | `6c82e9dd..6a1b057c` | updated | Lines 327–341 estimate a height-dependent row limit capped at twenty; 438–444 include it in memo identity. Removed the two fixed-five claims from `gallery/reference-project.html#project-news` and mirrored sizing in the existing reference search summary. Scrolling remains possible; no exact-fitting or full-history guarantee. |
| `menubar/Sources/CommandemMenuBar/ProjectNewsText.swift` | `6c82e9dd..6a1b057c` | updated | Lines 5–16/35–39 retain hidden/compact states and allocate half the available height in the expanded state. The same News prose describes allocation, not measured pixel fit. |
| `menubar/Sources/CommandemMenuBar/ProjectNewsSessions.swift` | `6c82e9dd..6a1b057c` | updated | Lines 21/63–65 pass the twenty-row production reader limit; session/subscription bounds at 9–10 remain. News prose retains the no-older-paging and no-complete-history limits. |
| `menubar/Sources/CommandemMenuBar/CommandemWindow.swift` | `6c82e9dd..6a1b057c` | none | Lines 68/88–93 add Roadmap sort to project-key rename migration. No tab, navigation or conversation-ownership change; existing rename guidance does not promise a different preference lifetime. |
| `menubar/Sources/CommandemMenuBar/RolesSettings.swift` | `6c82e9dd..6a1b057c` | updated | Lines 95–118/421–447 display a human-readable global planner/worker summary with hover/accessibility scope. `gallery/reference-workspaces.html#commandcenter` now explains global defaults and project override scope without promising full model/effort identifiers. No new settings control or authority. |

Supporting source outside the existing extractor was also read rather than
silently added to its certification surface: `RoadmapSortMenu.swift` lines
15–27/182–191 and `RoadmapBoardView.swift` lines 50–54/120–131 support the
Plan sort/pin paragraph. Plan's Step key is absent at this checkpoint, so
the page explicitly declines a step-ordering promise. `ReceiptsView.swift`
lines 348–376/442–507 support the receipt trust explanation;
`OverviewDialog.swift` lines 371–388 support the Review/inbox count
boundary. `internal/rules/rules.go` lines 701–702 only changes suggestion
copy that these pages did not quote, so it needs no prose correction.

`OptionDraftMerge.swift` lines 53–118 preserves surrounding text, replaces
or removes the tracked selection, and keeps text unchanged when an update cannot safely locate the previous
selection. A later selection may append a new block; the docs say so
rather than copying an overbroad comment about permanently stopping autofill.
`ChatPrivacyIssueBanner.swift` lines 13–54 and `CommandemChat.swift` lines
4631–4679 support the privacy recovery paragraphs: recognized typed refusal
notices, Settings/Dismiss without retry or override, available plain-text
return, no automatic image reattachment and continuity of a refused
correction's original reply. This is not a claim that every malformed error
uses the new banner or that all automatic retry policies changed.

The published review date/source metadata and reference-coverage date/source
advance together. All 336 surface evidence entries and all 547 reference
identity tuples stay intact. Screenshots, research assets, source code and
review predicates are unchanged. Verification results are recorded below
only after the actual required gallery/freshness/reference runs finish.


The first focused Site/Reference/Docs run failed the two existing primary
source-notice controls: the review manifest had advanced to October 22,
but the handbook's visible `time` element still said October 21. This was
an omission in this documentation update, not an inherited test failure.
The notice and its reviewed pin were corrected together; original failing
JSON output and its natural exit-one receipt are retained. Browser-opt-in
cases remain explicitly skipped because this unit does not regenerate
screenshots or claim fresh browser/native rendering.


### Final verification

The final source-frozen checks passed naturally: registry overrides unset,
`make site-verify` completed in 101.207 seconds. It includes `make gallery`,
74 site, 16 freshness and eight package Python controls, JavaScript controls,
all 41 page/reference checks, exact tracked-input package verification and
`verify_docs_freshness.py` against the exact `6a1b057c` source checkpoint.
The final focused `go test ./test/e2e -run 'Site|Reference|Docs'` completed in
5.809 seconds with 53 unique TestIDs PASS, zero FAIL and five explicit
browser-opt-in SKIPs. This includes the unchanged reference-identity guard
and primary-notice healthy/negative controls. The skipped browser tests are
not reported as rendered-page evidence. No test predicate was changed.

The manifest advances 48 reviewed or metadata-only pins and preserves 149
pins. All 336 surface evidence entries and 547 reference identity tuples
remain unchanged. Only seven HTML pages have substantive prose changes;
the remaining HTML changes carry the coherent source/date metadata. Source,
tests, image bytes and deployment configuration are unchanged. No native
build, provider call, install, screenshot regeneration or publication was
performed. The coordinator owns integration and any separately approved
website deployment. The parent documentation Mission remains open.

## Composer refinement source review (2026-10-22)

The owner prioritized a less cluttered input area and both tab rows. The
runtime author owns Mission `m-e6db295d`; this lane owns the selected docs
follow-through. This review uses committed source
`dbeb4247cae672c023da9aa81cb4b372d9835abf`, composed by a normal fast-forward
in the docs workbench. The earlier source checkpoints and verification
receipts above remain historical; this is not an installed-app observation.

Three authored blocks needed correction. `reference-project.html#chat` still
placed Loadout behind a narrow-width More menu and described a second Profile
chip. `reference-profiles.html#loadouts` and `guide-accounts.html#select`
repeated that separate-chip path. Their new text follows the one target
selector and preserves the existing active-turn switch, explicit identity,
Loadout missing-account fallback and privacy limitations.

| Reviewed committed source | Corresponding doc impact |
| --- | --- |
| `ComposerProviderPill.swift:75–174,200–209` | Agent/Profile/Model/Effort share a deferred selector. Its description retains current/pending Profile information; an old slider checks supplied live agent/model/account and current catalog before changing effort. Snapshot-only callers are not upgraded to live-account admission. Mode/continuation actions remain. |
| `ComposerEffortSlider.swift:20–41,55–94,96–175` and `DeferredMenu.swift:315–317,351–355` | Provider/model/account choices bound the discrete native slider, including provider default. Construction is lazy; requested effort is not provider-reported effective effort. Native labels use actual tick geometry with room for endpoint captions. |
| `CommandemChatPane.swift:567–576,620–670,677–735,1857–1863` | Existing deferred account-switch actions remain, with one Profile selector, meaningful privacy/workbench controls and compact quota access through telemetry. Control absence does not certify a passed privacy check. Missing saved Loadout accounts retain the documented default fallback. |
| `ChatComposerViews.swift:358–477,500–533` and `ChatComposerClusters.swift:201–215,513–516` | The actual composer places the target above the editor and attachment, commands and Loadout in the footer. Session info remains in the command menu. Send/Stop behavior remains existing runtime behavior. |
| `ChatTabStrip.swift:108–136,274–313`, `ChatTargetCaption.swift:7–38,109–143`, `CommandemWindow.swift:6039–6053` and `ChatTabHoverSnapshotProvider.swift:41–69` | Plain captions preserve reported-model priority without inventing alias versions. Effort is requested configuration; hover/session details and accessibility model/effort descriptions have distinct scopes. Tab identity, move, close and sole-tab fallback claims remain unchanged. |

The four required source contracts that changed since the preceding reviewed
commit `6a1b057c` were inspected individually, rather than restamped:

| Contract, range `6a1b057c..dbeb4247` | Doc impact / review result |
| --- | --- |
| `cmd/commandem/cobracmd.go:1096–1097` | No contradiction in the selected account/Profile prose. Two additive flags authorize a checked local interactive session-start Privacy override; they do not turn Settings/Dismiss into a grant. Detailed flag documentation and the separate E11 host acceptance are outside this composer follow-through. |
| `CommandemChatPane.swift` | Updated the three composer/Profile blocks for the single selector, footer Loadout and compact telemetry. The added Codex quota mirror uses its existing reader; missing quota stays unknown. |
| `CommandemWindow.swift` | Updated the Chat paragraph for plain model/effort tab captions. Dwell snapshots recheck request identity after awaiting; this does not certify provider data availability. |
| `DeferredMenu.swift` | Reviewed the legacy action-only initializer and separate lazy custom-view factory. The new effort view is built at menu opening, not by the closed SwiftUI trigger. |

The review manifest preserves all 197 required keys and the 336 reference
surface records. Its coherent source advances to the exact runtime commit
above; all other required source-contract bytes were checked unchanged.
The showcase-only `Snapshot.swift` and `OverviewDialog.swift` are outside the
146 required source contracts and remain subject to separate media provenance,
pixel review and publication gates. No screenshot, research asset, release
availability statement, CLI identity or coverage declaration changes here.

Runtime-author R6 evidence reports 221 selected native methods: 217 passed,
four explicit capture opt-in skips, zero failures. This docs lane independently
reparsed those exact identities and eight native tick observations (Claude,
Codex, Antigravity and a subset at 320/360 points), and viewed the original
slider plus the unchanged accepted wide/dark and compact/light captures.
These are synthetic offscreen controls and pixels, not physical menu tracking,
live pending-Profile transactions, provider behavior, a full merge gate or an
installed-app certification. Earlier compile, fixture and hook failures remain
in the runtime packet; its successful normal commit did not erase them.

The four separately supplied whole-composer acceptance methods qualify
geometry, initial Profile presentation and an externally supplied model
binding. They do not install detached pane State or certify a live draft or
Loadout transaction. This docs lane started no Swift compiler, native test,
capture, install, restart, provider call or publication. The env-unset gallery
build, `make site-verify` and freshness checks passed. The focused Go
`Site|Reference|Docs` group completed with 53 passing identities and five
explicit browser opt-in skips; those skips are not browser-rendering evidence.
The unchanged reference-coverage and screenshot script suites passed 10 and
15 checks respectively. An initial module-style Python invocation could not
import the scripts' sibling modules; the normal direct-script invocations
passed without source changes. Website deployment remains separate.

## Clean-target clarification source review (2026-10-22)

The owner superseded the previous parenthesized effort captions with clean
chat targets and explicit requested reasoning in the composer: `Codex Sol`
on the tab and `Codex GPT-6.1-Sol · High` in the composer. The updated
`reference-project.html#chat` distinguishes those surfaces and documents
Thinking → Show thinking updates as the existing all-chat appearance
preference, not a model-reasoning switch. The existing Show thinking row in
`reference-preferences.html#item-65` names that shared preference. Earlier
accepted source and test receipts above remain historical.

This review follows exact runtime commit
`d53e3baa4560169799c75d5fbcefbf950c33bfb1`, fast-forward landed on main and
present unchanged in this workbench. Source inspection covers
`ChatTargetCaption.swift`, `ChatTabBarAppKit.swift`, `ComposerProviderPill.swift`
and `DeferredMenu.swift`. Known Codex family IDs receive separate tab and
composer presentations without inferring versions for aliases. The Thinking
action writes the existing display preference rather than a target binding,
provider flag or send path.

All 146 required handbook source contracts were byte-compared between
`dbeb4247` and `d53e3baa`. Only `DeferredMenu.swift` changed: its coordinator
seeds and refreshes the mounted trigger’s accessibility label when the
supplied value changes. The applied-value cache preserves the unchanged path
without AppKit reads or eager menu construction. The other 145 required
source contracts are unchanged. The review manifest keeps all 197 required
keys and advances to the exact committed source above; all 33 content/article
source tokens, the handbook index token and reference-coverage metadata follow
that source. The 336 surface records, 547 reference search identities, 168 CLI
verbs and media/provenance declarations are unchanged.

The runtime packet `codex-clean-targets-20261022` records 144 terminal native
methods in matching-r3: 144 passed, zero failed and zero skipped. Its source
pins stayed unchanged. The normal runtime commit completed its hooks in
81.596 seconds: focused Swift tests, secret scan, roadmap guard and workbench
gate passed; non-applicable Go/schema/gesture checks were explicitly skipped.
The workbench post-commit skipped installation. These receipts do not claim a
full merge-suite pass or installed-app behavior.

The lead Codex lane and independent reviewer inspected both original synthetic
captures, wide/dark and 360-point/light. Their recorded review confirms clean
selected tabs, full High wording with a dot, and legible narrow composer
controls. Those pixels do not qualify the exact Codex wording, provider-default
wording or open Thinking menu; matching mounted native controls cover those
assertions. The sample was offscreen and makes no live-provider, physical-input
or installed-app claim. Earlier failed runs and the owner’s later wording
clarification remain in the runtime packet and are not erased by these passes.

This documentation author started no compiler, native test, capture, build,
install or release gate. The lead lane subsequently ran the local verification
below against the frozen author bytes.

Root follow-through: `make site-verify` (including the gallery build) passed
in 128.735 seconds: 74 site controls, 16 freshness controls and eight package
controls passed; static site/package checks and the exact-source handbook
freshness check passed. Focused site/reference/design-ID Go controls also
passed; the five browser opt-in checks were explicitly skipped. No browser
navigation, publication, app installation or unfiltered native suite is claimed.
All frozen authored bytes stayed exact during those gates. This final paragraph
and reviewer attribution correction record the completed outcomes afterward;
they change no product promise, metadata pin or media provenance.


## 2026-10-23 Matrix scorer and embedding-help source review

Reviewed exact integrated source `02cca9e4b8a3a20ce669b6e76565be4741214aa6`
after coordinator acceptance of scorer `3b1ac728` and embedding namespace
`b151cec4`. Only two of 146 handbook source contracts differ from the prior
reviewed `ef581497`: `cmd/commandem/sessions.go` and `cmd/commandem/cobracmd.go`.
The other 144 contracts remain byte-identical. The sessions caller now reports
additive scorer provenance; the reference-context paragraph explains pair-local
fallback, actual scoring counts, callback attempts versus provider calls,
unknown backend identity and legacy cached graphs.

The separate embedding author's `COBRACMD_DOC_REVIEW.json` was verified against
the integrated file hash and diff: exactly one recall `--reindex` help string
now describes the observed-dimension probe and selective compatibility repair.
Its generated CLI markdown also restores an already-landed capture-status row.
The gallery's command-summary-only JSON is unchanged; no flag, default or
command summary changed in that unit. This review does not claim an owner
corpus reindex was run, or treat a configured namespace as provider attestation.

The single combined pin pass binds the actual ancestor above, preserving the
existing review date/release label, all 197 required keys, 336 surface records
and 547 reference search identities (168 CLI verbs). Content and handbook source tokens agree.
Screenshot, PDF, media-bundle and publication provenance remain untouched.
Only the bounded scorer task closes after actual host acceptance; the broad
training/activation Mission remains open.

A first sessions-only draft was held uncommitted when the coordinator requested
this combined review. Its initial gallery gate refused an inherited external
registry endpoint; an environment-only retry using the canonical local API
passed. Both receipts and the held draft remain in the scorer evidence root;
they are not substituted for checks of this combined source. Local gates for
the final bytes are recorded in the combined follow-through READY packet.
No browser, semantic-accuracy, provider, training, activation, app-install or
public-release acceptance is claimed.


## 2026-10-23 exact Operation selection source review

Reviewed exact coordinator-accepted source
`a314c80a5a0ceca986e50d27070f63c36e690333` after A0 host integration. Only
`cmd/commandem/cobracmd.go` differs among 146 handbook source contracts from
the prior reviewed `02cca9e4` source; the other 145 remain byte-identical.
Its diff adds only the Operation `--mission` StringArray flag and Operation
help paragraph. The earlier recall help and capture-status documentation are
retained. Canonical help generation and the final built command tree updated
`help_op` and CLI markdown; live man JSON still matches the pinned 168-verb
summary exactly.

One planning-reference paragraph explains CLI exact selection, existing opt-in,
unselected-dependency deferrals, quota estimates and unresolved routing. It
separates read-only preview, `--stage` draft persistence, `op start`
authorization and `--execute` dispatch. It promises no native multi-selection
UI or editable runtime routing. The same date/release label and all 197 pin
keys, 336 surface records and 547 reference search identities remain intact;
source tokens advance to the actual integrated ancestor above. No screenshot,
PDF, media bundle or publication provenance changed.

The coordinator accepted the rebased A0 with vet, operation, broad command and
binary flag/inventory checks. Source qualification retains the invalid first
fixture, the qualified missing-feature baseline, the empty-cause copy failure
and normal commit index-contention refusal. Final source checks passed 60
matching identities, 459 race identities, 33 binary/design identities, vet,
private build, offline client drift and normal hooks. These are synthetic
software controls; they do not establish live quota accuracy or runtime route
identity. Only the bounded A0 integration task closes; the parent stays open.
Final local documentation gate receipts are in the A0 docs READY packet.
No browser, native UI, provider, owner dispatch, install or release is claimed.


## 2026-10-23 frozen Operation routing follow-through

Reviewed exact integrated source `2d7632c72991a9353e726ae4a2477111a7b76e9f`
after coordinator acceptance of frozen routing. Only `cmd/commandem/cobracmd.go`
differs among the 146 pinned contracts since the a1a5e4e1 Matrix review: five
route-edit flags and the Operation help now distinguish configured preview
hints, guarded draft edits, authorization, frozen Claude/Codex routes and
other adapters' late model/Profile resolution. The other 145 contract hashes,
including the reviewed sessions.go topology pin, remain exact. Generated CLI
markdown already contains the five reviewed flags; the command-summary-only
reference JSON is unchanged.

The planning paragraph's blanket dispatch-time route claim was stale. It now
explains opaque revision guards, local model/Profile evidence, frozen limits
and supported fallback chains, per-turn revalidation and no recapture on resume.
The command reference names the real non-Claude Mission gate and normal-turn
super-escalation limitation. Neither page claims a native Operation editor,
live catalog attestation or a provider run. Preview, saved draft, authorization
and actual execution remain separate; --yes does not bypass checks.

The one reviewed Cobra pin advances to the integrated source above. All 197
review keys, 336 surface records, 547 reference identities and the peer Matrix
paragraph remain preserved. Source tokens agree across the handbook and
reference coverage. The review date and pre-release label stay unchanged.
Screenshots, PDFs, media-bundle hashes and publication provenance are untouched.
The retained routing packet includes 888 identical normal/race terminal IDs,
fake delivery and omission controls, fixture failures and independent grades;
coordinator host acceptance ran the rebased source before landing. This
documentation pass starts no native test, provider, install or publication.

Local documentation gates passed with both recipe-registry endpoint overrides
unset: site-verify covered 74 site controls, 16 freshness controls and eight
package controls, then verified 41 pages and exact tracked build inputs. The
selected reference/CLI/notice/design-ID run passed all 37 terminal identities;
ten reference-coverage controls also passed. All frozen doc inputs stayed exact
during the successful run. The first gallery attempt was refused before those
checks because inherited external client endpoint variables were set; that
environment-invalid result is retained, with no product failure inferred.
No browser navigation or deployment was run.


<!-- project-created-open reviewed source: 115f210cea2b8d9abaa76080e01831d1ebe0917c -->

Project creation navigation review against 115f210cea2b8d9abaa76080e01831d1ebe0917c: successful single app creation
uses the exact returned registration identity, dismisses the wizard and Home,
and opens the existing saved/default project tab. Delayed arrival has an Open
recovery action; later explicit navigation cancels automatic opening. CLI-only
creation does not navigate the desktop. App's passive window fixture and Guided's
installed-controller seam compile out of Release. Only App/Window/Guided code
pins advance; existing S1 settings/style pins, 338 surface records, 168 CLI summaries
and 549 reference identities remain unchanged. The isolated original captures
qualified the same-window synthetic Home-to-Roadmap handoff, not a native Create
gesture or provider turn; faint old Home chrome limits them to acceptance media.
Owner app was absent and bounded defaults/registry observations were unchanged,
not an OS-level isolation guarantee. No screenshot/media/publication restamp.
The review date remains October 24, when the frozen source evidence was reviewed;
the rebased source and documentation gates were rechecked on October 25.
The canonical environment-unset site-verify gate passed its 98 Python tests,
JavaScript controls, 41-page reference check, package check and freshness check.
The separate freshness check and selected handbook/reference e2e tests also passed.
Browser, Lighthouse and deployment checks were not run. Final installation
remains a separate recorded step.


### October 25: explicit DEBUG driver Release gate review

Reviewed Makefile at `25a3cc3508911bccc4f24db7e16fa228677ce609`: seventeen appended lines add only the explicit-input
`test-driver-release-absence` target and its two binary variables. No existing
build, test or install target changes. The contributor guide now explains the
Debug witness, bounded reserved-byte/defined-symbol check and separate scenario
acceptance. The actual union Debug/arm64 Release pair passed the same gate and
the real compiled guard-leak opposite was rejected; those remain bounded
artifact results, not whole Release XCTest or installation claims. The new
October 25 review and actual source are synchronized across machine and visible
review fields. Only Makefile's code-contract hash advances; all 204 keys, the
other 152 contract hashes, 338 coverage records, 168 CLI summaries, 549 identities
and media provenance remain unchanged. Local documentation checks and later
integration/delivery are recorded separately.


## 2026-10-25: guided coding roadmap staging (m-1dc4677f)

Reviewed runtime source `690c4ef98d3361ffbe18d4aa523952178d9421eb`. The owner expected new coding
projects to develop a roadmap. Actual input controls found two missing
roadmap-instruction failures with a healthy creation-only opposite. A separate
isolated App baseline delivered staging and navigation but lost the review
action when the generic Opened message replaced it.

The reviewed Window change carries the exact request's staged-work hint and
uses the existing persistent Command Center action after panes are restored.
GuidedNewDialog now appends explicit roadmap proposal, approval and persistence
instructions to coding enqueue payloads and design goals; task rendering is
labelled preparation rather than writing a build plan. The first-project guide
adds only that coding-work explanation and its TOC link. Documents, simple and
blank creation, registration, media and historical provenance remain unchanged.

The same candidate passed all 74 focused/affected methods without skips. Two
healthy isolated App controls and the coding role passed on one signed artifact;
the exact fake-CLI payload and later three-second action state were checked.
Original first-destination captures were complete and reviewed. The normal
Release build completed in 720.84 seconds; the existing DEBUG-absence gate
passed and still rejected a retained actually compiled driver leak. Normal
commit hooks passed before the source was rebased without code changes.

Only the Window and GuidedNewDialog code pins advance. The other 151 reviewed
contracts, all 204 map keys, 338 coverage surfaces, CLI inventories and protected
media remain bound to their retained bytes. All 34 handbook pages and coverage
source metadata now name the actual committed runtime above. This is a causal
source review, not an automatic restamp of unrelated code.

Invalid fixture/configuration attempts remain in local evidence, including a
retracted pre-execution Release path review; no runtime guard or assertion was
relaxed. The private SwiftUI command-observation cause remains unknown. These
checks used synthetic projects and a fake CLI, not a native Create click, real
queue, provider, generated roadmap or roadmap-quality measurement. Broader
full-batch coverage and installed delivery remain separate release gates.

## 2026-10-26: Antigravity catalog discovery and setup (m-ff49d15b)

Reviewed source: `92b6b3c9f5a34d341753eee9b91a2f102c03a2de`, normally rebased onto the accepted peer head
`703ae13fee1202f9d524fcab685f61bed8f22b96`. The normal source commit passed
all applicable hooks in 1737.492 seconds with native/outer exit 0, exactly 19
paths and a clean workbench. Rebase preserved all 1439 native/contract inputs,
the six reviewed postimages, the peer Missions and root keys. Its original
receipt remains bound to `44e2132ca5aa25dbaf65f9e7c62a9539f61dd910`.

The owner could sign in but lacked discovered model choices. A bounded native
observation established six exact slug-tab-label rows; the unchanged real CLI
with a fake vendor exposed the missing selector while healthy plain/error
opposites passed. Affected Go and hermetic model checks passed after the change.
The mounted setup baseline failed AX admission before its product assertion
and remains instrument-invalid. No live authentication or completion follows.

The six reviewed contract postimages address that discovery gap:

- `cmd/commandem/model.go` routes Antigravity through the bounded whole-catalog
  decoder. Additive IDs, labels and status preserve raw catalog/plain output;
  diagnostics stay separate and unknown formats supply no guessed IDs.
- `docs/antigravity-adapter-assessment.md` explicitly supersedes the former
  text-only presentation boundary, recording the observed TSV contract and
  the continuing native sign-in, account-isolation and completion limits.
- `AgentModelPreferences.swift` observes the shared app-session catalog and
  exposes refresh while preserving provider defaults, manual IDs and selection.
- `AgentSetupController.swift` adds an explicit 35-second catalog check with
  presentation/request-order guards. Stale replies cannot replace newer data;
  catalog failure does not erase independent CLI/account observations.
- `AgentSetupView.swift` renders shared names, exact IDs and failure states,
  including account-dialog results, without treating metadata as account proof.
- `ProviderAccountView.swift` publishes explicit results and collapses the
  persistent sign-in terminal after success. Bounded scrolling applies only to
  Antigravity; other providers keep their direct content hierarchy.

The original interrupted normal hook retained 139 methods: 136 PASS, one
opt-in skip and two existing Profile AX instrument failures, without a terminal
receipt. That evidence exposed the viewport wrapping other providers. The raw
two-method correction passed but lost its supervisor receipt; a separately
qualified durable same-artifact control passed both with native/outer exit 0.
Amended matching independently passed all 111 ordinary methods, no failures
or skips, with native/outer exit 0 and exact 1027 source pins. The physical
Profile-menu opt-in remains excluded. No test actions or assertions weakened.

Earlier 109-method matching, complete 391-image render and successful Release
cover the earlier viewport source. Later 600/1200-second renders stopped at
353/391 and 266/391; neither is complete-render acceptance. ReleaseR2 timed
out during post-semantic SIL optimization; escaped compiler cleanup was later
reconciled without erasing its automatic-cleanup failure. ReleaseR3 stopped
on observation errors without a compile verdict; five owned descendants were
reconciled. ReleaseR4 refused an unavailable identity at 746.827 seconds; all
28 recorded identities later had no match and exact ps returned exit 1/empty,
then its exact job was booted out. Historical PID reuse and causes remain
unknown. Separate zombie and active-retirement controls support narrow observer
mechanisms, not retrospective cause attribution or broad Swift reliability.

Actual current-source ReleaseR5 independently qualified in 1176.625 seconds:
native/outer exit 0, natural joined closure, no errors or signals, all 35
observed identities positively retired once, and empty active/live/unresolved
sets. The 1027 source pins, three support files and Debug witness stayed exact.
The arm64 Release executable SHA is
`ea486e4d88a8ce32edb902527f54f085b94ad0d41bbfdeac1472ff7f67706989`;
both selected Debug-positive fixture markers were absent. Independent grade
SHA `8029db05d7e892e37a3b4a3dd0466cc318dc9ab5c8316cb9a4fc02b0451116bf`
supports this result. This is no all-DEBUG-symbol, App-package, signing,
installation or universal unobserved-descendant claim.

Two current-source account/setup PNGs were actually viewed for names, IDs and
catalog/setup state. Tight raw TSV spacing and disabled nil-CLI fixture actions
remain explicit limits. Final limited visual acceptance remains pending: the
normal hook passed with SnapshotTests selected and an actual built
executable; suppressed success output proves no named testcase/skip verdict. The later full unfiltered log must explicitly show
`SnapshotTests.testRenderAllProducesExpectedPNGs` passed, not skipped. That
requires real whole-render exit 0, 174 expected DEBUG PNGs above 5000 bytes
and three health sidecars, then deletes temporary output. This supplies no
retained 391-image/CRC/dimension/full-gallery acceptance. Full/discriminator,
integration, installed delivery and ordinary push need their own receipts.

Final pin review advances exactly six owned contract hashes while preserving
the accepted peer's other 147 pins, all 204 review keys, 338 coverage records,
CLI inventories and all 25 protected media bytes/modes. The accepted peer metrics.go pin and refreshed foreign digest are preserved.
All 34 final committed page preimages were re-observed, including the three
authored reference pages. Explicit per-page date counts preserve docs.html's
existing October 26 label, change only the 32 reviewed October 25 body labels
to October 26, and invent no completion-integrity label. The final source
binding and finite 37-path/41-hash effect were reviewed together. Private HOME proves neither strict defaults isolation nor unchanged
owner defaults. Full-suite, discriminator, integration and installed delivery remain pending.


## 2026-10-26: Antigravity fixed catalog viewports (m-ff49d15b)

Reviewed correction source: `d3d01054d472656354643aa378a0daad4ca085f6`.

The preceding F6 full run produced 4,659 terminal results: 4,579 PASS,
78 explicit SKIP and 2 FAIL. One failure was the nested scroller guard.
It identified the two new maxHeight frames in the Antigravity account
and setup views. The existing source rule rejects this pattern; that
proves a source guard regression, without establishing a runtime freeze.

The correction changes only two runtime lines. ProviderAccountView.swift
uses `.frame(height: 560)` in place of `.frame(maxHeight: 680)`.
AgentSetupView.swift uses `.frame(height: 150)` in place of
`.frame(maxHeight: 150)`. The account height leaves space for the header
and padding in the existing 600 by 680 fixture. Other providers keep
their direct content and the Profile hierarchy stays in place. No
exemption, test, wait, assertion or snapshot fixture was changed.

The corrected source passed the targeted matching run: 119 PASS, zero
failures and zero skips, with native and outer exit 0. This includes
the nested scroller guard and all seven hover tests. The hover results
record status only. The other F6 failure was an async provider
continuation assertion after its existing 800 ms wait; its cause remains
unknown. No hover behavior or timing was changed to obtain a pass.
The accepted matching grade is
`nested-scroll-matching-r1/execution/INDEPENDENT_ACTUAL_GRADE.json`,
SHA 178633dcc3c9671294dcdbf9629474945f634932f4af2c1fd31e6ea237ddabc2.

The ordinary Release build also qualified on these corrected bytes.
Native and outer exit were 0, and the durable outer elapsed time was
906.7516 seconds. All 1,439 source pins and the four owned postimages
stayed exact. The result was an ARM64 executable. The two selected
Debug marker strings were absent from Release and remained present in
the unchanged Debug witness. This checks those two markers; it does
not certify every DEBUG symbol, an App package or an installation.
Each matching and Release run positively retired all 44 of its observed
identities, with no active, live or unresolved identities at closure.
The accepted Release grade is
`nested-scroll-release-r1/execution/INDEPENDENT_ACTUAL_GRADE.json`,
SHA 634976eed12287cb87faa2be747b06289a9ed87ecc901018cd63302fe93660de.

The ordinary correction commit completed with normal hooks, native and
outer exit 0, a clean workbench, exact source and four committed blobs.
The Swift focused hook reported Passed. Its successful captured test
output was suppressed, so no method count is inferred. The direct child
joined and its original process group was absent; this is not a census
of escaped descendants. Two earlier observer refusals remain recorded
separately and did not create commits or change the source.

The original F6 full result remains failed. Its non-skipped
SnapshotTests.testRenderAllProducesExpectedPNGs PASS covers the earlier
bytes, and its actual discriminator did not run. That evidence is kept
in the original independent grade, SHA
7e79a8bed7db344747833466eb00733654af2f86343fc205904581799b32fe96.
It is not new-source full or visual acceptance. No current-source PNG
review is claimed here. A fresh unfiltered full run, the required named
Snapshot non-skipped PASS, the actual discriminator and later delivery
remain pending. There is no complete 391-image gallery, owner-state
invariance, installation or push claim.

This finite handbook review advances the two Swift contract hashes and
preserves the other 151 contracts: 147 foreign pins and four earlier
owned pins. It keeps all 204 review keys, 338 coverage surfaces, CLI
inventories and 25 protected media files and modes. The 34 page source
metadata values and coverage source header move from the prior reviewed
source to this correction source. Existing dates, release labels and
page bodies stay exact. All 33 visible October 26 review labels stay
in place; research-completion-integrity keeps its absence of a visible
label. This is an explicit two-contract review, with 37 changed paths
and 37 changed review-map hashes. The separate docs commit has its own
receipt and does not replace the runtime source binding.


## 2026-10-26: Stable lane names and durable local mailbox (m-62902978)

Trigger and evidence: exact-address announce destinations stop naming the same tab after a new session. The retained production-source baseline demonstrated two named-lane failures while legacy exact-address delivery passed. Source `d2f9043e714fce0bacd8d0b204af7d1e157d9e94` adds an immutable local name binding to a project and exact tab, seven-day offline note eligibility, and content-free stored/uncertain/delivered/expired history.

Mechanism and limits: an observed address supplies the binding, not proof of liveness. Before dispatch the durable record becomes uncertain; interrupted or failed attempts are not automatically replayed. Delivered requires complete local request-pipe write completion and persisted terminal state, not provider execution or exactly-once execution. Existing provider and exact-address behavior stays unchanged. Native component-walk storage refuses symlink ancestors; Go storage rechecks descriptor identity but does not cover every ancestor-directory replacement. Failed early native fixtures and their later corrections remain in external evidence, rather than being counted as passes.

Verification: the actual pipeline control and all 126 mailbox/send regression methods passed without skips. The ordinary ARM64 Release build passed. Fresh unfiltered discovery contained 4,690 methods: 4,612 passed, 78 retained skips, zero failures; all 126 critical methods passed, the named Snapshot render test passed, and the focused-discrimination control passed. The normal source commit and later original-group closure were independently reviewed; normal land returned zero with the original group absent. These are source and local gate results. Automatic packaging/installation and running-owner delivery remain separate acceptance steps. There was one actual land operation, which returned zero. The initial independent land review overconstrained filesystem read permissions for one synthetic test file (0600 in the workbench versus 0644 in the Git checkout); it is retained beside the corrected review using exact Git tree modes and unchanged source bytes.

Documentation change: review the Cobra announce contract and canonical CLI JSON, describe named destinations and uncertainty in the existing Broadcast sections, and advance the 34 page source metadata values to this source. Preserve all 152 other code-contract pins, 167 other review hash values, 204 review keys, 338 identity surfaces, visible review dates, media, all primary agent guides, and the peer Antigravity assessment bytes and pin. The earlier standalone `verify_reference.py` invocation was a no-op; it supplies no reference-gate evidence. This follow-through requires actual `reference_errors` invocation and canonical site verification before qualification.

Confidence: the retained controls and full run prove the named local storage/transport contract on the qualified source. They do not establish remote provider execution, exactly-once delivery, a real owner-session restart, or installed mailbox acceptance. Docs-only changes do not authorize another App build or a pending-worker supersession.

## 2026-10-26: Plan-only partial PR coverage (m-8c7fd3cd)

The approved host timing on the diagnostic Go candidate measured the PR
review aggregate at 29,461 ms of 29,996 ms in inbox collection. Remote runs
were 16 ms. This identifies one aggregate, not a particular request or
network cause. The near-30-second context and swallowed collector errors
leave cancellation and coverage unknown; an empty needs_you array is not
proof of an empty attention queue.

Reviewed source 78bf98d4ca866aa175aae573528063d0fae8bea4 uses the existing noPRs policy only for Plan,
reports partial inbox_coverage with omitted=[prs], names the omission in
source_errors.inbox, and leaves the unmeasured inbox.prs timing absent.
Authoritative inbox, queue and remote runs retain their prior policies.
Runtime text, the actual help golden and one generated CLI Markdown row
now describe coverage. The generated man JSON object is unchanged; its
Go HTML-escape byte difference was accepted separately, with the original
strict byte-guard failure retained. No generator was replayed.

The private full-inbox opposite entered and held fake gh collection and
returned a synthetic PR plus a real reminder. Old Plan then produced the
three intended policy failures. The candidate passed, and a misleading
coverage label with PR collection restored failed the two actual-call
and measured-leg checks. Exact candidate bytes were restored. Focused
normal and race runs each passed all 15 selected identities, with vet and
diff checks passing. An earlier FIFO reader-cleanup invalid is retained;
its cleanup-only sentinel correction changed no assertions or bounds.

One ordinary source commit ran all applicable hooks successfully and
skipped installation on the workbench branch. Its immediate process-group
refusal remains unqualified; a separate later ESRCH observation and root
created-tree review admit the existing commit without replay. This note
does not turn that original receipt green.

This finite follow-through changes only the Cobra contract pin and the
required source metadata, preserving all 152 foreign contract pins,
unchanged page bodies, reference JSON, surface records and media. Dates
and release labels are unchanged. Installed CLI/App delivery, a fresh
host performance result and an ordinary full-Go push are not claimed.
