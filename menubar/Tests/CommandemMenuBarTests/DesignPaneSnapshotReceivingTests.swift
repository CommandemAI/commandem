#if DEBUG
import AppKit
import XCTest
@testable import CommandemMenuBar

/// Renders only the Design pane cases through the owned snapshot child. No
/// installed app, provider, real state or screen capture.
final class DesignPaneSnapshotReceivingTests: XCTestCase {
    func testDesignPaneRendersInLightAndDark() throws {
        let out = FileManager.default.temporaryDirectory.appendingPathComponent(
            "design-pane-native-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let keep = ProcessInfo.processInfo.environment["COMMANDEM_DESIGN_SNAPSHOT_KEEP"] == "1"
        defer { if !keep { try? FileManager.default.removeItem(at: out) } }
        var package = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while package.path != "/", !FileManager.default.fileExists(atPath: package.appendingPathComponent("Package.swift").path) {
            package.deleteLastPathComponent()
        }
        let executable = package.appendingPathComponent(".build/debug/CommandemMenuBar")
        guard FileManager.default.isExecutableFile(atPath: executable.path) else {
            return XCTFail("INSTRUMENT_INVALID: current SwiftPM debug renderer missing")
        }
        var env = ProcessInfo.processInfo.environment
        env["POLARIS_SNAPSHOT"] = out.path
        env["COMMANDEM_SNAPSHOT_ONLY"] = "design-pane"
        let result = try SnapshotChildLifetime.run(executable: executable, environment: env,
            repository: package.deletingLastPathComponent(),
            receiptURL: out.appendingPathComponent("renderer-lifetime.json"))
        XCTAssertEqual(result.receipt.outcome, "child_exit")
        XCTAssertEqual(result.watchdogStatus, 0)
        XCTAssertEqual(result.receipt.renderer_returncode, 0)
        guard result.watchdogStatus == 0, result.receipt.renderer_returncode == 0 else { return }
        let pngs = try FileManager.default.contentsOfDirectory(atPath: out.path).filter { $0.hasSuffix(".png") }
        XCTAssertEqual(pngs.sorted(), DesignPaneSnapshotCatalog.names.sorted())
        var bitmaps: [String: NSBitmapImageRep] = [:]
        for name in DesignPaneSnapshotCatalog.names {
            let data = try Data(contentsOf: out.appendingPathComponent(name))
            XCTAssertGreaterThan(data.count, 8000, "blank render: \(name)")
            bitmaps[name] = try XCTUnwrap(NSBitmapImageRep(data: data))
            if keep { print("DESIGN_PANE_PNG \(out.appendingPathComponent(name).path) bytes=\(data.count)") }
        }
        // The two themes must actually differ: sample the pane background.
        let light = try XCTUnwrap(bitmaps["design-pane-light.png"]?.colorAt(x: 6, y: 6)?.usingColorSpace(.deviceRGB))
        let dark = try XCTUnwrap(bitmaps["design-pane-dark.png"]?.colorAt(x: 6, y: 6)?.usingColorSpace(.deviceRGB))
        XCTAssertGreaterThan(light.brightnessComponent, 0.7)
        XCTAssertLessThan(dark.brightnessComponent, 0.3)
        // The populated case draws more than the empty one (images, preview, diff).
        let full = try Data(contentsOf: out.appendingPathComponent("design-pane-dark.png")).count
        let empty = try Data(contentsOf: out.appendingPathComponent("design-pane-empty-dark.png")).count
        XCTAssertGreaterThan(full, empty)
    }
}
#endif
