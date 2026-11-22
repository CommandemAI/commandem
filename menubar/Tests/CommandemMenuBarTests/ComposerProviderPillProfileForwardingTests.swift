import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Forwarding contract for supplied Profile items. Pending state, inherited
/// preference mutation, and busy-turn transitions remain the pane's existing
/// behavior; these fixtures do not claim to execute those state transitions.
@MainActor
final class ComposerProviderPillProfileForwardingTests: XCTestCase {
    private final class Inputs {
        var agent: String
        var model = "default"
        var effort = "default"
        var builds = 0
        var label = "synthetic"
        var actions: [String] = []
        init(agent: String) { self.agent = agent }
    }

    private struct Fixture {
        let window: NSWindow
        let host: NSHostingView<AnyView>
        let coordinator: DeferredMenu.Coordinator
        func close() {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func withPill(_ inputs: Inputs,
                          items: @escaping () -> [DeferredMenu.Item],
                          check: (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let suiteName = "commandem-profile-forwarding-test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suiteName))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suiteName)
        }
        let pill = ComposerProviderPill(
            agent: Binding(get: { inputs.agent }, set: { inputs.agent = $0 }),
            model: Binding(get: { inputs.model }, set: { inputs.model = $0 }),
            commandemPath: nil,
            account: "default", profileItems: items)
        let host = NSHostingView(rootView: AnyView(pill.defaultAppStorage(defaults)))
        host.frame = .init(x: 0, y: 0, width: 400, height: 50)
        let window = NSWindow(contentRect: .init(x: -10000, y: -10000, width: 400, height: 50),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer {
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
        host.layoutSubtreeIfNeeded()
        let buttons = descendants(host).compactMap { $0 as? NSButton }.filter {
            ($0.accessibilityLabel()?.hasPrefix("Agent, ") ?? false)
                && $0.target is DeferredMenu.Coordinator
        }
        XCTAssertEqual(buttons.count, 1)
        let button = try XCTUnwrap(buttons.first)
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        try check(Fixture(window: window, host: host, coordinator: coordinator))
    }

    private func profileRows(_ menu: NSMenu) throws -> [NSMenuItem] {
        let start = try XCTUnwrap(menu.items.firstIndex {
            $0.isSectionHeader && $0.title == "Profile"
        })
        var rows = Array(menu.items.dropFirst(start + 1).prefix { !$0.isSectionHeader })
        // The shared menu adds a separating rule before its next section.
        while rows.last?.isSeparatorItem == true { rows.removeLast() }
        return rows
    }

    private func fire(_ row: NSMenuItem) throws {
        XCTAssertTrue(row.isEnabled)
        let target = try XCTUnwrap(row.target as? NSObject)
        _ = target.perform(try XCTUnwrap(row.action), with: row)
    }

    func testPendingCheckedAndPreferenceRowsReachActualNativeMenuUnchanged() throws {
        let input = Inputs(agent: "claude")
        try withPill(input, items: {
            input.builds += 1
            return [
                .init(title: "default", checked: false) { input.actions.append("default") },
                .init(title: "synthetic (after current turn)", checked: true) {
                    input.actions.append("synthetic")
                },
                .separator,
                .init(title: "Use default as global default") { input.actions.append("global") },
                .init(title: "Use inherited account (inherited)") { input.actions.append("inherited") }
            ]
        }) { fixture in
            XCTAssertEqual(input.builds, 0, "mounting a closed picker must not materialize Profile rows")
            let rows = try profileRows(fixture.coordinator.makePrimaryMenu())
            XCTAssertEqual(rows.map(\.title), ["default", "synthetic (after current turn)", "",
                "Use default as global default", "Use inherited account (inherited)"])
            guard rows.count == 5 else { return }
            XCTAssertEqual(rows[0].state, .off)
            XCTAssertEqual(rows[1].state, .on)
            XCTAssertTrue(rows[2].isSeparatorItem)
            XCTAssertTrue(input.actions.isEmpty)
            try fire(rows[1])
            XCTAssertEqual(input.actions, ["synthetic"])
            XCTAssertEqual(input.agent, "claude")
            XCTAssertEqual(input.model, "default")
            XCTAssertEqual(input.effort, "default")
        }
    }

    func testGlobalAndInheritedCallbacksAreEachForwardedExactlyOnce() throws {
        let input = Inputs(agent: "codex")
        try withPill(input, items: {
            [.init(title: "default", checked: true) { input.actions.append("default") },
             .init(title: "Use default as global default") { input.actions.append("global") },
             .init(title: "Use inherited account (inherited)") { input.actions.append("inherited") }]
        }) { fixture in
            let rows = try profileRows(fixture.coordinator.makePrimaryMenu())
            try fire(try XCTUnwrap(rows.first { $0.title == "Use default as global default" }))
            XCTAssertEqual(input.actions, ["global"])
            try fire(try XCTUnwrap(rows.first { $0.title == "Use inherited account (inherited)" }))
            XCTAssertEqual(input.actions, ["global", "inherited"])
            XCTAssertEqual(input.agent, "codex")
            XCTAssertEqual(input.model, "default")
            XCTAssertEqual(input.effort, "default")
        }
    }

    func testProfileSupplierIsLazyAndReevaluatesAtEachNativeMenuConstruction() throws {
        let input = Inputs(agent: "gemini")
        try withPill(input, items: {
            input.builds += 1
            let delivered = input.label
            return [.init(title: delivered, checked: true) { input.actions.append(delivered) }]
        }) { fixture in
            XCTAssertEqual(input.builds, 0)
            let first = try profileRows(fixture.coordinator.makePrimaryMenu())
            XCTAssertEqual(input.builds, 1)
            XCTAssertEqual(first.map(\.title), ["synthetic"])
            input.label = "fresh-profile"
            let next = try profileRows(fixture.coordinator.makePrimaryMenu())
            XCTAssertEqual(input.builds, 2, "menu content must not be cached across openings")
            XCTAssertEqual(next.map(\.title), ["fresh-profile"])
            try fire(try XCTUnwrap(next.first { $0.title == "fresh-profile" }))
            XCTAssertEqual(input.actions, ["fresh-profile"])
            XCTAssertEqual(input.agent, "gemini")
            XCTAssertEqual(input.model, "default")
            XCTAssertEqual(input.effort, "default")
        }
    }

    func testUnsupportedProviderNeverEvaluatesSuppliedProfileItems() throws {
        // Grok left this list when it gained named accounts (16687a3c6); an ACP preset is the
        // built-in-adjacent provider that still has no profile support.
        XCTAssertTrue(AgentAccountProfiles.supports("grok"))
        for provider in ["local", "api:synthetic", "acp:opencode"] {
            XCTAssertFalse(AgentAccountProfiles.supports(provider), provider)
            let input = Inputs(agent: provider)
            try withPill(input, items: {
                input.builds += 1
                return [.init(title: "must not appear") { input.actions.append("unexpected") }]
            }) { fixture in
                XCTAssertEqual(input.builds, 0)
                let menu = fixture.coordinator.makePrimaryMenu()
                XCTAssertFalse(menu.items.contains { $0.title == "Profile" || $0.title == "must not appear" })
                XCTAssertEqual(input.builds, 0)
                XCTAssertTrue(input.actions.isEmpty)
            }
        }
    }
}
