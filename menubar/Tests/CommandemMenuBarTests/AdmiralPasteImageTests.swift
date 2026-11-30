import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-28: an image cannot be pasted into the Admiral chat
/// (the toolbar panel) while normal chats accept it. These mount the real
/// pane composer (ChatPaneView.composerBox) for the Admiral namespace and for
/// an ordinary chat tab namespace, offscreen, and paste an image from a
/// private pasteboard through the text view's own paste.
@MainActor
final class AdmiralPasteImageTests: XCTestCase {
    @MainActor
    private final class ImageDragInfo: NSObject, @preconcurrency NSDraggingInfo {
        let draggingDestinationWindow: NSWindow?
        let draggingPasteboard: NSPasteboard
        let draggingLocation: NSPoint
        let draggingSource: Any?
        let draggingSourceOperationMask: NSDragOperation = .copy
        let draggedImageLocation: NSPoint = .zero
        let draggedImage: NSImage? = nil
        let draggingSequenceNumber = 1
        var draggingFormation: NSDraggingFormation = .none
        var animatesToDestination = false
        var numberOfValidItemsForDrop = 1
        var springLoadingHighlight: NSSpringLoadingHighlight { .none }

        init(window: NSWindow, pasteboard: NSPasteboard, point: NSPoint, source: NSView) {
            draggingDestinationWindow = window
            draggingPasteboard = pasteboard
            draggingLocation = point
            draggingSource = source
        }

        func slideDraggedImage(to screenPoint: NSPoint) {}
        override func namesOfPromisedFilesDropped(atDestination dropDestination: URL) -> [String]? { nil }
        func resetSpringLoading() {}
        func enumerateDraggingItems(options enumOpts: NSDraggingItemEnumerationOptions,
                                    for view: NSView?, classes classArray: [AnyClass],
                                    searchOptions: [NSPasteboard.ReadingOptionKey: Any],
                                    using block: (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {}
    }


    private var pasteboards: [NSPasteboard] = []
    private var suite: String?
    private var imageFiles: [URL] = []
    private final class ImagePromise: NSObject, NSFilePromiseProviderDelegate {
        func filePromiseProvider(_ provider: NSFilePromiseProvider, fileNameForType type: String) -> String { "Screenshot.png" }
        func filePromiseProvider(_ provider: NSFilePromiseProvider, writePromiseTo url: URL, completionHandler: @escaping (Error?) -> Void) { completionHandler(nil) }
    }

    override func tearDown() async throws {
        pasteboards.forEach { $0.releaseGlobally() }
        pasteboards = []
        imageFiles.forEach { try? FileManager.default.removeItem(at: $0) }
        TestPrefsOverride.active = nil
        if let suite { UserDefaults().removePersistentDomain(forName: suite) }
        try await super.tearDown()
    }

    private func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }

    private func png() -> Data {
        let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 6, pixelsHigh: 4, bitsPerSample: 8, samplesPerPixel: 4,
                                   hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
        return rep.representation(using: .png, properties: [:])!
    }

    /// Mounts the composer of a chat living in `namespace` and pastes a PNG.
    private func pastedImageCount(namespace: String, agent: String = "claude") throws -> Int {
        _ = NSApplication.shared
        let model = CommandemModel(); model.commandemPath = "/usr/bin/false"
        let chat = CommandemChat()
        chat.registryProject = "Synthetic project"
        chat.registryPreferenceKey = namespace
        let pane = ChatPaneView(project: "Synthetic project", model: model, chat: chat,
            mode: .constant("default"), chatModel: .constant("default"),
            chatEffort: .constant("default"), chatAgent: .constant(agent),
            chatWorkbench: .constant(false), pick: .constant(.fresh),
            reloadNonce: .constant(0), findRequest: .constant(0))
        let host = NSHostingView(rootView: pane.composerBox.frame(width: 500))
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 200)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first)
        defer {
            editor.invalidateFocusPublication()
            window.contentView = nil; window.orderOut(nil); window.close()
        }
        let board = NSPasteboard(name: NSPasteboard.Name("admiral-paste-test-\(UUID().uuidString)"))
        pasteboards.append(board)
        board.clearContents()
        board.setData(png(), forType: .png)
        editor.pasteboardSource = { board }
        editor.paste(nil)
        return chat.pendingImages.count
    }

    private func isolateDefaults() {
        let name = "admiral-paste-image-test-\(UUID().uuidString)"
        suite = name
        TestPrefsOverride.active = ScratchDefaults(suiteName: name)!
    }

    func testAnOrdinaryChatTabTakesAPastedImage() throws {
        isolateDefaults()
        XCTAssertEqual(try pastedImageCount(namespace: "Synthetic project\u{1}tab:23"), 1)
    }

    func testTheAdmiralChatTakesAPastedImage() throws {
        isolateDefaults()
        let ns = AdmiralTab.ensureNamespace(host: "Synthetic project")
        XCTAssertTrue(AdmiralTab.isTab(namespace: ns))
        XCTAssertEqual(try pastedImageCount(namespace: ns), 1)
    }

    /// The production wiring: the Admiral drawer's ChatTabHost (and an ordinary
    /// chat tab's) mounted through the real registry, with the hosted composer.
    private func hostedPastedImageCount(namespace: String, panel: Bool, dropping: Bool = false, fileAndPromise: Bool = false) async throws -> Int {
        _ = NSApplication.shared
        return try await ChatRegistry.withIsolatedRegistryForTesting { registry in
            let model = CommandemModel(); model.commandemPath = "/usr/bin/false"
            let state = registry.viewState(project: "Synthetic project", key: namespace)
            let chat = registry.chat(project: "Synthetic project", key: namespace, agent: state.chatAgent)
            let tabHost = ChatTabHost(project: "Synthetic project", model: model, paneChat: nil,
                                      chatState: state, chatRegistry: registry, namespace: namespace,
                                      openRoadmapRef: nil, onOpenCrossSearchResult: nil)
            let host: NSHostingView<AnyView> = panel
                ? NSHostingView(rootView: AnyView(AdmiralPanelSurface(
                    store: .shared, deliverer: .shared, commandemPath: nil, deliver: { _ in },
                    isPinned: false, setPinned: { _ in }, close: {}) { tabHost }))
                : NSHostingView(rootView: AnyView(tabHost))
            host.frame = NSRect(x: 0, y: 0, width: 520, height: 700)
            let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            host.layoutSubtreeIfNeeded()
            for _ in 0..<40 {
                RunLoop.current.run(until: Date().addingTimeInterval(0.05))
                host.layoutSubtreeIfNeeded()
                if descendants(host).contains(where: { $0 is ComposerTextView }) { break }
            }
            let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first,
                                       "no composer mounted")
            defer { editor.invalidateFocusPublication(); window.contentView = nil; window.orderOut(nil); window.close() }
            XCTAssertNotNil(editor.onPasteAttachments, "the composer has no paste-attachment handler")
            let board = NSPasteboard(name: NSPasteboard.Name("admiral-paste-test-\(UUID().uuidString)"))
            pasteboards.append(board)
            board.clearContents()
            let promise = ImagePromise()
            if fileAndPromise {
                let url = FileManager.default.temporaryDirectory.appendingPathComponent("admiral-drop-\(UUID().uuidString).png")
                try png().write(to: url)
                imageFiles.append(url)
                board.writeObjects([url as NSURL, NSFilePromiseProvider(fileType: "public.png", delegate: promise)])
            } else {
                board.setData(png(), forType: .png)
            }
            defer { withExtendedLifetime(promise) {} }
            if dropping {
                let drag = ImageDragInfo(window: window, pasteboard: board,
                                         point: editor.convert(NSPoint(x: 4, y: 4), to: nil), source: host)
                _ = editor.draggingEntered(drag)
                _ = editor.prepareForDragOperation(drag)
                _ = editor.performDragOperation(drag)
                editor.concludeDragOperation(drag)
            } else {
                editor.pasteboardSource = { board }
                editor.paste(nil)
            }
            return chat.pendingImages.count
        }
    }

    func testHostedOrdinaryChatTabTakesAPastedImage() async throws {
        isolateDefaults()
        let n = try await hostedPastedImageCount(namespace: "Synthetic project\u{1}tab:23", panel: false)
        XCTAssertEqual(n, 1)
    }

    func testHostedAdmiralPanelTakesAPastedImage() async throws {
        isolateDefaults()
        let ns = AdmiralTab.ensureNamespace(host: "Synthetic project")
        let n = try await hostedPastedImageCount(namespace: ns, panel: true)
        XCTAssertEqual(n, 1)
    }

    // Calls the native destination, not paste(), so a paste-only fix cannot
    // satisfy this control. No HID, visible window, or real clipboard is used.
    func testHostedAdmiralComposerTakesADroppedImage() async throws {
        isolateDefaults()
        let ns = AdmiralTab.ensureNamespace(host: "Synthetic project")
        let count = try await hostedPastedImageCount(namespace: ns, panel: true, dropping: true)
        XCTAssertEqual(count, 1)
    }

    func testHostedOrdinaryComposerTakesADroppedImage() async throws {
        isolateDefaults()
        let count = try await hostedPastedImageCount(namespace: "Synthetic project\u{1}tab:23", panel: false, dropping: true)
        XCTAssertEqual(count, 1)
    }

    func testHostedAdmiralComposerPastesAndDropsAFileURLWithAPromise() async throws {
        isolateDefaults()
        let ns = AdmiralTab.ensureNamespace(host: "Synthetic project")
        for dropping in [false, true] {
            let count = try await hostedPastedImageCount(namespace: ns, panel: true, dropping: dropping, fileAndPromise: true)
            XCTAssertEqual(count, 1, "dropping=\(dropping)")
        }
    }

    /// Mission m-85506ede: Edit > Paste validation decides whether Cmd-V reaches
    /// `paste`. A plain-text NSTextView reports it disabled for an image-only
    /// pasteboard, so the key was swallowed (reproduced in the VM gate).
    func testEditPasteIsEnabledForAnImageOnlyPasteboard() {
        _ = NSApplication.shared
        let board = NSPasteboard(name: NSPasteboard.Name("admiral-paste-validate-\(UUID().uuidString)"))
        pasteboards.append(board)
        board.clearContents()
        board.setData(png(), forType: .png)
        let editor = ComposerTextView(frame: NSRect(x: 0, y: 0, width: 200, height: 40))
        editor.isRichText = false
        editor.pasteboardSource = { board }
        let item = NSMenuItem(title: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        editor.onPasteAttachments = { _ in true }
        XCTAssertTrue(editor.validateUserInterfaceItem(item), "an attachable image enables Edit > Paste")
        XCTAssertTrue(ComposerPaste.hasAttachment(board))
        board.clearContents()
        board.setString("plain text", forType: .string)
        XCTAssertFalse(ComposerPaste.hasAttachment(board), "text stays an ordinary paste")
        board.clearContents()
        XCTAssertFalse(ComposerPaste.hasAttachment(board), "an empty pasteboard attaches nothing")
    }
}
