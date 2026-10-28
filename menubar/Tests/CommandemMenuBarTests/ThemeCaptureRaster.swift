import Foundation
import CoreGraphics
import ImageIO

/// Test-only observer. Preserve the PNG's embedded monitor profile while
/// converting into an explicitly tagged sRGB bitmap before comparing colors.
/// NSBitmapImageRep.colorAt alone returns Generic RGB for these captured PNGs.
struct ThemeCaptureRaster {
    enum Failure: Error { case invalidImage, invalidContext, invalidCoordinate }
    let width: Int
    let height: Int
    private let bytes: [UInt8]

    init(data: Data) throws {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              let image = CGImageSourceCreateImageAtIndex(source, 0, nil) else {
            throw Failure.invalidImage
        }
        try self.init(image: image)
    }

    init(image: CGImage) throws {
        let w = image.width, h = image.height
        width = w
        height = h
        guard w > 0, h > 0, w <= 8192, h <= 8192,
              let space = CGColorSpace(name: CGColorSpace.sRGB) else {
            throw Failure.invalidImage
        }
        var storage = [UInt8](repeating: 0, count: w * h * 4)
        let rendered = storage.withUnsafeMutableBytes { pointer -> Bool in
            guard let context = CGContext(data: pointer.baseAddress, width: w, height: h,
                bitsPerComponent: 8, bytesPerRow: w * 4, space: space,
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
            context.interpolationQuality = .none
            context.draw(image, in: CGRect(x: 0, y: 0, width: w, height: h))
            return true
        }
        guard rendered else { throw Failure.invalidContext }
        bytes = storage
    }

    func rgba8(x: Int, y: Int) throws -> [UInt8] {
        guard x >= 0, y >= 0, x < width, y < height else { throw Failure.invalidCoordinate }
        let offset = (y * width + x) * 4
        return Array(bytes[offset..<(offset + 4)])
    }
}
