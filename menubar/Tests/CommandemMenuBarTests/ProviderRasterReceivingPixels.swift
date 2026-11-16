#if DEBUG
import AppKit
import XCTest

/// Independent receiving decoder. Honor the CGImage's ICC profile and read
/// explicit sRGB RGBA8 bytes; colorAt may return a wrongly GenericRGB color.
@MainActor
enum ProviderRasterReceivingPixels {
    enum Invalid: Error { case size, image }
    struct Pixels {
        let width: Int
        let height: Int
        let bytes: [UInt8]
        func rgba(_ x: Int, _ y: Int) -> (r: CGFloat, g: CGFloat, b: CGFloat, a: CGFloat) {
            let i = (y * width + x) * 4, alpha = CGFloat(bytes[i + 3]) / 255
            guard alpha > 0 else { return (0, 0, 0, 0) }
            return (min(1, CGFloat(bytes[i]) / 255 / alpha), min(1, CGFloat(bytes[i + 1]) / 255 / alpha),
                    min(1, CGFloat(bytes[i + 2]) / 255 / alpha), alpha)
        }
        func colors(alpha floor: CGFloat) -> [NSColor] {
            var result: [NSColor] = []
            for y in 0..<height { for x in 0..<width {
                let value = rgba(x, y)
                if value.a > floor {
                    result.append(NSColor(srgbRed: value.r, green: value.g, blue: value.b, alpha: value.a))
                }
            } }
            return result
        }
    }
    static func decode(_ image: CGImage) throws -> Pixels {
        let width = image.width, height = image.height
        guard width > 0, height > 0, width <= 4096, height <= 4096,
              width * height <= 8_388_608 else { throw Invalid.size }
        var bytes = [UInt8](repeating: 0, count: width * height * 4)
        try bytes.withUnsafeMutableBytes { raw in
            let context = try XCTUnwrap(CGContext(data: raw.baseAddress, width: width, height: height,
                bitsPerComponent: 8, bytesPerRow: width * 4,
                space: try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB)),
                bitmapInfo: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue))
            context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        }
        return Pixels(width: width, height: height, bytes: bytes)
    }
    static func colors(_ bitmap: NSBitmapImageRep, alpha: CGFloat) throws -> [NSColor] {
        try decode(try XCTUnwrap(bitmap.cgImage)).colors(alpha: alpha)
    }
    static func reference(_ rgba: [UInt8], side: Int = 2, spaceName: CFString = CGColorSpace.sRGB) throws -> CGImage {
        guard rgba.count == 4, side > 0, side <= 64 else { throw Invalid.size }
        return try referencePixels(Array(repeating: rgba, count: side * side).flatMap { $0 }, width: side, height: side, spaceName: spaceName)
    }
    static func referencePixels(_ bytes: [UInt8], width: Int, height: Int, spaceName: CFString = CGColorSpace.sRGB) throws -> CGImage {
        guard width > 0, height > 0, width <= 64, height <= 64, bytes.count == width * height * 4 else { throw Invalid.size }
        let provider = try XCTUnwrap(CGDataProvider(data: Data(bytes) as CFData))
        return try XCTUnwrap(CGImage(width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 32,
            bytesPerRow: width * 4, space: try XCTUnwrap(CGColorSpace(name: spaceName)),
            bitmapInfo: CGBitmapInfo(rawValue: CGBitmapInfo.byteOrder32Big.rawValue | CGImageAlphaInfo.premultipliedLast.rawValue),
            provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
    }
}
#endif
