import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API receiving controls. CLI is an owned literal-output script;
/// no Settings, auth lookup, real provider or owner App is invoked.
@MainActor
final class ModelMenuColdCatalogueTests: XCTestCase {
    private let aliases = ["default", "opus", "fable", "sonnet", "haiku"]
    private final class Inputs: ObservableObject {
        @Published var agent: String
        @Published var model = "default"
        @Published var account: String
        var modelWrites: [String] = []
        init(agent: String, account: String = "default") { self.agent = agent; self.account = account }
    }
    private struct MountedPill: View {
        @ObservedObject var input: Inputs
        let path: String
        var body: some View {
            ComposerProviderPill(agent: $input.agent,
                model: Binding(get: { input.model }, set: { input.modelWrites.append($0); input.model = $0 }),
                commandemPath: path, account: input.account,
                accountSelection: $input.account)
        }
    }
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect { frameRect }
    }
    private func declaration(_ ids: [String], labels: [String: String] = [:]) throws -> Data {
        let models = ids.map { ["id": $0, "label": labels[$0] ?? "Declared " + $0] }
        return try JSONSerialization.data(withJSONObject: ["schema_version": 1, "catalog": [
            ["id": "claude", "label": "Claude", "models": ["static": models,
             "discover_cmd": ["model", "--agent", "claude", "--json"], "effort_levels": []]]]])
    }
    private func withColdClaude(_ body: () async throws -> Void) async throws {
        let state = ClaudeModelCatalog.shared
        let saved = state.snapshotForTesting()
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent("model-cache-owned-" + UUID().uuidString)
        state.resetForTesting(directory: directory)
        defer {
            state.restoreForTesting(saved)
            XCTAssertEqual(state.snapshotForTesting(), saved, "catalogue fixture must restore exact prior state")
            if FileManager.default.fileExists(atPath: directory.path) {
                XCTAssertNoThrow(try FileManager.default.removeItem(at: directory))
            }
        }
        do { try await body() } catch { await drainLateRefreshes(state); throw error }
        await drainLateRefreshes(state)
    }
    /// A mounted pill queues `Task { refreshCatalogue }` when its menu is made.
    /// Such a task can start after the case that made it has returned. It then
    /// takes the shared per-account `refreshing` slot of whichever case runs
    /// next and holds it while it works against the earlier case's (deleted)
    /// CLI, so the next case's own refresh is skipped and never retried.
    /// Let those tasks start and finish before the catalogue is restored.
    private func drainLateRefreshes(_ state: ClaudeModelCatalog) async {
        try? await Task.sleep(nanoseconds: 50_000_000) // queued tasks start
        let deadline = ProcessInfo.processInfo.systemUptime + 5
        while state.isRefreshing(), ProcessInfo.processInfo.systemUptime < deadline {
            try? await Task.sleep(nanoseconds: 20_000_000)
        }
    }
    /// Control for the drain: a refresh a case leaves queued must be finished
    /// before the next case starts, or it holds that case's refresh slot.
    func testALateRefreshFromAnEarlierCaseCannotHoldTheNextCasesSlot() async throws {
        try await withColdClaude {
            let state = ClaudeModelCatalog.shared
            Task { @MainActor in
                await state.refresh(commandemPath: "/nonexistent/late-pill-cli") { _, _ in
                    try? await Task.sleep(nanoseconds: 400_000_000)
                    return .init(ok: false, output: "", stderr: "late", exitCode: 1)
                }
            }
        }
        try await withColdClaude {
            try await Task.sleep(nanoseconds: 60_000_000)
            XCTAssertFalse(ClaudeModelCatalog.shared.isRefreshing(),
                           "LATE_REFRESH_HOLDS_NEXT_CASES_SLOT: an earlier case's refresh is still in flight")
        }
    }
    func testColdClaudeAlwaysOffersBuiltInAliasFloor() async throws {
        try await withColdClaude {
            let choices = ChatProviderModels.models(for: "claude", selected: "fixture-custom-preserved", preferencesRaw: "")
            for alias in aliases { XCTAssertTrue(choices.contains(alias), "COLD_CLAUDE_ALIAS_FLOOR_MISSING: \(alias) actual=\(choices)") }
            XCTAssertTrue(choices.contains("fixture-custom-preserved"))
            var config = AgentModelCatalogConfig()
            var hidden = AgentModelCatalogConfig.Provider()
            hidden.hiddenModels = aliases
            config.providers["claude"] = hidden
            let hiddenChoices = ChatProviderModels.models(for: "claude", selected: "fixture-custom-preserved",
                preferencesRaw: AgentModelPreferences.encode(config))
            for alias in aliases {
                XCTAssertTrue(hiddenChoices.contains(alias), "CLAUDE_BUILTIN_FLOOR_CANNOT_BE_HIDDEN: \(alias) actual=\(hiddenChoices)")
            }
        }
    }
    func testUnavailableAliasNeverInventsAnOldVersion() async throws {
        try await withColdClaude {
            for alias in aliases where alias != "default" {
                XCTAssertEqual(ChatModelPrefs.label(alias), alias.capitalized + " (latest)", "COLD_CLAUDE_STALE_ALIAS_VERSION")
            }
        }
    }
    private struct FakeCLI {
        let root, path, calls: URL
        func recordedCalls() -> [String] { (try? String(contentsOf: calls, encoding: .utf8))?.split(separator: "\n").map(String.init) ?? [] }
    }
    private func fakeCLI(declaredIDs: [String] = ["fixture-claude-declared"],
                         declaredLabels: [String: String] = [:],
                         discovery: String? = nil) throws -> FakeCLI {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("model-menu-owned-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let path = root.appendingPathComponent("owned-commandem"), calls = root.appendingPathComponent("argv.log")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let declared = String(decoding: try declaration(declaredIDs, labels: declaredLabels), as: UTF8.self)
        let claudeDiscovery = discovery ?? #"{"agent":"claude","catalog":[{"id":"fixture-claude-discovered"}],"alias_targets":{"fable":{"id":"fixture-fable-current","name":"Fixture Fable current"}}}"#
        let body = """
        #!/bin/sh
        printf '%s\\n' "$*" >> \(quote(calls.path))
        case "$1" in
          provider) printf '%s\\n' '{"profiles":[]}' ;;
          clis) printf '%s\\n' \(quote(declared)) ;;
          model)
            case "$3" in
              claude) printf '%s\\n' \(quote(claudeDiscovery)) ;;
              codex) printf '%s\\n' '{"agent":"codex","models":["fixture-codex-account-model"],"efforts":{"fixture-codex-account-model":["low","high"]}}' ;;
              *) exit 73 ;;
            esac ;;
          *) exit 74 ;;
        esac
        """
        try body.write(to: path, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
        return .init(root: root, path: path, calls: calls)
    }
    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
    private func coordinator(_ host: NSView) throws -> DeferredMenu.Coordinator {
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
            $0.accessibilityLabel()?.hasPrefix("Agent, ") == true && $0.target is DeferredMenu.Coordinator
        })
        return try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
    }
    private func modelRows(_ menu: NSMenu) throws -> [NSMenuItem] {
        try wholeModelGroup(menu).filter {
            !$0.isSeparatorItem && !$0.isSectionHeader && $0.action != nil && $0.title != "Other model…"
        }
    }
    private func withMounted(_ input: Inputs, cli: FakeCLI,
                             body: (NSHostingView<AnyView>) async throws -> Void) async throws {
        _ = NSApplication.shared
        let suite = "model-menu-owned-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: AnyView(MountedPill(input: input, path: cli.path.path).defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: 650, height: 70)
        let window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 650, height: 70),
                                   styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.contentView = host; window.orderFront(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        try await body(host)
    }
    /// The old expectation evaluated off the main thread and returned false
    /// there, and `makePrimaryMenu` only enqueues the catalogue refresh.
    /// Under load that waiter never sampled a published catalogue, so the
    /// 60 s ceiling expired even after the CLI had written its receipt.
    /// Yield runs the refresh task; layout publishes the offscreen pill.
    private func waitFor(_ predicate: @escaping @MainActor () -> Bool) async {
        let start = ProcessInfo.processInfo.systemUptime
        let deadline = start + 60
        while ProcessInfo.processInfo.systemUptime < deadline {
            if predicate() { return }
            await Task.yield()
            for case let window as FixtureWindow in NSApp.windows {
                window.contentView?.layoutSubtreeIfNeeded()
            }
            if predicate() { return }
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        let waited = ProcessInfo.processInfo.systemUptime - start
        XCTFail("WAIT_TIMEOUT waited=\(String(format: "%.2f", waited))s bound=60s; \(FlakeDiagnostics.load())")
    }
    func testColdMountedClaudeComposerLoadsActualFakeCatalogueWithoutSettings() async throws {
        let cli = try fakeCLI()
        defer { try? FileManager.default.removeItem(at: cli.root) }
        try await withColdClaude {
            // Discriminating delivery control: the very same actual script must
            // first populate full choices through the existing production API.
            let probe = ClaudeModelCatalog()
            await probe.refresh(commandemPath: cli.path.path)
            XCTAssertTrue(ClaudeModelCatalog.choices.contains("fixture-claude-discovered"), "MODEL_MENU_INSTRUMENT_INVALID: owned CLI discovery not accepted")
            XCTAssertTrue(cli.recordedCalls().contains("model --agent claude --json"), "MODEL_MENU_INSTRUMENT_INVALID: owned command not delivered")
            print("MODEL_MENU_FAKE_CLI_PROBE accepted=\(ClaudeModelCatalog.choices.contains("fixture-claude-discovered")) calls=\(cli.recordedCalls())")
            ClaudeModelCatalog.shared.resetForTesting(directory: cli.root.appendingPathComponent("cold-cache"))
            try Data().write(to: cli.calls, options: .atomic)
            let input = Inputs(agent: "claude")
            try await withMounted(input, cli: cli) { host in
                _ = try coordinator(host).makePrimaryMenu()
                // The CLI call being recorded only says the script started; the
                // catalogue publishes its choices after the output is parsed.
                // Wait for the published state the rows are built from.
                await waitFor {
                    cli.recordedCalls().contains("model --agent claude --json")
                        && ClaudeModelCatalog.choices.contains("fixture-claude-discovered")
                }
                let rows = try modelRows(coordinator(host).makePrimaryMenu())
                print("MODEL_MENU_ACTUAL agent=claude calls=\(cli.recordedCalls()) rows=\(rows.map(\.title))")
                XCTAssertTrue(rows.contains { $0.title == "fixture-claude-discovered" }, "COLD_COMPOSER_IGNORED_AVAILABLE_CLAUDE_CATALOGUE")
                XCTAssertTrue(input.modelWrites.isEmpty, "refresh cannot change the selected model")
            }
        }
    }
    func testCodexCatalogueUsesItsOwnAccountAndModelAction() async throws {
        let cli = try fakeCLI()
        defer { try? FileManager.default.removeItem(at: cli.root) }
        let account = "fixture-codex-" + UUID().uuidString.lowercased()
        let input = Inputs(agent: "codex", account: account)
        try await withMounted(input, cli: cli) { host in
            _ = try coordinator(host).makePrimaryMenu()
            // The argv line is written when the script starts; the row exists only after
            // its output is parsed and published under this account's key.
            await waitFor {
                cli.recordedCalls().contains("model --agent codex --json --account " + account)
                    && ChatProviderModels.codexModels(for: account).contains("fixture-codex-account-model")
            }
            let rows = try modelRows(coordinator(host).makePrimaryMenu())
            print("MODEL_MENU_ACTUAL agent=codex account=\(account) calls=\(cli.recordedCalls()) rows=\(rows.map(\.title))")
            let target = try XCTUnwrap(rows.first { $0.title == "fixture-codex-account-model" })
            XCTAssertFalse(rows.contains { $0.title == "fixture-claude-discovered" || $0.title == "fixture-claude-declared" })
            XCTAssertFalse(cli.recordedCalls().contains { $0.contains("--agent claude") })
            let sender = try XCTUnwrap(target.target as? NSObject)
            _ = sender.perform(try XCTUnwrap(target.action), with: target)
            XCTAssertEqual(input.modelWrites, ["fixture-codex-account-model"])
            XCTAssertEqual(input.agent, "codex"); XCTAssertEqual(input.account, account)
        }
    }
    func testClaudeOtherModelEntrySendsTheVerbatimValueThroughItsActualPopover() async throws {
        let cli = try fakeCLI()
        defer { try? FileManager.default.removeItem(at: cli.root) }
        try await withColdClaude {
            let input = Inputs(agent: "claude")
            try await withMounted(input, cli: cli) { host in
                let menu = try coordinator(host).makePrimaryMenu()
                let other = try XCTUnwrap(menu.allItems.first { $0.title == "Other model…" })
                let handler = try XCTUnwrap(other.target as? NSObject)
                let existing = Set(NSApp.windows.map(ObjectIdentifier.init))
                _ = handler.perform(try XCTUnwrap(other.action), with: other)
                @MainActor func fields() -> [NSTextField] {
                    NSApp.windows.filter { !existing.contains(ObjectIdentifier($0)) }.flatMap {
                        $0.contentView.map(descendants) ?? []
                    }.compactMap { $0 as? NSTextField }.filter { $0.placeholderString == "Model ID" }
                }
                defer {
                    for window in NSApp.windows where !existing.contains(ObjectIdentifier(window)) {
                        window.orderOut(nil); window.close()
                    }
                }
                await waitFor { !fields().isEmpty }
                let field = try XCTUnwrap(fields().first)
                let literal = " owned-claude-model:verbatim "
                field.stringValue = literal
                field.delegate?.controlTextDidChange?(Notification(name: NSControl.textDidChangeNotification, object: field))
                // SwiftUI's Button need not have an NSButton backing view.
                // Walk only the newly owned popover's public accessibility tree.
                var pending: [NSObject] = NSApp.windows.filter { !existing.contains(ObjectIdentifier($0)) }
                    .compactMap { $0.contentView }
                var seen = Set<ObjectIdentifier>()
                var pressTarget: NSObject?
                while let node = pending.popLast(), seen.count < 2000 {
                    guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                    if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
                    let label: String?
                    let children: NSArray?
                    if let accessible = node as? any NSAccessibilityProtocol {
                        label = accessible.accessibilityLabel()
                        children = accessible.accessibilityChildren() as NSArray?
                    } else {
                        label = (node as AnyObject).accessibilityLabel?()
                        children = (node as AnyObject).accessibilityChildren?() as NSArray?
                    }
                    if label == "Use model", node.responds(to: NSSelectorFromString("accessibilityPerformPress")) {
                        pressTarget = node; break
                    }
                    if let children { pending.append(contentsOf: children.compactMap { $0 as? NSObject }) }
                    if let view = node as? NSView { pending.append(contentsOf: view.subviews) }
                }
                if let pressTarget {
                    let delivered = (pressTarget as? any NSAccessibilityProtocol)?.accessibilityPerformPress()
                        ?? (pressTarget as AnyObject).accessibilityPerformPress?() ?? false
                    XCTAssertTrue(delivered, "MODEL_OTHER_INSTRUMENT_INVALID: actual accessibility press refused")
                    print("MODEL_OTHER_SUBMIT actual_accessibility_press=\(delivered)")
                } else {
                    let action = try XCTUnwrap(field.action, "MODEL_OTHER_INSTRUMENT_INVALID: neither accessible button nor real text-field submit action")
                    XCTAssertTrue(field.sendAction(action, to: field.target), "MODEL_OTHER_INSTRUMENT_INVALID: actual TextField submit refused")
                    print("MODEL_OTHER_SUBMIT actual_textfield_submit=true")
                }
                await waitFor { input.modelWrites.count == 1 }
                XCTAssertEqual(input.modelWrites, [literal])
                XCTAssertEqual(input.model, literal)
                XCTAssertEqual(input.agent, "claude")
                let config = AgentModelPreferences.decode()
                XCTAssertTrue(config.providers["claude"]?.customModels.contains(literal) == true)
                XCTAssertFalse(config.providers["codex"]?.customModels.contains(literal) == true)
                print("MODEL_OTHER_ACTUAL provider=claude writes=\(input.modelWrites.count) verbatim=\(input.model == literal)")
            }
        }
    }

    func testOldClaudeModelRowCannotWriteAfterSwitchingToCodexAccount() async throws {
        let cli = try fakeCLI()
        defer { try? FileManager.default.removeItem(at: cli.root) }
        try await withColdClaude {
            let input = Inputs(agent: "claude")
            try await withMounted(input, cli: cli) { host in
                _ = try coordinator(host).makePrimaryMenu()
                // The argv line is written when the script starts. The row
                // exists only after that output is parsed into the catalogue.
                await waitFor {
                    cli.recordedCalls().contains("model --agent claude --json")
                        && ClaudeModelCatalog.choices.contains("fixture-claude-discovered")
                }
                let row = try XCTUnwrap(modelRows(coordinator(host).makePrimaryMenu()).first {
                    $0.title == "fixture-claude-discovered"
                })
                let originalHandler = try XCTUnwrap(row.target as? NSObject)
                let originalAction = try XCTUnwrap(row.action)
                input.agent = "codex"
                input.account = "fixture-codex-replacement"
                _ = originalHandler.perform(originalAction, with: row)
                XCTAssertTrue(input.modelWrites.isEmpty)
                XCTAssertEqual(input.model, "default")
                XCTAssertEqual(input.agent, "codex")
                XCTAssertEqual(input.account, "fixture-codex-replacement")
            }
        }
    }

    func testCodexRenderFixtureRestoresTheExactPreviouslyLoadedCatalogue() async throws {
        let cli = try fakeCLI()
        defer { try? FileManager.default.removeItem(at: cli.root) }
        let previous = ChatProviderModels.snapshotCodexForTesting()
        defer { ChatProviderModels.restoreCodexForTesting(previous) }
        await ChatProviderModels.refreshCodex(commandemPath: cli.path.path, account: "default", force: true)
        XCTAssertEqual(ChatProviderModels.codexModels(), ["fixture-codex-account-model"])
        let seeded = ChatProviderModels.snapshotCodexForTesting()
        ChatProviderModels.resetCodexForTesting()
        XCTAssertEqual(ChatProviderModels.codexModels(), [])
        ChatProviderModels.restoreCodexForTesting(seeded)
        XCTAssertEqual(ChatProviderModels.snapshotCodexForTesting(), seeded)
        XCTAssertEqual(ChatProviderModels.codexModels(), ["fixture-codex-account-model"])
        XCTAssertEqual(ChatProviderModels.efforts(for: "codex", model: "fixture-codex-account-model"), ["default", "low", "high"])
    }

    // Unlike modelRows(), span the whole model group: the root rows and the
    // nested "Pinned versions" or "More models" submenu, headers included.
    private func wholeModelGroup(_ menu: NSMenu) throws -> [NSMenuItem] {
        let group = menu.modelGroup()
        XCTAssertFalse(group.isEmpty, "the root menu must open with a Model (this chat) group")
        return group
    }

    func testLiteralOtherModelIDKeepsItsActionAndDoesNotDuplicateTheEntryCommand() async throws {
        let literal = "Other model…"
        let cli = try fakeCLI(declaredIDs: [], discovery: #"{"agent":"claude","catalog":[{"id":"Other model…"}]}"#)
        defer { try? FileManager.default.removeItem(at: cli.root) }
        try await withColdClaude {
            await ClaudeModelCatalog.shared.refresh(commandemPath: cli.path.path, force: true)
            XCTAssertTrue(ClaudeModelCatalog.choices.contains(literal), "MODEL_COMMAND_INSTRUMENT_INVALID: literal ID not admitted")
            let input = Inputs(agent: "claude")
            try await withMounted(input, cli: cli) { host in
                let selectable = try wholeModelGroup(coordinator(host).makePrimaryMenu()).filter {
                    !$0.isSectionHeader && !$0.isSeparatorItem && $0.action != nil && $0.isEnabled
                }
                XCTAssertEqual(Set(selectable.map(\.title)).count, selectable.count,
                               "LITERAL_MODEL_ID_MUST_NOT_DUPLICATE_THE_ENTRY_COMMAND_TITLE")
                let literalRow = try XCTUnwrap(selectable.first { $0.title == literal })
                XCTAssertEqual(selectable.last?.title, "Other model… (enter ID)", "DISTINCT_ENTRY_COMMAND_MUST_REMAIN_LAST")
                let handler = try XCTUnwrap(literalRow.target as? NSObject)
                _ = handler.perform(try XCTUnwrap(literalRow.action), with: literalRow)
                XCTAssertEqual(input.modelWrites, [literal], "literal row must still select its exact provider ID")
                XCTAssertEqual(input.model, literal)
            }
        }
    }

    func testClaudeGroupedMenuKeepsUniquePinnedRowsAndExactAliasCheckboxIdentity() async throws {
        let ids = ["claude-fable-5-2", "claude-opus-4-6", "claude-sonnet-4-5",
                   "claude-sonnet-4-5-20250929", "claude-sonnet-4-5-20251001",
                   "claude-sonnet-4-10", "claude-sonnet-4-9", "claude-3-7-sonnet-20250219",
                   "claude-haiku-4-5", "fixture-unknown-model"]
        let labels = ["claude-fable-5-2": "Fable 5.2", "claude-opus-4-6": "Opus 4.6",
                      "claude-sonnet-4-5": "Sonnet 4.5", "claude-sonnet-4-5-20250929": "Sonnet 4.5",
                      "claude-sonnet-4-5-20251001": "Sonnet 4.5", "claude-sonnet-4-10": "Sonnet 4.10",
                      "claude-sonnet-4-9": "Sonnet 4.9", "claude-3-7-sonnet-20250219": "Sonnet 3.7",
                      "claude-haiku-4-5": "Haiku 4.5", "fixture-unknown-model": "fixture-unknown-model"]
        let targets = ["fable": ["id": "claude-fable-5-2", "name": "Fable 5.2"],
                       "opus": ["id": "claude-opus-4-6", "name": "Opus 4.6"],
                       "sonnet": ["id": "claude-sonnet-4-5", "name": "Sonnet 4.5"],
                       "haiku": ["id": "claude-haiku-4-5", "name": "Haiku 4.5"]]
        let wire: [String: Any] = ["agent": "claude", "catalog": ids.map { ["id": $0] }, "alias_targets": targets]
        let discovery = String(decoding: try JSONSerialization.data(withJSONObject: wire), as: UTF8.self)
        let cli = try fakeCLI(declaredIDs: ids, declaredLabels: labels, discovery: discovery)
        defer { try? FileManager.default.removeItem(at: cli.root) }
        try await withColdClaude {
            await ClaudeModelCatalog.shared.refresh(commandemPath: cli.path.path, force: true)
            XCTAssertTrue(cli.recordedCalls().contains("model --agent claude --json"), "MODEL_GROUP_INSTRUMENT_INVALID: fake discovery not delivered")
            XCTAssertEqual(Set(ClaudeModelCatalog.choices), Set(aliases + ids), "MODEL_GROUP_INSTRUMENT_INVALID: offered IDs were not accepted")
            let input = Inputs(agent: "claude")
            input.model = "sonnet"
            try await withMounted(input, cli: cli) { host in
                let menu = try coordinator(host).makePrimaryMenu()
                let group = try wholeModelGroup(menu)
                let headers = group.filter(\.isSectionHeader).map(\.title)
                XCTAssertTrue(menu.items.contains { $0.title == "Pinned versions" && $0.submenu != nil },
                              "CLAUDE_MENU_GROUPS_MISSING: pinned versions belong in a submenu")
                XCTAssertTrue(headers.contains("Sonnet") && headers.contains("Other IDs"),
                              "CLAUDE_MENU_GROUPS_MISSING: family headers \(headers)")
                XCTAssertEqual(group.last(where: { $0.action != nil })?.title, "Other model…", "OTHER_MODEL_MUST_END_MODEL_GROUP")
                let rows = group.filter { !$0.isSeparatorItem && !$0.isSectionHeader && $0.action != nil && $0.title != "Other model…" }
                XCTAssertEqual(Set(rows.map(\.title)).count, rows.count, "CLAUDE_MODEL_TITLES_COLLIDE: \(rows.map(\.title))")
                var delivered: [String: [NSMenuItem]] = [:]
                var orderedIDs: [String] = []
                // Read identity through each real menu action instead of adding
                // test-only ID metadata or depending on a proposed API.
                for row in rows {
                    let before = input.modelWrites.count
                    let handler = try XCTUnwrap(row.target as? NSObject)
                    _ = handler.perform(try XCTUnwrap(row.action), with: row)
                    XCTAssertEqual(input.modelWrites.count, before + 1, "MODEL_GROUP_INSTRUMENT_INVALID: action did not deliver exactly once")
                    guard input.modelWrites.count == before + 1 else { continue }
                    let id = input.modelWrites[before]
                    delivered[id, default: []].append(row)
                    orderedIDs.append(id)
                }
                XCTAssertEqual(Set(delivered.keys), Set(aliases + ids))
                XCTAssertTrue(delivered.values.allSatisfy { $0.count == 1 }, "EACH_EXACT_MODEL_ID_MUST_APPEAR_ONCE")
                XCTAssertEqual(Array(orderedIDs.prefix(5)), ["default", "fable", "opus", "sonnet", "haiku"])
                let alias = try XCTUnwrap(delivered["sonnet"]?.first)
                let pinned = try XCTUnwrap(delivered["claude-sonnet-4-5"]?.first)
                XCTAssertEqual(alias.title, "Sonnet (latest: 4.5)")
                XCTAssertTrue(pinned.title.contains("Sonnet 4.5") && pinned.title.contains("pinned"))
                XCTAssertEqual(alias.state, .on, "STORED_ALIAS_MUST_KEEP_ITS_OWN_CHECKBOX")
                XCTAssertEqual(pinned.state, .off, "ALIAS_TARGET_IS_A_DISTINCT_PINNED_SELECTION")
                XCTAssertEqual(rows.filter { $0.state == .on }.count, 1)
                XCTAssertTrue(try XCTUnwrap(delivered["claude-sonnet-4-5-20250929"]?.first).title.contains("2025-09-29"))
                XCTAssertTrue(try XCTUnwrap(delivered["claude-sonnet-4-5-20251001"]?.first).title.contains("2025-10-01"))
                XCTAssertEqual(delivered["fixture-unknown-model"]?.first?.title, "fixture-unknown-model")
                XCTAssertLessThan(try XCTUnwrap(orderedIDs.firstIndex(of: "claude-sonnet-4-10")),
                                  try XCTUnwrap(orderedIDs.firstIndex(of: "claude-sonnet-4-9")), "VERSIONS_REQUIRE_NUMERIC_SORT")
                XCTAssertLessThan(try XCTUnwrap(orderedIDs.firstIndex(of: "claude-sonnet-4-5-20251001")),
                                  try XCTUnwrap(orderedIDs.firstIndex(of: "claude-sonnet-4-5-20250929")))
                // Rebuilding clears Coordinator.handlers. Retain both actual
                // targets/actions before the first rebuild so the second old
                // row remains an intentional, valid action receiver.
                let selections = [(pinned, "claude-sonnet-4-5", try XCTUnwrap(pinned.target as? NSObject), try XCTUnwrap(pinned.action)),
                                  (alias, "sonnet", try XCTUnwrap(alias.target as? NSObject), try XCTUnwrap(alias.action))]
                for (row, value, handler, action) in selections {
                    _ = handler.perform(action, with: row)
                    XCTAssertEqual(input.model, value, "MENU_ACTION_MUST_PRESERVE_EXACT_STORED_ID")
                    let current = try wholeModelGroup(coordinator(host).makePrimaryMenu())
                        .filter { $0.state == .on && !$0.isSectionHeader }
                    // A selected pinned model is checked at the root and in its
                    // own submenu; every checked row must still be that one model.
                    XCTAssertEqual(Set(current.map(\.title)), [row.title], "CHECKBOX_IDENTITY_MUST_FOLLOW_THE_STORED_ALIAS_OR_PIN")
                }
            }
        }
    }

}
