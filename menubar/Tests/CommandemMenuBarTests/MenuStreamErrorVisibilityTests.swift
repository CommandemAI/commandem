import AppKit
import SwiftUI
import Vision
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MenuStreamErrorVisibilityTests: XCTestCase {
    func testSourceErrorStaysVisibleWhileTransportIsConnected() async throws {
        if ProcessInfo.processInfo.environment["COMMANDEM_IN_VM"] == "1" {
            try await OCRWarmupFixture.prepare()
        }
        _ = NSApplication.shared
        let suite = "commandem-audit-menu-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let message = "AUDIT STATUS SOURCE FAILED"
        for connected in [false, true] {
            model.streamConnected = connected
            model.lastError = message
            let host = NSHostingView(rootView: AnyView(VStack(alignment: .leading, spacing: 8) {
                MenuContent(model: model)
            }.defaultAppStorage(defaults).environment(\.colorScheme, .light)
                .frame(width: 440, height: 1400, alignment: .topLeading)
                .padding(12).background(Color.white)))
            host.frame = NSRect(x: 0, y: 0, width: 464, height: 1424)
            let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 464, height: 1424),
                                  styleMask: .borderless, backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.animationBehavior = .none
            window.contentView = host
            window.orderFront(nil)
            defer {
                host.rootView = AnyView(EmptyView())
                window.orderOut(nil); window.contentView = nil; window.close()
            }
            host.layoutSubtreeIfNeeded(); window.displayIfNeeded()
            let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 464, pixelsHigh: 1424,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 464 * 4, bitsPerPixel: 32))
            bitmap.size = NSSize(width: 464, height: 1424)
            host.cacheDisplay(in: host.bounds, to: bitmap)
            let image = try XCTUnwrap(bitmap.cgImage)
            if let directory = ProcessInfo.processInfo.environment["COMMANDEM_AUDIT_SNAPSHOT_DIR"] {
                let root = URL(fileURLWithPath: directory, isDirectory: true)
                try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true,
                                                         attributes: [.posixPermissions: 0o700])
                try XCTUnwrap(bitmap.representation(using: .png, properties: [:])).write(
                    to: root.appendingPathComponent(connected ? "connected.png" : "disconnected.png"))
            }
            let request = VNRecognizeTextRequest()
            request.recognitionLevel = .accurate
            try VNImageRequestHandler(cgImage: image).perform([request])
            let text = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " ")
            XCTAssertTrue(text.contains(message), "Source error hidden with connected=\(connected); captured text: \(text)")
        }
    }
}
