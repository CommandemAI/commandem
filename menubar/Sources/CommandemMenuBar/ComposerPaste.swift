import AppKit
import UniformTypeIdentifiers

// Pasting an image into the chat composer (owner-reported 2026-11-27).
//
// The composer is an NSTextView with isRichText = false, which reads no image
// type from the pasteboard: Cmd-V of a screenshot (public.png / public.tiff
// image data) was a silent no-op while the text view had focus. The SwiftUI
// `.onPasteCommand` on the pane only runs when the text view is NOT the first
// responder, which is why a paste "sometimes worked". ComposerTextView.paste
// now asks this file first; an attachable pasteboard is attached like a
// dropped image (base64 PNG into the chat's pending images, which the Go
// proxy stores in the durable chat-images cache when the turn is sent), and
// every failure says why.
enum ComposerPaste {
    enum Outcome: Equatable {
        /// Nothing attachable: plain text, a non-image file, an empty pasteboard.
        case notAttachment
        case attached(Int)
        /// Pasted text was a path to a temp-dir image (a macOS screenshot
        /// thumbnail, which vanishes when the capture UI closes). The caller
        /// loads it with `loadTempImage`, off the main thread, and attaches
        /// the bytes, so the Go side stores them durably (internal/imagecache)
        /// and the chat never references the vanishing temp path.
        case readTempImage(URL)
        /// An image is on the pasteboard but this chat cannot take images.
        case unsupported
        /// An image is on the pasteboard but could not be read; says why.
        case failed(String)
    }

    private static let rawTypes: [(NSPasteboard.PasteboardType, String)] = [
        (.png, "public.png"), (.tiff, "public.tiff"), (NSPasteboard.PasteboardType("public.jpeg"), "public.jpeg"),
    ]

    /// An Office shape or drawing copy carries this beside its rich text and
    /// preview image: the image is the content, so it attaches.
    private static let drawingMarkers: [NSPasteboard.PasteboardType] = [
        NSPasteboard.PasteboardType("com.microsoft.Art--Text-ClipFormat"),
    ]
    private static let richTypes: [NSPasteboard.PasteboardType] = [
        .rtf, .html, .rtfd, NSPasteboard.PasteboardType("com.apple.flat-rtfd"),
        NSPasteboard.PasteboardType("com.apple.webarchive"), NSPasteboard.PasteboardType("public.rtf"),
        NSPasteboard.PasteboardType("public.html"),
    ]

    private static func imageFileURLs(_ pb: NSPasteboard) -> [URL] {
        ((pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]) ?? []).filter(isImageFile)
    }

    static func hasDrawingMarker(_ pb: NSPasteboard) -> Bool {
        pb.availableType(from: drawingMarkers) != nil
    }

    /// Rich text (a Word paragraph, a web selection) whose preview image rides
    /// along: no image file, no drawing marker, meaningful text. That stays a
    /// text paste. `handle` and `hasAttachment` both ask this, so they agree.
    static func richTextPreview(_ pb: NSPasteboard) -> Bool {
        guard pb.availableType(from: richTypes) != nil,
              rawTypes.contains(where: { pb.availableType(from: [$0.0]) != nil }),
              imageFileURLs(pb).isEmpty, !hasDrawingMarker(pb) else { return false }
        return companionText(pb) != nil
    }

    static func pngBase64(_ image: NSImage) -> String? {
        guard let tiff = image.tiffRepresentation, let rep = NSBitmapImageRep(data: tiff),
              let png = rep.representation(using: .png, properties: [:]) else { return nil }
        return png.base64EncodedString()
    }

    /// True for locations the OS reaps: TMPDIR, /var/folders, /private/var/folders,
    /// TemporaryItems and the screenshot UI's NSIRD_screencaptureui folders.
    static func isTempPath(_ path: String) -> Bool {
        let p = (path as NSString).standardizingPath
        let tmp = (NSTemporaryDirectory() as NSString).standardizingPath
        let markers = ["/var/folders/", "/private/var/folders/", "/TemporaryItems/", "NSIRD_screencaptureui"]
        if !tmp.isEmpty, tmp != "/", p.hasPrefix(tmp + "/") { return true }
        return markers.contains { p.contains($0) }
    }

    /// The image file a pasted text names, only when it is a single existing
    /// image path in a temp location. Paths elsewhere stay ordinary text.
    static func tempImagePath(fromText text: String) -> URL? {
        var t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("\""), t.hasSuffix("\""), t.count > 1 { t = String(t.dropFirst().dropLast()) }
        t = t.replacingOccurrences(of: "\\ ", with: " ")
        if t.hasPrefix("file://"), let u = URL(string: t) { t = u.path }
        guard t.hasPrefix("/"), !t.contains("\n"), isTempPath(t) else { return nil }
        let url = URL(fileURLWithPath: t)
        var isDir: ObjCBool = false
        guard isImageFile(url), FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), !isDir.boolValue else { return nil }
        return url
    }

    /// Reads the file off the main thread and hands the base64 bytes to `done`
    /// on the main actor (nil when the file is gone or unreadable).
    static func loadTempImage(_ url: URL, done: @escaping @MainActor (String?) -> Void) {
        DispatchQueue.global(qos: .userInitiated).async {
            let b64 = (try? Data(contentsOf: url, options: .mappedIfSafe)).flatMap { $0.isEmpty ? nil : $0.base64EncodedString() }
            Task { @MainActor in done(b64) }
        }
    }

    private static func isImageFile(_ url: URL) -> Bool {
        (UTType(filenameExtension: url.pathExtension.lowercased()))?.conforms(to: .image) == true
    }

    /// One image file name or path, with no URL scheme. A screenshot copy puts
    /// that name in public.utf8-plain-text beside the image bytes. A URL or
    /// any other text stays a text paste.
    static func bareImageFileName(_ text: String) -> Bool {
        var t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("\""), t.hasSuffix("\""), t.count > 1 {
            t = String(t.dropFirst().dropLast()).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        guard !t.isEmpty, t.count <= 400, !t.contains("\n"), !t.contains("\r"),
              !t.contains("://") else { return false }
        let name = (t as NSString).lastPathComponent
        guard !name.isEmpty, name != "/", name != "." else { return false }
        return isImageFile(URL(fileURLWithPath: name))
    }

    /// Trace only (metadata, never content): why `handle` would not attach this pasteboard.
    static func diagnose(_ pb: NSPasteboard) -> String {
        let types = (pb.types ?? []).map(\.rawValue).sorted().joined(separator: ",")
        let files = ((pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]) ?? [])
        let imageFiles = files.filter(isImageFile).count
        let promise = pb.canReadObject(forClasses: [NSFilePromiseReceiver.self], options: nil)
        let raw = rawTypes.filter { pb.availableType(from: [$0.0]) != nil }.map(\.1).joined(separator: "+")
        let text = pb.string(forType: .string)
        let hasText = !(text ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        let bare = text.map(bareImageFileName) ?? false
        let temp = text.map { tempImagePath(fromText: $0) != nil } ?? false
        let rich = richTextPreview(pb)
        let marker = hasDrawingMarker(pb)
        let why: String
        if imageFiles == 0, !promise, raw.isEmpty, !temp { why = "no_image_on_pasteboard" }
        else if imageFiles == 0, !promise, rich { why = "rich_text_preview_stays_text_paste" }
        else { why = "attachable" }
        return "types=[\(types)] files=\(files.count) image_files=\(imageFiles) promise=\(promise) raw=[\(raw)] text=\(hasText) bare_image_name=\(bare) temp_image_path=\(temp) rich_text_preview=\(rich) drawing_marker=\(marker) reason=\(why)"
    }

    /// True when `handle` would treat the pasteboard as an attachment (image
    /// file, file promise, raw image data or a temp-image path), without
    /// decoding anything. Edit > Paste validation asks this: NSTextView with
    /// isRichText = false reports Paste disabled for an image-only pasteboard,
    /// so AppKit consumed Cmd-V before ComposerTextView.paste ever ran
    /// (Mission m-85506ede, reproduced in the macOS 27 VM gate).
    static func hasAttachment(_ pb: NSPasteboard) -> Bool {
        if pb.canReadObject(forClasses: [NSFilePromiseReceiver.self], options: nil) { return true }
        let hasFiles = ((pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL]) ?? [])
            .contains(where: isImageFile)
        let hasRaw = rawTypes.contains { pb.availableType(from: [$0.0]) != nil }
        if hasFiles { return true }
        if let s = pb.string(forType: .string), tempImagePath(fromText: s) != nil { return true }
        if hasRaw, richTextPreview(pb) { return false }
        return hasRaw
    }

    /// The text to paste beside an attached image, or nil when the text is
    /// only the image's own name (a screenshot file name, a path, an image
    /// URL) or blank. Copied prose, a caption or a link stays meaningful.
    static func companionText(_ pb: NSPasteboard) -> String? {
        guard let s = pb.string(forType: .string) else { return nil }
        let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.isEmpty || bareImageFileName(t) || tempImagePath(fromText: t) != nil { return nil }
        if let u = pb.string(forType: .URL), u.trimmingCharacters(in: .whitespacesAndNewlines) == t { return nil }
        if !t.contains("\n"), !t.contains(" "), let u = URL(string: t), u.scheme != nil, isImageFile(u) { return nil }
        return s
    }

    /// Attach image files or raw image data, preferring the files when both
    /// are present. A file-promise marker can accompany usable image bytes.
    /// Only a bare promise needs the drag-only explanation.
    static func handle(_ pb: NSPasteboard, supportsImages: Bool, add: (String) -> Void) -> Outcome {
        let files = (pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL] ?? [])
            .filter(isImageFile)
        let promises = pb.readObjects(forClasses: [NSFilePromiseReceiver.self], options: nil) as? [NSFilePromiseReceiver] ?? []
        let raw = rawTypes.first { pb.data(forType: $0.0) != nil }
        if files.isEmpty, promises.isEmpty, raw == nil, let s = pb.string(forType: .string),
           let url = tempImagePath(fromText: s) {
            return supportsImages ? .readTempImage(url) : .unsupported
        }
        guard !files.isEmpty || !promises.isEmpty || raw != nil else { return .notAttachment }
        // Text beside an image no longer vetoes the image (owner 2026-12-10,
        // chat_events.log COMPOSER-ATTACH tiff=true text=true fell through to
        // paste-text). The caller also pastes `companionText`. A chat that
        // cannot take images keeps the old behavior: the text pastes.
        if files.isEmpty, promises.isEmpty, richTextPreview(pb) { return .notAttachment }
        if !supportsImages, companionText(pb) != nil { return .notAttachment }
        guard supportsImages else { return .unsupported }

        if !files.isEmpty {
            var added = 0
            for url in files {
                if let image = NSImage(contentsOf: url), let b64 = pngBase64(image) { add(b64); added += 1 }
            }
            return added > 0 ? .attached(added) : .failed("The pasted image file could not be read.")
        }
        if let (type, label) = raw, let data = pb.data(forType: type) {
            if let image = NSImage(data: data), let b64 = pngBase64(image) { add(b64); return .attached(1) }
            return .failed("The pasted image could not be read (\(label), \(data.count) bytes).")
        }
        if !promises.isEmpty {
            // NSFilePromiseReceiver.receivePromisedFiles raises
            // NSInternalInconsistencyException outside a drag operation
            // (found by test, 2026-11-27): a promise cannot be pasted, only
            // dropped. Say so instead of crashing or doing nothing.
            return .failed("A screenshot file promise can only be dropped, not pasted. Drag the screenshot onto the chat, or copy the image itself.")
        }
        return .notAttachment
    }
}
