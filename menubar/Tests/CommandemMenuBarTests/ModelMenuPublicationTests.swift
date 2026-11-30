import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor final class ModelMenuPublicationTests: XCTestCase {
    func testPublishedChoicesUpdateTheSameOpenMenuButDoNoWorkWhileClosed() {
        var values = ["cached-choice"], builds = 0, openings = 0
        let coordinator = DeferredMenu.Coordinator(items: {
            builds += 1
            return values.map { .init(title: $0, action: {}) }
        }, contextItems: nil)
        coordinator.onOpen = { openings += 1 }
        coordinator.refreshOpenMenu(revision: 1)
        XCTAssertEqual(builds, 0, "a closed selector materializes no native rows")
        let opened = coordinator.makePrimaryMenu()
        XCTAssertEqual(openings, 1)
        XCTAssertEqual(opened.items.map(\.title), ["cached-choice"])
        values = ["cached-choice", "newly-discovered-choice"]
        coordinator.refreshOpenMenu(revision: 2)
        XCTAssertEqual(opened.items.map(\.title), values, "the exact already-open NSMenu must update in place")
        XCTAssertEqual(builds, 2)
        coordinator.refreshOpenMenu(revision: 2)
        XCTAssertEqual(builds, 2, "unchanged publication cannot rebuild the menu")
        coordinator.menuDidClose(opened)
        values.append("choice-received-while-closed")
        coordinator.refreshOpenMenu(revision: 3)
        XCTAssertEqual(builds, 2)
        XCTAssertEqual(opened.items.count, 2)
    }
    func testCatalogueRevisionChangesOnlyForVisibleChoicesOrObservedLabels() {
        let state = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        state.resetForTesting(directory: nil)
        defer { state.restoreForTesting(saved) }
        let wire = Data(#"{"catalog":[{"id":"owned-model"}],"alias_targets":{"fable":{"id":"owned-current","name":"Owned current"}}}"#.utf8)
        XCTAssertTrue(state.accept(wire))
        let revision = state.revision
        XCTAssertTrue(state.accept(wire))
        XCTAssertEqual(state.revision, revision)
        XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"owned-model"}],"alias_targets":{"fable":{"id":"owned-next","name":"Owned next"}}}"#.utf8)))
        XCTAssertEqual(state.revision, revision + 1)
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Owned next")
    }
    private func nativeCoordinator(_ host: NSView) throws -> DeferredMenu.Coordinator {
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first { $0.target is DeferredMenu.Coordinator })
        return try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
    }
    func testLegacyPickerUsesTheSelectedAccountsObservedAliasLabel() async throws {
        _ = NSApplication.shared
        let state = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        state.resetForTesting(directory: nil); defer { state.restoreForTesting(saved) }
        XCTAssertTrue(state.accept(Data(#"{"alias_targets":{"fable":{"id":"default-model","name":"Default account Fable"}}}"#.utf8)))
        let declaration = #"{"schema_version":1,"catalog":[{"id":"claude","label":"Claude","models":{"static":[],"discover_cmd":["model","--agent","claude","--json"],"effort_levels":[]}}]}"#
        await state.refresh(commandemPath: "/owned/not-executed", account: "owned-second", force: true, runner: { _, args in
            if args.first == "clis" { return .init(ok: true, output: declaration, stderr: "", exitCode: 0) }
            XCTAssertEqual(args, ["model", "--agent", "claude", "--json", "--account", "owned-second"])
            return .init(ok: true, output: #"{"agent":"claude","account":"owned-second","alias_targets":{"fable":{"id":"second-model","name":"Second account Fable"}}}"#, stderr: "", exitCode: 0)
        })
        let suite = "model-label-owned-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite)), previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let host = NSHostingView(rootView: ChatProviderPicker(agent: .constant("claude"), model: .constant("fable"), commandemPath: nil, account: "owned-second").defaultAppStorage(defaults))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 80); host.layoutSubtreeIfNeeded()
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        let modelButton = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }.first {
            $0.accessibilityLabel()?.hasPrefix("Model:") == true
        })
        let menu = try XCTUnwrap(modelButton.target as? DeferredMenu.Coordinator).makePrimaryMenu()
        XCTAssertTrue(menu.items.contains { $0.title == "Second account Fable" })
        XCTAssertFalse(menu.items.contains { $0.title == "Default account Fable" })
        XCTAssertEqual(ChatModelPrefs.label("fable"), "Default account Fable")
    }
    func testFailedRefreshIsQuietlyDisclosedInTheActualComposerMenu() async throws {
        _ = NSApplication.shared
        let state = ClaudeModelCatalog.shared, saved = ClaudeModelCatalog.shared.snapshotForTesting()
        state.resetForTesting(directory: nil); defer { state.restoreForTesting(saved) }
        XCTAssertTrue(state.accept(Data(#"{"catalog":[{"id":"owned-last-good"}]}"#.utf8)))
        await state.refresh(commandemPath: "/owned/not-executed", force: true, runner: { _, _ in
            .init(ok: false, output: "", stderr: "owned failure", exitCode: 1)
        })
        let host = NSHostingView(rootView: ComposerProviderPill(agent: .constant("claude"), model: .constant("default"), commandemPath: nil))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 80); host.layoutSubtreeIfNeeded()
        let menu = try nativeCoordinator(host).makePrimaryMenu()
        let pinned = try XCTUnwrap(menu.submenu("Pinned versions"), "pinned and unknown models live under Pinned versions")
        XCTAssertTrue(pinned.items.contains { $0.title == "owned-last-good" })
        XCTAssertTrue(pinned.items.contains { !$0.isEnabled && $0.title.contains("Could not refresh") && $0.title.contains("cached model choices") })
    }

}
