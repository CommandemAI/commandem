import AppKit
import CryptoKit
import ImageIO
import XCTest
@testable import CommandemMenuBar

/// Test-observer qualification only. No window, provider, retries, or resized
/// rasters. The saved-original arm is explicitly opted into by the host.
@MainActor
final class ProjectNewsTaskViewportObserverTests: XCTestCase {
    private func equal(_ actual: CGRect, _ expected: CGRect,
                       file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(actual.minX, expected.minX, accuracy: 0.0001, file: file, line: line)
        XCTAssertEqual(actual.minY, expected.minY, accuracy: 0.0001, file: file, line: line)
        XCTAssertEqual(actual.width, expected.width, accuracy: 0.0001, file: file, line: line)
        XCTAssertEqual(actual.height, expected.height, accuracy: 0.0001, file: file, line: line)
    }

    func testFlippedAndUnflippedMappingWithNonzeroOriginsAndNativeScales() throws {
        let root = CGRect(x: 10, y: 20, width: 120, height: 80)
        let viewport = CGRect(x: 20, y: 30, width: 60, height: 40)
        let box = CGRect(x: 0.2, y: 0.1, width: 0.3, height: 0.2)
        for scale in [1, 2] {
            for flipped in [false, true] {
                let g = try ProjectNewsTaskViewportGeometry(rootBounds: root, rootIsFlipped: flipped,
                    viewportInRoot: viewport, pixelsWide: 120 * scale, pixelsHigh: 80 * scale)
                equal(g.pixelRect, CGRect(x: 10 * scale, y: (flipped ? 10 : 30) * scale,
                                         width: 60 * scale, height: 40 * scale))
                equal(try g.rootRect(forVisionBox: box),
                      CGRect(x: 32, y: flipped ? 58 : 34, width: 18, height: 8))
            }
        }
        let nonuniform = try ProjectNewsTaskViewportGeometry(rootBounds: root, rootIsFlipped: true,
            viewportInRoot: viewport, pixelsWide: 240, pixelsHigh: 240)
        equal(try nonuniform.rootRect(forVisionBox: box), CGRect(x: 32, y: 58, width: 18, height: 8))
    }

    func testFractionalViewportUsesOnlyContainedWholePixels() throws {
        let viewport = CGRect(x: 1.1, y: 2.2, width: 20.3, height: 30.4)
        let g = try ProjectNewsTaskViewportGeometry(rootBounds: CGRect(x: 0, y: 0, width: 100, height: 80),
            rootIsFlipped: true, viewportInRoot: viewport, pixelsWide: 200, pixelsHigh: 160)
        equal(g.pixelRect, CGRect(x: 3, y: 5, width: 39, height: 60))
        let mapped = try g.rootRect(forVisionBox: CGRect(x: 0, y: 0, width: 1, height: 1))
        equal(mapped, CGRect(x: 1.5, y: 2.5, width: 19.5, height: 30))
        XCTAssertTrue(viewport.contains(mapped))
        XCTAssertNotEqual(mapped, viewport, "Do not expand outward or pretend fractional edges are whole pixels")
    }

    func testInvalidViewportAndVisionBoxesFailClosed() throws {
        let root = CGRect(x: 0, y: 0, width: 100, height: 80)
        for bad in [CGRect(x: -1, y: 0, width: 20, height: 20),
                    CGRect(x: 0, y: 0, width: 0, height: 20),
                    CGRect(x: 20, y: 20, width: -10, height: 10),
                    CGRect(x: 1.1, y: 1.1, width: 0.1, height: 0.1)] {
            XCTAssertThrowsError(try ProjectNewsTaskViewportGeometry(rootBounds: root, rootIsFlipped: true,
                viewportInRoot: bad, pixelsWide: 100, pixelsHigh: 80), "INVALID_VIEWPORT: \(bad)")
        }
        let g = try ProjectNewsTaskViewportGeometry(rootBounds: root, rootIsFlipped: false,
            viewportInRoot: CGRect(x: 10, y: 10, width: 60, height: 40), pixelsWide: 100, pixelsHigh: 80)
        for bad in [CGRect(x: -0.1, y: 0, width: 0.2, height: 0.2),
                    CGRect(x: 0.9, y: 0, width: 0.2, height: 0.2),
                    CGRect(x: 0, y: 0, width: 0, height: 0.2),
                    CGRect(x: 0.5, y: 0.5, width: -0.2, height: 0.2),
                    CGRect(x: CGFloat.nan, y: 0, width: 0.2, height: 0.2)] {
            XCTAssertThrowsError(try g.rootRect(forVisionBox: bad), "INVALID_VISION_BOX: \(bad)")
        }
    }

    private func pixels(_ image: CGImage) throws -> Data {
        let context = try XCTUnwrap(CGContext(data: nil, width: image.width, height: image.height,
            bitsPerComponent: 8, bytesPerRow: image.width * 4,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        context.interpolationQuality = .none
        context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        return Data(bytes: try XCTUnwrap(context.data), count: image.width * image.height * 4)
    }

    func testActualCGImageCropPreservesNativePixelOrientation() throws {
        // Asymmetric rows/columns: a flipped, shifted, or resized crop cannot
        // accidentally pass. This qualifies CGImage cropping, not just algebra.
        let width = 6, height = 4
        var rgba = [UInt8]()
        for y in 0..<height {
            for x in 0..<width { rgba += [UInt8(20 + y * 40), UInt8(10 + x * 20), 0, 255] }
        }
        let provider = try XCTUnwrap(CGDataProvider(data: Data(rgba) as CFData))
        let image = try XCTUnwrap(CGImage(width: width, height: height, bitsPerComponent: 8,
            bitsPerPixel: 32, bytesPerRow: width * 4, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue
                | CGBitmapInfo.byteOrder32Big.rawValue), provider: provider, decode: nil,
            shouldInterpolate: false, intent: .defaultIntent))
        let crop = try XCTUnwrap(image.cropping(to: CGRect(x: 2, y: 1, width: 2, height: 2)))
        XCTAssertEqual(crop.width, 2); XCTAssertEqual(crop.height, 2)
        var expected = Data()
        for y in 1...2 { expected.append(contentsOf: rgba[((y * width + 2) * 4)..<((y * width + 4) * 4)]) }
        XCTAssertEqual(try pixels(crop), expected, "CROP_ORIENTATION: native pixel rows/columns must be preserved")
        let wrong = try XCTUnwrap(image.cropping(to: CGRect(x: 2, y: 0, width: 2, height: 2)))
        XCTAssertNotEqual(try pixels(wrong), expected)
    }

    private func image(_ url: URL, expectedHash: String) throws -> CGImage {
        let bytes = try Data(contentsOf: url)
        let actualHash = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
        guard actualHash == expectedHash else {
            throw ProjectNewsTaskViewportGeometry.Failure(description: "INVALID saved original: hash differs from its capture receipt")
        }
        let source = try XCTUnwrap(CGImageSourceCreateWithData(bytes as CFData, nil))
        return try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
    }

    func testSavedOriginalsAdmitSameViewportAndRejectTheBlank() throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_SAVED_OCR_FIXTURES"] else {
            throw XCTSkip("Saved-original qualification requires the explicit private R2 fixture directory")
        }
        let directory = URL(fileURLWithPath: path, isDirectory: true)
        let jsonFiles = try FileManager.default.contentsOfDirectory(at: directory,
            includingPropertiesForKeys: nil).filter { $0.pathExtension == "json" }
        var records: [String: (URL, [String: Any])] = [:]
        for url in jsonFiles {
            let record = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
            guard let opening = record["opening"] as? String,
                  ["initial", "afterMissionReturn"].contains(opening) else { continue }
            XCTAssertNil(records[opening], "Saved original must be unique per opening")
            records[opening] = (url, record)
        }
        XCTAssertEqual(Set(records.keys), Set(["initial", "afterMissionReturn"]))
        var admittedPixels: Data?
        for opening in ["initial", "afterMissionReturn"] {
            let (url, record) = try XCTUnwrap(records[opening])
            let original = try image(url.deletingPathExtension().appendingPathExtension("png"),
                                     expectedHash: try XCTUnwrap(record["image_sha256"] as? String))
            let blank = try image(URL(fileURLWithPath: url.deletingPathExtension().path + "-blank.png"),
                                  expectedHash: try XCTUnwrap(record["blank_sha256"] as? String))
            // Saved rects are native WINDOW coordinates. Use an unflipped
            // window-content space here; live delivery maps through root then
            // back to window. Geometry tests above separately cover root flips.
            let bounds = NSRectFromString(try XCTUnwrap(record["root_bounds"] as? String))
            XCTAssertEqual(bounds.origin, .zero)
            let viewport = NSRectFromString(try XCTUnwrap(record["mission_clip_window"] as? String))
            let g = try ProjectNewsTaskViewportGeometry(rootBounds: bounds, rootIsFlipped: false,
                viewportInRoot: viewport, pixelsWide: original.width, pixelsHigh: original.height)
            let crop = try XCTUnwrap(original.cropping(to: g.pixelRect))
            let blankCrop = try XCTUnwrap(blank.cropping(to: g.pixelRect))
            let currentPixels = try pixels(crop)
            if let admittedPixels { XCTAssertEqual(currentPixels, admittedPixels, "Same native viewport pixels") }
            else { admittedPixels = currentPixels }
            let observations = try ProjectNewsTaskFieldOpener.ocr(crop)
            let negative = try ProjectNewsTaskFieldOpener.ocr(blankCrop)
            let targets = observations.filter { $0.confidence >= 0.5 && ProjectNewsTaskFieldOpener.exactTaskCaption($0.text) }
            XCTAssertEqual(targets.count, 1, "SAVED_VIEWPORT_TARGET: \(opening) \(observations.map(\.text))")
            for positive in ["Campaigns", "Missions"] {
                XCTAssertTrue(observations.contains {
                    $0.confidence >= 0.5 && $0.text.range(of: "\\b" + positive + "\\b", options: .regularExpression) != nil
                },
                              "SAVED_VIEWPORT_POSITIVE: \(opening) \(positive)")
            }
            XCTAssertFalse(negative.contains { $0.confidence >= 0.5 && ProjectNewsTaskFieldOpener.exactTaskCaption($0.text) },
                           "Saved same-size blank must never admit Add task")
            if let target = targets.first {
                XCTAssertTrue(viewport.contains(try g.rootRect(forVisionBox: target.box)))
            }
            print("news_saved_viewport opening=\(opening) crop=\(g.pixelRect) targets=\(targets.count) texts=\(observations.map(\.text))")
        }
    }
}
