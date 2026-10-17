import AppKit
import Darwin
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The mounted picker must see a completed CLI discovery without an unrelated
/// parent repaint. This fixture does not contact an inference server.
@MainActor
final class LocalCatalogRefreshTests: XCTestCase {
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
        defer { ChatProviderModels.installLocalCatalogFixture(saved) }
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
            // Unblock the fixture even when calibration throws before release.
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
            printf '%s\\n' 'ready' > \(quote(ready.path))
            IFS= read -r barrier < \(quote(gate.path)) || exit 32
            printf '%s\\n' '{"agent":"local","state":"ready","models":["fixture-local-a","fixture-local-b"],"evidence":[]}' ;;
          *) exit 31 ;;
        esac
        """.write(to: shim, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: shim.path)
        let picker = ChatProviderPicker(agent: .constant("local"), model: .constant("default"),
                                        commandemPath: shim.path)
        let host = NSHostingView(rootView: picker)
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 650, height: 70),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.orderFrontRegardless()
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        host.layoutSubtreeIfNeeded()
        let readyDeadline = Date().addingTimeInterval(8)
        while !FileManager.default.fileExists(atPath: ready.path), Date() < readyDeadline {
            try await Task.sleep(nanoseconds: 20_000_000)
            host.layoutSubtreeIfNeeded()
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: ready.path), "fake discovery request reached its gate")
        // Let the earlier provider-settings sync paint before releasing model
        // discovery, so it cannot accidentally mask the missing notification.
        try await Task.sleep(nanoseconds: 100_000_000)
        host.layoutSubtreeIfNeeded()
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
