import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Transcript media in the MOUNTED documents: the two chat-styled renderers
/// (`TranscriptDocView`, `AppKitTranscriptView`) built by SwiftUI from the
/// chat pane's environment, in an off-screen window.
///
/// Every other media test sets `style.mediaRoot` by hand. These prove the
/// treatment is delivered: the environment's media root reaches the style the
/// representable builds. Drop `s.mediaRoot = mediaRoot` from either style
/// builder (a merge can) and no local picture renders in the app; these fail.
final class TranscriptMediaMountedTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        TranscriptMedia.holdsLoadsForTesting = false
    }

    override func tearDown() {
        TranscriptMedia.holdsLoadsForTesting = false
        try? FileManager.default.removeItem(at: base)
    }

    @MainActor private final class Mount {
        let hosting: NSHostingView<AnyView>
        let window: NSWindow
        let viewport = ChatHistoryViewport()
        let presentation = UUID()
        var installs = 0

        init() {
            hosting = NSHostingView(rootView: AnyView(EmptyView()))
            hosting.frame = NSRect(x: 0, y: 0, width: 640, height: 700)
            window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
            var callbacks = ChatHistoryViewport.Callbacks()
            callbacks.reserveIntent = { _ in true }
            viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
            window.contentView = hosting
            window.setIsVisible(true)
        }

        func show(_ view: some View) {
            hosting.rootView = AnyView(view)
            hosting.layoutSubtreeIfNeeded()
        }

        /// The history reader: the settled document with its viewport.
        func showReader(_ messages: [CommandemChat.ChatMessage], mediaRoot: String?, defaults: UserDefaults) {
            show(ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                                  expandedRuns: [], onToggleRun: nil,
                                  historyViewport: viewport, historyPresentation: presentation,
                                  onInstalledHistoryDocument: { [weak self] _, _, _ in self?.installs += 1 },
                                  historyUnfoldToolRuns: false, historyLeadingInset: 0)
                    .frame(maxWidth: .infinity)
            }
            .environment(\.transcriptMediaRoot, mediaRoot)
            .defaultAppStorage(defaults))
        }

        func textViews() -> [NSTextView] {
            func all(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(all) }
            return all(hosting).compactMap { $0 as? NSTextView }.filter { !$0.isEditable }
        }

        func close() {
            hosting.rootView = AnyView(EmptyView())
            window.contentView = nil
            window.orderOut(nil)
            viewport.deactivate()
            window.close()
        }
    }

    @MainActor private func pumpUntil(_ seconds: TimeInterval = 5, _ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(seconds)
        while !condition(), Date() < end { RunLoop.main.run(until: Date().addingTimeInterval(0.01)) }
        return condition()
    }

    private func withPrivateDefaults(_ body: (UserDefaults) throws -> Void) throws {
        guard TestPrefsOverride.active == nil else { return XCTFail("INSTRUMENT_INVALID: private test defaults required") }
        _ = NSApplication.shared
        let suite = "commandem.media.mounted." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suite)
        }
        try body(defaults)
    }

    private func finished(_ file: URL, observed: ((String, Bool) -> Void)? = nil) -> XCTestExpectation {
        let expectedPath = file.resolvingSymlinksInPath().path
        return expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            let path = (note.object as? NSString).map { $0 as String } ?? ""
            // Match the exact owned source identity, not a basename shared
            // with a load left over from another fixture.
            let accepted = URL(fileURLWithPath: path).resolvingSymlinksInPath().path == expectedPath
            observed?(path, accepted)
            return accepted
        }
    }

    /// A delayed load from a different owned fixture can have the same file
    /// name. It must be observed but must not satisfy this fixture's arrival.
    /// Posting both notifications is synchronous; no sleep establishes the
    /// negative result and no actual media load or window is needed here.
    func testLoadArrivalRejectsUnrelatedSameBasenameBeforeAcceptingExactPath() throws {
        let expected = root.appendingPathComponent("docs/shot.png").resolvingSymlinksInPath()
        let unrelated = base.appendingPathComponent("outside/shot.png").resolvingSymlinksInPath()
        try MediaFixture.png(expected)
        try MediaFixture.png(unrelated)
        XCTAssertNotEqual(unrelated.path, expected.path)
        XCTAssertEqual(unrelated.lastPathComponent, expected.lastPathComponent)
        var observedPaths: [String] = []
        var acceptedPaths: [String] = []
        let arrival = finished(expected) { path, accepted in
            observedPaths.append(path)
            if accepted { acceptedPaths.append(path) }
        }
        // An erroneous early fulfillment should fail our explicit admission
        // assertions, rather than create an over-fulfillment instrument error.
        arrival.assertForOverFulfill = false

        NotificationCenter.default.post(name: TranscriptMedia.didFinishLoad, object: unrelated.path as NSString)
        XCTAssertEqual(observedPaths, [unrelated.path], "delivery witness: the actual notification predicate saw the unrelated path")
        XCTAssertTrue(acceptedPaths.isEmpty, "an unrelated fixture with the same basename must not fulfill this arrival")

        NotificationCenter.default.post(name: TranscriptMedia.didFinishLoad, object: expected.path as NSString)
        XCTAssertEqual(observedPaths, [unrelated.path, expected.path], "the exact path must reach the same predicate after the rejected opposite")
        XCTAssertEqual(acceptedPaths, [expected.path], "only this fixture's exact owned path may fulfill its arrival")
        wait(for: [arrival], timeout: 1)
    }

    private func media(_ text: NSTextView) -> [TranscriptMedia.Attachment] {
        text.textStorage.map(MediaFixture.media) ?? []
    }

    @MainActor
    func testBothChatRenderersTakeTheMediaRootFromTheEnvironment() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let messages = [CommandemChat.ChatMessage(role: "assistant", text: "Here it is.\n\n![Shot](docs/shot.png)\n")]
        try withPrivateDefaults { defaults in
            let renderers: [(name: String, view: (String?) -> AnyView)] = [
                ("TranscriptDocView", { mediaRoot in
                    AnyView(ScrollView {
                        TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil)
                            .frame(maxWidth: .infinity)
                    }.environment(\.transcriptMediaRoot, mediaRoot).defaultAppStorage(defaults))
                }),
                ("AppKitTranscriptView", { mediaRoot in
                    AnyView(AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                                                followBottom: false, windowBase: messages.count)
                        .environment(\.transcriptMediaRoot, mediaRoot).defaultAppStorage(defaults))
                }),
            ]
            for renderer in renderers {
                // Control first: with no media root the same mount renders the text.
                let plain = Mount()
                plain.show(renderer.view(nil))
                if renderer.name == "AppKitTranscriptView" {
                    XCTAssertTrue(pumpUntil { plain.textViews().contains {
                        ($0.delegate as? AppKitTranscriptView.Coordinator)?.paintedMessages.count == messages.count
                    } }, "INSTRUMENT_INVALID: AppKit must paint the explicitly admitted message window")
                }
                XCTAssertTrue(pumpUntil { plain.textViews().contains { $0.string.contains("[image: Shot]") } },
                              "\(renderer.name): control, no media root keeps the textual fallback")
                XCTAssertTrue(plain.textViews().allSatisfy { media($0).isEmpty })
                plain.close()

                let mount = Mount()
                mount.show(renderer.view(root.path))
                XCTAssertTrue(pumpUntil { mount.textViews().contains { !self.media($0).isEmpty } },
                              "\(renderer.name): the environment's media root must reach the document style, or no local picture renders")
                mount.close()
            }
        }
    }

    /// The newest messages draw through the live tail's TranscriptFragmentHost,
    /// not the settled document. It must take the same media root, or the
    /// newest picture is the text "[image: alt]" while older ones render.
    @MainActor
    func testLiveTailFragmentHostRendersMediaLikeSettledRows() throws {
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        let message = CommandemChat.ChatMessage(role: "assistant", text: """
            Newest picture:

            ![Shot](docs/shot.png)

            Hosted:

            ![Remote](https://example.invalid/a.png)

            Outside:

            ![Secret](../outside/secret.png)
            """)
        try withPrivateDefaults { defaults in
            func host(_ mediaRoot: String?) -> AnyView {
                AnyView(TranscriptFragmentHost(messages: [message], fontSizeName: "100", fontDesignName: "System",
                                               single: .init())
                    .frame(width: 600)
                    .environment(\.transcriptMediaRoot, mediaRoot).defaultAppStorage(defaults))
            }
            let plain = Mount()
            plain.show(host(nil))
            XCTAssertTrue(pumpUntil { plain.textViews().contains { $0.string.contains("[image: Shot]") } },
                          "control: no media root keeps the textual fallback")
            plain.close()

            let mount = Mount()
            mount.show(host(root.path))
            XCTAssertTrue(pumpUntil { mount.textViews().contains { !self.media($0).isEmpty } },
                          "an in-project image in a tail row must render as a picture")
            let tv = try XCTUnwrap(mount.textViews().first { !self.media($0).isEmpty })
            XCTAssertEqual(self.media(tv).count, 1, "only the in-project image is a picture")
            XCTAssertFalse(tv.string.contains("[image: Shot]"))
            XCTAssertTrue(tv.string.contains("Remote"), "a remote image is a link labelled with its alt text")
            XCTAssertFalse(tv.string.contains("[image: Remote]"))
            XCTAssertTrue(tv.string.contains("[image: Secret]"), "a path outside the project stays text")
            mount.close()
        }
    }

    /// Restored history with pictures in the mounted reader: the document
    /// seals, stays sealed when the pictures arrive, and pages (older messages
    /// prepended) without re-requesting what it already shows.
    @MainActor
    func testMountedHistoryReaderPagesWithPicturesAndKeepsItsSeal() throws {
        let capture = try MediaFixture.png(base.appendingPathComponent("capture.png"))
        try MediaFixture.png(root.appendingPathComponent("docs/shot.png"))
        try MediaFixture.png(root.appendingPathComponent("docs/old.png"))
        var tool = CommandemChat.ChatMessage(role: "tool", text: "")
        tool.toolName = "Read"
        tool.toolResult = "[image]"
        tool.toolImages = [ChatImageReference(id: "t", path: capture.path, mediaType: "image/png", sizeBytes: 10)]
        let newest = [
            tool,
            CommandemChat.ChatMessage(role: "assistant", text: "The screen now:\n\n![Shot](docs/shot.png)\n"),
            CommandemChat.ChatMessage(role: "user", text: "Good."),
        ]
        let older = [
            CommandemChat.ChatMessage(role: "user", text: "What did it look like before?"),
            CommandemChat.ChatMessage(role: "assistant", text: "Before the change:\n\n![Old](docs/old.png)\n"),
        ]
        try withPrivateDefaults { defaults in
            let mount = Mount()
            defer { mount.close() }
            let arrivals = [finished(capture), finished(root.appendingPathComponent("docs/shot.png"))]
            mount.showReader(newest, mediaRoot: root.path, defaults: defaults)
            XCTAssertTrue(pumpUntil { mount.installs > 0 }, "INSTRUMENT_INVALID: the reader must install its document")
            let text = try XCTUnwrap(mount.textViews().first { $0.delegate is TranscriptDocView.Coordinator })
            let storage = try XCTUnwrap(text.textStorage)
            XCTAssertTrue(pumpUntil { media(text).count == 2 },
                          "the tool image and the Markdown image are both in the mounted document (the Markdown one after its background check swaps the reserved box)")
            let first = ChatHistoryViewport.sealNativeBodyReporting(storage)
            XCTAssertNil(first.rejection, "a document with pictures must seal")
            let sealed = try XCTUnwrap(first.sealed)
            let before = storage.string

            wait(for: arrivals, timeout: 20)
            XCTAssertTrue(media(text).allSatisfy(\.settled), "the pictures arrive in the mounted attachments")
            XCTAssertEqual(storage.string, before, "an arriving picture changes no text")
            XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(sealed, storage), "the seal taken before the load still matches")

            // Page: older history is prepended.
            let installs = mount.installs
            let started = TranscriptMedia.loadsStarted
            let last = finished(root.appendingPathComponent("docs/old.png"))
            mount.showReader(older + newest, mediaRoot: root.path, defaults: defaults)
            XCTAssertTrue(pumpUntil { mount.installs > installs && (text.textStorage?.string.contains("What did it look like before?") ?? false) },
                          "the paged document is installed in the same reader")
            wait(for: [last], timeout: 20)
            let paged = media(text)
            XCTAssertEqual(paged.count, 3)
            XCTAssertTrue(paged.allSatisfy(\.settled))
            XCTAssertEqual(TranscriptMedia.loadsStarted, started + 1, "only the newly paged picture is loaded; the two on screen are reused")
            let again = ChatHistoryViewport.sealNativeBodyReporting(try XCTUnwrap(text.textStorage))
            XCTAssertNil(again.rejection, "the paged document seals too")
            XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(try XCTUnwrap(again.sealed), try XCTUnwrap(text.textStorage)))
        }
    }
}
