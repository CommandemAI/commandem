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
    private func declaration(_ ids: [String]) throws -> Data {
        let models = ids.map { ["id": $0, "label": "Declared " + $0] }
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
        try await body()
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
    private func fakeCLI() throws -> FakeCLI {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("model-menu-owned-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let path = root.appendingPathComponent("owned-commandem"), calls = root.appendingPathComponent("argv.log")
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let declared = String(decoding: try declaration(["fixture-claude-declared"]), as: UTF8.self)
        let body = """
        #!/bin/sh
        printf '%s\\n' "$*" >> \(quote(calls.path))
        case "$1" in
          provider) printf '%s\\n' '{"profiles":[]}' ;;
          clis) printf '%s\\n' \(quote(declared)) ;;
          model)
            case "$3" in
              claude) printf '%s\\n' '{"agent":"claude","catalog":[{"id":"fixture-claude-discovered"}],"alias_targets":{"fable":{"id":"fixture-fable-current","name":"Fixture Fable current"}}}' ;;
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
        let start = try XCTUnwrap(menu.items.firstIndex { $0.isSectionHeader && $0.title == "Model" })
        return Array(menu.items.dropFirst(start + 1).prefix { !$0.isSeparatorItem && !$0.isSectionHeader })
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
    private func waitFor(_ predicate: @escaping @MainActor () -> Bool) async {
        let ready = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
            guard Thread.isMainThread else { return false }
            return MainActor.assumeIsolated { predicate() }
        }, object: nil)
        await fulfillment(of: [ready], timeout: 3)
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
                await waitFor { cli.recordedCalls().contains("model --agent claude --json") }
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
            await waitFor { cli.recordedCalls().contains("model --agent codex --json --account " + account) }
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
                let other = try XCTUnwrap(menu.items.first { $0.title == "Other model…" })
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
                await waitFor { cli.recordedCalls().contains("model --agent claude --json") }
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

}
