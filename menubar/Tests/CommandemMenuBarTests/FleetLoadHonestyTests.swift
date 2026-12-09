import AppKit
import SwiftUI
import Vision
import XCTest
@testable import CommandemMenuBar

@MainActor
final class FleetLoadHonestyTests: XCTestCase {
    override func setUp() async throws { try await OCRWarmupFixture.prepare(fastInGuest: true) }

    func testFailedAndMalformedFleetReadAreNotAnEmptyFleet() async throws {
        _ = NSApplication.shared
        let suite = "audit-fleet-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        for kind in ["empty", "failed", "malformed"] {
            let dir = FileManager.default.temporaryDirectory.appendingPathComponent("audit-fleet-" + UUID().uuidString)
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            defer { try? FileManager.default.removeItem(at: dir) }
            let marker = dir.appendingPathComponent("delivered")
            let cli = dir.appendingPathComponent("commandem-fixture")
            let body = kind == "empty" ? "echo '{\"nodes\":[],\"active_swarms\":[]}'" : (kind == "malformed" ? "echo 'invalid-json'" : "echo 'AUDIT FLEET FETCH FAILED' >&2")
            try Data("#!/bin/sh\n\(body)\nprintf delivered > '\(marker.path)'\nexit \(kind == "failed" ? 42 : 0)\n".utf8).write(to: cli)
            try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: cli.path)
            let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults), synchronizeManifestPreferences: false)
            model.commandemPath = cli.path
            let host = NSHostingView(rootView: AnyView(FleetAreaView(model: model, previewRows: [])
                .defaultAppStorage(defaults).environment(\.colorScheme, .light).background(Color.white)))
            host.frame = NSRect(x: 0, y: 0, width: 920, height: 700)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 920, height: 700), styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false; window.animationBehavior = .none; window.contentView = host; window.orderFront(nil)
            defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
            var captured = ""
            let rendered = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                guard Thread.isMainThread, FileManager.default.fileExists(atPath: marker.path) else { return false }
                return MainActor.assumeIsolated {
                    do {
                        host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
                        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 920, pixelsHigh: 700, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 920 * 4, bitsPerPixel: 32))
                        bitmap.size = NSSize(width: 920, height: 700); host.cacheDisplay(in: host.bounds, to: bitmap)
                        let request = OCRWarmupFixture.makeRequest(fastInGuest: true)
                        try VNImageRequestHandler(cgImage: XCTUnwrap(bitmap.cgImage)).perform([request])
                        captured = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ")
                        let settled = captured.contains("No Outposts") || captured.contains("Outposts unavailable")
                        if settled, let root = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"] {
                            try FileManager.default.createDirectory(atPath: root, withIntermediateDirectories: true)
                            try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(to: URL(fileURLWithPath: root).appendingPathComponent(kind + ".png"))
                        }
                        return settled
                    } catch { return false }
                }
            }, object: nil)
            await fulfillment(of: [rendered], timeout: 10)
            XCTAssertTrue(FileManager.default.fileExists(atPath: marker.path), "real fleet command must be delivered")
            if kind == "empty" { XCTAssertTrue(captured.contains("No Outposts"), captured) }
            else {
                XCTAssertTrue(captured.contains("Outposts unavailable"), captured)
                XCTAssertFalse(captured.contains("No Outposts"), captured)
            }
        }
    }
}
