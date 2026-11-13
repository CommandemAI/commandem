import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor final class HarborCaptureMeasurementTests: XCTestCase {
    private func bitmap(blankPane: Bool = false) throws -> NSBitmapImageRep {
        let context = try XCTUnwrap(CGContext(data: nil, width: 150, height: 93, bitsPerComponent: 8,
            bytesPerRow: 600, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.clear(CGRect(x: 0, y: 0, width: 150, height: 93))
        context.setFillColor(CGColor(red: 1, green: 1, blue: 1, alpha: 1))
        context.fill(CGRect(x: 0, y: 3, width: blankPane ? 90 : 150, height: 90))
        return NSBitmapImageRep(cgImage: try XCTUnwrap(context.makeImage()))
    }

    func testWindowContentPassesDespiteTransparentFraming() throws {
        let b = try bitmap()
        XCTAssertLessThan(WindowSelfCapture.opaqueSampleFraction(b), 0.95, "Retain the original padded-image refusal")
        XCTAssertEqual(HarborCaptureMeasurement.opaqueFraction(b, contentPixels: CGRect(x: 0, y: 0, width: 150, height: 90)), 1)
    }
    func testMissingPaneStillFailsInsideTheSameContentRectangle() throws {
        XCTAssertLessThan(HarborCaptureMeasurement.opaqueFraction(try bitmap(blankPane: true),
            contentPixels: CGRect(x: 0, y: 0, width: 150, height: 90)), 0.95)
    }
    func testInvalidOrOutOfImageContentCannotPass() throws {
        let b = try bitmap()
        for rect in [CGRect.zero, CGRect(x: -1, y: 0, width: 150, height: 90),
                     CGRect(x: 0, y: 0, width: 151, height: 90)] {
            XCTAssertEqual(HarborCaptureMeasurement.opaqueFraction(b, contentPixels: rect), 0)
        }
    }
}
