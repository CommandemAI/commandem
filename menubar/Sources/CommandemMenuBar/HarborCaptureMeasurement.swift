#if DEBUG
import AppKit

/// A window capture can include framing outside the content view. The content
/// rectangle is supplied from native window geometry, never inferred from alpha.
enum HarborCaptureMeasurement {
    static func opaqueFraction(_ bitmap: NSBitmapImageRep, contentPixels: CGRect) -> Double {
        let bounds = CGRect(x: 0, y: 0, width: bitmap.pixelsWide, height: bitmap.pixelsHigh)
        guard contentPixels.width > 0, contentPixels.height > 0,
              [contentPixels.minX, contentPixels.minY, contentPixels.width, contentPixels.height].allSatisfy({ $0.isFinite }),
              bounds.contains(contentPixels) else { return 0 }
        var opaque = 0
        for column in 0..<24 { for row in 0..<18 {
            let x = Int(contentPixels.minX + (Double(column) + 0.5) * contentPixels.width / 24)
            let y = Int(contentPixels.minY + (Double(row) + 0.5) * contentPixels.height / 18)
            if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) >= 0.95 { opaque += 1 }
        } }
        return Double(opaque) / (24 * 18)
    }
}
#endif
