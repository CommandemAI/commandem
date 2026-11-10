import AppKit
import XCTest
@testable import CommandemMenuBar

final class PostTalkRedesignRenderOutputTests: XCTestCase {
    @MainActor func testNoDefaultPNGWriteAndExplicitOutputStillWrites() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("prototype-output-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: root) }
        let legacy = root.appendingPathComponent("default")
        let explicit = root.appendingPathComponent("explicit")
        let bitmap = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 2, pixelsHigh: 1,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB, bytesPerRow: 8, bitsPerPixel: 32))
        bitmap.setColor(.black, atX: 0, y: 0)
        bitmap.setColor(.white, atX: 1, y: 0)
        let payload = try XCTUnwrap(bitmap.representation(using: .png, properties: [:]))
        let names = ["plan", "home"].flatMap { pane in
            ["narrow", "wide"].flatMap { width in ["light", "dark"].map { pane + "-" + width + "-" + $0 + ".png" } }
        }
        for name in names {
            try PostTalkPrototypePNGOutput.write(payload, to: legacy.appendingPathComponent(name), environment: [:])
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: legacy.path), "Default rendering must not create PNG output")
        try PostTalkPrototypePNGOutput.write(payload, to: legacy.appendingPathComponent(names[0]),
            environment: [PostTalkPrototypePNGOutput.environmentKey: explicit.path])
        XCTAssertEqual(try Data(contentsOf: explicit.appendingPathComponent(names[0])), payload)
        XCTAssertThrowsError(try PostTalkPrototypePNGOutput.write(payload, to: legacy.appendingPathComponent(names[0]),
            environment: [PostTalkPrototypePNGOutput.environmentKey: "relative-output"]))
    }
}
