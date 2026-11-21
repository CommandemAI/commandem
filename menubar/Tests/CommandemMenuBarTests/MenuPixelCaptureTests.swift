import AppKit
import ImageIO
import XCTest
@testable import CommandemMenuBar

@MainActor
final class MenuPixelCaptureTests: XCTestCase {
    func testTrackedPopupWritesReadablePrivatePNG() async throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_MENU_CAPTURE_TEST"] == "1",
                          "Requires an interactive WindowServer session")
        let app = NSApplication.shared
        let screen = try XCTUnwrap(NSScreen.main)
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("menu-capture-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("diagnostics", isDirectory: true)
        let origin = screen.visibleFrame.origin
        let host = NSWindow(contentRect: NSRect(x: origin.x + 50, y: origin.y + 100, width: 250, height: 180),
                            styleMask: [.titled], backing: .buffered, defer: false)
        host.isReleasedWhenClosed = false
        defer { host.close() }
        host.makeKeyAndOrderFront(nil)
        app.activate(ignoringOtherApps: true)
        try await Task.sleep(nanoseconds: 300_000_000)
        let menu = NSMenu()
        menu.addItem(withTitle: "Synthetic menu capture", action: nil, keyEquivalent: "")
        var capture: Task<Void, Error>?
        let sample = Timer(timeInterval: 0.25, repeats: false) { _ in
            MainActor.assumeIsolated {
                guard let popup = app.windows.first(where: {
                    $0.isVisible && String(describing: type(of: $0)) == "NSPopupMenuWindow" && $0.windowNumber > 0
                }) else { return }
                guard let target = MenuTrackingObserver.captureTarget(for: popup, among: app.windows) else { return }
                capture = Task.detached { try MenuTrackingObserver.storePopup(target, to: directory) }
            }
        }
        let stop = Timer(timeInterval: 2, repeats: false) { _ in
            MainActor.assumeIsolated { menu.cancelTracking() }
        }
        defer { sample.invalidate(); stop.invalidate() }
        RunLoop.main.add(sample, forMode: .eventTracking)
        RunLoop.main.add(stop, forMode: .eventTracking)
        menu.popUp(positioning: nil, at: NSPoint(x: 25, y: 90), in: host.contentView)
        let pending = try XCTUnwrap(capture, "The synthetic menu must track in a real popup window")
        try await pending.value
        let path = directory.appendingPathComponent("menu-latest.png")
        let source = try XCTUnwrap(CGImageSourceCreateWithURL(path as CFURL, nil))
        let image = try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
        XCTAssertGreaterThan(image.width, 2)
        XCTAssertGreaterThan(image.height, 2)
        let bitmap = NSBitmapImageRep(cgImage: image)
        XCTAssertGreaterThan(bitmap.colorAt(x: image.width / 2, y: image.height / 2)?.alphaComponent ?? 0, 0)
        let mode = try FileManager.default.attributesOfItem(atPath: path.path)[.posixPermissions] as? Int
        XCTAssertEqual(mode, 0o600)
    }
}
