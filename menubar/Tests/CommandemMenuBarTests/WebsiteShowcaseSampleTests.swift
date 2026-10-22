import AppKit
import XCTest
@testable import CommandemMenuBar

/// Explicit two-image sample in its own fresh private test process.
/// File/dimension/nonuniform-pixel checks are delivery checks, not a pixel verdict.
@MainActor
final class WebsiteShowcaseSampleTests: XCTestCase {
    private enum AdmissionFailure: Error { case invalid }

    private func requireDirectory(_ url: URL, privateMode: Bool) throws {
        let metadata = try FileManager.default.attributesOfItem(atPath: url.path)
        guard metadata[.type] as? FileAttributeType == .typeDirectory,
              !privateMode || (metadata[.posixPermissions] as? NSNumber)?.intValue == 0o700 else {
            XCTFail("an admitted owned path must be a private regular directory")
            throw AdmissionFailure.invalid
        }
    }

    private func canonicalURL(_ raw: String) throws -> URL {
        guard raw.hasPrefix("/"), !raw.utf8.contains(0),
              !raw.split(separator: "/").contains(where: { $0 == "." || $0 == ".." }) else {
            XCTFail("admitted paths must be absolute and unambiguous")
            throw AdmissionFailure.invalid
        }
        let url = URL(fileURLWithPath: raw, isDirectory: true).standardizedFileURL
        guard url.resolvingSymlinksInPath().path == url.path else {
            XCTFail("an admitted path must not traverse a symlink")
            throw AdmissionFailure.invalid
        }
        return url
    }

    private func requireIsolatedProcess(_ environment: [String: String]) throws {
        guard environment["COMMANDEM_WEBSITE_SHOWCASE_ISOLATED"] == "1",
              let admittedRoot = environment["COMMANDEM_WEBSITE_SHOWCASE_PRIVATE_ROOT"] else {
            XCTFail("capture requires a fresh explicitly isolated process")
            throw AdmissionFailure.invalid
        }
        let root = try canonicalURL(admittedRoot)
        guard root.path.split(separator: "/").count >= 4 else {
            XCTFail("a dedicated owned process root is required")
            throw AdmissionFailure.invalid
        }
        try requireDirectory(root, privateMode: true)
        for key in ["HOME", "CFFIXED_USER_HOME", "COMMANDEM_HOME", "POLARIS_HOME",
                    "COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "TMPDIR", "TMP", "TEMP"] {
            let raw = try XCTUnwrap(environment[key], "missing private process path for \(key)")
            let url = try canonicalURL(raw)
            guard url.path.hasPrefix(root.path + "/") else {
                XCTFail("all process state paths must be children of the admitted owned root")
                throw AdmissionFailure.invalid
            }
            try requireDirectory(url, privateMode: true)
        }
        let expectedHome = try canonicalURL(try XCTUnwrap(environment["HOME"]))
        let fixedHome = try canonicalURL(try XCTUnwrap(environment["CFFIXED_USER_HOME"]))
        guard expectedHome.path == fixedHome.path,
              NSHomeDirectory() == expectedHome.path,
              FileManager.default.homeDirectoryForCurrentUser.standardizedFileURL.path == expectedHome.path else {
            XCTFail("Foundation must observe the admitted private HOME before model creation")
            throw AdmissionFailure.invalid
        }
        guard environment["COMMANDEM_SNAPSHOT_SCALE"] == "1",
              environment["POLARIS_SNAPSHOT_SCALE"] == nil || environment["POLARIS_SNAPSHOT_SCALE"] == "1" else {
            XCTFail("this exact two-image sample requires explicit scale 1")
            throw AdmissionFailure.invalid
        }
    }

    func testTwoWebsiteShowcaseSamples() throws {
        let environment = ProcessInfo.processInfo.environment
        guard let path = environment["COMMANDEM_WEBSITE_SHOWCASE_SAMPLE_DIR"], !path.isEmpty else {
            throw XCTSkip("explicit durable website sample directory required")
        }
        try requireIsolatedProcess(environment)
        let output = try canonicalURL(path)
        let temporaryRoots = ["/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"]
        guard !temporaryRoots.contains(where: { output.path == $0 || output.path.hasPrefix($0 + "/") }) else {
            return XCTFail("website sample PNGs require durable output")
        }
        let manager = FileManager.default
        // The caller supplies an existing canonical parent, never the leaf.
        // Refuse even an empty existing leaf so evidence is never reused.
        guard !manager.fileExists(atPath: output.path) else {
            return XCTFail("choose a new output directory; existing evidence is never reused")
        }
        try requireDirectory(output.deletingLastPathComponent(), privateMode: false)
        try manager.createDirectory(at: output, withIntermediateDirectories: false,
                                    attributes: [.posixPermissions: 0o700])
        try requireDirectory(output, privateMode: true)
        XCTAssertTrue(try manager.contentsOfDirectory(atPath: output.path).isEmpty)

        let application = NSApplication.shared
        let oldPolicy = application.activationPolicy()
        let existingWindows = Set(application.windows.map(ObjectIdentifier.init))
        _ = application.setActivationPolicy(.accessory)
        defer {
            for window in application.windows where !existingWindows.contains(ObjectIdentifier(window)) {
                window.isReleasedWhenClosed = false
                window.orderOut(nil)
                window.close()
            }
            _ = application.setActivationPolicy(oldPolicy)
        }
        Snapshot.renderWebsiteShowcaseSamples(into: output.path)
        let expected: [String: (width: Int, height: Int)] = [
            "01-command-center-current.png": (760, 1080),
            "23-plan-current.png": (1160, 730),
        ]
        XCTAssertEqual(Set(try manager.contentsOfDirectory(atPath: output.path)), Set(expected.keys),
                       "capture only the two preregistered images")
        let pngSignature = Data([137, 80, 78, 71, 13, 10, 26, 10])
        for name in expected.keys.sorted() {
            let file = output.appendingPathComponent(name)
            guard file.resolvingSymlinksInPath().path == file.path else {
                return XCTFail("captured PNG must not be a symlink")
            }
            let metadata = try manager.attributesOfItem(atPath: file.path)
            XCTAssertEqual(metadata[.type] as? FileAttributeType, .typeRegular)
            let bytes = try Data(contentsOf: file)
            XCTAssertGreaterThan(bytes.count, 4_000, "tiny output does not qualify a populated showcase")
            XCTAssertEqual(Data(bytes.prefix(8)), pngSignature)
            let image = try XCTUnwrap(NSBitmapImageRep(data: bytes), "valid PNG required")
            let size = try XCTUnwrap(expected[name])
            XCTAssertEqual(image.pixelsWide, size.width)
            XCTAssertEqual(image.pixelsHigh, size.height)
            XCTAssertGreaterThan(image.samplesPerPixel, 0)
            // Bounded observation discriminates flat/blank PNGs from actual
            // populated rendering. It does not identify text or approve layout.
            var sampledColors = Set<String>()
            for row in 0..<32 {
                for column in 0..<32 {
                    let x = min(image.pixelsWide - 1, (column * image.pixelsWide + image.pixelsWide / 2) / 32)
                    let y = min(image.pixelsHigh - 1, (row * image.pixelsHigh + image.pixelsHigh / 2) / 32)
                    if let color = image.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) {
                        sampledColors.insert("\(Int((color.redComponent * 255).rounded()))/\(Int((color.greenComponent * 255).rounded()))/\(Int((color.blueComponent * 255).rounded()))/\(Int((color.alphaComponent * 255).rounded()))")
                    }
                }
            }
            XCTAssertGreaterThan(sampledColors.count, 8, "flat or nearly blank output must not qualify")
            print("website_showcase_sample name=\(name) pixels=\(image.pixelsWide)x\(image.pixelsHigh) bytes=\(bytes.count) sampled_colors=\(sampledColors.count)")
        }
        // Root/coordinator must independently view both retained PNGs and
        // grade content delivery, clipping and truthful fixture disclosure.
    }
}
