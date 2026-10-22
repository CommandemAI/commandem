import AppKit
import XCTest
@testable import CommandemMenuBar

/// Explicit two-image sample, deliberately separate from SnapshotTests'
/// hundreds-of-views subprocess gallery. Run in its own focused test process.
/// This synchronous MainActor entry initializes NSApplication before the
/// production shot() helper creates its off-screen windows and settles RunLoop.
@MainActor
final class ComposerRefinementSampleTests: XCTestCase {
    func testTwoComposedRefinementSamples() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_COMPOSER_REFINEMENT_SAMPLE_DIR"],
              !path.isEmpty else {
            throw XCTSkip("explicit durable synthetic-composer sample directory required")
        }
        guard path.hasPrefix("/"), !path.utf8.contains(0),
              !path.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            return XCTFail("sample output must be an absolute, unambiguous path")
        }
        let output = URL(fileURLWithPath: path, isDirectory: true)
        let resolved = output.resolvingSymlinksInPath().path
        guard resolved == output.path else {
            return XCTFail("capture output must not traverse a symlink")
        }
        let temporaryRoots = ["/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"]
        guard !temporaryRoots.contains(where: { resolved == $0 || resolved.hasPrefix($0 + "/") }) else {
            return XCTFail("sample PNGs require durable output, not a temporary directory")
        }
        let manager = FileManager.default
        try manager.createDirectory(at: output, withIntermediateDirectories: true,
                                    attributes: [.posixPermissions: 0o700])
        let attributes = try manager.attributesOfItem(atPath: output.path)
        guard attributes[.type] as? FileAttributeType == .typeDirectory,
              (attributes[.posixPermissions] as? NSNumber)?.intValue == 0o700 else {
            return XCTFail("the owned capture directory must be a private regular directory")
        }
        guard try manager.contentsOfDirectory(atPath: output.path).isEmpty else {
            return XCTFail("choose a fresh owned output directory; never overwrite retained evidence")
        }

        let application = NSApplication.shared
        let previousPolicy = application.activationPolicy()
        let beforeWindows = Set(application.windows.map { ObjectIdentifier($0) })
        _ = application.setActivationPolicy(.accessory)
        defer {
            // This dedicated sample process owns only its newly created
            // windows. No global app lookup, HID, provider or foreign signal.
            for window in application.windows where !beforeWindows.contains(ObjectIdentifier(window)) {
                window.isReleasedWhenClosed = false
                window.orderOut(nil)
                window.close()
            }
            _ = application.setActivationPolicy(previousPolicy)
        }
        Snapshot.renderComposerRefinementSamples(into: output.path)

        let expected: [String: (width: Int, height: Int)] = [
            "composer-refined-dark-wide.png": (820, 330),
            "composer-refined-light-360.png": (360, 420),
        ]
        let actual = Set(try manager.contentsOfDirectory(atPath: output.path))
        XCTAssertEqual(actual, Set(expected.keys), "this route must capture exactly the two preregistered images")
        let requestedScale = ProcessInfo.processInfo.commandemEnv("SNAPSHOT_SCALE").flatMap(Int.init) ?? 1
        let scale = max(1, requestedScale)
        for name in expected.keys.sorted() {
            let file = output.appendingPathComponent(name)
            let metadata = try manager.attributesOfItem(atPath: file.path)
            XCTAssertEqual(metadata[.type] as? FileAttributeType, .typeRegular)
            let bytes = try Data(contentsOf: file)
            XCTAssertGreaterThan(bytes.count, 4_000, "a tiny image does not qualify a populated composer")
            let image = try XCTUnwrap(NSBitmapImageRep(data: bytes), "valid PNG required for \(name)")
            let size = try XCTUnwrap(expected[name])
            XCTAssertEqual(image.pixelsWide, size.width * scale)
            XCTAssertEqual(image.pixelsHigh, size.height * scale)
            XCTAssertGreaterThan(image.samplesPerPixel, 0)
            print("composer_refinement_sample name=\(name) pixels=\(image.pixelsWide)x\(image.pixelsHigh) bytes=\(bytes.count)")
        }
        // PNG presence and dimensions do not establish visual acceptance.
        // The owner/coordinator must inspect both retained images separately.
    }
}
