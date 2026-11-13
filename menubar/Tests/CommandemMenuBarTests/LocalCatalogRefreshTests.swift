import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The mounted picker must see a completed CLI discovery without an unrelated
/// parent repaint. This fixture does not contact an inference server.
@MainActor
final class LocalCatalogRefreshTests: XCTestCase {
    private final class FixtureWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    private func modelItems(_ host: NSView) throws -> [String] {
        let button = try XCTUnwrap(descendants(host).compactMap { $0 as? NSButton }
            .first { $0.accessibilityLabel()?.hasPrefix("Model:") == true })
        let coordinator = try XCTUnwrap(button.target as? DeferredMenu.Coordinator)
        return coordinator.items().map(\.title)
    }

    func testCompletedDiscoveryRefreshesMountedLocalModelMenu() async throws {
        let saved = ChatProviderModels.localCatalog
        // ISOLATION: AgentModelPreferences.key has no injectable `defaults`
        // parameter -- routed through TestPrefsOverride into an isolated
        // suite instead of racing other `swift test` processes on the real,
        // shared UserDefaults.standard domain.
        let suiteName = "commandem-local-catalog-refresh-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            ChatProviderModels.installLocalCatalogFixture(saved)
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        defaults.removeObject(forKey: AgentModelPreferences.key)
        ChatProviderModels.installLocalCatalogFixture(.init(
            server: nil, state: "unreachable", models: [], evidence: []))
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("local-catalog-fixture-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let shim = root.appendingPathComponent("fixture-cli")
        let gate = root.appendingPathComponent("release-discovery")
        let ready = root.appendingPathComponent("discovery-started")
        XCTAssertEqual(mkfifo(gate.path, 0o600), 0)
        defer {
            // Best-effort release after the structured child joins. Its own read
            // deadline, rather than cancellation or this defer, bounds early failure.
            let cleanupFD = open(gate.path, O_WRONLY | O_NONBLOCK)
            if cleanupFD >= 0 {
                _ = "go\n".withCString { write(cleanupFD, $0, 3) }
                close(cleanupFD)
            }
        }
        let quote: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        try """
        #!/bin/sh
        case "$1" in
          provider) printf '%s\\n' '{"profiles":[]}' ;;
          model)
            exec 3<> \(quote(gate.path)) || exit 32
            printf '%s\\n' 'ready' > \(quote(ready.path)) || exit 33
            IFS= read -r -t 8 barrier <&3 || exit 34
            exec 3>&-
            printf '%s\\n' '{"agent":"local","state":"ready","models":["fixture-local-a","fixture-local-b"],"evidence":[]}' ;;
          *) exit 31 ;;
        esac
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
        let picker = ChatProviderPicker(agent: .constant("local"), model: .constant("default"),
                                        commandemPath: nil)
        let host = NSHostingView(rootView: picker)
        let window = FixtureWindow(contentRect: NSRect(x: -10000, y: -10000, width: 650, height: 70),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.orderFrontRegardless()
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        // The structured child is joined even when this fixture throws early.
        // The fake CLI's own read deadline bounds it independently of Task
        // cancellation, which the process-capture helper does not propagate.
        // Force bypasses the private discovery cooldown on repeated runs;
        // this test measures the mounted-menu cache boundary, not .task routing.
        var qualifiedDelivery = false
        try await withThrowingTaskGroup(of: Void.self) { group in
            group.addTask { @MainActor in
                await ChatProviderModels.refreshLocal(commandemPath: shim.path, force: true)
            }
            let readyDeadline = Date().addingTimeInterval(8)
            while !FileManager.default.fileExists(atPath: ready.path), Date() < readyDeadline {
                try await Task.sleep(nanoseconds: 20_000_000)
                host.layoutSubtreeIfNeeded()
            }
            guard FileManager.default.fileExists(atPath: ready.path) else {
                XCTFail("INVALID instrument: fake discovery request never reached its gate")
                return
            }
            let initial = try modelItems(host)
            XCTAssertFalse(initial.contains("fixture-local-a"), "opposite: pre-discovery catalog is empty")
            let fd = open(gate.path, O_WRONLY | O_NONBLOCK)
            guard fd >= 0 else { XCTFail("INVALID instrument: discovery gate has no reader"); return }
            defer { close(fd) }
            let released = "go\n".withCString { write(fd, $0, 3) }
            XCTAssertEqual(released, 3)
            let deadline = Date().addingTimeInterval(8)
            while ChatProviderModels.localModels != ["fixture-local-a", "fixture-local-b"], Date() < deadline {
                try await Task.sleep(nanoseconds: 20_000_000)
                host.layoutSubtreeIfNeeded()
            }
            guard ChatProviderModels.localModels == ["fixture-local-a", "fixture-local-b"] else {
                XCTFail("INVALID instrument: actual CLI catalog did not reach production state")
                return
            }
            qualifiedDelivery = true
            // Give a scheduled SwiftUI update its own turn; do not manually replace
            // the view until after measuring the real mounted selector.
            var refreshed = try modelItems(host)
            let renderDeadline = Date().addingTimeInterval(2)
            while !refreshed.contains("fixture-local-b"), Date() < renderDeadline {
                try await Task.sleep(nanoseconds: 20_000_000)
                host.layoutSubtreeIfNeeded()
                refreshed = try modelItems(host)
            }
            print("LOCAL_CATALOG_DELIVERY discovered=\(ChatProviderModels.localModels.count) mounted=\(refreshed)")
            XCTAssertTrue(refreshed.contains("fixture-local-a"),
                          "completed discovery must update the existing picker without a parent repaint")
            XCTAssertTrue(refreshed.contains("fixture-local-b"))
            try await group.waitForAll()
        }
        guard qualifiedDelivery else { return }
        host.rootView = ChatProviderPicker(agent: .constant("local"), model: .constant("default"),
                                           commandemPath: nil)
        host.layoutSubtreeIfNeeded()
        try await Task.sleep(nanoseconds: 50_000_000)
        let rebuilt = try modelItems(host)
        XCTAssertTrue(rebuilt.contains("fixture-local-a"),
                      "healthy opposite: newly constructed picker reads the delivered catalog")
        XCTAssertTrue(rebuilt.contains("fixture-local-b"))
    }
}
