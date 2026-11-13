# 12. Plain words inventory: raw CLI strings and internal jargon shown as UI copy

Audit date 2026-11-12, repo main at f30ffea7f (clean tree). Read-only audit; nothing in the repo was changed.
S = menubar/Sources/CommandemMenuBar/. Line numbers are from that commit.

## 0. How this list was built, and how far to trust it

- PROVEN BY CODE READ: every row below cites a file:line that I opened or that a scanner matched at f30ffea7f.
- INSTRUMENT: a Python port of the AgentCopyGuardTests lexer (string literals only, comments and interpolations skipped)
  over all 595 Swift files (40,475 literals; 33,004 outside fixtures). Scripts in /tmp/plain-words-scan/ (scan.py, guard.py).
  The appendix (section 9) is the scanner's raw output, so the list is complete for the pattern classes even where
  I did not hand-write a replacement.
- NOT PROVEN: that each string is reached on screen today. I ran no build and took no captures. Rows marked [review]
  were seen in the design-review captures; all others are convicted only by the code path (a literal passed to
  Text/Label/Button/help/flash or assigned to an error/notice/status property that a view renders).
- STALE-STATE CHECK: review 03 was written 14:56; SettingsWindow.swift changed at 16:18 (e5d8e5ff3 "drop the stale
  not-wired toggle, plain help text"). These review items are ALREADY GONE and are not listed: "Stored now; not yet
  wired", "Compact is the pre-density sizing", "a 58-point rail", "22pt is the tallest", "Voice list loaded.",
  "Export ALL", "ON-DEVICE". Still present from that issue: rows E-SET-1..6.

Classes: (a) command where a button should be; (b) internal identifier where a name should be; (c) raw error;
(d) raw timestamp, duration or number; (e) internal term with a plain equivalent; (f) developer note in UI copy;
(g) legacy "polaris" naming.

Row format: file:line | current | class | replacement

## 1. Top 20 (what the owner sees daily: Inbox, sidebar reasons, Home, chat notices)

T1. internal/rules/rules.go:758,760,765,767,770,778,786,789,799,828,830,833,836 | Suggest() returns 13 sentences with a backticked command, e.g. "agent idle 5h after its last reply - `commandem nudge X` to continue it"; rendered verbatim at S/NotificationCenterView.swift:1216, S/CommandemApp.swift:2071 and :2160, S/SidebarHoverCard.swift:170, S/ProjectSwitcher.swift:310 [review] | a | Go already emits action {kind, ref, label} (internal/contract/stream.go:55,75) but Swift decodes only kind (S/CommandemModel.swift:1328). Decode ref and label; render a plain sentence from a reason code plus one button from action.label. Sentences in section 4. Command goes to the row's context menu as "Copy command".
T2. internal/rules/rules.go:906-960 | SuggestAction() claims to walk Suggest's chain "branch for branch" but has NO codeScanHighSeverity branch (Suggest has one at :786), so a code-scan project gets the button of whatever lower branch matches | a | Add the branch (kind "codescan", label "View code findings") and a table-driven test that both functions agree for every reason in the attention fixture. This is a correctness bug, not copy.
T3. S/CommandemStream.swift:783-812 | attentionReasonFromSnapshot re-derives the reason Swift-side in its own order (PR review first) and emits "finished (\(lc))" with the raw last_completion value; used for notification text | b | Delete it. Read a Go-supplied reason code (attention_reason exists on the web row, internal/contract/types.go:65, but is not on the stream project) and map it through the shared copy table.
T4. S/CommandemApp.swift:2179 | "running (pid \(pid))" in sidebar row and menu summary [review] | b | "Running". Pid goes in the hover card under Details.
T5. S/CommandemApp.swift:2172 | "error: \(err)" (raw p.error from the core) in sidebar summary | c | "Hit an error" plus button "Open log". Raw text in the hover card.
T6. cmd/commandem/inbox.go:717,838 | Detail: "failed: " + raw r.Err (a Go error string) on Inbox rows | c | Detail "The run failed." plus button "Open Debrief"; raw error inside the Debrief sheet. Add an err_kind code so the app can say "Ran out of budget", "Stopped by you", "The agent exited early".
T7. cmd/commandem/inbox.go:901 | Title "%d roadmap sync conflict(s) across %d project(s)" | e | "3 roadmap changes conflict with GitHub in 2 projects" (real plurals) plus button "Review conflicts".
T8. cmd/commandem/inbox.go:1087-1089 | "Run cost caps cannot be verified" / "...until this is repaired", action "queue --repair-caps" | a | "Commandem cannot confirm the spending limits on queued runs, so they will not start." Button "Repair limits" runs queue --repair-caps.
T9. cmd/commandem/roadmap.go:1080 and :1088 | "Define the Campaigns this roadmap is working toward (roadmap --add-campaign \"...\")." and "Campaign %q has no Missions -- add one that moves it (roadmap --add \"...\" --supports %q --status now)." shown in the Roadmap Next card [review] | a | "This roadmap has no Campaigns yet." button "Add Campaign". "Campaign X has no Missions yet." button "Add Mission". Emit next_action {kind, ref} beside the text; CLI keeps the parenthetical.
T10. cmd/commandem/verbs.go:569-578 via S/CommandemLog.swift (lastError) | "commandem: no log resolvable for Cardem. last_completion: \"\" log_glob: \"\" ... completion_marker is tripped." as the Log pane body [review] | c | Empty state "No log is set up for Cardem." button "Open project settings". Go: add `log --json` status no_log so the app does not parse stderr.
T11. internal/suggest (no call to reseed.StripLeadingGeneratedSeed; agentproxy.go:48, chatarchive/claude.go:138 and web_chat.go:366 do call it) | suggestion chip "--- RECOVERED CONTEXT (what the just-complete..." [review] | b | Strip the generated seed before a prior prompt becomes a suggestion candidate; drop any candidate starting with "---" or "<". HYPOTHESIS on mechanism: convicted by absence of the strip call, not reproduced.
T12. internal/agents/reseed.go:95 and :163 | chat notices "Restored %d fact(s) from this session's re-seed ledger (resumed after an earlier compaction)." and "Recovered %d fact(s)%s the compaction dropped -- seeding your next message (on-device, no quota)." [review] | e | "Carried 4 earlier facts into this chat." and "The chat was shortened to fit. 4 facts were kept and will go with your next message." Note S/CommandemChat.swift:208 string-matches "re-seed ledger"; add a notice_kind field first or that classifier breaks.
T13. S/StreamingTail.swift:288 | "This session had no replayable messages. Send a message to continue it." [review] | e | "No earlier messages to show. Send a message to pick up where this left off."
T14. S/CommandemChat.swift:3472 | "Auto-continue stopped: `commandem kill` is active. Run `commandem kill --clear` to resume." | a | "Auto-continue is paused because all runs were stopped." button "Allow runs again" (runs kill --clear).
T15. S/AgentsDialog.swift:88,94,96,99 | "Killing all runs + dropping stop sentinel", "Cleared stop sentinel", button "Clear sentinel", help "Lifts a prior kill sentinel so the runner can drain again." [review] | e | "Stopping all runs", "Runs can start again", button "Allow runs again", help "Runs were stopped with Stop all. This lets queued runs start again."
T16. S/AgentsDialog.swift:177,183,187,257 (same pattern S/RunMonitorDialog.swift:197,200; S/FleetRows.swift:49; S/SidebarActivity.swift:239) | Text(r.phase) raw wire value in monospace, "mode=\(m)", "profile=\(account)", Text(r.enqueuedAt) raw RFC3339 with microseconds [review] | b,d | Phase through one label table (queued "Queued", awaiting-approval "Needs your approval", executing "Running", done "Finished", failed "Failed", killed "Stopped"). Settings as chips "Asks before edits" / "Work account". Time "Nov 4, 4:39 PM" (relative under 24h); exact value in tooltip.
T17. S/AgentsDialog.swift:115,123 | empty state "Enqueue work with `commandem enqueue <project> \"<task>\"` to populate this view."; section "Recent (terminal)" [review] | a,e | "No runs yet." button "Queue a task". Section "Finished".
T18. S/RoadmapBoardView.swift:2428 | "Direct roadmap read is unavailable. Showing roadmap data from Plan." in warning orange [review] | e | If the data is current, show nothing. If it is a saved copy: "Showing the roadmap saved at 12:31." button "Refresh", neutral colour.
T19. S/CommandemGate.swift:282,321 and S/RoadmapBoardView.swift:2903,2906,2912 | "No evidence contract is attached. Define what must be true before dispatch."; badge readiness.uppercased() ("MISSING"); fields "Start YYYY-MM-DD", "End YYYY-MM-DD", "Dependencies: Project@m-id, ..." [review] | e,b | "No check yet. Add one so a run can prove this Mission is done." button "Add check". Badge "No check" / "Needs review" / "Ready". Date pickers. Dependencies become a search-and-pick field showing Mission titles.
T20. internal/health/health.go:1347 (seeded Mission note) | "Replace with real Missions: `commandem roadmap <project> --add ...`" shown in the Plan detail panel [review] | a | "Starter Mission. Replace it with your real work." The app already has Add Mission.

## 2. Rest of the daily surfaces

### Home / Bridge
H1. S/HomeCommandCenter.swift:513 | flash "Queued plan-only task for X (review with commandem queue)" | a | "Queued for X. It will plan first and wait for your approval." action "Open Runs".
H2. S/HomeCommandCenter.swift:546 | "Fleet dispatched. Watch the fleet feed; stop with commandem kill." | a | "Squadron started. Follow it on the Bridge." action "Stop all".
H3. S/HomeCommandCenter.swift:543 | "Fleet dispatched in the background (pid \(pid)). Survives an app relaunch -- watch the fleet feed." | b | "Squadron started in the background. It keeps running if you quit the app."
H4. S/HomeCommandCenter.swift:228 | "Each card becomes one UNATTENDED autopilot worker in its own isolated git worktree (no re-decomposition). Tools auto-approve under the egress denylist ... stop with commandem kill" | e,a | "Each card starts one agent in its own copy of the repo. It works without asking, cannot push or publish, and uses your X quota. Changes land on a branch for you to review." Button "Stop all" already exists.
H5. S/HomeCommandCenter.swift:765 | "The standing agent guardrails: guardrail profile, hard-floor mode, and unsafe_allow lifts. Edit with commandem persona / commandem policy." | a,e | "What agents may never do, and the exceptions you have allowed." button "Edit in Settings".
H6. S/HomeCommandCenter.swift:2024 | "Recorded in X. Open the project, or see all with commandem recall." | a | "Recorded in X." button "Show all lessons".
H7. S/HomeCommandCenter.swift:2009,2048 | Text(lesson.kind), Text(message.kind) raw wire kinds (note, handoff, status) | b | Label table: "Note", "Handoff", "Status".
H8. S/HomeStuckSessionsPanel.swift:113,136 | help "Auto-continue this owned session (bounded + killable via `commandem kill`)"; flash "Couldn't nudge X (see `commandem stalled`)." | a,e | "Ask the agent to carry on. You can stop it at any time." / "Could not nudge X." button "Show stalled chats".
H9. S/HomeFleetNodes.swift:106 | Text(item.reason) (Go fleet reason string) | b | UNVERIFIED content; route through the copy table. "node" in headings becomes "Outpost".
H10. S/HomeClassicWidgets.swift:65 | "Window: \(w.type.replacingOccurrences(of: "_", with: " "))" (five_hour, seven_day) | b | "Resets every 5 hours" / "Weekly limit" via humanRateWindow (S/ChatPrefs.swift:1149), whose default branch at :1155 has the same underscore trick.
H11. S/ActiveNowSection.swift:119 | ActiveNow.actionLabel(item.action) | b | UNVERIFIED mapping completeness; assert the label table covers every action kind.
H12. S/ActivityDetailView.swift:78 | "Full run receipts are in the queue's Receipts view (`commandem queue --receipts`)." | a | "See every finished run in Runs." button "Open Runs".
H13. S/FleetArea.swift:291-292 | "Fix: commandem fleet add X URL --token-file F to re-register with a fresh token, or commandem fleet rm X if it's stale." | a | "Outpost X is rejecting this Mac's token." buttons "Reconnect" and "Remove Outpost". Copy command in Details.
H14. S/FleetRows.swift:206 | "Stop asking for exactly this pattern (writes policy, revisit with commandem policy)" | a | "Always allow this exact command. You can undo this in Settings, Guardrails."
H15. S/SidebarActivity.swift:306 | "commandem \(args.first) failed" | c | "That did not work." plus the action's own name; raw output under Details.
H16. S/SidebarActivity.swift:149 and S/CommandemDiff.swift:1025 | Text(file.status) raw git letters (M, A, D, ??) | b | Keep the letter as a badge; add accessibility label and tooltip "Modified", "Added", "Deleted", "New".

### Chat
C1. internal/agents/acpengine.go:602, codexapproval.go:589, museengine.go:754 | notice "A standing allowance of a guardrail command is a disclosed policy lift, not a grant: use `commandem policy add unsafe_allow ...`" | a,e | "This command is on the never-run list, so it cannot be always-allowed from here." button "Open Guardrails".
C2. internal/agents/agentproxy.go:463 | "Showing a bounded tail of the local session. The complete record stays in the commandem support directory." | e | "Showing the most recent part of this chat. The full history is saved on this Mac."
C3. internal/agents/agentproxy.go:376,412,432,452 | "Codex transcript could not be loaded locally. Your next message will still resume the saved thread; any resume failure will be reported." / "...starts from the saved id..." | e | "Earlier messages could not be shown. Your next message still continues the same chat."
C4. S/ChatCapacityError.swift:66 | "...retried once with its invisible resume context trimmed. Start a new chat to continue, or open this session in `commandem sessions --view`..." | a,e | "This chat is too long to continue. Start a new chat, or open the old one to read it." buttons "New chat", "Open history".
C5. S/CommandemChat.swift:2604 | "Connecting... (resolving the commandem binary)" | e | "Connecting..."
C6. S/CommandemChat.swift:2824,4384,4506; S/CommandemStream.swift:209; S/CommandemExec.swift:205; S/CommandemShell.swift:101; S/CommandemLog.swift:57 | "chat spawn failed: \(error.localizedDescription)", "send failed: ...", "spawn failed: ...", "log spawn failed: ..." | c | "Could not start the chat." / "Your message was not sent." button "Try again"; system error under Details.
C7. S/CommandemStream.swift:168; S/WebServerSupervisor.swift:277; S/ChatTransportAdoption.swift:141; S/CommandemLog.swift:35; S/CommandemExec.swift:263; S/MissionLaunch.swift:483; S/AgentPersonaSettings.swift:197 | "commandem binary not found in ~/go/bin, /usr/local/bin, or /opt/homebrew/bin." / "commandem path not resolved yet." (7 sites) | e | One shared string: "Commandem's command line tool was not found." button "Show how to install". Paths under Details.
C8. S/CommandemStream.swift:328,397,440 | "commandem stream exited without output (\(code)); retrying", "stream is schema v\(n); this app was built ...", "snapshot: dropped N malformed project(s) (schema drift?)" (routed to lastError) | c | "Reconnecting..." / "The app and the command line tool are different versions. Update both." / "N projects could not be read." UNVERIFIED which of these reach a view rather than only the log.
C9. S/CommandemChatPane.swift:2569,2585,2605 | "Could not create workbench: \(result.combined)", "Could not sync workbench: ...", "Workbench land failed: ..." and on success the raw CLI output as the notice | c | Plain sentence plus "Details" disclosure; success "Landed on main."
C10. S/ChatComposerViews.swift:868 | "Exact % captured X — commandem only sees turns it drives..." | e | "Updated X. Only chats run through Commandem are counted." (also an em dash)
C11. S/ChatAutomaticReason.swift:31,39 | "⟳ commandem automatic v1: " prefix on automatic turns | b | UNVERIFIED whether shown or a wire marker stripped before display. If shown: "Sent automatically:".
C12. S/AnnounceWatch.swift:149,154 and S/OperatorNoteCard.swift:120,123 | "(To reply to @X only: commandem announce --to @X --yes -- ... \"<your reply>\"; its current lane address is ...)" | a | This text is addressed to the AGENT and is correct there. In the card the owner sees, hide it behind "Reply instructions sent to the agent".
C13. S/AgentPlanCard.swift:80,135 | "... plan continues (N more characters). Use Copy plan or `commandem queue --run` for the rest." / "Couldn't load this run's plan. `commandem queue --run X` shows it." | a | "The plan is longer than shown." button "Show full plan". / "Could not load this plan." button "Try again".
C14. S/ChatHeaderTelemetry.swift:310 | Text(snapshot.state) | b | UNVERIFIED value set; route through the label table.
C15. S/ContinuationPrompt.swift:91 | "exit code 1" | e | Agent-facing prompt text; allow-list, not UI.

### Runs, Monitor, Fleet panes
R1. S/RunnerDialog.swift:68 | "Runner loop: not recorded by queue or status (they list runs, not the runner process), so an idle runner and no runner look the same." [review] | f | One state line: "Runner: not started from this app" / "Running, 0 of 3 busy". Needs a Go-side runner liveness fact (a pid file or lock probe) to be honest.
R2. S/RunnerDialog.swift:203,259 | raw status and last-output text (the queue JSON dump) in a scroll box [review] | b | Remove. Counts only: "2 queued, 1 waiting for approval". "Show raw output" disclosure for debugging.
R3. S/RunnerDialog.swift:146 | "The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in." [review] | e | "The runner works through queued tasks while you are away. It only writes plans unless you turn on Let it make changes."
R4. S/RunnerDialog.swift:217 | "Auto-execute (write permission)" | e | Switch "Let it make changes" with the line "Approved and new tasks run without asking. Agents still cannot push or publish."
R5. S/RunnerDialog.swift:252,335,50 | "Install launchd", "Runner launchd agent installed", "Installs a login launchd agent ... Remove it with `commandem runner --uninstall`." [review] | e,a | "Start at login", "The runner will start when you log in.", and a matching "Stop starting at login" button.
R6. S/RunnerDialog.swift:226 | "...requested Commandem workers. CLI ceiling and account limits may reduce concurre..." | e | "How many agents may work at once. Your accounts' limits may lower this."
R7. S/ReceiptsView.swift:90 and S/WeekView.swift:889 | "Receipt-backed provider, Profile, model, effort, token, cost, and outcome reporting." / "Receipt-backed completions from the last 7 days" [review] | e | "What each finished run used and how it ended." / "Runs finished in the last 7 days".
R8. S/ReceiptsView.swift:622,639,650-660 | Text(r.kind), Text(r.timestamp) raw, "provider=X · profile=Y · model=Z · effort=E", "provider/Profile/model/effort unknown (legacy receipt)" [review] | b,d | "Codex, gpt-6, medium effort, Work account" as plain text; shared time formatter; "Older run. Settings were not recorded."
R9. S/MonitorDialog.swift:567 | "Cause unknown. Deterministic rule: \(rule). Shared identity relates N signals but does not prove a mechanism." [review] | e | "Cause not known. 2 other signals share the same source, which may or may not be related."
R10. S/SignalsDoc.swift:44,49,51,112 and S/MonitorDialog.swift:520,610 | row head "\(severity) · \(kind) · \(state)" from wire values ("upsert"), "\(project) · \(observedAt)" raw RFC3339, evidence id "capacity:2d98dfeb7945dcf0", link "Open canonical source" [review] | b,d | Head "Warning, capacity"; drop state when it is "upsert"; time "2 min ago"; link "Open" (or "Open in Usage"); source id only under Details.
R11. S/MonitorDialog.swift:529,543,551,571,697 | "\(gate.contractID) · \(gate.status)", "\(check.checkID) · \(status) · N ms", "Protected \(kind) · \(path) · \(status)", Text(ref.id) | b,d | Check name plus "Passed in 1.2 s"; ids in tooltip or Copy.
R12. S/MonitorDialog.swift:824 | "commandem observe --json failed or returned an incompatible snapshot. Existing signals remain visible when available." | c | "Could not refresh. Showing the last results." button "Try again". Same template for S/HealthDialog.swift:249, S/DependenciesSettingsPane.swift:136, S/AgentInstallWizard.swift:120.
R13. S/MonitorDialog.swift:877 | "Result: retry --run X --account Y" | a | "Queued a retry on the Y account."
R14. S/MonitorActions.swift:97 | "Stop only this run. This does not engage the fleet-wide kill sentinel." | e | "Stop only this run. Other runs keep going."
R15. S/AutomationsView.swift:255,300,382,397 | shortRevision() of "sha256:8565..." in the header and on every row; "\(kind.uppercased()) · \(arming_state.uppercased()) · \(revision)" ("MANUAL ARM"); history "\(evaluated_at) · \(revision) · \(permission)" [review] | b,d | Remove hashes from text ("Copy version id" in a menu). "Manual. You start it." / "On. Starts at login." History "Nov 12, 12:42 PM, sent a notification".
R16. S/AutomationsView.swift:282,289,351-357,369,381 | "\(trigger) → \(effect.kind)", arming raw, rows "Fallback (not automatic)", "Authority", "Next evaluation: event-driven", GroupBox "Exact-revision history", "\(project ?? "fleet") · \(status) · \(effect)" [review] | e,b | "When checks fail, notify me". "If it cannot run", "May do", "Runs when the event happens", "History".
R17. S/AutomationsView.swift:213,223 | "This performs only the declared X effect. Plan staging remains plan-only and quota-gated." / "Arming persists the reviewed watcher across login. It retains the closed notify, Slack, and stage-plan-only authority shown here." | e | "This will X once, now." / "This rule will keep running after you log in. It can notify you, post to Slack, or queue a plan. It cannot run agents."
R18. S/SwarmLiveDoc.swift:97-108 and S/SwarmListDoc.swift:90 | text link runs "Open run · Steer · Budget · Kill"; counts "%d✓ %d✗ %d… %d☠" [review] | a,d | Row buttons (or a trailing "..." menu) Open, Message, Limits, Stop. Counts "3 done, 1 failed, 2 running, 0 stopped".
R19. S/SwarmListDoc.swift:52-53,63 | "job -- give `conduct`, `orchestrate --goal`, or `recipe run --execute` a --name to start one, or run a saved template with `swarm run <template> --execute`." / "... N older swarm(s) not shown (row budget N; pass --all to the CLI for the rest)." | a | "No Squadrons yet. Start one from the Bridge." button "New Squadron". / "N older Squadrons hidden." button "Show all".
R20. S/SwarmLiveView.swift:142 | "Save this swarm's report as Markdown (`swarm report --md`)." | a | "Save this Squadron's report as a Markdown file."
R21. internal/worktree/worktree.go:48,78 shown at S/BranchReviewDialog.swift:186 and S/ChangeReviewCard.swift:193 | branch "polaris/autopilot-Textem-20261104-164100-3340" as the row's second line [review] | g,b | New branches "commandem/..."; keep recognising "polaris/" on read. Row shows "Autopilot run, Nov 4, 4:41 PM"; branch name in tooltip and Copy.
R22. S/BranchReviewDialog.swift:229 | Text(rv.reason) | b | UNVERIFIED content; copy table.
R23. S/CommandemPanes.swift:879,894 | button "Export IDs"; Text(s.id) session UUID as the detail header [review] | b | "Copy session IDs" in a "..." menu. Header shows the session's first prompt and date; id behind Copy.
R24. S/CommandemPanes.swift:170,200 and S/MessagingHistory.swift:51,108 | event and stage names with underscores replaced ("check transition", "\(e.id) · \(link_status)") | b | Label tables.
R25. S/ImportedArchiveBrowserSheet.swift:239 | "\(index): \(archiveID.prefix(12)) · \(state)" | b | Archive name and date; id in tooltip.
R26. S/SharedPermissionsView.swift:39 | "\(action.kind): \(action.resource)" monospace | b | Acceptable as the exact grant, but give it a plain lead line ("May run: git push") and keep the exact pattern below.
R27. S/GitRollupDialog.swift:187; S/TagReleaseSheet.swift:38,80,89,97; S/ConflictResolveSheet.swift:50,148,174,236,245 | "Push failed for X: \(res.combined.suffix(160))", "git tag failed: ...", "merge --abort FAILED: ... -- the working tree may still be mid-merge.", "Runs `gh release create` after tagging." | c,a | Sentence plus Details: "Could not push X." / "Could not create the tag." / "Could not cancel the merge. The project may still be mid-merge." / "Also publish a GitHub release".
R28. S/ControlPane.swift:145,487,716,720 | "Deploys by environment (X). Use the CLI: commandem deploy X --env <name>"; "This runs: commandem ..."; labels "claude --model", "claude --effort" | a,e | Environment picker plus "Deploy". "This runs:" is a fair confirmation of a user-defined command; keep. Labels "Model", "Effort".
R29. S/ControlPane.swift:780 | "...Requires gemini CLI or GOOGLE_AI_STUDIO_API_KEY..." | e | "Needs Gemini CLI or a Google AI Studio key." link "Set up".
R30. S/ChangeReviewCard.swift:264 | "Routes the structured review to the strongest available model (--model auto --execute). Spends tokens; results cache per change set." | e | "Review with the strongest model you have. This uses quota. Results are kept until the changes change."

### Plan (Roadmap, Missions, Operations, Launch, Debrief)
P1. S/RoadmapBoardView.swift:810 | banner "Comment counts are updating." [review] | f | Remove; a count that is loading needs no banner.
P2. S/RoadmapBoardView.swift:532 | "Each mission becomes a plan-only queued run (kind=enqueue, --mode plan). Nothing executes until you start the runner." | e | "Each Mission is queued to be planned. Nothing runs until you start the runner."
P3. S/RoadmapBoardView.swift:1552 | Text(node.mission.ref) monospace ("Project@m-ab12cd34") | b | Mission title; ref in tooltip.
P4. S/RoadmapBoardView.swift:2041; S/RoadmapView.swift:4935; S/MissionLaunch.swift:753,765; S/PlanMissionsDocument.swift:303; S/RoadmapBoardView.swift:3468 | "This Mission has no durable id yet, so it cannot be launched" (6 sites) | e | "This Mission was written by an older version and cannot be launched yet." button "Update roadmap file".
P5. S/RoadmapBoardView.swift:3350,3353 | field.rawValue with underscores replaced and capitalised; review.state.rawValue.uppercased() | b | Label tables ("Planned start", "Changed", "Conflict").
P6. S/RoadmapBoardView.swift:3481 | "PR reviews omitted from Plan; use commandem inbox to request PR reviews." | a | "Pull requests are not shown here." button "Open Inbox".
P7. S/RoadmapBoardView.swift:723,2143,2204,2238,2280 | scenario save and load failures with error.localizedDescription | c | "Could not save this scenario." plus Details.
P8. S/RoadmapView.swift:2192 | "A roadmap lives in the project's commandem.toml. Run `commandem init` in the project to start one." | a | "This project has no roadmap yet." button "Start a roadmap".
P9. S/RoadmapView.swift:4053 | "Mission N: edit via `commandem roadmap --set N`" | a | Remove; the row is editable in place. If it is not, that is the bug.
P10. S/RoadmapView.swift:4163,4170 | field "YYYY-MM-DD"; "Use a real date in YYYY-MM-DD format." | d | Date picker.
P11. S/RoadmapView.swift:5361 | failure text built from error.localizedDescription.prefix(180) | c | Sentence plus Details.
P12. S/PlanMutation.swift:149,201 | "X: Y update failed; `<argv>` said: <stderr>. The previous value was restored." / "refusing to write by position. Rewrite the manifest with a current commandem to assign ids" | c | "Could not change the Y of X. Nothing was changed." plus Details. / as P4.
P13. S/CommandemGate.swift:262,265,406,460,480,490 | "Failure · fail closed", "Preflight · \(status) · \(ago)", Text(contract.revision), "\(check.kind.uppercased()) · \(check.id)", "\(input.kind) · \(path ?? revision ?? sha256)" | b,e | "If a check cannot run: treat as failed". "Last tested 5 min ago: passed". Check names; ids and hashes behind Copy.
P14. S/CommandemGate.swift:278 | "Needs review. Open the project-owned contract, review its checks and protections, then mark provenance reviewed before preflight." | e | "Read the checks, then mark them reviewed. After that you can test them." buttons "Open checks", "Mark reviewed".
P15. S/CommandemOperationPlan.swift:55,128,224 and S/OperationPlanSheet.swift:50,52 | "Choose valid Missions and an absolute commandem path, then preview again."; "The CLI preview reply is unavailable or incompatible. Update commandem, then inspect op plan --json before trying again. No Save draft was requested."; "commandem op show X --json" | c,a | "Could not build the preview. Nothing was saved." button "Try again"; "Copy command" for the op commands.
P16. S/MissionLaunch.swift:353,356,500,785,813,821,822 | "This card understands launch contract version N; this commandem sent M."; "This commandem build doesn't report whether a launch is allowed..."; "commandem says this cannot be launched, and did not say why."; "(commandem printed nothing)"; "Check the queue (commandem queue) before launching again." | c,e | One sentence family: "The app and the command line tool are different versions. Update both." / "This cannot be launched. No reason was given." / "Check Runs before launching again." button "Open Runs".
P17. S/MissionLaunchSheet.swift:128,231 | Text(t.status); "Blank lets commandem decide. commandem refuses a budget cap for an agent whose cost it does not track. Turn caps are not available for a queued launch." | b,e | "Leave blank for the default. A spending limit only works for agents whose cost is reported."
P18. internal/launch/limits.go:118,170,176,185,187,191,213,245 and done.go:63 (rendered as limit notes on the launch card) | notes containing "--sandbox", "acceptEdits, not bypassPermissions", "--worktree", "(git -C, sh -c)", "--max-turns", "--max-budget-usd", "Use --via enqueue to bind it." | e,a | Two fields per limit: plain (one sentence, no flags) and detail (today's text). Card shows plain; "Why" discloses detail. done.go already has a Plain field; extend that precedent to limits.
P19. internal/debrief/debrief.go:363,467,484,488,1175 and S/DebriefDoc.swift:255 | "the --until goal command exited 0...", "browser check (--verify-url)", "Checked by the run's --until goal command, not an outcome gate" | e | "The run's own finish test passed. That is not a check written for this Mission." Flag names in the Details disclosure.
P20. S/DebriefDoc.swift:455,461,475 | "...check that commandem is responding."; "This commandem build has no Debrief command. Update commandem and retry."; "...newer than this build understands (schema N)..." | e | "The Debrief did not load. Try again." / "Update Commandem to see Debriefs." / "This Debrief was written by a newer version. Some facts may be missing."
P21. S/PlanningSyncPanel.swift:36,91,116,202 | "Planning Sync contract mismatch: \(error)"; "Choose a schema-1 Planning preview JSON under 2 MiB. Authored source identity and revision must match the preview."; Text(summary.state.rawValue); item.action.rawValue.capitalized | c,b | "This file is not a planning preview Commandem can read." Label tables.
P22. S/WeekView.swift (3 raw-output sites) | CLI output into status text | c | Sentence plus Details.
P23. cmd/commandem/roadmap.go:1084,1096 | "Every Campaign is done. Decide the next outcome, or archive the roadmap." / "All Missions for X are done -- mark the Campaign done, or add the remaining work." | e | Fine apart from the " -- "; replace with a period.

### Health, Brief, Config, Discover
D1. S/HealthDialog.swift:215-229 vs internal/health/health.go:1131 | label map keys "commandem_manifest" but Go emits "polaris_manifest", so the row shows the raw id; the mapped label itself is "polaris.toml". Unmapped and shown raw: claudemd_quality, memory_capture_hook, research_reproducibility, roadmap_current, roadmap_push_binding, ticket_stamp_hook | g,b | Label every check: "Project file", "Roadmap names current work", "Instructions quality", "Lesson capture on commit", "Roadmap check on push", "Ticket stamp on commit", "Reproducible research". Guard: a test that every Go check name has a label (contract file, section 4).
D2. internal/health/health.go:393,602,613,619,705,836,848,1140,1174,1221 and hooks.go:107,111,116,175,271,277 rendered at S/HealthDialog.swift:174 | FixHint "run `commandem health --apply --check X`", "seed one: `commandem roadmap <p> --add ...` (or health --apply)", "mark what you're on: `commandem roadmap <p> --set N --status now`..." under a row that already has a Fix button | a | App: hide the hint when the check is fixable (the Fix button is the hint); otherwise show a plain fix_plain field. CLI keeps FixHint.
D3. internal/health/health.go:537,1315,1354,1578 | messages "brief directives current; recorded lessons differ (refresh explicitly with commandem brief --apply)", "commandem.toml scaffolded (edit it, then `commandem add .`)", "seeded a starter [[mission]] (edit via `commandem roadmap`)" | a,e | "Standing instructions are current. Your recorded lessons have changed." button "Refresh". / "Created the project file." / "Added a starter Mission."
D4. S/BriefDialog.swift:69,127,145,164,174 | button "Dry-run (commandem brief)"; template "...by `commandem brief --apply`"; "write failed: ..."; "brief --apply exited N" [review] | a,c | Button "Preview changes". "Could not save." / "Could not apply the instructions." plus Details.
D5. S/DirectivesSettingsPane.swift:117,139,159,288 | "...Configure the same set from the CLI with `commandem onboard`."; "Runs `commandem brief --apply`: ..."; "Could not load directives (\(stderr or "bad JSON"))." | a,c | Drop the CLI sentence. "Writes these rules into every project's CLAUDE.md. Your own text there is kept." / "Could not load the rules."
D6. S/CommandemPanes.swift:631,683,765; S/CommandemWindow.swift:3925,3967; S/LocateProjectSheet.swift:81 | "Save polaris.toml, then `commandem add` to re-sync the registry."; "CLAUDE.md, .claude/settings*, .mcp.json, polaris.toml; polaris.toml is editable in-window."; "Saved polaris.toml for X"; "...also set them in polaris.toml."; "The in-repo polaris.toml is kept..." | g,a | "commandem.toml" everywhere (LocateProjectSheet's "(or legacy polaris.toml)" is the one correct use). Save should re-register itself: "Saved. The project list is updated."
D7. S/CommandemPanes.swift:740,749,759; S/AddProjectDialog.swift:134,141,160,168; S/CommandemFiles.swift:46,891; S/SidebarFileBrowser.swift:570 | "write failed: ...", "commandem add failed: \(r.combined)", "scaffold failed: ...", "read failed: ...", "Save failed: ..." | c | "Could not save the file." / "Could not add this project." plus Details.
D8. S/CommandemFiles.swift:1305,1312,1327,1335 | "Couldn't open in VS Code — install the `code` command (VS Code → Shell Command: Install 'code' in PATH)." | e | "Could not open VS Code. In VS Code, run Shell Command: Install 'code' command in PATH." (em dash and backticks out)
D9. S/DiscoverView.swift:242,276,278,279,325,606,733,932 | "...or run your own with `commandem registry serve`."; "Search the registry, or `commandem recipe publish` to contribute one." (3 variants); "Import one with `commandem recipe import <file>.md`..."; "The catalog is empty. `commandem mcp catalog` lists what's available."; "Installed recipe X. Run it: commandem recipe run X <project>"; "Installed plugin X. Run it: commandem X" | a | Buttons "Publish...", "Import...", "Run recipe...". "Installed X." action "Run".
D10. S/DiscoverView.swift:439,502,545,627,809 | Text(p.slug) as the card title; Text(s.category); "sha256 \(hash)" | b | Display name as title, slug as secondary; hash under "Verify".
D11. S/GuidedNewDialog.swift:415,986,235,882 | "Review and approve the build task from Command Center (or `commandem queue`)."; "run `commandem recipe show X` for the full quality bar."; Text(b.category.rawValue); slug de-hyphenated | a,b | "Review and approve the build task on the Bridge." button "Open". "Show the full checklist".
D12. S/ImagePaneView.swift:126 | "Analyze this image with Claude (commandem analyze; spends quota)" | e | "Analyze this image with Claude. This uses quota."
D13. S/SaturatePanel.swift:55 | "Plan-only: staged to the queue for review. Nothing runs until you start `commandem runner`. Sizing is a flat-plan heuristic, not an invoice." | a,e | "These are queued as plans for you to review. Nothing runs until you start the runner. The sizes are estimates."
D14. S/UsageTokens.swift:346,428 | "COMMANDEM_USAGE_TOKENS_JSON did not decode."; "The installed commandem is older than this app (it lacks tokens --archive-only). Update the command line, then reload." | c | "Could not read usage." / "Update Commandem's command line tool, then reload."
D15. S/AllSessionsGraphView.swift:451; S/MatrixBridgePreview.swift:133,509; S/PrivacyPreflight.swift:164; S/UsageWidget.swift:28; S/AgentAccountProfiles.swift:126; S/CollaborationAdaptersPanel.swift:188,342,343,375,377; S/CollaborationDestinationSetupSheet.swift:237,276; S/CollaborationDestinationRemovalSheet.swift:154; S/RolesSettings.swift:237; S/SpeechPlaybackSettings.swift:266 | reason codes and states shown with underscores swapped for spaces, or raw (index_reason, exclusion codes, evidence, watcher.id, "Review: \(plan.id)") | b | Label tables; ids behind Copy. The 24 replacingOccurrences(of: "_") sites are one mechanical batch.
D16. S/AgentBuilderSheet.swift:506,1032-1033,66 | "Tap an existing agent to inspect its raw definition or compile preview below."; "To actually create this agent, run `commandem agents X --export Y --to managed-agents --deploy --execute` from the terminal."; Text(template.engine) | a,e | "Select an agent to see its files." / button "Create on Anthropic..." with a confirm, or "Copy command" if it must stay terminal-only.
D17. S/AgentBuilderEditorView.swift:70,105 | placeholders "Used when no model id is set", "Cron, e.g. 0 9 * * 1 (stages a run, never starts one)" [review] | e | Placeholder "e.g. reviewer"; help below the field. Schedule becomes a picker ("Every Monday at 9:00") with "Custom..." for cron; help "Queues a run for your approval. It never starts one."
D18. S/AgentBuilderImport.swift:129 | "The CLI does not yet explain what is lost for this field. Filed as a follow-up." | f | "This setting may not carry over."
D19. S/AgentBuilderCompileView.swift:296 and S/AgentBuilderModel.swift:1009 | "These files have no commandem marker, meaning they were written by hand..." | e | "These files were written by hand, so Commandem left them alone."
D20. S/AgentModelPreferences.swift:613 | "...configure the server URL and measured tier with commandem model." | a | "...Set the server address in Settings, Local models."

### Settings
E-SET-1. S/SettingsWindow.swift:883 | "Setting the environment variable COMMANDEM_SIMPLE_LAYOUT=1 forces this on." [review] | e | Remove.
E-SET-2. S/SettingsWindow.swift:881 | "...Use this if the window freezes. Restart to apply everywhere." [review] | e | "Shows one pane at a time. Takes full effect after a restart."
E-SET-3. S/SettingsWindow.swift:824 and S/CommandemWindow.swift:3319 | "Current sidebar (names and status)" [review] | e | "Full sidebar".
E-SET-4. S/SettingsWindow.swift:1000 | "The file is settings.toml. From a terminal: commandem prefs --edit" | a | Keep "Open settings file"; drop the sentence.
E-SET-5. S/SettingsWindow.swift:1025 | "The recipe registry that Discover browses and `recipe search/install` use. Run your own with `commandem registry serve`." | a | "Where Discover looks for recipes."
E-SET-6. S/SettingsWindow.swift:1506,1518,1530 | "commandem " + args; placeholder "commandem args, e.g. check {project}"; "Argv for the commandem CLI only; {project} becomes the selected project." | e | This is a power feature that is about commands; keep the commands, fix "Argv": "Arguments for the commandem command. {project} is replaced with the selected project."
E-SET-7. S/SettingsWindow.swift:1330 | "Add commandem tools (status / search / recall / open / activity / roadmap) and your recipes to Claude Desktop over MCP." | e | "Let Claude Desktop see your projects, search them and use your recipes."
E-SET-8. S/AutoContinueSettings.swift:131 | "These configure the periodic status ping + completion follow-up (roadmap Mission 322). The app-wide watcher that fires them is not shipped yet -- the cadence + detail you set here take effect when it lands." | f | Hide the section until it works. This is the same defect class as the auto-detach row removed today.
E-SET-9. S/AutoContinueSettings.swift:95 | "...a PASS that subverted the verifier (os.Exit / edited test / t.Skip) is rejected and fed back. Runs always seed cross-project memory, isolate in a throwaway worktree..." | e | "If a run passes its check by cheating (skipping or editing the test), the pass is rejected. Every run works in its own copy of the repo."
E-SET-10. S/CapBrokerSettings.swift:33 | "Let an unattended run reach a hard-floor command (push, cloud CLIs, ssh) through a live human approval at spawn -- the wall stays whole, this is a door beside it. Enroll a factor here, then authorize commands with `commandem autop..." | e,a | "Let a run use a blocked command (push, cloud tools, ssh) after you approve it with Touch ID or a passphrase when the run starts."
E-SET-11. S/PolicySettingsPane.swift:414,427,611 | "...Written to policy.toml (unsafe_allow) and named on stderr at every run start — never silent."; "...a banner while off + stderr at every run start..."; "Could not load the policy (\(stderr or "bad JSON"))." | e,c | "Agents will be able to run it without asking. Every run says so when it starts." / "Could not load your guardrails."
E-SET-12. S/PairingSettings.swift:170,172,196,205 | "...The web server must be running (`commandem web --token-file ... --allow-dispatch`)."; "Couldn't arm pairing: \(r.output)"; "Failed to revoke X: \(r.output)" | a,c | "Turn on Remote access first." button "Turn on". "Could not start pairing." plus Details.
E-SET-13. S/BackupExportSettings.swift:24,56,75 | "To restore, run in a terminal: commandem backup --restore <file>" | a | Button "Restore from backup..." with the typed confirmation the CLI already requires.
E-SET-14. S/LimitSettings.swift:57 | "...The effective rule is pinned before launch and shown by `commandem limits`." | a | "...The limit that applies is fixed when a run starts."
E-SET-15. S/NotificationPreferences.swift:409 | "...`commandem prefs interrupts all` restores a banner for every type..." | a | "To get a banner for everything, turn on Interrupt for all types." as a switch in this pane.
E-SET-16. S/RolesSettings.swift:62 | "In commandem chats and autopilot, the super agent delegates file edits to the worker role. Plan mode is exempt. Existing worker subagents are resumed when possible." | e | "In chats and runs, the lead agent hands file edits to the Worker role, except in Plan mode."
E-SET-17. S/GestureBindingSettings.swift:107 and S/DesktopExtraButtonSettings.swift:24 | "\(action.family.rawValue): \(action.id)"; button.rawValue.capitalized | b | action.title, which exists at :30 of the same file.
E-SET-18. S/SettingsWindow.swift:984 and S/CommandemApp.swift:1683 | loginItemError = error.localizedDescription | c | "Could not change Start at login." plus Details.
E-SET-19. S/SettingsWindow.swift:75 vs :67 | help text now agrees with the control (fixed in e5d8e5ff3), but the code comment at S/CommandemWindow.swift:6379 still says "Roadmap by default" | - | No UI change; noted so nobody re-reports it.

### Window chrome, menus, misc
M1. S/ChromeContextMenus.swift:42 | menu item "Worktree" | e | "Workbench" (the product's own word).
M2. S/CommandemWindow.swift:3427,4539,4564,5142,5175,5456,5473,5484 | model.flash(error.localizedDescription) with no lead sentence (8 sites) | c | Every flash starts with what failed in the owner's words; system text after it or under Details.
M3. S/CommandemApp.swift:1232; S/FileLinkOpen.swift:199,234; S/SwarmLiveView.swift:248; S/ChatTranscriptViews.swift:2267; S/CommandemWindow.swift:5249 | "X: \(error.localizedDescription)" flashes | c | Already have a lead sentence; acceptable. Low priority; just route through the shared error helper.
M4. S/CommandemDiff.swift:415 | "git diff failed: exit \(code)" or errorSummary(r.combined) | c | "Could not read the changes." plus Details.
M5. S/CommandemSearch.swift:170 | "JSON decode: \(error.localizedDescription)" | c | "Search results could not be read."
M6. S/SessionGraphView.swift:276 | "Couldn't parse the Matrix: \(error)" | c | "Could not load the Matrix."
M7. S/VoiceInput.swift:183,220,246,722 and S/MicSettings.swift:145,181 | raw speech errors; "commandem " + arguments shown for a voice command | c,a | "The microphone is not available." / show the command's title, with the command line as secondary text.
M8. S/NextWaiting.swift:204 (context: "inbox --next") | decode context string | - | Log only; allow-list.
M9. S/HelpView.swift:36-194 | the in-app help is a CLI reference (16 command lines; "The CLI is the product; this window is a view of it") | e | Allow-listed file: commands belong here, in code blocks. But the opening paragraph contradicts the owner's 2026-11-06 "chat is the main function" decision and has an em dash. Rewrite the prose, keep the command blocks.

## 3. Class (d) as a whole: times, durations, numbers

- 61 functions in 48 files turn a date or duration into a String (grep: func ...ago|age|stamp|when|elapsed|duration|since|time|date...-> String). 65 files construct a DateFormatter, RelativeDateTimeFormatter or call .formatted. There is no shared formatter.
- Raw RFC3339 reaches Text at: S/AgentsDialog.swift:257; S/ReceiptsView.swift:639; S/SignalsDoc.swift:49; S/AutomationsView.swift:382 and :353 (next_evaluation). [review] also saw "2026-10-30T03:35" in the Sessions list (S/CommandemPanes.swift, exact line not pinned).
- Durations as raw units: S/MonitorDialog.swift:543 "\(durationMS) ms".
- "(s)" plurals: Go internal/rules/rules.go:828, internal/agents/reseed.go:95,163, cmd/commandem/inbox.go:901, internal/projectdashboard/collect.go:153, internal/triggers/triggers.go:605; Swift S/SwarmListDoc.swift:63, S/CommandemStream.swift:440.

## 4. Mechanism to stop recurrence

### 4.1 One copy contract: contract/copy.json
What exists today:
- contract/vocab.json pins the wire VALUES (phases, buckets, inbox_kinds, suggestion_action_kinds) with a Go test and a Swift test. contract/agent_display.json pins id -> label for agents, also tested both sides. That second file is the precedent.
- web/src/format/labels.ts (432 lines) already maps attention reason, run phase, inbox kind, Mission status and inbox actions to sentences, and its test asserts no output contains a backtick or starts with "commandem ". Its own comment says it is "Kept in sync by inspection, not codegen".
- Swift has no equivalent. It has scattered partial maps (HealthDialog.checkLabel, humanRateWindow, receiptDisplayLabel, RolesSettings.humanBinding, AgentBuilderModel.plainLanguageError) and 24 underscore-to-space fallbacks.
So the same wire value is worded three ways (CLI sentence, web label, Swift ad hoc). Proposal:
- contract/copy.json with tables: attention_reasons {code: {sentence, action_label}}, agent_phases, inbox_kinds, stop_reasons, health_checks {name: {label, fix_plain}}, signal_kinds, suggestion_action_kinds {kind: label}, chat_notice_kinds.
- Go test: every code in the matching vocab set has an entry, no entry contains a backtick, " --", "commandem " or U+2014.
- Swift: WireCopy.swift loads the same JSON (bundle resource, like agent_display.json) and a WireCopyTests asserts coverage against WireVocab. Web: labels.ts imports the JSON instead of its literal maps.
- Proposed sentences for attention_reasons (owner to approve wording): approvals "A tool is waiting for your answer" [Open chat]; stalled "The agent went quiet mid-task" [Nudge]; idle-after-reply "The agent finished its reply and nothing has happened since" [Nudge]; monitor-down "A monitored site is down" [Show history]; vuln-critical "A serious dependency vulnerability was found" [Show]; codescan-high-severity "A serious code issue was found" [Show]; links "Some links are broken" [Show]; budget-exceeded "This project used its weekly token budget" [none]; agent-plan "A plan is ready for you" [Review plan]; killed "A run was stopped. Review what it changed" [Review]; review "Pull requests are waiting for your review" [Open]; error "Hit an error" [Open log]; failing-checks "Checks are failing: X, Y" [Run checks]; finished-run "A run finished" [Review]; workbench "Work in claude-1 is ready to land" [Land].

### 4.2 Go side: add codes beside sentences (additive, no schema bump)
- StreamProject: add attention_reason (already computed for the web row, types.go:65) so Swift stops deriving its own (T3).
- InboxItem: add err_kind for failed rows; action stays the argv it already is (section 6).
- health.Result: add fix_plain; roadmap --json: add next_action {kind, ref}; launch limits: add plain beside note (done.go's Plain is the precedent); ChatEvent notice: add notice_kind.

### 4.3 One time and duration formatter
Swift: enum Plain { static func when(_ iso: String) -> String; static func when(_ date: Date); static func duration(_ seconds: Double); static func count(_ n: Int, _ singular: String, _ plural: String) }.
Rules: under 1 min "just now"; under 1 h "12 min ago"; same day "3:39 PM"; this year "Nov 4, 3:39 PM"; else "Nov 4, 2025". Durations "45 s", "3 min", "1 h 20 min". Exact value always in .help(). Then a guard bans new DateFormatter( / RelativeDateTimeFormatter( / ISO8601DateFormatter( outside Plain.swift and the parse cache (65 files to migrate; allow-list the existing ones and burn down).

### 4.4 One error presenter
PlainError(lead: "Could not save the file.", detail: raw). Views render lead plus a "Details" disclosure with Copy. Guard bans assigning .combined / .stderr / .output / localizedDescription into an interpolated literal outside PlainError. Generalise AgentBuilderModel.plainLanguageError (S/AgentBuilderModel.swift:1018), which already does this for one screen.

### 4.5 Guard test: PlainWordsGuardTests (same lexer as AgentCopyGuardTests)
Scope: string literals in Sources that are either passed directly to a UI constructor (Text, Label, Button, TextField, Section, Menu, Toggle, Picker, help, accessibilityLabel, title:, message:, flash) or are prose (two or more words). Skip literals whose statement is a log call (NSLog, print, fputs, log, trace, record). Skip files: Snapshot.swift, LiveSnapshot.swift, LiveSoak.swift, *Fixture*, Seeded*, *Demo*, *Probe*, *Trace*, RenderWatch.swift, HelpView.swift.
Patterns (literal text, interpolations replaced by a marker):
- P1 backtick code span: `[^`\n]+`
- P2 binary plus verb: (?<![\w/.-])commandem [a-z][a-z-]+
- P3 flag: (?:^|[\s(\[`'"])--[a-z][a-z-]+
- P4 env var: \b[A-Z]{3,}_[A-Z0-9_]{3,}\b
- P5 internal term: \b(sentinel|launchd|launchctl|stderr|stdout|stdin|pid|sha256|argv|NDJSON|flock|upsert|exit code|schema drift)\b (case-insensitive)
- P6 legacy name: polaris (case-insensitive)
- P7 key=value with an interpolated value, direct UI only: \b[a-z_]+=<interp>
- P8 dash rule: U+2014, or " -- " used as a dash
- P9 developer note: not yet wired|next slice|not shipped yet|roadmap Mission \d+|\bphase \d+\b|Filed as a follow-up|not (yet )?built( yet)?
Source-line patterns (not literal-based):
- S1 (Text|Label|Button|help)\([^)]*\.rawValue
- S2 Text\((ident\.)+(phase|kind|status|state|mode|reason|origin|verdict|source|category|engine)\)
- S3 Text\((ident\.)+(id|runID|sha|hash|revision|digest|ref|slug|branch|path)\)
- S4 replacingOccurrences\(of: "[_-]", with: " "\)
- S5 "...\((ident)\.(combined|stderr|output|localizedDescription)..." assigned to error|notice|status|message|flash
Allow-list: (file, exact substring, reason) triples, as AgentCopyGuardTests does; an entry that no longer matches anything fails the test, so the list cannot rot. Include the self-test that file has (testGuardRejectsNewCopy...): feed one planted violation per pattern and assert it is caught, so the guard is seen red before it is trusted.
Land it with today's hits as the allow-list and a ratchet: the allow-list count may only go down.

What it flags TODAY (prototype run, /tmp/plain-words-scan/guard.py, f30ffea7f):
- P1 38 literals in 24 files; P2 92 in 53; P3 58 in 39; P4 3 in 3; P5 17 in 10; P6 6 in 3; P7 6 in 5; P9 2 in 2.
- P1-P7 and P9 together: 158 distinct literals in 77 files, 63 of them passed directly to a UI constructor.
- P8 (dashes): 138 literals in 61 files (124 not already counted above). This is the project's own "no em dashes in user-facing strings" rule, currently unenforced.
- S1 10; S2 22 plus 14 interpolated; S3 14; S4 24; S5 113 assignments (62 use localizedDescription).
- Known false positives in those counts: P2 matches agent-facing prompt text (AnnounceWatch, OperatorNoteCard, ContinuationPrompt) and "commandem path/binary" phrases; P7 matches three debug overlays (ProjectNewsRegion.swift:225, RoadmapView.swift:1703, AppKitTranscript.swift:1150) that are UNVERIFIED as release-visible; S2 and S3 include legitimate cases (file path in Files, slug as secondary text). Expect roughly 25 to 35 permanent allow-list entries.
Go side: internal/rules/vocab_lint_test.go already exists; extend the same idea to a test that no value in contract/copy.json and no *_plain / label field produced by rules, inbox, health, launch or debrief contains P1-P3.

## 5. Order of work and batch sizes

B0 (0.5 day, Go + Swift, unblocks the rest): add attention_reason to StreamProject; decode action.ref and action.label in Swift; fix the SuggestAction code-scan gap (T2) with the agreement test.
B1 (1 day): contract/copy.json plus WireCopy.swift plus tests; port web labels.ts to read it. About 60 table entries.
B2 (1 to 1.5 days): top 20 (T1-T20). About 45 Swift sites and 12 Go sites.
B3 (0.5 day): Plain time/duration/count formatter; migrate the 6 raw-timestamp sites and the "(s)" plurals now, the other 60 call sites later under the ratchet.
B4 (1 day): PlainError plus the 21 worst raw-error sites (C6, C9, D7, M2, R27); the remaining ~90 S5 sites by screen.
B5 (0.5 day): PlainWordsGuardTests with today's allow-list and the ratchet. Do this BEFORE B6-B9 so each later batch shrinks a number.
B6 Runs, Monitor, Fleet (R1-R30): 1.5 days. R1 needs a real runner liveness fact from Go; do not paper over it with copy.
B7 Plan, Launch, Debrief (P1-P23): 1.5 days, of which P18/P19 (plain fields in Go) is half.
B8 Health, Brief, Config, Discover, Builder (D1-D20): 1.5 days.
B9 Settings and chrome (E-SET-1..19, M1-M9): 1 day.
B10 dashes (P8, 138 literals): 0.5 day, mechanical, but each needs a human read because a dash usually marks a sentence that should be two.
B11 legacy naming in Go artefacts (worktree branch prefix, polaris-*.log names, polaris_manifest check id): 0.5 day plus a compatibility read path. Not owner-visible daily except the branch name (R21) and the health row (D1).
Total: about 11 to 12 working days for one builder. Sizes are estimates from site counts, not measured.

## 6. Go strings used by BOTH the CLI and the app, and how to split them

Principle: the CLI sentence may name a command; the wire carries a code plus a structured action; the app words it from contract/copy.json and draws a button. Never make the app parse or regex a CLI sentence.

| Go source | CLI use (keep) | App use today | Split |
|---|---|---|---|
| rules.Suggest (rules.go:741) | status prints the sentence with the command | rendered raw in 5 Swift places | Already half done: SuggestAction {kind, ref, label} is emitted on the stream and web. Missing: attention_reason on the stream; Swift ignoring ref/label; the code-scan branch. suggestion_text is today a byte copy of suggest (status.go:1382), so it does not help; make it the plain sentence or drop it. |
| InboxItem (contract/types.go:137) | inbox prints title/detail and "commandem <action>" | title/detail raw; action dispatched | Good shape already: kind, ref, action (argv without the binary name), url, node. Web derives button labels from kind and never shows action. Swift should do the same. Add err_kind; make Detail for failed rows a code plus raw. |
| nextitem (internal/nextitem) | "2 of 7: why" | toast | Already clean: reason plus reason_kind, and the command is deliberately kept out of Reason (nextitem.go:83). This is the model to copy. |
| health.Result.FixHint | prints the command | shown under a row that has a Fix button | Add fix_plain; app hides FixHint when fixable. |
| roadmapNextAction (roadmap.go:1078) | prints with the flag hint | Next card | Add next_action {kind: add_campaign|add_mission|finish|start, ref}. |
| cmdLog stderr (verbs.go:569) | multi-line diagnostic | Log pane body | Add a JSON status (no_log, reason) the pane reads; stderr stays for the terminal. |
| launch limits Note (internal/launch/limits.go) | full technical note | launch card | Add plain per limit; note becomes the "Why" detail. |
| debrief gate evidence (debrief.go:467-488) | names --until / --verify-url | Debrief sheet | Same: plain plus detail. |
| ChatEvent notice Text (internal/agents, 56 notice/system/error literals) | n/a (chat only) | chat notice rows | Add notice_kind; Swift already keys on substrings (CommandemChat.swift:208), which will break on any reword. |
| health check Name (polaris_manifest etc.) | --check argument | row title | Keep the id on the wire; label from copy.json. Renaming the id is optional and needs an alias. |

## 7. Counts per class (hand-inventoried rows in sections 1 and 2; a row with two classes counts in both)

Hand-inventoried rows: 152 (many rows cover several file:line sites). Per class: (a) 49, (b) 35, (c) 29, (d) 7, (e) 59, (f) 4, (g) 3. Rows marked "-" (no change needed): 2.

## 8. Not verified

- No build, no screenshots, no run of the app. On-screen reachability rests on code paths, except rows marked [review].
- The 56 notice/system/error literals in internal/agents were sampled (8 read), not all audited.
- observe signal titles and evidence strings (cmd/commandem/observe.go and its collectors) were not read; R10 is from the Swift renderer and the review capture.
- internal/activity titles, internal/automations text, internal/missionstep, internal/ownereye findings: scanned for commands and flags only (0 hits for the first three; ownereye has 13 matches that I did not open).
- Whether CommandemStream.lastError strings (C8) and ChatAutomaticReason's prefix (C11) are ever painted.
- The three key=value debug overlays under P7.
- The exact line that prints "2026-10-30T03:35" in the Sessions list.
- T11's mechanism is inferred from a missing call, not reproduced.
- iOS (ios/) and the web client's own screens were not audited; only web/src/format/labels.ts was read (first 120 of 432 lines).
- The guard counts come from my Python port of the lexer, not from a Swift test. Expect small differences once written in Swift.

## 9. Appendix: every literal the prototype guard flags today (scanner output, not hand-triaged)

Format: file:line | U = passed directly to a UI constructor, - = prose literal | patterns | text (interpolations shown as <>; truncated at 200 chars).

S/ActivityDetailView.swift:78 | U | P1,P2,P3 | Full run receipts are in the queue's Receipts view (`commandem queue --receipts`).
S/ActivityDetailView.swift:99 | - | P3 | --format=%an  %ad%n%n%B
S/ActivityFeed.swift:193 | - | P8 | No events — <> event type(s) are hidden.
S/AddProjectDialog.swift:168 | - | P2 | commandem add failed: <>
S/AgentBuilderCompileView.swift:296 | U | P2 | These files have no commandem marker, meaning they were written by hand, 
S/AgentBuilderImport.swift:129 | - | P9 | The CLI does not yet explain what is lost for this field. Filed as a follow-up.
S/AgentBuilderModel.swift:1009 | - | P2 | Some files are hand-authored (no commandem marker) and were left untouched.
S/AgentBuilderSheet.swift:1032 | - | P2,P3 | To actually create this agent, run `commandem agents <> --export <> 
S/AgentBuilderSheet.swift:1033 | - | P3 | --to managed-agents --deploy --execute` from the terminal.
S/AgentInstallWizard.swift:120 | - | P2,P3 | commandem setup agents --json failed: 
S/AgentModelPreferences.swift:613 | - | P2 | Models discovered from the configured OpenAI-compatible server appear automatically. Add an ID for a server model that discovery omits; configure the server URL and measured tier with commandem model.
S/AgentPersonaSettings.swift:197 | - | P2 | commandem path not resolved yet.
S/AgentPlanCard.swift:80 | - | P1,P2,P3 | \n\n… plan continues (<> more characters). Use Copy plan or `commandem queue --run` for the rest.
S/AgentPlanCard.swift:135 | U | P1,P2,P3 | Couldn't load this run's plan. `commandem queue --run <>` shows it.
S/AgentSetupObservation.swift:67 | - | P3 | claude auth status --json
S/AgentsDialog.swift:88 | - | P5 | Killing all runs + dropping stop sentinel
S/AgentsDialog.swift:94 | - | P5 | Cleared stop sentinel
S/AgentsDialog.swift:96 | U | P5 | Clear sentinel
S/AgentsDialog.swift:99 | U | P5 | Lifts a prior kill sentinel so the runner can drain again.
S/AgentsDialog.swift:115 | - | P1,P2 | Enqueue work with `commandem enqueue <project> \"<task>\"` to populate this view.
S/AgentsDialog.swift:183 | U | P7 | mode=<>
S/AgentsDialog.swift:187 | U | P7 | profile=<>
S/AnnounceWatch.swift:149 | - | P2,P3,P8 | \n\n(To reply to @<> only: commandem announce --to @<> --yes -- <> \"<your reply>\"; its current lane address is <>)
S/AnnounceWatch.swift:154 | - | P2,P3,P8 | \n\n(To reply to <> only: commandem announce --to <><> --yes -- <> \"<your reply>\")
S/AppKitTranscript.swift:1150 | U | P7 | target=<> animate=<>
S/AppThemeOverride.swift:459 | - | P8 | Imported <> themes from your editors — pick one above.
S/AutoContinueSettings.swift:95 | U | P8 | When a fleet run has a verify gate, a PASS that subverted the verifier (os.Exit / edited test / t.Skip) is rejected and fed back. Runs always seed cross-project memory, isolate in a throwaway worktree
S/AutoContinueSettings.swift:128 | - | P8 | Status-only is FREE -- turns, cost, and last action are read from the run's own receipt + log, no model call.
S/AutoContinueSettings.swift:129 | - | P8 | The summary routes cost-first to the cheapest available model (on-device apple / local / Haiku) -- never the run's own model, since a ping fires repeatedly.
S/AutoContinueSettings.swift:131 | U | P8,P9 | These configure the periodic status ping + completion follow-up (roadmap Mission 322). The app-wide watcher that fires them is not shipped yet -- the cadence + detail you set here take effect when it 
S/BackupExportSettings.swift:24 | U | P2,P3 | To restore, run in a terminal: commandem backup --restore <file>
S/BackupExportSettings.swift:36 | U | P8 | Export ONE workspace as a portable bundle -- its projects, their roadmaps + comment threads, and scoped memory (chats excluded). Import merges a bundle back conservatively (never clobbers an existing 
S/BackupExportSettings.swift:56 | - | P2 | Where to save the full commandem backup
S/BackupExportSettings.swift:75 | - | P2 | Choose a commandem workspace bundle (.json)
S/BranchReviewDialog.swift:64 | U | P8 | Branches left by agent runs (orchestrate/autopilot). Review the diff, then merge or discard -- each in its own repo.
S/BranchReviewDialog.swift:127 | - | P8 | Merge of <> pending -- resolve or abort from the row.
S/BriefDialog.swift:69 | U | P2 | Dry-run (commandem brief)
S/BriefDialog.swift:127 | - | P1,P2,P3 | # Standing directives\n\n(Write your directives here. They will be propagated to every project's CLAUDE.md by `commandem brief --apply`.)\n
S/BriefDialog.swift:174 | - | P3 | brief --apply exited <>
S/CapBrokerSettings.swift:33 | U | P1,P2,P3,P8 | Let an unattended run reach a hard-floor command (push, cloud CLIs, ssh) through a live human approval at spawn -- the wall stays whole, this is a door beside it. Enroll a factor here, then authorize 
S/ChangeReviewCard.swift:53 | - | P8 | depend on this -- <><>
S/ChangeReviewCard.swift:264 | U | P3 | Routes the structured review to the strongest available model (--model auto --execute). Spends tokens; results cache per change set.
S/ChatAutomaticReason.swift:31 | - | P2 | ⟳ commandem automatic v1: 
S/ChatAutomaticReason.swift:39 | - | P2 | ⟳ commandem automatic v1: 
S/ChatCapacityError.swift:66 | - | P1,P2,P3 | \nThis session's history is too large for the model to resume, even after Commandem retried once with its invisible resume context trimmed. Start a new chat to continue, or open this session in `comma
S/ChatComposerClusters.swift:419 | U | P8 | <> — <>
S/ChatComposerClusters.swift:763 | U | P8 | <> older sessions -- open the History tab
S/ChatComposerViews.swift:699 | U | P8 | Editing message <> — send to rewind the conversation to here
S/ChatComposerViews.swift:760 | - | P8 | Quick Answer — answer this now, alongside the running task, with a separate 
S/ChatComposerViews.swift:762 | - | P8 | the task will NOT see this message — use plain Send to give the 
S/ChatComposerViews.swift:817 | U | P8 | Usage refresh finished (no exact % returned — is claude logged in?)
S/ChatComposerViews.swift:868 | U | P2,P8 | Exact % captured <> — commandem only sees turns it drives, so work in a terminal or another Claude session is not counted here.
S/ChatModelNudge.swift:125 | - | P8 | <> — <> at <> effort would be faster
S/ChatModelNudge.swift:126 | - | P8 | <> — <> would be faster
S/ChatModelNudge.swift:127 | - | P8 | <> — <> effort would be enough
S/ChatPrefs.swift:195 | U | P8 | <> — <>
S/ChatPromptQuality.swift:86 | - | P8 | Add a little more detail — <>
S/ChatTranscriptViews.swift:2235 | U | P8 | Kept your edited text -- stopped auto-filling the checked options here.
S/CloudDispatch.swift:135 | - | P3 | claude --teleport 
S/CloudDispatch.swift:156 | - | P8 | cloud session credits, off-screen -- no Terminal.app window. You'll get a 
S/CollaborationAdaptersPanel.swift:384 | U | P2 | Catalog inspection starts no sync. Add destination saves reviewed Local Markdown configuration only; it does not export content or start a watcher. The commandem daemon owns configured folder watchers
S/CommandemApp.swift:629 | U | P8 | Command palette (⌘K) — search projects or run a command
S/CommandemChat.swift:1605 | U | P5 | com.scarcrux.commandem.chat.stdin
S/CommandemChat.swift:2604 | - | P2 | Connecting… (resolving the commandem binary)
S/CommandemChat.swift:2828 | - | P5 | commandem-chat spawned (pid <>)
S/CommandemChat.swift:3472 | - | P1,P2,P3 | Auto-continue stopped: `commandem kill` is active. Run `commandem kill --clear` to resume.
S/CommandemChat.swift:5015 | - | P8 | Continue your previous response -- it may have been cut off.
S/CommandemChat.swift:5065 | - | P8 | never a signal -- so the bridge detaches rather than stops, 
S/CommandemChat.swift:5360 | - | P8 | This limit resets in <> -- 
S/CommandemChat.swift:5463 | - | P8 | The limit has reset. <> held message<> -- Send delivers <>.
S/CommandemChat.swift:5520 | U | P8 | Limit reset -- resuming the reply that was cut off.
S/CommandemChatPane.swift:758 | U | P8 | <> — <>
S/CommandemChatPane.swift:2696 | U | P8 | Resend on a fresh session with no resumed transcript and no carried summary -- only what you typed.
S/CommandemDiff.swift:301 | - | P3 | diff --git
S/CommandemDiff.swift:1311 | - | P3 | diff --git
S/CommandemDiff.swift:1571 | - | P3 | diff --git
S/CommandemExec.swift:181 | - | P8 | enqueue+spawn <>ms<> -- <>
S/CommandemExec.swift:230 | U | P5 | commandem.exec.stderr
S/CommandemExec.swift:243 | - | P8 | SUBPROC <>ms -- <>
S/CommandemExec.swift:263 | - | P2 | commandem path not resolved yet.
S/CommandemFiles.swift:654 | U | P8 | Unsaved changes — Cmd-S to save, or Revert to discard
S/CommandemFiles.swift:1305 | - | P1,P8 | Couldn't open in VS Code — install the `code` command (VS Code → Shell Command: Install 'code' in PATH).
S/CommandemFiles.swift:1312 | - | P1 | Couldn't launch VS Code (`code` not on PATH).
S/CommandemFiles.swift:1327 | - | P1,P8 | Couldn't open in VS Code — install the `code` command (VS Code → Shell Command: Install 'code' in PATH).
S/CommandemLog.swift:35 | - | P2 | commandem path not resolved yet.
S/CommandemModel.swift:1041 | U | P8 | Registered <> — opening
S/CommandemMonitor.swift:526 | - | P8 | Monitor is partial — 
S/CommandemOperationPlan.swift:55 | - | P2 | Choose valid Missions and an absolute commandem path, then preview again.
S/CommandemOperationPlan.swift:128 | - | P3 | The CLI preview reply is unavailable or incompatible. Update commandem, then inspect op plan --json before trying again. No Save draft was requested.
S/CommandemOperationPlan.swift:224 | - | P2,P3 | <> failed without a usable CLI diagnostic. Check the commandem path or update the CLI, then inspect op plan --json, op ls or op show before trying again.
S/CommandemPanes.swift:631 | U | P1,P2,P6 | Save polaris.toml, then `commandem add` to re-sync the registry.
S/CommandemPanes.swift:667 | U | P8 | Showing the first <> of <> chars — open in VS Code for the rest.
S/CommandemPanes.swift:683 | - | P6 | CLAUDE.md, .claude/settings*, .mcp.json, polaris.toml; polaris.toml is editable in-window.
S/CommandemPanes.swift:759 | - | P2 | commandem add failed: <>
S/CommandemPanes.swift:765 | U | P6 | Saved polaris.toml for <>
S/CommandemStream.swift:168 | - | P2 | commandem binary not found in ~/go/bin, /usr/local/bin, or /opt/homebrew/bin.
S/CommandemStream.swift:328 | - | P2 | commandem stream exited without output (<>); retrying
S/CommandemStream.swift:398 | - | P8 | against v<> -- update Commandem.app if data looks off.
S/CommandemWindow.swift:2468 | U | P8 | Drafted <>#<> in chat — review and send
S/CommandemWindow.swift:3925 | U | P6 | Replaces the project's tags in the registry index. For tags that survive a re-add, also set them in polaris.toml.
S/CommandemWindow.swift:3967 | U | P6 | Deletes its registry entry. The in-repo polaris.toml is kept, so you can re-add it later. Won't stop any running job.
S/CommandemWindow.swift:6828 | U | P8 | <> is missing -- moved or renamed? Locate it to repoint this project.
S/ComposerProviderPill.swift:220 | U | P8 | <> — <>
S/ConflictResolveSheet.swift:50 | U | P3 | git merge --abort: restores the pre-merge working tree
S/ConflictResolveSheet.swift:223 | - | P8 | No check_command configured for <> -- completing without a check gate.
S/ConflictResolveSheet.swift:226 | - | P8 | Checks failed -- the merge is NOT committed. Fix (or abort), then retry.
S/ConflictResolveSheet.swift:245 | - | P3,P8 | merge --abort FAILED: <> -- the working tree may still be mid-merge.
S/ContinuationPrompt.swift:28 | - | P8 | you need rather than guessing -- otherwise do not wait.
S/ContinuationPrompt.swift:34 | - | P8 |  If the task cannot be completed correctly -- the spec is contradictory 
S/ContinuationPrompt.swift:35 | - | P8 | or impossible, or you cannot solve it honestly -- say so plainly and stop, 
S/ContinuationPrompt.swift:71 | - | P8 | You indicated the work is complete. VERIFY it end to end -- run the 
S/ContinuationPrompt.swift:72 | - | P8 | relevant checks/tests and exercise what you built -- fix anything that 
S/ContinuationPrompt.swift:91 | - | P5 | exit code 1
S/ControlPane.swift:145 | - | P2,P3 | Deploys by environment (<>). Use the CLI: commandem deploy <> --env <name>
S/ControlPane.swift:716 | U | P3 | claude --model
S/ControlPane.swift:720 | U | P3 | claude --effort
S/ControlPane.swift:780 | U | P4 | Sends uncommitted diff (review) or codebase summary (evaluate) to Gemini for an independent assessment. Requires gemini CLI or GOOGLE_AI_STUDIO_API_KEY.
S/DebriefDoc.swift:255 | - | P3 | Checked by the run's --until goal command, not an outcome gate
S/DebriefDoc.swift:455 | - | P2 | The Debrief did not load within 20 seconds. Retry, or check that commandem is responding.
S/DebriefDoc.swift:461 | - | P2 | This commandem build has no Debrief command. Update commandem and retry.
S/DependenciesSettingsPane.swift:136 | - | P2,P3 | commandem doctor --deps --json failed or returned no output.
S/DesktopExtraButtonSettings.swift:17 | U | P8 | Back and forward side buttons run the action below, anywhere in the window -- they always act on the primary pane, never the pinned second pane. Off until enabled above; an unbound, disabled, or unrec
S/DesktopExtraButtonSettings.swift:39 | U | P8 | Middle button: already covered by Mouse gestures above -- holding and drawing it dispatches a gesture, and a plain middle click intentionally does nothing (so it is not offered again here).
S/DesktopGestureFeedbackSettings.swift:89 | U | P8 | The brief label that names the action while you draw a gesture. Off leaves the gesture itself unaffected -- only what is painted. Size also scales the practice canvas' hint text below.
S/DiffDoc.swift:88 | - | P3 | diff --git
S/DiffPaneFind.swift:44 | - | P3 | diff --git 
S/DiffPaneFind.swift:95 | - | P3 | diff --git 
S/DirectivesSettingsPane.swift:117 | U | P1,P2 | Enabled modules render above your directives.md prose. Configure the same set from the CLI with `commandem onboard`.
S/DirectivesSettingsPane.swift:139 | U | P1,P2,P3 | Runs `commandem brief --apply`: writes the enabled directives into every project's CLAUDE.md (your prose preserved).
S/DirectivesSettingsPane.swift:159 | U | P1,P2,P3 | Runs `commandem brief --apply`. Only the managed directives block changes; your own prose in each CLAUDE.md is preserved byte-for-byte.
S/DirectivesSettingsPane.swift:215 | U | P8 | optional — blank = use your real name
S/DiscoverView.swift:242 | U | P1,P2 | Set a registry URL in Settings → Integrations, or run your own with `commandem registry serve`.
S/DiscoverView.swift:276 | - | P1,P2 | Search the registry, or `commandem recipe publish` to contribute one.
S/DiscoverView.swift:278 | - | P1,P2 | Search the registry, or `commandem plugins publish` to contribute one.
S/DiscoverView.swift:279 | - | P1,P2 | Search the registry, or `commandem skills publish <dir>` to contribute one.
S/DiscoverView.swift:325 | - | P1,P2 | Import one with `commandem recipe import <file>.md`, or browse the registry in the Recipes tab.
S/DiscoverView.swift:333 | U | P8 | Starters — build a new project
S/DiscoverView.swift:336 | U | P8 | Analysis — run against a project
S/DiscoverView.swift:606 | - | P1,P2 | The catalog is empty. `commandem mcp catalog` lists what's available.
S/DiscoverView.swift:610 | U | P8 | Add a provider's MCP server to a project — the agent you dispatch (<>) then uses it natively. Commandem wires it; it never reimplements it.
S/DiscoverView.swift:733 | U | P2 | Installed recipe <>. Run it: commandem recipe run <> <project>
S/DiscoverView.swift:809 | U | P5 | sha256 <>
S/DiscoverView.swift:818 | U | P8 | [<>] line <>: <> — <>
S/ExperimentsView.swift:114 | - | P8 | DRIFT — declared revision does not match sources
S/FileLinkOpen.swift:119 | U | P8 | Couldn’t open <> — it no longer exists.
S/FileLinkOpen.swift:177 | U | P8 | Outside a registered project — opening the default application.
S/FleetArea.swift:291 | - | P2,P3 | Fix: commandem fleet add <> <> --token-file F to re-register with a fresh token, 
S/FleetArea.swift:292 | - | P2 | or commandem fleet rm <> if it's stale.
S/FleetRows.swift:206 | U | P2 | Stop asking for exactly this pattern (writes policy, revisit with commandem policy)
S/GuidedNewDialog.swift:326 | U | P8 | What it is, who it's for, the tone -- the build treats this as the source of truth. (The mic key on the keyboard dictates.)
S/GuidedNewDialog.swift:415 | - | P1,P2 | Review and approve the build task from Command Center (or `commandem queue`).
S/GuidedNewDialog.swift:986 | - | P1,P2 | run `commandem recipe show <>` for the full quality bar.
S/HealthDialog.swift:249 | - | P2,P3 | commandem health --json failed or returned no output.
S/HomeCommandCenter.swift:228 | U | P2 | Each card becomes one UNATTENDED autopilot worker in its own isolated git worktree (no re-decomposition). Tools auto-approve under the egress denylist and <> quota is spent. Changes land on a branch p
S/HomeCommandCenter.swift:513 | U | P2 | Queued plan-only task for <> (review with commandem queue)
S/HomeCommandCenter.swift:543 | U | P5,P8 | Fleet dispatched in the background (pid <>). Survives an app relaunch -- watch the fleet feed.
S/HomeCommandCenter.swift:546 | U | P2 | Fleet dispatched. Watch the fleet feed; stop with commandem kill.
S/HomeCommandCenter.swift:687 | - | P3 | approve --run run-1
S/HomeCommandCenter.swift:765 | U | P2 | The standing agent guardrails: guardrail profile, hard-floor mode, and unsafe_allow lifts. Edit with commandem persona / commandem policy.
S/HomeCommandCenter.swift:2024 | U | P2 | Recorded in <>. Open the project, or see all with commandem recall.
S/HomeRemindersPanel.swift:79 | - | P8 | Clear the snooze -- <> re-enters attention now
S/HomeRoadmapSummary.swift:100 | U | P8 | —
S/HomeRoadmapSummary.swift:265 | - | P3 | gh issue view <> --web
S/HomeStuckSessionsPanel.swift:113 | U | P1,P2 | Auto-continue this owned session (bounded + killable via `commandem kill`)
S/HomeStuckSessionsPanel.swift:136 | - | P1,P2 | Couldn't nudge <> (see `commandem stalled`).
S/ImagePaneView.swift:126 | U | P2 | Analyze this image with Claude (commandem analyze; spends quota)
S/LimitSettings.swift:57 | U | P1,P2 | Project Config may override these defaults, and a chat or one dispatch may override that project. The effective rule is pinned before launch and shown by `commandem limits`.
S/LocalModelTryGrade.swift:141 | U | P8 | Make <> the default Local agent and close Settings -- open Chat to start talking to it.
S/LocateProjectSheet.swift:81 | - | P6,P8 | No commandem.toml (or legacy polaris.toml) in that folder -- pick the project's root.
S/MarkdownText.swift:840 | - | P8 | \n\n*… content truncated for display (<> chars total) — open the source for the rest.*
S/MissionLaunch.swift:353 | - | P2 | This card understands launch contract version <>; this commandem sent <>. Update the app or commandem.
S/MissionLaunch.swift:356 | - | P2 | This commandem build doesn't report whether a launch is allowed, so the card won't offer one.
S/MissionLaunch.swift:483 | - | P2 | commandem path not resolved yet.
S/MissionLaunch.swift:500 | - | P2 | commandem says this cannot be launched, and did not say why.
S/MissionLaunch.swift:785 | - | P2 | The launch preview could not be read. The app and the commandem binary may be out of step.
S/MissionLaunch.swift:813 | - | P2 | (commandem printed nothing)
S/MissionLaunch.swift:821 | - | P2 | commandem gave no reason (it may have timed out).
S/MissionLaunch.swift:822 | - | P2 | Check the queue (commandem queue) before launching again. Launch stays off until you confirm.
S/MissionLaunchSheet.swift:231 | U | P2 | Changing any of these refreshes the card. Blank lets commandem decide. commandem refuses a budget cap for an agent whose cost it does not track. Turn caps are not available for a queued launch.
S/MonitorActions.swift:97 | U | P5 | Stop only this run. This does not engage the fleet-wide kill sentinel.
S/MonitorDialog.swift:220 | U | P8 | Refresh failed — showing the last successful snapshot. <>
S/MonitorDialog.swift:594 | - | P8 | Stale — its freshness deadline has passed.
S/MonitorDialog.swift:596 | - | P8 | Age unknown — the source recorded no timestamp.
S/MonitorDialog.swift:824 | - | P2,P3 | commandem observe --json failed or returned an incompatible snapshot. Existing signals remain visible when available.
S/MonitorDialog.swift:877 | U | P3 | Result: retry --run <> --account <>
S/NextWaiting.swift:204 | U | P3 | inbox --next
S/NotesPane.swift:119 | U | P8 | A private per-project scratchpad — decisions, TODOs, links.
S/NotificationPreferences.swift:409 | - | P1,P2 | Only approvals, plans awaiting approval and failed deploys interrupt by default. Everything else arrives quietly in Notification Center (no banner, no sound) and in the badges. A failed deploy means t
S/OperationPlanSheet.swift:50 | - | P2,P3 | commandem op show <> --json
S/OperationPlanSheet.swift:52 | - | P2,P3 | commandem op ls --json
S/OperatorNoteCard.swift:120 | - | P2,P3 |  only: commandem announce --to 
S/OperatorNoteCard.swift:123 | - | P2,P3 | commandem announce --to 
S/PairingSettings.swift:170 | - | P1,P2,P3 | Scan the QR with the Commandem app. The web server must be running (`commandem web --token-file … --allow-dispatch`).
S/PinnedLinksPane.swift:38 | U | P8 | Pin the URLs you open for this project — docs, a dashboard, the tracker.
S/PlanMutation.swift:149 | - | P1 | <>: <> update failed; `<>` said: <>. The previous value was restored.
S/PlanMutation.swift:201 | - | P2 | refusing to write by position. Rewrite the manifest with a current commandem to assign ids
S/PolicySettingsPane.swift:93 | U | P8 | Reach the internet or other hosts — the exfiltration surface.
S/PolicySettingsPane.swift:95 | - | P8 | Fetch or send data over HTTP(S) — can upload files or secrets anywhere.
S/PolicySettingsPane.swift:101 | - | P8 | Raw network connections — a reverse-shell / exfiltration tool.
S/PolicySettingsPane.swift:102 | - | P8 | netcat variant — raw network connections.
S/PolicySettingsPane.swift:107 | U | P8 | Publish code or rewrite history — hard to undo once pushed.
S/PolicySettingsPane.swift:109 | - | P8 | Publish commits to a remote — can overwrite remote history.
S/PolicySettingsPane.swift:110 | - | P8 | Move HEAD / unstage — can discard local commits.
S/PolicySettingsPane.swift:114 | - | P8 | Change remote URLs — can redirect where code is pushed.
S/PolicySettingsPane.swift:115 | - | P8 | Create/delete tags — can move release pointers.
S/PolicySettingsPane.swift:116 | - | P8 | GitHub CLI — PRs, releases, repo + settings changes.
S/PolicySettingsPane.swift:119 | U | P8 | Release a package to a public registry — irreversible.
S/PolicySettingsPane.swift:131 | - | P8 | AWS CLI — create/destroy resources and incur cost.
S/PolicySettingsPane.swift:138 | - | P8 | Spawn a nested claude — would run OUTSIDE this run's tool denylist (floor-laundering).
S/PolicySettingsPane.swift:139 | - | P8 | Spawn a nested codex agent — runs outside this run's wall.
S/PolicySettingsPane.swift:140 | - | P8 | Spawn a nested gemini agent — runs outside this run's wall.
S/PolicySettingsPane.swift:239 | - | P8 | Your machine, your rules — protection is disclosure, not walls.
S/PolicySettingsPane.swift:261 | U | P8 | Auto-accept everything the policy allows — prompts only for Ask entries and gated sets.
S/PolicySettingsPane.swift:296 | U | P8 | Guardrails OFF for <> — every gated command is permitted in unattended runs.
S/PolicySettingsPane.swift:365 | U | P8 | Remove every override — every command back to its default deny.
S/PolicySettingsPane.swift:414 | - | P5,P8 | Agents will be able to run it with no human in the loop. Written to policy.toml (unsafe_allow) and named on stderr at every run start — never silent.
S/PolicySettingsPane.swift:427 | U | P5,P8 | Every gated command (git push, ssh, aws, curl, publishers, WebFetch, …) will be PERMITTED in unattended agent runs across every registered repo. It stays disclosed — a banner while off + stderr at eve
S/PolicySettingsPane.swift:549 | - | P8 | <>: every entry is hard-floor -- never liftable, by design.
S/PolicySettingsPane.swift:656 | U | P8 | Not human-proof -- agent-proof.\n\nYOU can run this live in chat\n(one-time override at the gate, chat_allow_override).\n\nWhat no SETTING can do is grant it to an UNATTENDED run,\nbecause every setti
S/ProjectNewsRegion.swift:225 | U | P7 | visible=<> scopeGeneration=<> token=<> reader=<> readerPhase=<> task=<> <>
S/ProjectOverviewSnapshotData.swift:154 | - | P3 | queue --receipts exited with an error
S/ProjectSavedViews.swift:484 | - | P8 | Legacy layout — re-save to capture configurations
S/PromptSnippets.swift:27 | - | P8 | Explain the current uncommitted diff at a high level -- what changed and why.
S/PromptSnippets.swift:177 | U | P8 | Reusable prompt fragments -- insert them into the chat composer from the / menu (\"Prompt snippets\"). {project} is filled at insert; you edit before sending.
S/ProviderAccountView.swift:92 | - | P8 | EXPERIMENTAL: Grok Build has no status/whoami command either, so \u{201c}check connection\u{201d} reports only whether its credential cache file exists -- never your codes or tokens, which never belon
S/ProviderAccountView.swift:438 | U | P8 | Model improvement off — attest
S/QuickActionsMenu.swift:759 | U | P8 | Quick Actions — frequent messages, saved templates, scripts, and context to insert.
S/RoadmapBoardView.swift:532 | U | P3 | Each mission becomes a plan-only queued run (kind=enqueue, --mode plan). Nothing executes until you start the runner.
S/RoadmapBoardView.swift:2570 | U | P8 | Now — today's focus (<>)
S/RoadmapBoardView.swift:2573 | U | P8 | All active — now + next (<>)
S/RoadmapBoardView.swift:3068 | U | P8 | —
S/RoadmapBoardView.swift:3481 | - | P2 | PR reviews omitted from Plan; use commandem inbox to request PR reviews.
S/RoadmapLanes.swift:117 | U | P8 | Over the soft WIP limit of <> — finishing beats starting
S/RoadmapLanes.swift:121 | U | P8 | —
S/RoadmapPulse.swift:69 | - | P8 | <> missions in flight — more than one person can carry
S/RoadmapPulse.swift:75 | - | P8 | Nothing in flight — <> queued and ready to start
S/RoadmapPulse.swift:202 | - | P8 | Over the soft limit of <> — finishing beats starting
S/RoadmapView.swift:1703 | U | P7 | model=<> epoch=<> visible=<> overview=<> preview=<>
S/RoadmapView.swift:2192 | U | P1,P2 | A roadmap lives in the project's commandem.toml. Run `commandem init` in the project to start one.
S/RoadmapView.swift:2365 | U | P8 | No campaigns yet — the outcomes your missions roll up to. Add one to give the roadmap a backbone.
S/RoadmapView.swift:3571 | U | P8 | No missions yet — add the first one below.
S/RoadmapView.swift:3613 | U | P8 | Showing <> of <> missions — show all
S/RoadmapView.swift:3771 | U | P8 | +<> completed missions — Show all to see them
S/RoadmapView.swift:4053 | U | P1,P2,P3 | Mission <>: edit via `commandem roadmap --set <>`
S/RoadmapView.swift:4105 | U | P8 | <> roadmap-history entr<> — open the mission to read/add
S/RoadmapView.swift:4157 | - | P8 | Due <> — click to edit
S/RoadmapView.swift:4927 | U | P8 | Drafted in <> chat — review and send
S/RolesSettings.swift:62 | - | P2 | In commandem chats and autopilot, the super agent delegates file edits to the worker role. Plan mode is exempt. Existing worker subagents are resumed when possible.
S/RunMonitorDialog.swift:200 | U | P7 | profile=<>
S/RunnerDialog.swift:50 | U | P1,P2,P3,P5 | Installs a login launchd agent that keeps executing queued agent runs with write permission while you are away. Remove it with `commandem runner --uninstall`.
S/RunnerDialog.swift:146 | U | P3 | The runner drains the agent queue unattended. PLAN-ONLY by default; --auto-execute is opt-in.
S/RunnerDialog.swift:252 | U | P5 | Install launchd
S/RunnerDialog.swift:335 | U | P5 | Runner launchd agent installed
S/SaturatePanel.swift:55 | U | P1,P2 | Plan-only: staged to the queue for review. Nothing runs until you start `commandem runner`. Sizing is a flat-plan heuristic, not an invoice.
S/SettingsWindow.swift:552 | - | P8 | Quitting or relaunching kills every chat's process the instant you ask, even mid-turn -- the pre-mission behavior. The session's resume id still survives.
S/SettingsWindow.swift:576 | - | P8 | Messages sent during a limit are held and delivered automatically when the window resets -- across as many 5-hour windows as it takes. The hold banner can still change this for one episode.
S/SettingsWindow.swift:620 | U | P8 | Never / ask-first / allowed command rules, applied to every repo and agent. All tiers are editable -- including the shipped floor, via explicit lifts that are disclosed at every run start.
S/SettingsWindow.swift:820 | U | P8 | Which tab a project's full Roadmap pane opens to the first time -- a project you've already switched tabs in keeps its own remembered choice regardless of this default.
S/SettingsWindow.swift:883 | U | P4 | Setting the environment variable COMMANDEM_SIMPLE_LAYOUT=1 forces this on.
S/SettingsWindow.swift:990 | U | P8 | Off (default): closing the window keeps Commandem running in the menu bar (⭐) + Dock so the status stream, notifications, and chats persist — reopen from the Dock or the menu bar. On: closing the wind
S/SettingsWindow.swift:1000 | U | P2,P3 | The file is settings.toml. From a terminal: commandem prefs --edit
S/SettingsWindow.swift:1025 | U | P1,P2 | The recipe registry that Discover browses and `recipe search/install` use. Run your own with `commandem registry serve`.
S/SettingsWindow.swift:1330 | - | P2 | Add commandem tools (status / search / recall / open / activity / roadmap) and your recipes to Claude Desktop over MCP.
S/SettingsWindow.swift:1518 | U | P2 | commandem args, e.g. check {project}
S/SettingsWindow.swift:1530 | U | P5 | Appear in the command palette as ⌁ entries. Argv for the commandem CLI only; {project} becomes the selected project.
S/SidebarActivity.swift:94 | - | P8 |  — hide panel
S/SidebarActivity.swift:94 | - | P8 |  — show panel
S/SidebarFileBrowser.swift:561 | - | P8 | Replaced <> occurrence<> -- Save to write, Revert to undo.
S/SpeechPlaybackSettings.swift:432 | U | P8 | <> — <>
S/SwarmListDoc.swift:52 | - | P1,P3,P8 | job -- give `conduct`, `orchestrate --goal`, or `recipe run --execute` a --name to start 
S/SwarmListDoc.swift:53 | - | P1,P3 | one, or run a saved template with `swarm run <template> --execute`.
S/SwarmListDoc.swift:63 | - | P3 | \n\n… <> older swarm(s) not shown (row budget <>; pass --all to the CLI for the rest).
S/SwarmLiveView.swift:116 | - | P8 | and every live worker halts at its next turn boundary.\n\nNo confirmation -- this is the brake.
S/SwarmLiveView.swift:142 | U | P1,P3 | Save this swarm's report as Markdown (`swarm report --md`).
S/SwarmLiveView.swift:338 | - | P8 | worker never exceeds the caps this swarm was launched with -- the CLI refuses a raise 
S/SwarmLiveView.swift:372 | - | P8 | or finished -- the CLI refuses otherwise, naming the reason.
S/TagReleaseSheet.swift:28 | U | P8 | Tag release — <>
S/TagReleaseSheet.swift:38 | - | P1 | Runs `gh release create` after tagging.
S/UsageTokens.swift:346 | - | P4 | COMMANDEM_USAGE_TOKENS_JSON did not decode.
S/UsageTokens.swift:428 | - | P2,P3 | The installed commandem is older than this app (it lacks tokens --archive-only). Update the command line, then reload.
S/WebServerSupervisor.swift:277 | - | P2 | commandem binary not found
S/WorkspaceSwitcher.swift:54 | U | P8 | Workspace cleared — all projects
S/WorkspaceSwitcher.swift:122 | - | P8 | Workspace: <> — click to switch
