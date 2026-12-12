import Foundation
import XCTest
@testable import CommandemMenuBar

final class AgentCopyGuardTests: XCTestCase {
    // Class (b), file + literal substring. Each entry names the actual provider
    // surface, not a generic permission to mention Claude anywhere in a file.
    // Routing identifiers/model IDs are not copy; the lexer excludes those
    // separately, but still checks a bare name passed to a UI text constructor.
    private static let allowed: [(file: String, substring: String)] = [
        ("ChatTerminalHandoff.swift", "Only Claude tabs can continue in Terminal."), // Claude-only by code: pauseDecision refuses agent != "claude"; the message names the one agent that can continue in Terminal.
        ("ChatTerminalHandoff.swift", "claude --resume <interpolation>"), // The literal Claude CLI command the owner runs to continue the session; a command, not a selected-agent label.
        ("ReviewAction.swift", "Review with Claude (/code-review)"), // The Review action drafts Claude's /code-review command, so it names Claude, not the selected agent.
        ("ReviewAction.swift", "Drafts /code-review in this project's Claude chat."), // Same Claude-only action: it opens the project's Claude chat to run /code-review.
        ("StuckTurnRecovery.swift", "CLAUDE_CONFIG_DIR"), // Exact Claude CLI environment variable that locates the default Claude profile's transcripts for identity checks; a wire name, not display copy.
        ("ProjectOverviewModel.swift", "Claude only: about "), // Dollars exist only for the Claude sessions (Codex has no price table); the tile must say so.
        ("ProjectOverviewModel.swift", "The legacy tokens total covers Claude main sessions only"), // Names why the old total is not used.
        ("AgentSetupObservation.swift", "claude auth status --json"), // Exact Go-owned setup probe provenance, not display copy; changing the wire token would reject valid observations.
        ("ClaudeModelCatalog.swift", "claude-models-<interpolation>.json"), // Exact account-keyed passive cache filename, not provider display copy; matched exactly and never in a UI constructor below.
        ("AgentBuilderSheet.swift", "Sets which engine this agent is routed to. Create always writes a Claude file now; "), // Genuinely Claude-specific today: agents --create always compiles the Claude target regardless of the chosen engine (CLAUDE.md's "agents --create" doc: "+ its compiled claude target, legacy --create parity"); other engines only land from Compile. Not selected-agent display copy.
        ("PrivateDemoLaunch.swift", "CLAUDE_CONFIG_DIR"), // Exact Claude runtime environment binding for its empty private config root; never displayed as selected-agent copy.
        ("SeededDemoWorkspace.swift", "CLAUDE_CONFIG_DIR"), // Exact runtime key binding the empty private Claude config root; not selected-agent UI wording.
        ("OperationLiveFixture.swift", "CLAUDE_CONFIG_DIR"), // Exact native environment protocol key for the empty private provider root, not selected-agent display copy.
        ("AgentPersonaSettings.swift", "No personas yet in this project's .claude/agents/."), // Literal on-disk directory the personas feature reads/writes, not a selected-agent label.
        ("AgentPersonaSettings.swift", "'s .claude/agents file and, if it was built in the Agent Builder"), // Same literal directory; the delete confirmation names the actual file being removed (plus, for a Builder agent, the definition and generated files the CLI's definition-aware --delete also removes).
        ("Snapshot.swift", "this agent is pinned to a Claude model, which Codex cannot run."), // Agent Builder compile-skip fixture: the CLI's own verbatim skip_reason wire text (compile/codex.go), not selected-agent copy.
        ("AgentPersonaSettings.swift", "These are written to .claude/agents/ in this project."), // Starter picker discloses the literal directory it writes before Add.
        ("WireVocab.swift", "Auto (Claude decides)"), // Claude's native mode label, a value mirrored from contract/vocab.json chat_mode_display_labels.claude_auto; vocab, not per-agent display copy.
        ("AgentDisplay.swift", "Claude"), // The display table IS the label source ChatAgentPrefs.label resolves through, pinned to contract/agent_display.json.
        ("AgentDisplay.swift", "Anthropic's terminal agent (claude). Claude account or API key."), // Claude's catalog summary, mirrored from internal/agentspec.
        ("AllSessionsGraphView.swift", "(claude "), // Counts for the actual Claude source, alongside Codex/Gemini.
        ("BriefDialog.swift", "Save & Apply writes them as a text block into each project's CLAUDE.md"), // Actual brief destination filename.
        ("BriefDialog.swift", "They will be propagated to every project's CLAUDE.md by `commandem brief --apply`"), // Generated brief instructions name the file.
        ("ChatComposerViews.swift", "Harvesting exact Claude usage"), // Claude-only statusLine quota probe.
        ("ChatComposerViews.swift", "Usage refreshed without an exact percentage. Is Claude logged in?"), // Claude probe login failure.
        ("ChatComposerViews.swift", "Claude quota. "), // Accessibility text for the Claude-only quota chip.
        ("ChatComposerViews.swift", "Claude subscription quota"), // Claude subscription popover title.
        ("ChatComposerViews.swift", "another Claude session is not counted here."), // Limits of the Claude quota accounting.
        ("ChatPrefs.swift", "Claude's default"), // Claude model/effort defaults, not other providers' tiers.
        ("CommandemManifestForm.swift", "Counts Claude transcripts plus token-reporting agent runs"), // The budget's measured scope is specifically Claude's stable transcript archive; other providers contribute through receipts.
        ("CommandemApp.swift", "Claude account"), // Menu invokes Claude auth login/logout.
        ("CommandemPanes.swift", "Claude"), // Stats section reads the Claude transcript-only payload.
        ("CommandemPanes.swift", "Claude config"), // Config reader lists Claude files.
        ("CommandemPanes.swift", "CLAUDE.md, .claude/settings*, .mcp.json, polaris.toml"), // Literal config filenames.
        ("CommandemPanes.swift", "claude --model"), // Literal Claude CLI flag.
        ("ControlPane.swift", "claude --model"), // Literal Claude CLI flag (agent block moved here from CommandemPanes.swift).
        ("CommandemPanes.swift", "claude --effort"), // Literal Claude CLI flag.
        ("ControlPane.swift", "claude --effort"), // Literal Claude CLI flag (agent block moved here from CommandemPanes.swift).
        ("DependenciesSettingsPane.swift", "External CLIs (claude, git, gh, ...) and local toolchain pieces (node, swift, ...) Commandem can use."), // Names the actual dependency binaries doctor --deps checks, alongside gh/go/gemini/openai.
        ("DependenciesSettingsPane.swift", "Claude Code"), // depLabel maps the real dependency key "claude" to its actual product name, alongside "gh": "GitHub CLI" and "gemini": "Gemini" in the same dictionary.
        ("DependenciesSettingsPane.swift", "Claude data-use posture"), // depLabel maps the real dependency key "claude-training" to its actual label, same dictionary as above.
        ("DirectivesSettingsPane.swift", "Opt-in rules that propagate into every project's CLAUDE.md."), // Brief destination file.
        ("DirectivesSettingsPane.swift", "Preview (rendered into CLAUDE.md)"), // Brief destination file.
        ("DirectivesSettingsPane.swift", "writes the enabled directives into every project's CLAUDE.md"), // Actual brief command effect.
        ("DirectivesSettingsPane.swift", "Write to every project's CLAUDE.md"), // Actual brief command target.
        ("DirectivesSettingsPane.swift", "your own prose in each CLAUDE.md is preserved byte-for-byte."), // Brief preservation contract.
        ("DirectivesSettingsPane.swift", "Propagated to every project's CLAUDE.md."), // Actual brief completion message.
        ("DiscoverView.swift", "(~/.claude/skills). Install it?"), // Actual skill installation path.
        ("DiscoverView.swift", "to ~/.claude/skills (all sessions on this machine)."), // Actual skill installation path.
        ("GuidedNewDialog.swift", "a published claude.ai artifact link"), // Supported Claude artifact URL source.
        ("GuidedNewDialog.swift", "https://figma.com/design/… or https://claude.ai/public/artifacts/…"), // Literal supported URLs.
        ("HealthDialog.swift", "CLAUDE.md brief"), // Health check for that specific file.
        ("ImagePaneView.swift", "Analyze this image with Claude (commandem analyze; spends quota)"), // analyzeImage uses agents.Run, the Claude-only image backend.
        ("ImagePaneView.swift", "Analyze image with Claude"), // Accessibility text for the same Claude-only action.
        ("BridgeFixtures.swift", "claude (main chat)"), // Squadron fixture coordinator: a recorded lane name from the wire record, not selected-agent copy.
        ("BridgeFixtures.swift", "scripts/sign.sh"), // Squadron overlap fixture: wire-format JSON naming workbench slots, decoded by the Bridge.
        ("BridgeFixtures.swift", "cmd/commandem/runner.go"), // Same overlap record shape with two workbench slots.
        ("LiveSnapshot.swift", "\"sw-live-13-running\",\"name\":\"dep-audit-payments\",\"origin\":\"conduct\""), // Live-window fleet swarms fixture: a wire-format JSON record decoded by SwarmsModel.Record for the running-swarm live-snapshot state, not UI copy.
        ("LiveSnapshot.swift", "\"catalog_text\":\"Fixture family catalog\""), // agy-picker live scene: a wire-format model catalog JSON fed to AntigravityCatalogState.accept as test fixture data, not UI copy.
        ("PolicySettingsPane.swift", "Claude's built-in web-fetch tool."), // Describes Claude's WebFetch tool.
        ("PolicySettingsPane.swift", "claude"), // Literal executable title in the command denylist.
        ("PolicySettingsPane.swift", "Spawn a nested claude"), // Literal denied executable, not the selected agent.
        ("ProviderAccountView.swift", "View Claude usage…"), // Only rendered in the Claude account branch.
        ("ProviderAccountView.swift", "Claude subscription"), // The sign-in choice (subscription or API credits) is offered only for Claude (offersConsoleSignIn); it names the actual Claude plan type next to "API credits (Console)".
        ("ProviderAccountView.swift", "Uses a claude.ai Pro or Max plan. Usage counts against the plan's limits."), // The note under that Claude-only choice; it names the actual claude.ai plans.
        ("Snapshot.swift", "26k-claude-account-billing-<interpolation>"), // Snapshot file names for the Claude account billing fixture, not display copy.
        ("Snapshot.swift", "claude-yolo-access-menu-<interpolation>"), // Snapshot file names for the Claude YOLO Access menu fixture (m-fbcfc9ad), not display copy.
        ("ProviderQuotaPresentation.swift", "Claude"), // ClaudeQuotaPresentation.help's provider name, factored out of ChatComposerViews.swift so the composer popover and the status-strip hover tooltip share one Claude-quota formatter.
        ("SaturatePanel.swift", "Turn your unused weekly Claude allowance"), // Saturate sizes work against Claude weekly subscription headroom.
        ("SettingsWindow.swift", "Claude Desktop"), // The specific third-party MCP client, not a coding-agent label.
        ("SettingsWindow.swift", "propagated into every project's CLAUDE.md."), // Actual brief destination file.
        ("SettingsWindow.swift", "Library/Application Support/Claude/claude_desktop_config.json"), // Claude Desktop's on-disk MCP config path.
        ("SettingsWindow.swift", "Connected. Restart Claude Desktop if you just changed this."), // Claude Desktop MCP setup status.
        ("SettingsWindow.swift", "Claude Desktop isn't installed."), // Specific application installation check.
        ("SettingsWindow.swift", "to Claude Desktop over MCP."), // Specific MCP client integration.
        ("SettingsWindow.swift", "Connected Claude Desktop. Restart it to load commandem."), // Specific MCP client setup status.
        ("SettingsWindow.swift", "Disconnected Claude Desktop."), // Specific MCP client setup status.
        ("SettingsWindow.swift", "Claude Desktop wiring failed."), // Specific MCP client setup failure.
        ("Snapshot.swift", "\"claude\":{\"session_count\":3"), // Wire-format fixture for the Claude stats source.
        ("Snapshot.swift", "24 sessions across 6 projects  (claude 12, codex 6, gemini 6)"), // Fixture counts actual provider sources.
        ("Snapshot.swift", "claude code"), // Names the actual competing product in the comparison fixture.
        ("Snapshot.swift", "\"right\":\"claude-opus\""), // Replay fixture compares two actual provider-model configurations.
        ("Snapshot.swift", "Claude"), // Provider quota fixture explicitly renders Claude and Codex accounts.
        ("Snapshot.swift", "agent/claude-4-chat-ref-links"), // Chat reference-link fixture: a real branch name the reference linker must recognize, not selected-agent copy.
        ("Snapshot.swift", "@commandem-claude-4"), // Chat reference-link fixture: a real lane address the linker must recognize.
        ("Snapshot.swift", "State: live (Claude)"), // Hover-card fixture for a lane whose agent really is Claude.
        ("BridgeStaffSnapshots.swift", "\"agent\":\"claude\""), // Staff board fixture: wire-format JSON from `squadron ls --json`, where the agent field is a provider id, not UI copy.
        ("Snapshot.swift", "reminder from claude-swiftsmall (m-de7f0bee)"), // Owned-reminder inbox fixture: free-form text an agent wrote into a real reminder's detail field (D6/t-54617d52), not selected-agent display copy.
        ("AgentAutonomySnapshots.swift", "5. How much agents may do on their own (Claude)"), // snapshot fixture text.
        ("ChatModelBulkSnapshots.swift", "Claude"), // snapshot fixture text.
        ("ChatModelBulkSnapshots.swift", "Opus is now used by 5 Claude chats and by new Claude chats."), // snapshot fixture text.
        ("ChatModelBulkSnapshots.swift", "Opus is now used by 4 Claude chats; 2 skipped because their account does not list it."), // snapshot fixture text.
        ("EditorLanguageSnapshots.swift", "id = \"claude\""), // snapshot fixture text.
        ("LimitSettingsSnapshots.swift", "Claude"), // snapshot fixture text.
        ("RelaunchDialogSnapshots.swift", "Acme Web \\u{00B7} Claude"), // snapshot fixture text.
        ("RelaunchDialogSnapshots.swift", "Nimbus \\u{00B7} Claude"), // snapshot fixture text.
        ("Snapshot.swift", "Claude style. Which of these matches what you see?"), // snapshot fixture text.
        ("Snapshot.swift", "Claude style: the parser moved into its own package."), // snapshot fixture text.
        ("Snapshot.swift", "Its CLAUDE.md is from that repository, not from you."), // instruction file name.
        ("Snapshot.swift", "CLAUDE.md changed in Commandem (your commit a1b2c3d)."), // instruction file name.
        ("Snapshot.swift", "A Claude memory file changed while the chat in Acme Web was open."), // snapshot fixture text.
        ("Snapshot.swift", "\"description\": \"A blank starting point with the core toolset.\""), // Agent Builder's Managed Agents export-preview fixture -- real JSON captured against the real CLI (U2 follow-up); the model id inside is a wire identifier, not copy.
        ("Snapshot.swift", "\"description\": \"Reviews changes for bugs and risk before they land.\","), // Agent Builder's Deploy-preview fixture (the CLI's own literal dry-run stdout for the code-reviewer persona), real JSON captured against the real CLI.
        ("Snapshot.swift", "\"description\": \"Reviews changes for bugs and risk before they land: reads the full diff,"), // Same Deploy-preview fixture family, the longest-content variant (58p's taller sibling).
        ("Snapshot.swift", "\"sw-2-bbbbbbbbbbbb\",\"name\":\"security-header-broadcast\",\"origin\":\"broadcast\""), // Fleet swarms off-screen fixtures (record + report): wire-format JSON decoded by SwarmsModel, not UI copy.
        ("Snapshot.swift", "\"sw-1-aaaaaaaaaaaa\",\"name\":\"dep-audit-payments\",\"origin\":\"conduct\""), // Fleet swarms off-screen live-running fixture: wire-format JSON decoded by SwarmsModel.Record, not UI copy.
        ("SpendWidget.swift", "Claude archive list-price estimates"), // Labels the legacy Claude-transcript estimate separately from provider/Profile reported cost.
        ("UsageDialog.swift", "claude.ai"), // Tab for the actual subscription website.
        ("UsageDialog.swift", "Claude subscription: live (from /usage)"), // Claude subscription rate windows.
        ("UsageDialog.swift", "claude.ai / other CLI draws the same quota uncounted"), // Claude subscription accounting caveat.
        ("UsageDialog.swift", "Claude activity · as of "), // Claude stats-cache activity panel.
        ("UsageDialog.swift", "From claude's own usage history (stats-cache.json)"), // Actual Claude data source.
        ("Snapshot.swift", "\"claude\":{\"captured_at\""), // Usage-pane fixture: wire JSON for `usage --json` real windows, decoded by CommandemUsage; not display copy.
        ("UsageFixtures.swift", "provider"), // Wire-format fixtures of `tokens --all-agents --json`, decoded by UsageTokens; provider ids are data.
        ("UsageFixtures.swift", "all_agents"), // Same fixture family.
        ("UsageDashboard.swift", "Cost is a Claude list-price estimate"), // Dollars exist only for Claude (the repository's price table); Codex and Gemini are stated unknown on purpose.
        ("UsageDialog.swift", "Claude quota"), // Names the Claude branch's quota read; the selected-provider branches have their own copy.
        ("UsageDialog.swift", "Exact percentages come from Claude's own /usage"), // Claude subscription windows.
        ("UsageDialog.swift", "Exact percentages from Claude's own /usage"), // Claude subscription windows.
        ("UsageDialog.swift", "Run a Claude chat to record one"), // Claude's rate-limit events are what record the window.
        ("UsageTokens.swift", "Claude"), // UsageFormat.agent: display name for the "claude" provider id, beside Codex and Gemini.
        ("UsageTokens.swift", "Claude only, at list price"), // Dollar tile: only Claude has a price table.
        ("UsageTokens.swift", "Claude cost unknown"), // Same tile, no estimate reported.
        ("UsageTokens.swift", "Claude list-price estimate"), // Same tile's label.
        ("UsageWebView.swift", "claude.ai · subscription usage"), // Embedded Claude subscription site.
        ("UsageWebView.swift", "Clears the embedded claude.ai session"), // That website's authentication session.
        ("UsageWebView.swift", "Live, authenticated claude.ai page rendered in-app."), // That website's authentication disclosure.
        ("WorkModes.swift", "claude/"), // Built-in Mission role bindings use provider/model routing IDs, never display copy.
        ("MissionLaunchFixtures.swift", "\"agent\": \"claude\", \"model\": \"sonnet\", \"effort\": \"medium\""), // Launch-card contract fixture: wire JSON for `commandem launch --json` `who`, decoded by MissionLaunchPreview; not selected-agent display copy.
        ("MissionLaunchFixtures.swift", "\"agent\": \"codex\", \"model\": \"gpt\""), // Same fixture family: wire JSON `who` for a codex-bound launch, exercising enforcement and failover rows.
        ("MissionLaunchFixtures.swift", "If codex hits its limit"), // Same fixture family: a wire `notes[]` entry naming a failover, as the real binary emits.
        ("MissionLaunchFixtures.swift", "claude has no write boundary here"), // Verbatim copies of unit 9's launch-sample JSON files (wire data, including the binary's own limit notes), not app copy.
        ("BridgeCommandFixtures.swift", "claude@a"), // Bridge command fixture: recorded chat-lane addresses (agent@lane wire form) decoded by the Bridge, not display copy.
        ("BridgeCommandFixtures.swift", "Nimbus-claude-"), // Same fixture: workbench slot names as the wire record carries them.
        ("AgentProfileSnapshots.swift", "{\"id\":\"claude-4\",\"name\":\"Skipper\""), // Agent profile fixture: wire JSON of commandem profile ls --json (agent ids and agent tags as the record carries them), not display copy.
        ("AgentProfileSnapshots.swift", "{\"id\":\"claude-1\",\"name\":\"Ember\""), // Same profile fixture family: wire JSON for the surfaces snapshot (member ids, lane tags and addresses as the record carries them), not display copy.
        ("CommitIdentitySnapshots.swift", "Atlas-claude-1"), // Commit-identity fixture: a workbench slot name from the wire record, not display copy.
        ("ProjectOverviewSnapshotData.swift", "claude-<interpolation>"), // Overview fixture: workbench slot ids, branches, dirs and tracker JSON built from the slot index, decoded as wire data.
        ("SquadronLaunchSnapshots.swift", "\"routing\":{\"agent\":\"claude\",\"model\":\"sonnet\"}"), // Squadron launch fixture: wire JSON of a swarm plan worker, decoded by the launch model.
        ("YourStepsSnapshots.swift", "claude@lane-3"), // Your Steps fixture: a recorded chat-session address (agent@lane wire form), not display copy.
        ("CloudDispatch.swift", "claude --teleport "), // Parses claude's own literal CLI output ("Resume with: claude --teleport <id>"), not app copy.
        ("CloudDispatch.swift", "__resolve-claude-bin"), // Literal hidden commandem verb name (cmd/commandem/cloudresolve.go), not display copy.
        ("CloudDispatch.swift", "empty claude path from __resolve-claude-bin"), // Internal error string naming that same verb; cloud sessions are Claude Code only.
    ]

    private static func violations(_ source: String, file: String) -> [CopyLiteral] {
        var scanner = CopyScanner(source)
        return scanner.scan().filter { hit in
            guard hit.isCopyCandidate else { return false }
            return !allowed.contains { entry in
                guard entry.file == file else { return false }
                if entry.file == "ClaudeModelCatalog.swift",
                   entry.substring == "claude-models-<interpolation>.json" {
                    return !hit.directUI && hit.text == entry.substring
                }
                // A bare provider-name exception must not allow all future
                // sentences naming that provider in the same file.
                return ["Claude", "claude", "claude.ai", "Claude Desktop", "CLAUDE_CONFIG_DIR"].contains(entry.substring)
                    ? hit.text == entry.substring
                    : hit.text.contains(entry.substring)
            }
        }
    }

    func testSetupProbeExceptionDoesNotPermitUnrelatedProviderCopy() {
        XCTAssertTrue(Self.violations(#"let cache = directory.appendingPathComponent("claude-models-\(key).json")"#,
                                      file: "ClaudeModelCatalog.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("Reconnect Claude now")"#,
                                       file: "ClaudeModelCatalog.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("claude-models-\(key).json")"#,
                                       file: "ClaudeModelCatalog.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"let copy = "Use claude-models-\(key).json with Claude""#,
                                       file: "ClaudeModelCatalog.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"let cache = "claude-models-\(key).json""#,
                                       file: "OtherView.swift").isEmpty)
        XCTAssertTrue(Self.violations(#"let probe = "claude auth status --json""#,
                                      file: "AgentSetupObservation.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("Reconnect Claude now")"#,
                                       file: "AgentSetupObservation.swift").isEmpty)
        XCTAssertTrue(Self.violations(#"let key = "CLAUDE_CONFIG_DIR""#,
                                      file: "OperationLiveFixture.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("Reconnect Claude now")"#,
                                       file: "OperationLiveFixture.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("CLAUDE_CONFIG_DIR makes Claude reply")"#,
                                       file: "OperationLiveFixture.swift").isEmpty)
        XCTAssertTrue(Self.violations(#"let key = "CLAUDE_CONFIG_DIR""#,
                                      file: "SeededDemoWorkspace.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("Reconnect Claude now")"#,
                                       file: "SeededDemoWorkspace.swift").isEmpty)
        XCTAssertFalse(Self.violations(#"Text("CLAUDE_CONFIG_DIR makes Claude reply")"#,
                                       file: "SeededDemoWorkspace.swift").isEmpty)
    }

    /// Batch 29 fixture exceptions stay narrow: each allows its own fixture
    /// sentence only, so new product copy naming Claude in the same files
    /// (or the routed Settings line written back as a literal) still fails.
    func testFixtureExceptionsDoNotPermitProductCopy() {
        XCTAssertFalse(Self.violations(#"Text("Applies to new chats of Claude only.")"#,
                                       file: "SettingsWindow.swift").isEmpty)
        XCTAssertTrue(Self.violations(#"Text("Applies to new chats of \(ChatAgentPrefs.label("claude")) only.")"#,
                                      file: "SettingsWindow.swift").isEmpty)
        for file in ["ChatModelBulkSnapshots.swift", "LimitSettingsSnapshots.swift",
                     "RelaunchDialogSnapshots.swift", "AgentAutonomySnapshots.swift",
                     "EditorLanguageSnapshots.swift", "Snapshot.swift"] {
            XCTAssertFalse(Self.violations(#"Text("Reconnect Claude now")"#, file: file).isEmpty, file)
        }
        XCTAssertTrue(Self.violations(#"BulkStatusLine(text: "Opus is now used by 5 Claude chats and by new Claude chats.")"#,
                                      file: "ChatModelBulkSnapshots.swift").isEmpty)
        XCTAssertTrue(Self.violations(#"chat("b2", "Acme Web \u{00B7} Claude", .busy(.queued))"#,
                                      file: "RelaunchDialogSnapshots.swift").isEmpty)
    }

    private func appSources() throws -> [URL] {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(at: root,
            includingPropertiesForKeys: nil).filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 100, "Guard must scan the real app sources")
        return files.sorted { $0.path < $1.path }
    }

    func testNoHardcodedAgentCopy() throws {
        for file in try appSources() {
            let source = try String(contentsOf: file, encoding: .utf8)
            for hit in Self.violations(source, file: file.lastPathComponent) {
                XCTFail("\(file.lastPathComponent):\(hit.line): hardcoded agent copy: \(hit.text). Resolve through ChatAgentPrefs.label, or document the Claude-specific site.")
            }
        }
    }

    func testUserFacingSwiftLiteralsHaveNoEmDashes() throws {
        for file in try appSources() {
            // Snapshot.swift supplies mock conversations and sample state to
            // the development capture harness, outside the normal app path.
            guard file.lastPathComponent != "Snapshot.swift" else { continue }
            let source = try String(contentsOf: file, encoding: .utf8)
            var scanner = CopyScanner(source)
            for hit in scanner.scan() where hit.hasUserCopyDash {
                XCTFail("\(file.lastPathComponent):\(hit.line): em dash in user-facing Swift copy")
            }
        }
    }

    func testEmDashGuardCatchesVisibleCopyAndIgnoresCommentsAndDirectLogs() {
        let source = #"""
        // Text("comment — only")
        /* outer /* Text("nested — comment") */ */
        Text("Visible — label")
        let tooltip = "Returned \u{2014} tooltip"
        logger.debug("Diagnostic — details")
        model.flash("Diagnostic — details")
        """#
        var scanner = CopyScanner(source)
        XCTAssertEqual(scanner.scan().filter(\.hasUserCopyDash).map(\.text), [
            "Visible — label", #"Returned \u{2014} tooltip"#, "Diagnostic — details",
        ])
    }

    func testGuardRejectsNewCopyAndDoesNotConfuseIdentifiersWithProse() {
        let source = ##"""
        // Text("Claude comment")
        /* nested /* Text("claude comment") */ comment */
        let agent = "claude"
        let model = "claude-fable-5"
        let path = "~/.claude/projects"
        Text("Open in claude")
        Text("Claude")
        Text("claude")
        let copy = "Claude is replying…"
        Text("\(ChatAgentPrefs.label("claude")) is replying…")
        Text("\(ready ? "Claude is ready" : "Waiting")")
        Text(#"Claude raw copy"#)
        Text("""
        Claude multiline copy
        """)
        """##
        XCTAssertEqual(Self.violations(source, file: "NewView.swift").map(\.text), [
            "Open in claude", "Claude", "claude", "Claude is replying…",
            "Claude is ready", "Claude raw copy", "\nClaude multiline copy\n",
        ])
        XCTAssertEqual(Self.violations(#"Text("Claude is replying")"#,
                                      file: "CommandemPanes.swift").count, 1)
        XCTAssertEqual(Self.violations(#"Text("Claude account")"#,
                                      file: "NewView.swift").count, 1)
        XCTAssertTrue(Self.violations(#"Text("Claude account")"#,
                                     file: "CommandemApp.swift").isEmpty)
    }

    func testProviderCopyAndOpenDispatchAgree() {
        for agent in ["claude", "codex", "gemini", "antigravity", "goose", "local"] {
            let name = ChatAgentPrefs.label(agent)
            XCTAssertEqual(CustomMessages.defaultReplyingLabel(agent: agent), "\(name) is replying…")
            XCTAssertEqual(ChatModePrefs.description("auto", agent: agent), "\(name) approves safe actions itself")
            XCTAssertEqual(CommandemDispatch.openArgs(project: "fixture", agent: agent),
                           ["open", "fixture", "--agent", agent])
        }
        XCTAssertEqual(CustomMessages.line("My custom message", fallback:
            CustomMessages.defaultReplyingLabel(agent: "codex")), "My custom message")
    }
}

private struct CopyLiteral {
    let text: String
    let line: Int
    let directUI: Bool
    let sourcePrefix: String
    var hasUserCopyDash: Bool {
        let hasDash = text.contains("\u{2014}") ||
            text.range(of: ##"\\#*u\{0*2014\}"##, options: .regularExpression) != nil
        guard hasDash else { return false }
        if directUI { return true }
        return sourcePrefix.range(of:
            #"\b(?:(?:logger|log|Logger|Log)\.(?:trace|debug|info|notice|warning|error|critical|fault)|NSLog|os_log)\s*\(\s*$"#,
            options: .regularExpression) == nil
    }
    var isCopyCandidate: Bool {
        guard text.localizedCaseInsensitiveContains("claude") else { return false }
        if directUI || text == "Claude" { return true }
        // Wire identifiers, filenames, paths, preference keys and model IDs
        // have no whitespace. Prose, including one-word title-case names,
        // remains checked. UI constructors never get this exclusion.
        return text.range(of: #"^(?:[a-z][A-Za-z0-9_.:/~+-]*|[.~/][A-Za-z0-9_./~+-]*|CLAUDE\.md)$"#,
                          options: .regularExpression) == nil
    }
}

// A small lexical scanner rather than a line grep: comments aren't UI, Swift
// has multiline/raw literals, and interpolations can themselves contain strings.
// Interpolated expressions are scanned as code so a routing ID inside label()
// isn't mistaken for hardcoded prose in the surrounding string.
private struct CopyScanner {
    private let chars: [Character]
    private var i = 0
    private var line = 1
    private var hits: [CopyLiteral] = []
    private static let directUIPrefix = try! NSRegularExpression(pattern:
        #"(?:Text|Label|Button|TextField|Section|Menu|help|accessibilityLabel|accessibilityHint|title:)\s*\(?\s*$"#)
    init(_ source: String) { chars = Array(source) }
    mutating func scan() -> [CopyLiteral] { code(); return hits }
    // Compared in place: this runs at least twice per source character
    // (the // and /* checks), and allocating Array(s) on every call made the
    // two whole-tree scans take 12.7 s and 10.8 s (slow-test budget, 1305.49).
    private func at(_ s: String) -> Bool {
        var j = i
        for c in s {
            guard j < chars.count, chars[j] == c else { return false }
            j += 1
        }
        return true
    }
    private mutating func advance(_ n: Int = 1) {
        for _ in 0..<n where i < chars.count {
            if chars[i] == "\n" { line += 1 }
            i += 1
        }
    }
    private mutating func code(interpolation: Bool = false) {
        var depth = 0
        while i < chars.count {
            if at("//") {
                while i < chars.count && chars[i] != "\n" { advance() }
            } else if at("/*") {
                advance(2)
                var nesting = 1
                while i < chars.count && nesting > 0 {
                    if at("/*") { nesting += 1; advance(2) }
                    else if at("*/") { nesting -= 1; advance(2) }
                    else { advance() }
                }
            } else if chars[i] == "\"" || chars[i] == "#" {
                var hashes = 0
                while i + hashes < chars.count && chars[i + hashes] == "#" { hashes += 1 }
                if i + hashes < chars.count && chars[i + hashes] == "\"" {
                    literal(hashes: hashes)
                } else { advance() }
            } else if interpolation && chars[i] == ")" {
                advance()
                if depth == 0 { return }
                depth -= 1
            } else {
                if interpolation && chars[i] == "(" { depth += 1 }
                advance()
            }
        }
    }
    private mutating func literal(hashes: Int) {
        let startLine = line
        let prefix = String(chars[max(0, i - 100)..<i])
        // Compiled once: String.range(of:options: .regularExpression) recompiled
        // this pattern for each of the ~59,000 literals in Sources (most of
        // the scan's time).
        let direct = Self.directUIPrefix.firstMatch(in: prefix, range: NSRange(prefix.startIndex..., in: prefix)) != nil
        advance(hashes)
        let quotes = at("\"\"\"") ? 3 : 1
        advance(quotes)
        let end = String(repeating: "\"", count: quotes) + String(repeating: "#", count: hashes)
        let escape = "\\" + String(repeating: "#", count: hashes)
        var text = ""
        while i < chars.count {
            if at(end) { advance(end.count); break }
            if at(escape + "(") {
                advance(escape.count + 1)
                code(interpolation: true)
                text += "<interpolation>"
            } else if at(escape) {
                // Preserve escaped spelling for exact allowlist substrings.
                text += escape
                advance(escape.count)
                if i < chars.count { text.append(chars[i]); advance() }
            } else { text.append(chars[i]); advance() }
        }
        hits.append(CopyLiteral(text: text, line: startLine, directUI: direct, sourcePrefix: prefix))
    }
}
