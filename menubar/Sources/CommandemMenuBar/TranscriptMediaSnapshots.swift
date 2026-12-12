#if DEBUG
import AppKit
import AVFoundation
import ImageIO
import SwiftUI
import UniformTypeIdentifiers

// Snapshot cases for media in the settled transcript (TranscriptImage,
// TranscriptMedia) and in the live tail rows below it: a framed, captioned
// tool image and local Markdown images,
// beside the references that must NOT render (a remote image is a link, a
// data: URL and a path outside the project keep their text), for the default
// look and the three review-11 looks, light and dark.
//
// Everything is generated into a throwaway directory and removed afterwards;
// no binary fixture is committed. It uses a throwaway UserDefaults suite, so
// it never touches the owner's chat preferences.

/// A throwaway project with generated media, for the snapshot harness and tests.
struct TranscriptMediaFixture {
    let base: URL
    var root: URL { base.appendingPathComponent("proj") }

    static func make() -> TranscriptMediaFixture? {
        let base = FileManager.default.temporaryDirectory.appendingPathComponent("media-fixture-\(UUID().uuidString)")
        let fixture = TranscriptMediaFixture(base: base)
        do {
            for dir in ["proj/docs", "proj/recordings", "transient"] {
                try FileManager.default.createDirectory(at: base.appendingPathComponent(dir), withIntermediateDirectories: true)
            }
        } catch { return nil }
        guard writeImage(to: fixture.root.appendingPathComponent("docs/dashboard.png"), width: 1280, height: 800, hue: 0.58),
              writeImage(to: fixture.root.appendingPathComponent("docs/mobile.png"), width: 600, height: 900, hue: 0.08),
              writeImage(to: base.appendingPathComponent("transient/tool-capture.png"), width: 1024, height: 640, hue: 0.36),
              // Near white: on the white Page look only the hairline border shows where it ends.
              writeImage(to: fixture.root.appendingPathComponent("docs/receipt.png"), width: 900, height: 420, hue: 0.6, pale: true),
              // Never loaded by the harness: the sheet shows the reserved box too.
              writeImage(to: fixture.root.appendingPathComponent("docs/pending.png"), width: 1200, height: 500, hue: 0.75)
        else { fixture.remove(); return nil }
        // Two short generated clips (landscape mp4, portrait mov) and a file
        // that only claims to be a video. A machine with no encoder still
        // gets the image cases; the video lines then keep their text.
        _ = writeVideo(to: fixture.root.appendingPathComponent("recordings/walkthrough.mp4"),
                       width: 640, height: 360, seconds: 12, hue: 0.62)
        _ = writeVideo(to: fixture.root.appendingPathComponent("recordings/portrait.mov"),
                       width: 360, height: 640, seconds: 4, hue: 0.9)
        try? Data("this is not a video".utf8).write(to: fixture.root.appendingPathComponent("recordings/broken.mp4"))
        return fixture
    }

    /// A tiny H.264 clip written with AVAssetWriter (a few KB: flat frames with
    /// a moving bar). False when the encoder is unavailable.
    @discardableResult
    static func writeVideo(to url: URL, width: Int, height: Int, seconds: Int, hue: CGFloat, fps: Int32 = 10) -> Bool {
        try? FileManager.default.removeItem(at: url)
        let type: AVFileType = url.pathExtension.lowercased() == "mov" ? .mov : .mp4
        guard let writer = try? AVAssetWriter(outputURL: url, fileType: type) else { return false }
        let input = AVAssetWriterInput(mediaType: .video, outputSettings: [
            AVVideoCodecKey: AVVideoCodecType.h264, AVVideoWidthKey: width, AVVideoHeightKey: height,
        ])
        input.expectsMediaDataInRealTime = false
        let adaptor = AVAssetWriterInputPixelBufferAdaptor(assetWriterInput: input, sourcePixelBufferAttributes: [
            kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA,
            kCVPixelBufferWidthKey as String: width, kCVPixelBufferHeightKey as String: height,
        ])
        guard writer.canAdd(input) else { return false }
        writer.add(input)
        guard writer.startWriting() else { return false }
        writer.startSession(atSourceTime: .zero)
        let total = seconds * Int(fps)
        for frame in 0..<total {
            var waited = 0
            while !input.isReadyForMoreMediaData, waited < 5000 { usleep(1000); waited += 1 }
            var made: CVPixelBuffer?
            CVPixelBufferCreate(nil, width, height, kCVPixelFormatType_32BGRA, [
                kCVPixelBufferCGImageCompatibilityKey: true, kCVPixelBufferCGBitmapContextCompatibilityKey: true,
            ] as CFDictionary, &made)
            guard let buffer = made else { return false }
            CVPixelBufferLockBaseAddress(buffer, [])
            if let context = CGContext(data: CVPixelBufferGetBaseAddress(buffer), width: width, height: height,
                                       bitsPerComponent: 8, bytesPerRow: CVPixelBufferGetBytesPerRow(buffer),
                                       space: CGColorSpaceCreateDeviceRGB(),
                                       bitmapInfo: CGImageAlphaInfo.premultipliedFirst.rawValue
                                           | CGBitmapInfo.byteOrder32Little.rawValue) {
                // The bar starts well inside the frame. The poster is the
                // clip's first keyframe (frame 0), and with the bar at x = 0
                // every poster on the sheet showed a dark strip on its left
                // edge that was the fixture, not the frame.
                draw(in: context, width: CGFloat(width), height: CGFloat(height), hue: hue,
                     progress: 0.3 + 0.5 * CGFloat(frame) / CGFloat(max(1, total)))
            }
            CVPixelBufferUnlockBaseAddress(buffer, [])
            guard adaptor.append(buffer, withPresentationTime: CMTime(value: CMTimeValue(frame), timescale: fps)) else {
                return false
            }
        }
        input.markAsFinished()
        let done = DispatchSemaphore(value: 0)
        writer.finishWriting { done.signal() }
        done.wait()
        return writer.status == .completed
    }

    func remove() { try? FileManager.default.removeItem(at: base) }

    /// A drawn stand-in for a screenshot: a tinted page with a header and bars.
    @discardableResult
    static func writeImage(to url: URL, width: Int, height: Int, hue: CGFloat, pale: Bool = false) -> Bool {
        guard let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
                                      space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return false }
        if pale {
            // A white page with a few faint lines of "text".
            context.setFillColor(CGColor(gray: 0.995, alpha: 1))
            context.fill(CGRect(x: 0, y: 0, width: width, height: height))
            context.setFillColor(CGColor(gray: 0.9, alpha: 1))
            for row in 0..<5 {
                context.fill(CGRect(x: CGFloat(width) * 0.08, y: CGFloat(height) * (0.78 - CGFloat(row) * 0.15),
                                    width: CGFloat(width) * (0.7 - 0.09 * CGFloat(row)), height: CGFloat(height) * 0.05))
            }
        } else {
            draw(in: context, width: CGFloat(width), height: CGFloat(height), hue: hue, progress: 0.6)
        }
        guard let image = context.makeImage(),
              let destination = CGImageDestinationCreateWithURL(url as CFURL, UTType.png.identifier as CFString, 1, nil)
        else { return false }
        CGImageDestinationAddImage(destination, image, nil)
        return CGImageDestinationFinalize(destination)
    }

    static func draw(in context: CGContext, width: CGFloat, height: CGFloat, hue: CGFloat, progress: CGFloat) {
        func fill(_ color: NSColor, _ rect: CGRect) {
            context.setFillColor(color.usingColorSpace(.deviceRGB)?.cgColor ?? CGColor(gray: 0.5, alpha: 1))
            context.fill(rect)
        }
        fill(NSColor(hue: hue, saturation: 0.18, brightness: 0.96, alpha: 1), CGRect(x: 0, y: 0, width: width, height: height))
        fill(NSColor(hue: hue, saturation: 0.65, brightness: 0.55, alpha: 1),
             CGRect(x: 0, y: height * 0.86, width: width, height: height * 0.14))
        for row in 0..<4 {
            let y = height * (0.66 - CGFloat(row) * 0.16)
            fill(NSColor(hue: hue, saturation: 0.35, brightness: 0.8, alpha: 1),
                 CGRect(x: width * 0.08, y: y, width: width * (0.3 + 0.14 * CGFloat(row)), height: height * 0.07))
        }
        fill(NSColor(hue: hue, saturation: 0.8, brightness: 0.4, alpha: 1),
             CGRect(x: width * progress, y: 0, width: max(2, width * 0.02), height: height * 0.86))
    }
}

extension Snapshot {
    @MainActor static func transcriptMediaMessages(_ fixture: TranscriptMediaFixture) -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-2 * 3600)
        var minute = 0.0
        func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            minute += 1.5
            m.timestamp = t0.addingTimeInterval(minute * 60)
            return m
        }
        let capture = fixture.base.appendingPathComponent("transient/tool-capture.png")
        var tool = msg("tool", "")
        tool.toolID = "media-fixture"
        tool.toolName = "Read"
        tool.toolInput = "docs/dashboard.png"
        tool.filePath = fixture.root.appendingPathComponent("docs/dashboard.png").path
        tool.toolResult = "[image]"
        let bytes = (try? capture.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
        tool.toolImages = [ChatImageReference(id: "media-fixture", path: capture.path, mediaType: "image/png", sizeBytes: bytes)]
        var messages = [
            msg("user", "Show me the dashboard and the mobile layout after the change."),
            tool,
            msg("assistant", """
                Here is the dashboard after the change.

                ![Dashboard after the change](docs/dashboard.png)

                The mobile layout:

                ![Mobile layout](docs/mobile.png)

                The receipt is a nearly white page, and the export is still loading:

                ![Receipt](docs/receipt.png)

                ![Export preview](docs/pending.png)

                The reference design is hosted, so it is a link and is not fetched:

                ![Design reference](https://example.com/design/reference.png)

                An inline chart and a file outside the project keep their text:

                ![Inline chart](data:image/png;base64,iVBORw0KGgo=)

                ![Private notes](/etc/private-notes.png)
                """),
            msg("user", "And the recording?"),
            msg("assistant", """
                I recorded the walkthrough. Double-click the poster to open it.

                [walkthrough.mp4](recordings/walkthrough.mp4)

                The same flow on a phone:

                ![Phone recording](recordings/portrait.mov)

                A file the decoder cannot read stays a file link, and a hosted video stays a plain link:

                [broken.mp4](recordings/broken.mp4)

                [Hosted demo](https://example.com/videos/demo.mp4)
                """),
        ]
        // The six newest messages are live SwiftUI rows, not the settled
        // document. One of them holds media too, because the same rule must
        // hold there: the local picture shows, the hosted one is a link.
        // (Six short fillers here once kept all media in the document, which
        // hid that the live rows fetched remote images.)
        messages += [
            msg("user", "Good. Keep the header colour."),
            msg("assistant", """
                Kept. The header after the change:

                ![Header after the change](docs/dashboard.png)

                The hosted reference stays a link here too:

                ![Design reference](https://example.com/design/reference.png)
                """),
            msg("user", "And the bars?"),
            msg("assistant", "The bars use the same scale as before."),
            msg("user", "Ship it."),
            msg("assistant", "Done."),
        ]
        return messages
    }

    /// Tool result images alone (owner report 2026-11-24): a picture captioned
    /// with the name the agent read, then the one-line rows shown when there
    /// is no preview (the transient file is gone; the file cannot be decoded).
    @MainActor static func transcriptToolImageMessages(_ fixture: TranscriptMediaFixture) -> [CommandemChat.ChatMessage] {
        let t0 = Date().addingTimeInterval(-2 * 3600)
        var minute = 0.0
        func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
            var m = CommandemChat.ChatMessage(role: role, text: text)
            minute += 1.5
            m.timestamp = t0.addingTimeInterval(minute * 60)
            return m
        }
        func read(_ name: String, transient: String, bytes: Int?) -> CommandemChat.ChatMessage {
            let file = fixture.base.appendingPathComponent("transient/" + transient)
            var tool = msg("tool", "")
            tool.toolID = "tool-" + transient
            tool.toolName = "Read"
            tool.toolInput = "/tmp/shots/" + name
            tool.filePath = "/tmp/shots/" + name
            tool.toolResult = "[image]"
            let size = bytes ?? (try? file.resourceValues(forKeys: [.fileSizeKey]).fileSize) ?? 0
            tool.toolImages = [ChatImageReference(id: (transient as NSString).deletingPathExtension, path: file.path,
                                                  mediaType: "image/png", sizeBytes: size)]
            return tool
        }
        let corrupt = fixture.base.appendingPathComponent("transient/7f8a358cf9d986993e21d377.png")
        try? Data(repeating: 0x2A, count: 62_837).write(to: corrupt)
        return [
            msg("user", "Read the three card screenshots and compare them."),
            read("screen-l.png", transient: "tool-capture.png", bytes: nil),
            read("screen-s.png", transient: "e730dc1b1a8ef012fbfa26f2.png", bytes: 67_735),
            read("screen-m.png", transient: "7f8a358cf9d986993e21d377.png", bytes: nil),
            msg("assistant", "The large card is above. The small one was a temporary file that is gone, and the medium one could not be decoded."),
            // The six newest messages are live rows; these keep the tool rows in the document.
            msg("user", "Which one should ship?"),
            msg("assistant", "The large card: its title has room at every width."),
            msg("user", "And the small one?"),
            msg("assistant", "Keep it for the sidebar only."),
            msg("user", "Fine."),
            msg("assistant", "Done."),
        ]
    }

    static let transcriptMediaSnapshotNames: [String] = {
        var names: [String] = []
        for slug in ["default", "page", "conversation", "console"] {
            for scheme in ["dark", "light"] { names.append("37-media-\(slug)-\(scheme)") }
        }
        names += ["37-media-toolimage-dark", "37-media-toolimage-light"]
        return names
    }()

    /// Built early in a full run, consumed by `renderTranscriptMedia`.
    @MainActor static var preparedTranscriptMediaFixture: TranscriptMediaFixture?
    @MainActor static func prepareTranscriptMediaFixture() {
        preparedTranscriptMediaFixture = TranscriptMediaFixture.make()
    }

    @MainActor static func renderTranscriptMedia(into dir: String) {
        let suiteName = "snapshot-media-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suiteName)
        }
        guard let fixture = preparedTranscriptMediaFixture ?? TranscriptMediaFixture.make() else { return }
        preparedTranscriptMediaFixture = nil
        defer { fixture.remove() }
        // The harness loads a missing picture inline (TranscriptMedia.picture).
        // One file is left out on purpose, so the sheet shows a reserved box
        // that is still waiting, not only finished pictures.
        TranscriptMedia.harnessLeavesPending = [
            fixture.root.appendingPathComponent("docs/pending.png").resolvingSymlinksInPath().path,
        ]
        defer { TranscriptMedia.harnessLeavesPending = [] }
        let messages = transcriptMediaMessages(fixture)
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        let variants: [(slug: String, preset: ChatStylePreset?, colour: ChatColourLevel)] = [
            ("default", nil, .off), ("page", .page, .balanced),
            ("conversation", .conversation, .balanced), ("console", .console, .balanced),
        ]
        for variant in variants {
            (variant.preset ?? .bubbles).apply(to: defaults)
            let values = (variant.preset ?? .bubbles).values
            let look = chatLook(for: variant.preset, colour: variant.colour)
            for (scheme, dark) in [("dark", true), ("light", false)] {
                let name = "37-media-\(variant.slug)-\(scheme)"
                FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8))
                shot(name, into: dir, size: CGSize(width: 760, height: 2800)) {
                    TranscriptMediaFixtureView(messages: messages, values: values, look: look, dark: dark,
                                               defaults: defaults, actions: noop, root: fixture.root.path)
                }
            }
        }
        let toolMessages = transcriptToolImageMessages(fixture)
        ChatStylePreset.bubbles.apply(to: defaults)
        for (scheme, dark) in [("dark", true), ("light", false)] {
            let name = "37-media-toolimage-\(scheme)"
            FileHandle.standardError.write(Data("commandem-snapshot: rendering \(name)\n".utf8))
            shot(name, into: dir, size: CGSize(width: 760, height: 900)) {
                TranscriptMediaFixtureView(messages: toolMessages, values: ChatStylePreset.bubbles.values,
                                           look: chatLook(for: nil, colour: .off), dark: dark,
                                           defaults: defaults, actions: noop, root: fixture.root.path)
            }
        }
    }
}

/// The real transcript (document plus live rows) with the chat pane's
/// environment, a private defaults store and the fixture project as media root.
private struct TranscriptMediaFixtureView: View {
    let chat: CommandemChat
    let values: ChatStylePreset.Values
    let look: TranscriptLookPrefs.Values
    let dark: Bool
    let defaults: UserDefaults
    let actions: ChatRowActions
    let root: String

    @MainActor init(messages: [CommandemChat.ChatMessage], values: ChatStylePreset.Values,
                    look: TranscriptLookPrefs.Values, dark: Bool, defaults: UserDefaults,
                    actions: ChatRowActions, root: String) {
        let c = CommandemChat()
        c.messages = messages
        c.connected = true
        chat = c
        self.values = values; self.look = look; self.dark = dark
        self.defaults = defaults; self.actions = actions; self.root = root
    }

    var body: some View {
        ChatTranscriptView(project: "harbor-api", chat: chat,
                           bubbleColorName: values.color, fontDesignName: values.design,
                           fontSizeName: values.size, showAllHistory: true, expandedTools: [],
                           findScrollTarget: nil, isResume: false, onShowAllHistory: {}, actions: actions)
            .equatable()
            .environment(\.transcriptLook, look)
            .environment(\.transcriptPalette,
                         look.colour == .off ? nil : TranscriptPalette.current(dark: dark))
            .environment(\.transcriptMediaRoot, root)
            .environment(\.chatAgentName, ChatAgentPrefs.label("claude"))
            .defaultAppStorage(defaults)
            .preferredColorScheme(dark ? .dark : .light)
            .background(Color(nsColor: dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1)
                                            : NSColor.white))
    }
}
#endif
