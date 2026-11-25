import AppKit
import CoreGraphics
import Foundation

// Design pane logic: regions, crops, the handoff brief, the visual diff and the
// capture sequence. Pure or closure-injected so every piece is tested without
// a window, a chat process or the real support directory.

/// One marked region on the reference or the build capture.
struct DesignAnnotation: Identifiable, Equatable, Sendable {
    let id: UUID
    let slot: DesignImageSlot
    /// Unit space (0...1 on both axes), origin at the image's top left.
    let rect: CGRect
    var note: String

    init(id: UUID = UUID(), slot: DesignImageSlot, rect: CGRect, note: String = "") {
        self.id = id
        self.slot = slot
        self.rect = rect
        self.note = note
    }
}

enum DesignRegion {
    /// A draft holds a bounded set: each region becomes one attached image.
    static let limit = 8
    static let noteLimit = 500
    /// A drag smaller than this on either side is a slip, not a region.
    static let minimumSide: CGFloat = 0.02
    static let cropMaxPixel = 1024

    /// The unit rect between two points of a drag over an image drawn at `size`.
    static func unitRect(from start: CGPoint, to end: CGPoint, in size: CGSize) -> CGRect? {
        guard size.width > 1, size.height > 1 else { return nil }
        func clamp(_ v: CGFloat) -> CGFloat { min(max(v, 0), 1) }
        let x0 = clamp(min(start.x, end.x) / size.width), x1 = clamp(max(start.x, end.x) / size.width)
        let y0 = clamp(min(start.y, end.y) / size.height), y1 = clamp(max(start.y, end.y) / size.height)
        guard x1 - x0 >= minimumSide, y1 - y0 >= minimumSide else { return nil }
        return CGRect(x: x0, y: y0, width: x1 - x0, height: y1 - y0)
    }

    /// Whole pixels covered by a unit rect, clamped to the image.
    static func pixelRect(_ unit: CGRect, width: Int, height: Int) -> CGRect {
        let x = (unit.minX * CGFloat(width)).rounded(.down), y = (unit.minY * CGFloat(height)).rounded(.down)
        let maxX = (unit.maxX * CGFloat(width)).rounded(.up), maxY = (unit.maxY * CGFloat(height)).rounded(.up)
        return CGRect(x: x, y: y, width: max(1, maxX - x), height: max(1, maxY - y))
            .intersection(CGRect(x: 0, y: 0, width: width, height: height))
    }

    /// The region's pixels, scaled down when larger than `maxPixel` on a side.
    static func crop(_ image: CGImage, to unit: CGRect, maxPixel: Int = cropMaxPixel) -> CGImage? {
        let pixels = pixelRect(unit, width: image.width, height: image.height)
        guard !pixels.isEmpty, let cut = image.cropping(to: pixels) else { return nil }
        let longest = max(cut.width, cut.height)
        guard longest > maxPixel else { return cut }
        let scale = CGFloat(maxPixel) / CGFloat(longest)
        let width = max(1, Int(CGFloat(cut.width) * scale)), height = max(1, Int(CGFloat(cut.height) * scale))
        return DesignPixels(cut, width: width, height: height)?.image()
    }

    static func pngBase64(_ image: CGImage) -> String? {
        NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])?.base64EncodedString()
    }
}

/// An RGBA8 copy of an image at a chosen size. Row 0 is the top row.
struct DesignPixels {
    let width: Int
    let height: Int
    var bytes: [UInt8]

    init?(_ image: CGImage, width: Int, height: Int) {
        guard width > 0, height > 0 else { return nil }
        var storage = [UInt8](repeating: 0, count: width * height * 4)
        let drawn = storage.withUnsafeMutableBytes { buffer -> Bool in
            guard let context = CGContext(
                data: buffer.baseAddress, width: width, height: height, bitsPerComponent: 8,
                bytesPerRow: width * 4, space: CGColorSpaceCreateDeviceRGB(),
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
            context.interpolationQuality = .medium
            context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
            return true
        }
        guard drawn else { return nil }
        self.width = width
        self.height = height
        self.bytes = storage
    }

    func image() -> CGImage? {
        guard let provider = CGDataProvider(data: Data(bytes) as CFData) else { return nil }
        return CGImage(
            width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.premultipliedLast.rawValue),
            provider: provider, decode: nil, shouldInterpolate: true, intent: .defaultIntent)
    }
}

/// What a pixel comparison of two captures found.
struct DesignDiffResult: @unchecked Sendable {
    let changedPixels: Int
    let totalPixels: Int
    /// The two images had different pixel sizes; the earlier one was scaled.
    let sizeMismatch: Bool
    /// The unit rect that contains every changed pixel, nil when none changed.
    let bounds: CGRect?
    /// The later image washed out, with changed pixels in a solid marker color.
    let overlay: CGImage
    let beforeName: String
    let afterName: String

    var changedFraction: Double { totalPixels == 0 ? 0 : Double(changedPixels) / Double(totalPixels) }

    var summary: String {
        var line: String
        if changedPixels == 0 {
            line = "No pixel differs beyond the tolerance."
        } else {
            let percent = changedFraction * 100
            let shown = percent < 0.1 ? "under 0.1" : String(format: "%.1f", percent)
            line = "\(shown)% of pixels differ."
        }
        if sizeMismatch { line += " The images have different sizes, so the earlier one was scaled to compare." }
        return line
    }
}

enum DesignDiff {
    /// Largest per-channel difference (of 255) still treated as the same pixel.
    /// Absorbs antialiasing and scaling noise; a real color change is larger.
    static let tolerance = 24
    static let maxPixel = 1200

    static func compare(before: DesignImage, after: DesignImage,
                        tolerance: Int = tolerance, maxPixel: Int = maxPixel) -> DesignDiffResult? {
        let a = before.thumbnail, b = after.thumbnail
        let scale = min(1, CGFloat(maxPixel) / CGFloat(max(b.width, b.height)))
        let width = max(1, Int(CGFloat(b.width) * scale)), height = max(1, Int(CGFloat(b.height) * scale))
        guard let first = DesignPixels(a, width: width, height: height),
              var second = DesignPixels(b, width: width, height: height) else { return nil }
        var changed = 0
        var minX = width, minY = height, maxX = -1, maxY = -1
        for y in 0..<height {
            for x in 0..<width {
                let i = (y * width + x) * 4
                var delta = 0
                for c in 0..<4 {
                    delta = max(delta, abs(Int(first.bytes[i + c]) - Int(second.bytes[i + c])))
                }
                if delta > tolerance {
                    changed += 1
                    minX = min(minX, x); maxX = max(maxX, x)
                    minY = min(minY, y); maxY = max(maxY, y)
                    second.bytes[i] = 255; second.bytes[i + 1] = 0; second.bytes[i + 2] = 170
                } else {
                    // Wash the unchanged pixel toward white so the marker reads.
                    for c in 0..<3 { second.bytes[i + c] = UInt8(Int(second.bytes[i + c]) / 3 + 170) }
                }
                second.bytes[i + 3] = 255
            }
        }
        guard let overlay = second.image() else { return nil }
        let bounds: CGRect? = changed == 0 ? nil : CGRect(
            x: CGFloat(minX) / CGFloat(width), y: CGFloat(minY) / CGFloat(height),
            width: CGFloat(maxX - minX + 1) / CGFloat(width), height: CGFloat(maxY - minY + 1) / CGFloat(height))
        return DesignDiffResult(
            changedPixels: changed, totalPixels: width * height,
            sizeMismatch: a.width != b.width || a.height != b.height,
            bounds: bounds, overlay: overlay, beforeName: before.name, afterName: after.name)
    }
}

/// The reviewed text and images a chat composer receives. Building one sends nothing.
struct DesignBrief: @unchecked Sendable {
    let text: String
    /// Base64 PNG, one per listed region, in the order the text numbers them.
    let images: [String]
    /// The same crops for the preview.
    let crops: [CGImage]
}

enum DesignHandoff {
    /// Tokens ride in the composer as text, so a long file is cut.
    static let tokenTextLimit = 12_000

    static func percent(_ value: CGFloat) -> String { "\(Int((value * 100).rounded()))%" }

    static func regionLine(number: Int, annotation: DesignAnnotation, image: DesignImage) -> String {
        let pixels = DesignRegion.pixelRect(annotation.rect, width: image.thumbnail.width, height: image.thumbnail.height)
        let note = annotation.note.trimmingCharacters(in: .whitespacesAndNewlines)
            .components(separatedBy: .newlines).joined(separator: " ")
        let text = note.isEmpty ? "(no note)" : String(note.prefix(DesignRegion.noteLimit))
        return "\(number). \(annotation.slot.rawValue) \"\(image.name)\", "
            + "left \(percent(annotation.rect.minX)) top \(percent(annotation.rect.minY)) "
            + "width \(percent(annotation.rect.width)) height \(percent(annotation.rect.height)) "
            + "(\(Int(pixels.width)) x \(Int(pixels.height)) px of \(image.thumbnail.width) x \(image.thumbnail.height)): \(text)"
    }

    /// nil when there is nothing to hand over (no region and no note).
    static func brief(note: String, annotations: [DesignAnnotation],
                      images: [DesignImageSlot: DesignImage], diff: DesignDiffResult?,
                      tokens: (name: String, text: String)? = nil) -> DesignBrief? {
        var lines: [String] = [], encoded: [String] = [], crops: [CGImage] = []
        for annotation in annotations.prefix(DesignRegion.limit) {
            guard let image = images[annotation.slot],
                  let crop = DesignRegion.crop(image.thumbnail, to: annotation.rect),
                  let png = DesignRegion.pngBase64(crop) else { continue }
            encoded.append(png)
            crops.append(crop)
            lines.append(regionLine(number: encoded.count, annotation: annotation, image: image))
        }
        let overall = note.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !lines.isEmpty || !overall.isEmpty else { return nil }
        var text = "Design feedback from the Design pane."
        if !lines.isEmpty {
            text += "\n\nRegions. The attached images are these regions, cropped, in this order:\n"
                + lines.joined(separator: "\n")
        }
        if !overall.isEmpty { text += "\n\nOverall note:\n" + overall }
        if let diff {
            text += "\n\nPixel comparison of \"\(diff.beforeName)\" and \"\(diff.afterName)\": \(diff.summary)"
        }
        if let tokens {
            let body = tokens.text.count > tokenTextLimit
                ? String(tokens.text.prefix(tokenTextLimit)) + "\n(cut here; the full file is in the Design library)"
                : tokens.text
            text += "\n\nDesign tokens from the library (\(tokens.name)):\n" + body
        }
        text += "\n\nWhen you finish, say how the result was checked (a new capture or a test), not only that it changed."
        return DesignBrief(text: text, images: encoded, crops: crops)
    }

    /// Puts a reviewed brief in a chat's composer through the same staging the
    /// composer's own attach and draft paths use. It never sends: the owner
    /// presses Send in that chat.
    @MainActor
    static func stage(_ brief: DesignBrief, in chat: CommandemChat) {
        chat.pendingImages += brief.images
        chat.pendingDraft = ChatDraftPrefs.appendingDraft(brief.text, to: chat.pendingDraft ?? "")
    }
}

/// Capturing the window the Design pane sits in. The pane covers the screen
/// the owner wants, so it closes, the existing self-capture runs, and it
/// reopens. Reopening happens on every path so a failed capture never strands
/// the owner outside the pane.
enum DesignCapture {
    @MainActor
    static func windowBehindPane(
        close: () -> Void,
        settle: () async -> Void,
        capture: @MainActor () throws -> URL,
        load: @escaping @Sendable (URL) throws -> DesignImage,
        reopen: () -> Void
    ) async -> Result<DesignImage, Error> {
        close()
        await settle()
        let outcome: Result<DesignImage, Error>
        do {
            let url = try capture()
            outcome = await Task.detached { Result { try load(url) } }.value
        } catch {
            reopen()
            return .failure(error)
        }
        reopen()
        return outcome
    }

    static func name(at date: Date = Date()) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "HH:mm:ss"
        return "Commandem window \(formatter.string(from: date))"
    }
}
