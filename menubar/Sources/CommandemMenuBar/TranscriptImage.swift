import AppKit
import ImageIO

// Affordance ledger (audit F3): settled tool images stay in the TextKit
// document as thumbnails; opening the original moves to the attachment's
// file-link run. The streaming tail keeps its button with the same thumbnail.
// No inline full-resolution decode or per-image SwiftUI history row remains.
// Missing images retain a textual fallback. At most four images per result.
enum TranscriptImage {
    static let maxPixelSize = 512
    static let cacheLimit = 16 // 16 MiB for 512 x 512 RGBA8 thumbnails
    private struct Key: Hashable {
        let path: String
        let size: Int
    }
    private static let lock = NSLock()
    private static var cache: [Key: NSImage] = [:]
    private static var order: [Key] = []

    static func thumbnail(_ reference: ChatImageReference) -> NSImage? {
        // Serialize misses too: document and live-tail requests share one decode.
        lock.lock()
        defer { lock.unlock() }
        let key = Key(path: reference.path, size: reference.sizeBytes)
        if let hit = cache[key] { return hit }
        guard let source = CGImageSourceCreateWithURL(reference.localURL as CFURL,
                [kCGImageSourceShouldCache: false] as CFDictionary),
              let cg = CGImageSourceCreateThumbnailAtIndex(source, 0, [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: maxPixelSize,
                kCGImageSourceShouldCacheImmediately: true,
              ] as CFDictionary) else { return nil }
        let image = NSImage(cgImage: cg, size: NSSize(width: cg.width, height: cg.height))
        cache[key] = image
        order.append(key)
        if order.count > cacheLimit { cache.removeValue(forKey: order.removeFirst()) }
        return image
    }

    static func append(_ references: [ChatImageReference], to text: NSMutableAttributedString) {
        for reference in references.prefix(4) {
            guard let image = thumbnail(reference) else {
                text.append(NSAttributedString(string: "[image] Image unavailable\n"))
                continue
            }
            let attachment = NSTextAttachment()
            attachment.image = image
            let scale = min(1, min(320 / image.size.width, 200 / image.size.height))
            attachment.bounds = NSRect(origin: .zero, size: NSSize(
                width: image.size.width * scale, height: image.size.height * scale))
            let run = NSMutableAttributedString(attachment: attachment)
            run.addAttribute(.link, value: reference.localURL,
                             range: NSRange(location: 0, length: run.length))
            text.append(run)
            text.append(NSAttributedString(string: "\n"))
        }
    }
}
