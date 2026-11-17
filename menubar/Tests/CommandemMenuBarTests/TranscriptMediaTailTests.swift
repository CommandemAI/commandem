import AppKit
import ImageIO
import Network
import SwiftUI
import UniformTypeIdentifiers
import XCTest
@testable import CommandemMenuBar

/// Counts TCP connections to a listener bound to 127.0.0.1, and drops them.
///
/// Why not a URLProtocol recorder: SwiftUI's AsyncImage was mounted under one
/// and the recorder saw nothing (three control runs, 2026-11-13), so a "zero
/// requests" assertion built on it could not fail. A loopback socket sees any
/// client, whatever session it uses. Nothing leaves the machine.
final class LoopbackHits: @unchecked Sendable {
    private let listener: NWListener
    private let lock = NSLock()
    private var hits = 0
    let port: UInt16

    init() throws {
        let parameters = NWParameters.tcp
        parameters.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: .any)
        listener = try NWListener(using: parameters)
        let ready = DispatchSemaphore(value: 0)
        listener.stateUpdateHandler = { state in
            switch state {
            case .ready, .failed, .cancelled: ready.signal()
            default: break
            }
        }
        listener.newConnectionHandler = { _ in }
        listener.start(queue: .global(qos: .userInitiated))
        _ = ready.wait(timeout: .now() + 5)
        port = listener.port?.rawValue ?? 0
        listener.newConnectionHandler = { [weak self] connection in
            self?.lock.lock(); self?.hits += 1; self?.lock.unlock()
            connection.cancel()
        }
    }

    var count: Int { lock.lock(); defer { lock.unlock() }; return hits }
    func reset() { lock.lock(); hits = 0; lock.unlock() }
    func url(_ path: String) -> URL { URL(string: "http://127.0.0.1:\(port)/\(path)")! }
    func stop() { listener.cancel() }
}

/// Media in the LIVE TAIL: the newest messages are ordinary SwiftUI rows
/// (`ChatMessageRow` over `MarkdownText`), not the settled document. The same
/// owner rule holds there: a remote image is a link and is never fetched, and a
/// local picture is shown only from inside the chat's project.
///
/// The real row is rendered off-screen by the snapshot renderer into a temp
/// directory. Nothing is launched and nothing leaves the machine.
@MainActor
final class TranscriptMediaTailTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var outside: URL { base.appendingPathComponent("outside") }
    private var shots: URL { base.appendingPathComponent("shots") }

    override func setUp() async throws {
        base = try MediaFixture.project()
        try FileManager.default.createDirectory(at: shots, withIntermediateDirectories: true)
        TranscriptMedia.resetForTesting()
    }

    override func tearDown() async throws {
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    /// One flat colour, so a rendered picture is recognisable by its pixels.
    private func flat(_ url: URL, red: CGFloat, green: CGFloat, blue: CGFloat) throws {
        let context = try XCTUnwrap(CGContext(data: nil, width: 240, height: 160, bitsPerComponent: 8, bytesPerRow: 0,
                                              space: CGColorSpaceCreateDeviceRGB(),
                                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.setFillColor(CGColor(red: red, green: green, blue: blue, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: 240, height: 160))
        let destination = try XCTUnwrap(CGImageDestinationCreateWithURL(
            url as CFURL, UTType.png.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(destination, try XCTUnwrap(context.makeImage()), nil)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
    }

    /// Render through the snapshot renderer (the path every view snapshot uses).
    private func render(_ name: String, height: CGFloat = 900, @ViewBuilder _ view: () -> some View) throws -> NSBitmapImageRep {
        Snapshot.shot(name, into: shots.path, size: CGSize(width: 620, height: height), view)
        return try XCTUnwrap(NSBitmapImageRep(data: try Data(contentsOf: shots.appendingPathComponent(name + ".png"))))
    }

    /// The real live-tail row for an assistant message, with the chat pane's
    /// media root in its environment.
    private func tailRow(_ markdown: String) -> some View {
        let noop = ChatRowActions(
            copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {},
            toggleTool: { _ in }, openFile: { _ in })
        return ChatMessageRow(message: CommandemChat.ChatMessage(role: "assistant", text: markdown),
                              bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "100",
                              densityName: "regular", busy: false, toolExpanded: false,
                              userIndex: nil, contextTurn: nil, actions: noop)
            .environment(\.transcriptMediaRoot, root.path)
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    private func settle(_ seconds: TimeInterval) {
        RunLoop.current.run(until: Date().addingTimeInterval(seconds))
    }

    /// The colour the renderer produces for a flat picture file: the centre
    /// pixel of that picture shown alone. Self-calibrating, so the window's
    /// colour space cannot make the instrument blind.
    private func renderedColour(of file: URL, name: String) throws -> NSColor {
        let image = try XCTUnwrap(NSImage(contentsOf: file))
        let rep = try render(name, height: 200) { Image(nsImage: image).resizable() }
        return try XCTUnwrap(rep.colorAt(x: rep.pixelsWide / 2, y: rep.pixelsHigh / 2)?.usingColorSpace(.deviceRGB))
    }

    private func count(_ marker: NSColor, in rep: NSBitmapImageRep) -> Int {
        var hits = 0
        for y in stride(from: 0, to: rep.pixelsHigh, by: 2) {
            for x in stride(from: 0, to: rep.pixelsWide, by: 2) {
                guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { continue }
                if abs(c.redComponent - marker.redComponent) < 0.05, abs(c.greenComponent - marker.greenComponent) < 0.05,
                   abs(c.blueComponent - marker.blueComponent) < 0.05 { hits += 1 }
            }
        }
        return hits
    }

    func testRemoteImageLineInATailRowIssuesNoRequest() throws {
        let server = try LoopbackHits()
        defer { server.stop() }
        XCTAssertNotEqual(server.port, 0, "INSTRUMENT_INVALID: no loopback listener")
        // Control 1: the listener counts a plain request.
        let answered = expectation(description: "control request finished")
        URLSession(configuration: .ephemeral).dataTask(with: server.url("ping")) { _, _, _ in answered.fulfill() }.resume()
        wait(for: [answered], timeout: 10)
        XCTAssertGreaterThan(server.count, 0, "the listener must count a request or this test proves nothing")
        // Control 2: it also counts a SwiftUI AsyncImage rendered by this same
        // renderer, which is what the row used for a remote image line.
        server.reset()
        _ = try render("control-async", height: 200) { AsyncImage(url: server.url("control.png")) }
        settle(0.5)
        XCTAssertGreaterThan(server.count, 0, "the renderer must let an AsyncImage fetch or this test proves nothing")

        server.reset()
        _ = try render("row-remote") {
            tailRow("""
                The reference design:

                ![Design reference](\(server.url("design.png?session=abc123").absoluteString))

                ![](\(server.url("second.png").absoluteString))
                """)
        }
        settle(1.0)
        XCTAssertEqual(server.count, 0, "a remote image line in the live tail must issue no request")
    }

    func testPicturesOutsideTheProjectAreNeverShownByATailRow() throws {
        let secret = outside.appendingPathComponent("secret.png")
        try flat(secret, red: 1, green: 0, blue: 1)
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("leak.png"), withDestinationURL: secret)
        try FileManager.default.createSymbolicLink(at: root.appendingPathComponent("linkdir"), withDestinationURL: outside)

        // Control: the instrument sees the secret picture when a view shows it.
        let marker = try renderedColour(of: secret, name: "control-secret")
        let shown = try render("control-shown", height: 300) { Image(nsImage: NSImage(contentsOf: secret)!) }
        XCTAssertGreaterThan(count(marker, in: shown), 500, "the instrument must detect the picture or this test proves nothing")

        // A `~` path that climbs out of the home directory to the same file.
        let climb = String(repeating: "/..", count: NSHomeDirectory().split(separator: "/").count)
        let escapes = [
            secret.path,                                   // absolute, outside the project
            "~" + climb + secret.path,                     // through the home directory
            secret.absoluteString,                         // file://
            root.appendingPathComponent("leak.png").path,  // a symlink inside that points outside
            "leak.png",
            "linkdir/secret.png",
            "../outside/secret.png",
        ]
        let row = try render("row-escapes", height: 1600) {
            tailRow(escapes.map { "![secret](\($0))" }.joined(separator: "\n\n"))
        }
        XCTAssertEqual(count(marker, in: row), 0, "a picture outside the project must never be read into a tail row")
        for src in escapes {
            XCTAssertEqual(TranscriptMedia.resolve(src, root: root.path), .none, src)
        }
    }

    func testInProjectPictureIsLoadedOffTheBodyAndShownInATailRow() throws {
        let ok = root.appendingPathComponent("docs/ok.png")
        try flat(ok, red: 0, green: 1, blue: 0)
        let marker = try renderedColour(of: ok, name: "control-ok")
        let markdown = "The result:\n\n![Result](docs/ok.png)\n"
        // Loads held: the row is mounted, laid out and drawn, and nothing has
        // been read. A decode in `body` would show the picture here.
        TranscriptMedia.holdsLoadsForTesting = true
        let started = TranscriptMedia.loadsStarted
        let waiting = try render("row-waiting") { tailRow(markdown) }
        XCTAssertEqual(count(marker, in: waiting), 0, "the row shows text until the background load finishes")
        XCTAssertEqual(TranscriptMedia.loadsStarted, started, "nothing is loaded while the row renders")

        let path = MediaFixture.real(ok)
        let done = expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
        TranscriptMedia.holdsLoadsForTesting = false
        wait(for: [done], timeout: 20)
        XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1, "one background load")
        guard case .local(let file) = TranscriptMedia.resolve("docs/ok.png", root: root.path) else { return XCTFail("not resolved") }
        XCTAssertNotNil(TranscriptImage.cached(file.key), "the settled document then finds the picture in the shared cache")

        let loaded = try render("row-loaded") { tailRow(markdown) }
        XCTAssertGreaterThan(count(marker, in: loaded), 500, "the in-project picture is shown once it is loaded")
    }

    nonisolated func testRowPresentationIsDecidedFromTheTextAlone() {
        let root = "/tmp/proj"
        let remote = URL(string: "https://images.invalid/a.png?x=1")!
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "Diagram", src: remote.absoluteString, root: root),
                       .link(label: "Diagram", url: remote), "a remote image is a link labelled with its alt text")
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "", src: remote.absoluteString, root: nil),
                       .link(label: "images.invalid", url: remote), "also on a surface with no media root: never an image")
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "c", src: "data:image/png;base64,iVBORw0KGgo=", root: root), .text)
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "c", src: "javascript:alert(1)", root: root), .text)
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "c", src: "docs/a.png", root: nil), .text, "no media root: nothing local")
        XCTAssertEqual(TranscriptMedia.rowPresentation(alt: "c", src: "docs/a.png", root: root), .local)
    }

    /// The two calls this view must never contain again. A source check, as a
    /// second line behind the behaviour tests above.
    nonisolated func testMarkdownImageViewHasNoFetchAndNoSynchronousFileRead() throws {
        let source = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/MarkdownText.swift")
        let text = try String(contentsOf: source, encoding: .utf8)
        let code = text.components(separatedBy: "\n").filter { !$0.trimmingCharacters(in: .whitespaces).hasPrefix("//") }
            .joined(separator: "\n")
        XCTAssertTrue(code.contains("struct MarkdownImageView"), "the scan must be reading the right file")
        XCTAssertFalse(code.contains("AsyncImage("), "a remote Markdown image is a link, never fetched")
        XCTAssertFalse(code.contains("contentsOfFile"), "no file is read in a row body")
    }
}
